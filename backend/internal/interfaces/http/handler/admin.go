package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
	"go.uber.org/zap"
)

// ReadModelRebuilder rebuilds CQRS read model tables for a given app.
type ReadModelRebuilder interface {
	RebuildForApp(ctx context.Context, appID uuid.UUID) error
}

// AdminAuditor records an admin action durably, and says so when it cannot.
//
// Narrow on purpose: the synchronous write is the only thing this package needs
// from AuditService, and depending on the whole service would invite a handler
// to reach for the fire-and-forget Log instead. Satisfied by
// *service.AuditService.
type AdminAuditor interface {
	LogSync(ctx context.Context, userID *uuid.UUID, action entity.AuditAction,
		resourceType entity.AuditResourceType, resourceID *uuid.UUID,
		details map[string]any, ipAddress, userAgent string) error
}

// AdminHandler serves admin dashboard endpoints.
type AdminHandler struct {
	adminRepo        repository.AdminRepository
	triggers         AdminTriggerPublisher
	readModelBuilder ReadModelRebuilder
	auditor          AdminAuditor
}

// Admin trigger kinds. These are the wire values carried through Redis, so the
// publisher (this package) and the consumer (the scheduler role) name the same
// constants rather than two copies of the same string literal.
const (
	AdminTriggerKindDailySummary = "daily_summary"
	AdminTriggerKindDailyCatchup = "daily_catchup"
)

// AdminTriggerPublisher hands an operator-initiated scheduler run to whichever
// process runs the scheduler role, and returns the id it can be followed by.
//
// The handler used to hold *scheduler.NotificationScheduler and
// *scheduler.DailyCatchupScheduler directly and call them synchronously. Under
// the role split those handles are nil on an api instance — the schedulers run
// in a different process — so the admin trigger would have answered 503 on
// every instance that serves the admin UI. Publishing is what makes the
// trigger work across the split, and it also stops the HTTP request owning a
// platform-wide job: RunForHour and RunOnce iterate every user and every app
// against a 15s WriteTimeout.
type AdminTriggerPublisher interface {
	PublishAdminTrigger(ctx context.Context, kind string, params map[string]any) (jobID string, err error)
}

// ErrAdminTriggerQueueFull is returned by a publisher that refused the trigger
// because the queue is at its cap — nothing was enqueued and nothing was
// dropped.
//
// Declared here, in the package that must MAP it, rather than next to the
// publisher: the handler is what turns it into a status code, and it owes the
// caller a different answer from "the publish broke". A full queue means the
// scheduler role is not draining, which is a 503 the operator can act on.
var ErrAdminTriggerQueueFull = errors.New("admin trigger queue is full")

// WithTriggerPublisher supplies the sink for operator-initiated scheduler runs.
func (h *AdminHandler) WithTriggerPublisher(p AdminTriggerPublisher) *AdminHandler {
	h.triggers = p
	return h
}

// publishTrigger records the action, publishes it, and writes the 202. It
// returns having written a response in every case.
//
// 202 and not 200: the count the old synchronous handlers returned
// ("users_notified", "jobs_enqueued") was the one thing a published trigger
// cannot report, and inventing a zero for it would have been a fabricated
// value rendered as a fact. The job id is what the caller actually gets.
func (h *AdminHandler) publishTrigger(w http.ResponseWriter, r *http.Request,
	kind string, action entity.AuditAction, params map[string]any) {

	if h.triggers == nil {
		apierror.WriteStatus(w, http.StatusServiceUnavailable, "admin trigger publisher not configured")
		return
	}

	if !h.auditOrRefuse(w, r, action, entity.AuditResourcePlatform, nil, params) {
		return
	}

	jobID, err := h.triggers.PublishAdminTrigger(r.Context(), kind, params)
	if err != nil {
		logging.FromContext(r.Context()).Error("admin trigger publish failed",
			zap.String("kind", kind), zap.Error(err))

		// The authorizing record above was written for an action that did not
		// happen. Record the outcome too rather than leaving a trail that says
		// an operator triggered a job which never existed. Best-effort: this is
		// a correction to an already-written row, so failing it must not turn a
		// publish failure into a second, different error for the caller.
		h.recordTriggerFailure(r, action, kind, params, err)

		if errors.Is(err, ErrAdminTriggerQueueFull) {
			// 503, not 202: "accepted" would be a lie, and not 502 either —
			// nothing is broken, the scheduler role is simply not draining.
			apierror.WriteStatus(w, http.StatusServiceUnavailable,
				"the admin trigger queue is full; no scheduler is consuming it")
			return
		}
		apierror.WriteStatus(w, http.StatusBadGateway, "failed to publish the trigger")
		return
	}

	logging.FromContext(r.Context()).Info("admin trigger published",
		zap.String("kind", kind), zap.String("job_id", jobID), zap.Any("params", params))

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	body := map[string]interface{}{"job_id": jobID, "kind": kind, "status": "accepted"}
	for k, v := range params {
		body[k] = v
	}
	_ = json.NewEncoder(w).Encode(body)
}

// recordTriggerFailure appends an audit row saying the published action did not
// publish. Best-effort by design — see its caller.
func (h *AdminHandler) recordTriggerFailure(r *http.Request, action entity.AuditAction,
	kind string, params map[string]any, cause error) {

	user := middleware.UserFromContext(r.Context())
	if user == nil || h.auditor == nil {
		return // unreachable past auditOrRefuse; not worth depending on that
	}

	details := map[string]any{"kind": kind, "published": false, "error": cause.Error()}
	for k, v := range params {
		details[k] = v
	}
	if err := h.auditor.LogSync(r.Context(), &user.ID, action,
		entity.AuditResourcePlatform, nil, details, r.RemoteAddr, r.UserAgent()); err != nil {
		logging.FromContext(r.Context()).Error(
			"admin trigger failure not recorded — the audit log says it was triggered",
			zap.String("kind", kind), zap.Error(err))
	}
}

// WithAuditor supplies the audit sink for the admin surface.
func (h *AdminHandler) WithAuditor(a AdminAuditor) *AdminHandler {
	h.auditor = a
	return h
}

// auditOrRefuse records a MUTATING admin action and reports whether the caller
// may proceed. It writes the response itself when it refuses.
//
// Writing "who did this" is part of doing it. A platform-wide trigger or a
// read-model rewrite that happened with no record is indistinguishable
// afterwards from one that never happened, so an unrecordable action does not
// run. A nil auditor is the same answer: not wired is not a reason to act
// unrecorded.
func (h *AdminHandler) auditOrRefuse(w http.ResponseWriter, r *http.Request,
	action entity.AuditAction, resourceType entity.AuditResourceType,
	resourceID *uuid.UUID, details map[string]any) bool {

	user := middleware.UserFromContext(r.Context())
	if user == nil {
		// In production AuthMW + AdminMW make this unreachable; the handler
		// must not depend on that. A record naming nobody is not a record.
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return false
	}
	if h.auditor == nil {
		logging.FromContext(r.Context()).Error("admin action refused: no auditor configured",
			zap.String("action", string(action)), zap.String("actor", user.Email))
		apierror.WriteStatus(w, http.StatusServiceUnavailable, "audit sink not configured")
		return false
	}
	if err := h.auditor.LogSync(r.Context(), &user.ID, action, resourceType,
		resourceID, details, r.RemoteAddr, r.UserAgent()); err != nil {
		logging.FromContext(r.Context()).Error("admin action refused: audit write failed",
			zap.String("action", string(action)), zap.String("actor", user.Email), zap.Error(err))
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to record the action")
		return false
	}
	return true
}

// auditRead records a cross-tenant admin READ. It never blocks the read.
//
// The asymmetry with auditOrRefuse is deliberate, and a later reader will
// otherwise "fix" it: refusing a destructive action we cannot record loses
// nothing, while refusing a list because the audit insert failed turns a
// bookkeeping fault into an outage. The read is logged loudly instead.
//
// details carries the SHAPE of the query — which endpoint, how many records
// came back, any filter — and never the records. "Admin read 412 users" is the
// evidence; the 412 users are the thing being protected.
func (h *AdminHandler) auditRead(r *http.Request, endpoint string, resultCount int,
	filters map[string]any) {

	user := middleware.UserFromContext(r.Context())
	if user == nil || h.auditor == nil {
		logging.FromContext(r.Context()).Warn("cross-tenant admin read not audited",
			zap.String("endpoint", endpoint),
			zap.Bool("actor_resolved", user != nil),
			zap.Bool("auditor_configured", h.auditor != nil))
		return
	}
	details := map[string]any{"endpoint": endpoint, "result_count": resultCount}
	for k, v := range filters {
		details[k] = v
	}
	if err := h.auditor.LogSync(r.Context(), &user.ID, entity.AuditActionAdminRead,
		entity.AuditResourcePlatform, nil, details, r.RemoteAddr, r.UserAgent()); err != nil {
		logging.FromContext(r.Context()).Error("cross-tenant admin read not audited",
			zap.String("endpoint", endpoint), zap.String("actor", user.Email), zap.Error(err))
	}
}

func NewAdminHandler(adminRepo repository.AdminRepository) *AdminHandler {
	return &AdminHandler{adminRepo: adminRepo}
}

// ListUsers returns all users with onboarding status, plan tier, and app count.
// GET /api/v1/admin/users
func (h *AdminHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.adminRepo.ListUsers(r.Context())
	if err != nil {
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to fetch users")
		return
	}

	h.auditRead(r, "admin/users", len(users), nil)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"users": users,
		"total": len(users),
	})
}

// OnboardingFunnel returns aggregate onboarding funnel metrics.
// GET /api/v1/admin/onboarding
func (h *AdminHandler) OnboardingFunnel(w http.ResponseWriter, r *http.Request) {
	funnel, err := h.adminRepo.GetOnboardingFunnel(r.Context())
	if err != nil {
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to fetch onboarding funnel")
		return
	}

	// An aggregate, so no row count to report; audited anyway because it is
	// still a cross-tenant read by a non-owner.
	h.auditRead(r, "admin/onboarding", 0, nil)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(funnel)
}

// ListSyncJobs returns recent sync jobs across all apps.
// GET /api/v1/admin/sync?limit=50
func (h *AdminHandler) ListSyncJobs(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}

	jobs, err := h.adminRepo.ListSyncJobs(r.Context(), limit)
	if err != nil {
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to fetch sync jobs")
		return
	}

	h.auditRead(r, "admin/sync", len(jobs), map[string]any{"limit": limit})

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"jobs":  jobs,
		"total": len(jobs),
	})
}

// ListBilling returns all billing subscriptions with user info.
// GET /api/v1/admin/billing
func (h *AdminHandler) ListBilling(w http.ResponseWriter, r *http.Request) {
	subs, err := h.adminRepo.ListBillingSubscriptions(r.Context())
	if err != nil {
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to fetch billing subscriptions")
		return
	}

	h.auditRead(r, "admin/billing", len(subs), nil)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"subscriptions": subs,
		"total":         len(subs),
	})
}

// ResetAppData deletes all sync artifacts for a given app.
// DELETE /api/v1/admin/apps/{appID}/data
func (h *AdminHandler) ResetAppData(w http.ResponseWriter, r *http.Request) {
	appID, err := uuid.Parse(chi.URLParam(r, "appID"))
	if err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "invalid appID")
		return
	}

	// Destructive, cross-tenant and irreversible, so it must name who did it.
	//
	// This used to fall back to actor = "unknown" and log it, with the comment
	// "This is the only audit trail for the deletion" — which was true, and the
	// problem: log lines rotate, live in no audit table, and are the first thing
	// lost when the host is rebuilt. The repository now writes an audit_log row
	// inside the same transaction as the deletes.
	//
	// No identified actor means no deletion. In production the route sits behind
	// AuthMW + AdminMW so this cannot happen, but the handler must not rely on
	// that: a deletion record naming nobody is not an audit trail.
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}
	actor := user.Email

	// The app id must be repeated in the body.
	//
	// Not a security control — the route is already behind AuthMW and the
	// platform-admin gate. It is a guard against the operator's own slip, which
	// is the realistic failure mode for a single-operator tool: a stale or
	// mistyped id in a URL is an ordinary mistake, and this one deletes every
	// subscription, transaction, snapshot, sync job, event and review for that
	// app with no undo. The backups restore the whole database, not one app.
	//
	// ADR-064 made this attributable. Attribution says who destroyed the data;
	// it does not bring it back.
	var confirm struct {
		ConfirmAppID string `json:"confirm_app_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&confirm); err != nil || confirm.ConfirmAppID == "" {
		apierror.WriteStatus(w, http.StatusBadRequest,
			"confirm_app_id is required and must repeat the app id being reset")
		return
	}
	if confirm.ConfirmAppID != appID.String() {
		logging.FromContext(r.Context()).Warn("app data reset refused: confirmation did not match",
			zap.String("actor", actor),
			zap.String("url_app_id", appID.String()),
			zap.String("confirmed_app_id", confirm.ConfirmAppID))
		apierror.WriteStatus(w, http.StatusBadRequest,
			"confirm_app_id does not match the app in the URL")
		return
	}

	logging.FromContext(r.Context()).Warn("admin reset app data requested",
		zap.String("actor", actor), zap.String("app_id", appID.String()))

	deleted, err := h.adminRepo.ResetAppData(r.Context(), appID, user.ID)
	if err != nil {
		logging.FromContext(r.Context()).Error("reset app data failed", zap.String("app_id", appID.String()), zap.Error(err))
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to reset app data")
		return
	}

	logging.FromContext(r.Context()).Warn("admin reset app data completed",
		zap.String("actor", actor), zap.String("app_id", appID.String()),
		zap.Any("deleted", deleted))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"deleted": deleted,
	})
}

// TriggerDailySummary triggers daily summary notifications for a given hour.
// POST /api/v1/admin/notifications/daily-summary?hour=8&force=true
// Defaults to current UTC hour if not specified.
//
// force=true bypasses the sent_notifications dedupe claim added for the
// restart-resend bug. This endpoint exists specifically to re-send
// deliberately, so bypassing the claim is the feature, not something to
// guard against — but the audit record below must say whether a given call
// was an ordinary (deduped) trigger or an operator deliberately forcing a
// duplicate, which is why "force" rides in the same params map auditOrRefuse
// persists rather than being a second, undifferentiated action.
func (h *AdminHandler) TriggerDailySummary(w http.ResponseWriter, r *http.Request) {
	hour := time.Now().UTC().Hour()
	if v := r.URL.Query().Get("hour"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 23 {
			hour = n
		} else {
			apierror.WriteStatus(w, http.StatusBadRequest, "hour must be 0-23")
			return
		}
	}

	force := false
	if v := r.URL.Query().Get("force"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			apierror.WriteStatus(w, http.StatusBadRequest, "force must be a boolean")
			return
		}
		force = b
	}

	h.publishTrigger(w, r, AdminTriggerKindDailySummary,
		entity.AuditActionAdminTriggerSummary, map[string]any{"hour": hour, "force": force})
}

// SetReadModelBuilder adds the read model builder for admin rebuild triggers.
func (h *AdminHandler) SetReadModelBuilder(builder ReadModelRebuilder) {
	h.readModelBuilder = builder
}

// RebuildReadModel triggers a read model rebuild for a specific app.
// POST /api/v1/admin/apps/{appID}/rebuild-read-model
func (h *AdminHandler) RebuildReadModel(w http.ResponseWriter, r *http.Request) {
	if h.readModelBuilder == nil {
		apierror.WriteStatus(w, http.StatusServiceUnavailable, "read model builder not configured")
		return
	}

	appID, err := uuid.Parse(chi.URLParam(r, "appID"))
	if err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "invalid appID")
		return
	}

	if !h.auditOrRefuse(w, r, entity.AuditActionAdminRebuildReadModel,
		entity.AuditResourceApp, &appID, nil) {
		return
	}

	if err := h.readModelBuilder.RebuildForApp(r.Context(), appID); err != nil {
		logging.FromContext(r.Context()).Error("rebuild read model failed", zap.String("app_id", appID.String()), zap.Error(err))
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to rebuild read model")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status": "ok",
		"app_id": appID.String(),
	})
}

// TriggerDailyCatchup triggers the daily catchup sync for all apps.
// POST /api/v1/admin/sync/daily-catchup?lookback_days=2
func (h *AdminHandler) TriggerDailyCatchup(w http.ResponseWriter, r *http.Request) {
	lookbackDays := 2
	if v := r.URL.Query().Get("lookback_days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 30 {
			lookbackDays = n
		} else {
			apierror.WriteStatus(w, http.StatusBadRequest, "lookback_days must be 1-30")
			return
		}
	}

	h.publishTrigger(w, r, AdminTriggerKindDailyCatchup,
		entity.AuditActionAdminTriggerCatchup, map[string]any{"lookback_days": lookbackDays})
}
