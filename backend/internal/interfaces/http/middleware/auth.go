package middleware

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

var ErrUserNotFound = errors.New("user not found")

type contextKey string

const userContextKey contextKey = "user"

const emailVerifiedContextKey contextKey = "email_verified"

// OrgProvisioner creates a default organization (with the creator as OWNER) for a
// newly-created user, so every user has an org and org-scoped routes work. Satisfied
// by application/service.OrgService.
type OrgProvisioner interface {
	CreateOrganization(ctx context.Context, name string, creatorID uuid.UUID) (*entity.Organization, error)
}

type AuthMiddleware struct {
	tokenVerifier        service.AuthTokenVerifier
	userRepo             repository.UserRepository
	tracker              service.EventTracker
	orgProvisioner       OrgProvisioner
	requireEmailVerified bool
}

func NewAuthMiddleware(tokenVerifier service.AuthTokenVerifier, userRepo repository.UserRepository) *AuthMiddleware {
	return &AuthMiddleware{
		tokenVerifier: tokenVerifier,
		userRepo:      userRepo,
	}
}

// SetTracker sets the event tracker for lifecycle events.
func (m *AuthMiddleware) SetTracker(t service.EventTracker) {
	m.tracker = t
}

// SetRequireEmailVerified toggles rejecting authenticated requests whose Firebase
// token reports an unverified email. Default false (opt-in) — enabling it requires
// the client to send verification emails and existing users to verify, or they lock out.
func (m *AuthMiddleware) SetRequireEmailVerified(v bool) {
	m.requireEmailVerified = v
}

// SetOrgProvisioner sets the provisioner used to create a default org for new users.
func (m *AuthMiddleware) SetOrgProvisioner(p OrgProvisioner) {
	m.orgProvisioner = p
}

func (m *AuthMiddleware) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, err := extractBearerToken(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "missing or invalid authorization header")
			return
		}

		claims, err := m.tokenVerifier.VerifyIDToken(r.Context(), token)
		if err != nil {
			// Structured + request-scoped (carries request_id via RequestLogger) — the
			// migration pattern for the remaining stdlib log.Printf call sites.
			logging.FromContext(r.Context()).Warn("token verification failed", zap.Error(err))
			writeError(w, http.StatusUnauthorized, "invalid token")
			return
		}

		if m.requireEmailVerified && !claims.EmailVerified {
			writeError(w, http.StatusForbidden, "email not verified")
			return
		}

		user, err := m.userRepo.FindByFirebaseUID(r.Context(), claims.UID)
		if err != nil {
			if errors.Is(err, ErrUserNotFound) {
				user = entity.NewUser(claims.UID, claims.Email)
				if err := m.userRepo.Create(r.Context(), user); err != nil {
					logging.FromContext(r.Context()).Error("failed to create user", zap.String("firebase_uid", claims.UID), zap.Error(err))
					writeError(w, http.StatusServiceUnavailable, "service temporarily unavailable")
					return
				}
				if m.tracker != nil {
					m.tracker.Track(r.Context(), user.ID.String(), "user_signup", service.EventProperties{
						"email": user.Email,
						"role":  string(user.Role),
					})
					m.tracker.SetUserProperties(r.Context(), user.ID.String(), service.EventProperties{
						"$email":    user.Email,
						"role":      string(user.Role),
						"plan_tier": string(user.PlanTier),
					})
				}
				// Provision a default org + OWNER membership so the new user can use
				// org-scoped routes immediately. A failure here leaves the user without
				// an org (recoverable via the backfill migration), so log loudly rather
				// than block login.
				if m.orgProvisioner != nil {
					if _, perr := m.orgProvisioner.CreateOrganization(r.Context(), defaultOrgName(user.Email), user.ID); perr != nil {
						// This runs once (new-user branch only), so a failure leaves the user
						// org-less until the backfill (000042) is re-applied for them. Log with
						// identity so it's actionable without a table scan.
						logging.FromContext(r.Context()).Error("failed to provision default org", zap.String("user_id", user.ID.String()), zap.String("email", user.Email), zap.String("firebase_uid", claims.UID), zap.Error(perr))
					}
				}
			} else {
				logging.FromContext(r.Context()).Error("failed to look up user", zap.String("firebase_uid", claims.UID), zap.Error(err))
				writeError(w, http.StatusServiceUnavailable, "service temporarily unavailable")
				return
			}
		}

		ctx := context.WithValue(r.Context(), userContextKey, user)
		// Carried separately from the user record: users.email is whatever Firebase
		// reported at signup, with no verification requirement when
		// requireEmailVerified is off. RequirePlatformAdmin needs the per-request
		// truth, because the /admin allowlist matches on an address.
		ctx = context.WithValue(ctx, emailVerifiedContextKey, claims.EmailVerified)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// defaultOrgName builds a default org name from the email local-part (text before
// "@"), e.g. "alice@shop.com" → "alice's Organization"; falls back to
// "My Organization" when there's no local-part. Kept in sync with the SQL backfill
// (migration 000042), which derives the same name via split_part(email,'@',1).
func defaultOrgName(email string) string {
	if i := strings.IndexByte(email, '@'); i > 0 {
		return email[:i] + "'s Organization"
	}
	return "My Organization"
}

// EmailVerifiedFromContext reports whether the Firebase token for this request
// said the email is verified. False when absent, so a request that did not pass
// through Authenticate is treated as unverified.
func EmailVerifiedFromContext(ctx context.Context) bool {
	v, _ := ctx.Value(emailVerifiedContextKey).(bool)
	return v
}

// SetEmailVerifiedContext sets the flag in context (exported for testing).
func SetEmailVerifiedContext(ctx context.Context, verified bool) context.Context {
	return context.WithValue(ctx, emailVerifiedContextKey, verified)
}

func UserFromContext(ctx context.Context) *entity.User {
	user, ok := ctx.Value(userContextKey).(*entity.User)
	if !ok {
		return nil
	}
	return user
}

func extractBearerToken(r *http.Request) (string, error) {
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" {
		return "", errors.New("missing authorization header")
	}

	parts := strings.SplitN(authHeader, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", errors.New("invalid authorization format")
	}

	return parts[1], nil
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code":    http.StatusText(status),
			"message": message,
		},
	})
}

// InternalKeyMiddleware validates internal API key for service-to-service calls
type InternalKeyMiddleware struct {
	internalKey string
}

// NewInternalKeyMiddleware creates a middleware that validates X-Internal-Key header
func NewInternalKeyMiddleware(internalKey string) *InternalKeyMiddleware {
	return &InternalKeyMiddleware{
		internalKey: internalKey,
	}
}

// Authenticate validates the internal key from X-Internal-Key header
func (m *InternalKeyMiddleware) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m.internalKey == "" {
			writeError(w, http.StatusServiceUnavailable, "internal key not configured")
			return
		}

		key := r.Header.Get("X-Internal-Key")
		if key == "" {
			writeError(w, http.StatusUnauthorized, "missing X-Internal-Key header")
			return
		}

		// Constant-time: a byte-by-byte != leaks the shared secret's prefix
		// through response timing, and this key is the only thing standing in
		// front of the service-to-service routes. hmac.Equal is already used
		// elsewhere in this codebase for exactly this.
		if !hmac.Equal([]byte(key), []byte(m.internalKey)) {
			writeError(w, http.StatusUnauthorized, "invalid internal key")
			return
		}

		next.ServeHTTP(w, r)
	})
}
