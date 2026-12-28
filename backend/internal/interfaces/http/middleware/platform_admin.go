package middleware

import (
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
	"net/http"
	"strings"
)

// RequirePlatformAdmin gates the /admin surface on an explicit operator
// allowlist of email addresses.
//
// It replaces RequireRoles(ADMIN, OWNER) there, which could not deny anyone:
// entity.NewUser assigns RoleOwner to every signup and hasRequiredRole returns
// true for OWNER unconditionally, so every authenticated customer could read
// the cross-tenant user list and call the destructive data reset.
//
// Platform operator is not an org role — OWNER means "owns this org", not
// "runs LedgerGuard" — so it cannot be expressed in the roles table. An empty
// allowlist denies everyone, which is the right default for an unconfigured
// deployment.
func RequirePlatformAdmin(emails []string) func(http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(emails))
	for _, e := range emails {
		if e = normalizeEmail(e); e != "" {
			allowed[e] = struct{}{}
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user := UserFromContext(r.Context())
			if user == nil {
				apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
				return
			}

			email := normalizeEmail(user.Email)
			if _, ok := allowed[email]; !ok || email == "" {
				apierror.WriteStatus(w, http.StatusForbidden, "insufficient permissions")
				return
			}

			// The allowlist matches an address, so an unverified address would let
			// anyone who can self-register as ops@… take the whole operator surface.
			// Checked here rather than relying on FIREBASE_REQUIRE_EMAIL_VERIFIED,
			// which defaults to false and is not set in deploy/.
			if !EmailVerifiedFromContext(r.Context()) {
				apierror.WriteStatus(w, http.StatusForbidden, "verified email required")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func normalizeEmail(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}
