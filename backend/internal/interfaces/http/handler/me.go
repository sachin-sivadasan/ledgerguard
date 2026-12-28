package handler

import (
	"encoding/json"
	"net/http"

	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

// Fallback session policy, used when a MeHandler is constructed without one.
//
// Deliberately not zero. Every layer of this feature refuses to let "unset"
// mean "no timeout" — the config loader, this handler, and the client. One
// layer would do; three is on purpose, because the failure is silent and what
// it removes is a security control. AUDIT_RETENTION_DAYS defaulted to 0 meaning
// "keep forever" and read as a cautious choice for months while being the
// absence of one.
const (
	fallbackIdleTimeoutMinutes = 30
	fallbackWarnBeforeSeconds  = 60
)

// SessionPolicy is the client session policy served to every client by /me.
//
// It is served rather than compiled into the app because changing a compiled
// value means an app release and a full rollout — and for the APK, an app-store
// release that cannot be hot-fixed. A security control that needs a binary ship
// to adjust is one that never gets adjusted.
type SessionPolicy struct {
	IdleTimeoutMinutes int `json:"idle_timeout_minutes"`
	WarnBeforeSeconds  int `json:"warn_before_seconds"`
}

// sanitized returns a policy that is safe to serve: a non-positive timeout
// would read to the client as "never sign out".
func (p SessionPolicy) sanitized() SessionPolicy {
	if p.IdleTimeoutMinutes <= 0 {
		p.IdleTimeoutMinutes = fallbackIdleTimeoutMinutes
	}
	if p.WarnBeforeSeconds < 0 {
		p.WarnBeforeSeconds = fallbackWarnBeforeSeconds
	}
	// A warning longer than the timeout would fire immediately on every
	// interaction, which trains people to dismiss it.
	if p.WarnBeforeSeconds >= p.IdleTimeoutMinutes*60 {
		p.WarnBeforeSeconds = fallbackWarnBeforeSeconds
	}
	return p
}

type MeHandler struct {
	sessionPolicy SessionPolicy
}

func NewMeHandler(policy SessionPolicy) *MeHandler {
	return &MeHandler{sessionPolicy: policy.sanitized()}
}

// GetMe returns the current user's profile and the session policy.
// GET /api/v1/me
func (h *MeHandler) GetMe(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"id":         user.ID.String(),
		"email":      user.Email,
		"role":       user.Role.String(),
		"plan_tier":  user.PlanTier.String(),
		"created_at": user.CreatedAt,
		// The client reads this on every /me, so a change to the env var takes
		// effect for everyone within one session — no app release.
		"session_policy": h.sessionPolicy,
	})
}
