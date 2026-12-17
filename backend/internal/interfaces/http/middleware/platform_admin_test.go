package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

func platformAdminProbe(t *testing.T, allowlist []string, user *entity.User) int {
	return platformAdminProbeVerified(t, allowlist, user, true)
}

func platformAdminProbeVerified(t *testing.T, allowlist []string, user *entity.User, verified bool) int {
	t.Helper()

	reached := false
	h := RequirePlatformAdmin(allowlist)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil)
	if user != nil {
		ctx := SetUserContext(req.Context(), user)
		ctx = SetEmailVerifiedContext(ctx, verified)
		req = req.WithContext(ctx)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK && reached {
		t.Fatal("handler ran despite a non-200 response")
	}
	return rec.Code
}

func operator(email string) *entity.User {
	return &entity.User{ID: uuid.New(), Email: email, Role: valueobject.RoleOwner}
}

// Every signup gets RoleOwner (entity.NewUser), and RequireRoles short-circuits
// true for OWNER — so the previous /admin gate admitted every authenticated
// user to cross-tenant listings and destructive resets. Platform operators are
// not an org role; they are an explicit allowlist.
func TestRequirePlatformAdmin(t *testing.T) {
	allowlist := []string{"ops@ledgerspear.com", "  Sachin@Ledgerspear.com "}

	cases := []struct {
		name      string
		allowlist []string
		user      *entity.User
		want      int
	}{
		{"unauthenticated", allowlist, nil, http.StatusUnauthorized},
		{"ordinary owner is not an operator", allowlist, operator("customer@example.com"), http.StatusForbidden},
		{"listed operator", allowlist, operator("ops@ledgerspear.com"), http.StatusOK},
		{"match ignores case and surrounding space", allowlist, operator("sachin@ledgerspear.com"), http.StatusOK},
		{"empty allowlist denies everyone", nil, operator("ops@ledgerspear.com"), http.StatusForbidden},
		{"user with no email", allowlist, operator(""), http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := platformAdminProbe(t, tc.allowlist, tc.user); got != tc.want {
				t.Errorf("status = %d, want %d", got, tc.want)
			}
		})
	}
}

// The allowlist matches an email address, so an unverified address is a way in
// for anyone who can self-register as that address.
func TestRequirePlatformAdmin_RejectsUnverifiedEmail(t *testing.T) {
	got := platformAdminProbeVerified(t, []string{"ops@ledgerspear.com"}, operator("ops@ledgerspear.com"), false)
	if got != http.StatusForbidden {
		t.Errorf("status = %d, want %d", got, http.StatusForbidden)
	}
}
