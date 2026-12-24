package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/application/scheduler"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"go.uber.org/zap"
)

// ReadModelRebuilder rebuilds CQRS read model tables for a given app.
type ReadModelRebuilder interface {
	RebuildForApp(ctx context.Context, appID uuid.UUID) error
}

// AdminHandler serves admin dashboard endpoints.
type AdminHandler struct {
	adminRepo        repository.AdminRepository
	notifSched       *scheduler.NotificationScheduler
	catchupSched     *scheduler.DailyCatchupScheduler
	readModelBuilder ReadModelRebuilder
}

func NewAdminHandler(adminRepo repository.AdminRepository) *AdminHandler {
	return &AdminHandler{adminRepo: adminRepo}
}

// WithNotificationScheduler adds the notification scheduler for admin triggers.
func (h *AdminHandler) WithNotificationScheduler(s *scheduler.NotificationScheduler) *AdminHandler {
	h.notifSched = s
	return h
}

// ListUsers returns all users with onboarding status, plan tier, and app count.
// GET /api/v1/admin/users
func (h *AdminHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.adminRepo.ListUsers(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to fetch users")
		return
	}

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
		writeJSONError(w, http.StatusInternalServerError, "failed to fetch onboarding funnel")
		return
	}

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
		writeJSONError(w, http.StatusInternalServerError, "failed to fetch sync jobs")
		return
	}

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
		writeJSONError(w, http.StatusInternalServerError, "failed to fetch billing subscriptions")
		return
	}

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
		writeJSONError(w, http.StatusBadRequest, "invalid appID")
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
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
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
		writeJSONError(w, http.StatusBadRequest,
			"confirm_app_id is required and must repeat the app id being reset")
		return
	}
	if confirm.ConfirmAppID != appID.String() {
		logging.FromContext(r.Context()).Warn("app data reset refused: confirmation did not match",
			zap.String("actor", actor),
			zap.String("url_app_id", appID.String()),
			zap.String("confirmed_app_id", confirm.ConfirmAppID))
		writeJSONError(w, http.StatusBadRequest,
			"confirm_app_id does not match the app in the URL")
		return
	}

	logging.FromContext(r.Context()).Warn("admin reset app data requested",
		zap.String("actor", actor), zap.String("app_id", appID.String()))

	deleted, err := h.adminRepo.ResetAppData(r.Context(), appID, user.ID)
	if err != nil {
		logging.FromContext(r.Context()).Error("reset app data failed", zap.String("app_id", appID.String()), zap.Error(err))
		writeJSONError(w, http.StatusInternalServerError, "failed to reset app data")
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
// POST /api/v1/admin/notifications/daily-summary?hour=8
// Defaults to current UTC hour if not specified.
func (h *AdminHandler) TriggerDailySummary(w http.ResponseWriter, r *http.Request) {
	if h.notifSched == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "notification scheduler not configured")
		return
	}

	hour := time.Now().UTC().Hour()
	if v := r.URL.Query().Get("hour"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 23 {
			hour = n
		} else {
			writeJSONError(w, http.StatusBadRequest, "hour must be 0-23")
			return
		}
	}

	usersNotified := h.notifSched.RunForHour(r.Context(), hour)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"hour":           hour,
		"users_notified": usersNotified,
	})
}

// WithDailyCatchupScheduler adds the daily catchup scheduler for admin triggers.
func (h *AdminHandler) WithDailyCatchupScheduler(s *scheduler.DailyCatchupScheduler) *AdminHandler {
	h.catchupSched = s
	return h
}

// SetReadModelBuilder adds the read model builder for admin rebuild triggers.
func (h *AdminHandler) SetReadModelBuilder(builder ReadModelRebuilder) {
	h.readModelBuilder = builder
}

// RebuildReadModel triggers a read model rebuild for a specific app.
// POST /api/v1/admin/apps/{appID}/rebuild-read-model
func (h *AdminHandler) RebuildReadModel(w http.ResponseWriter, r *http.Request) {
	if h.readModelBuilder == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "read model builder not configured")
		return
	}

	appID, err := uuid.Parse(chi.URLParam(r, "appID"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid appID")
		return
	}

	if err := h.readModelBuilder.RebuildForApp(r.Context(), appID); err != nil {
		logging.FromContext(r.Context()).Error("rebuild read model failed", zap.String("app_id", appID.String()), zap.Error(err))
		writeJSONError(w, http.StatusInternalServerError, "failed to rebuild read model")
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
	if h.catchupSched == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "daily catchup scheduler not configured")
		return
	}

	lookbackDays := 2
	if v := r.URL.Query().Get("lookback_days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 30 {
			lookbackDays = n
		} else {
			writeJSONError(w, http.StatusBadRequest, "lookback_days must be 1-30")
			return
		}
	}

	jobCount := h.catchupSched.RunOnce(r.Context(), lookbackDays)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"lookback_days": lookbackDays,
		"jobs_enqueued": jobCount,
	})
}
