package handler

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

// LogoutAuditor records a completed server-side session revocation.
type LogoutAuditor interface {
	LogLogout(ctx context.Context, userID uuid.UUID, ipAddress, userAgent string)
}

// LogoutHandler revokes the caller's refresh tokens (server-side force-logout).
type LogoutHandler struct {
	revoker service.TokenRevoker
	auditor LogoutAuditor
}

// NewLogoutHandler constructs a LogoutHandler.
func NewLogoutHandler(revoker service.TokenRevoker) *LogoutHandler {
	return &LogoutHandler{revoker: revoker}
}

// SetAuditor supplies the activity audit sink.
func (h *LogoutHandler) SetAuditor(a LogoutAuditor) { h.auditor = a }

// Logout revokes all refresh tokens for the authenticated user. With revocation-checked
// verification (S4) enabled, this invalidates their existing sessions within the ID-token
// TTL — the server-side counterpart to a client sign-out.
// POST /api/v1/auth/logout
func (h *LogoutHandler) Logout(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	if err := h.revoker.RevokeRefreshTokens(r.Context(), user.FirebaseUID); err != nil {
		apierror.WriteStatus(w, http.StatusServiceUnavailable, "failed to revoke session")
		return
	}

	// Recorded AFTER the revoke succeeds, so the row means the session was
	// actually ended.
	//
	// Unlike a client-side sign-out, this is a server-side fact: the refresh
	// tokens are revoked at Firebase. An earlier plan in this area described a
	// logout record as an unverifiable client assertion — true of a client
	// sign-out, and wrong about this endpoint, which does the revoking itself.
	if h.auditor != nil {
		h.auditor.LogLogout(r.Context(), user.ID, r.RemoteAddr, r.UserAgent())
	}

	w.WriteHeader(http.StatusNoContent)
}
