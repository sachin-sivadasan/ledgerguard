package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

const (
	auditDefaultLimit = 50
	// auditMaxLimit caps one request. Without it a single call can pull the
	// whole table — and this is the one table nothing prunes by default
	// (AUDIT_RETENTION_DAYS is 0 = keep forever).
	auditMaxLimit = 200
)

// AuditReader is the narrow read this handler needs.
//
// Declared here rather than taking the whole AuditLogRepository: the handler
// uses one method, and a narrow interface is what lets the test stub it without
// implementing six.
type AuditReader interface {
	RecentActivity(ctx context.Context, limit, offset int) ([]*entity.AuditLog, error)
}

// AuditHandler serves the platform audit log to a platform admin.
//
// Mounted inside the /admin group, which applies AuthMW and the platform-admin
// gate and is not mounted at all if either is missing. That placement matters
// more than usual: this endpoint returns every user's actions across every
// tenant, so anywhere else it is a cross-tenant read behind ordinary auth.
// TestAuditRouteIsInsideTheAdminGate pins it.
type AuditHandler struct {
	reader  AuditReader
	auditor AdminAuditor
}

func NewAuditHandler(reader AuditReader) *AuditHandler {
	return &AuditHandler{reader: reader}
}

// WithAuditor supplies the sink that records reads OF the audit log.
//
// Reading every tenant's activity is the most sensitive read on the platform
// and was the one cross-tenant read that recorded nothing (found 2026-12-24 by
// sweeping the routes that carry no resource id). ADR-065 wired the /admin
// handlers; this endpoint was missed because the guard that enforced it keyed
// on methods of *AdminHandler, and this is a different type mounted in the same
// group. The guard now discovers by ROUTE, not by type.
func (h *AuditHandler) WithAuditor(a AdminAuditor) *AuditHandler {
	h.auditor = a
	return h
}

// auditTheAuditRead records that someone read the platform audit log.
//
// Same rule as the other admin reads (ADR-065): a failed write is logged and
// the read proceeds. details carries the page requested and how many rows came
// back — never the rows, which are other people's actions.
func (h *AuditHandler) auditTheAuditRead(r *http.Request, limit, offset, count int) {
	user := middleware.UserFromContext(r.Context())
	if user == nil || h.auditor == nil {
		logging.FromContext(r.Context()).Warn("platform audit log read was not recorded",
			zap.Bool("actor_resolved", user != nil),
			zap.Bool("auditor_configured", h.auditor != nil))
		return
	}
	if err := h.auditor.LogSync(r.Context(), &user.ID, entity.AuditActionAdminRead,
		entity.AuditResourcePlatform, nil, map[string]any{
			"endpoint":     "admin/audit",
			"limit":        limit,
			"offset":       offset,
			"result_count": count,
		}, r.RemoteAddr, r.UserAgent()); err != nil {
		logging.FromContext(r.Context()).Error("platform audit log read was not recorded",
			zap.String("actor", user.Email), zap.Error(err))
	}
}

// ListAudit returns recent platform audit entries, newest first.
//
// GET /api/v1/admin/audit?limit=&offset=
//
// This is the first reader the platform audit_log has ever had. The repository
// methods and AuditService.GetRecentActivity both existed and nothing routed to
// them — so every row was reachable only with psql on the host. An audit trail
// nobody can read during an incident is storage, not a control.
func (h *AuditHandler) ListAudit(w http.ResponseWriter, r *http.Request) {
	limit := auditDefaultLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > auditMaxLimit {
		limit = auditMaxLimit
	}

	offset := 0
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			offset = n
		}
	}

	entries, err := h.reader.RecentActivity(r.Context(), limit, offset)
	if err != nil {
		// NOT an empty list. "Nothing happened" and "we could not look" are
		// opposite answers, and the second one matters most during an incident —
		// which is the only time anyone opens this.
		logging.FromContext(r.Context()).Error("failed to read the audit log", zap.Error(err))
		apierror.WriteStatus(w, http.StatusServiceUnavailable, "could not read the audit log")
		return
	}

	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		out = append(out, map[string]any{
			"id":            e.ID,
			"user_id":       e.UserID,
			"action":        string(e.Action),
			"resource_type": string(e.ResourceType),
			"resource_id":   e.ResourceID,
			"details":       e.Details,
			"ip_address":    e.IPAddress,
			"created_at":    e.CreatedAt,
		})
	}

	// Recorded before the response is written: reading every tenant's activity
	// is itself an act worth a record, and the row must not depend on the
	// response succeeding.
	h.auditTheAuditRead(r, limit, offset, len(out))

	w.Header().Set("Content-Type", "application/json")
	// The body is an audit trail; a cached copy of it is a stale answer to a
	// question only asked when something has gone wrong.
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"entries": out,
		"limit":   limit,
		"offset":  offset,
	})
}
