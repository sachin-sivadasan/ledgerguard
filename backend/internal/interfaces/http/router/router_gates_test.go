package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/handler"
)

// The manual Partner-token routes are customer-facing: the caller stores their
// OWN token, and the live Flutter app calls them from Connect Shopify. They
// shared AdminMW with the cross-tenant /admin group, so swapping AdminMW to the
// platform-operator allowlist locked every ordinary customer out of onboarding.
// They must be gated by OrgAdminMW instead.
func TestManualTokenRoutesUseOrgGateNotPlatformGate(t *testing.T) {
	deny := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		})
	}
	pass := func(next http.Handler) http.Handler { return next }

	// Platform gate wide open, org gate closed. If the token routes answer 403
	// they are behind the org gate, which is what we want. If they answer
	// anything else they are behind the platform gate (or ungated).
	mux := New(Config{
		ManualTokenHandler: handler.NewManualTokenHandler(nil, nil),
		AuthMW:             pass,
		AdminMW:            pass,
		OrgAdminMW:         deny,
	})

	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/integrations/shopify/token"},
		{http.MethodGet, "/api/v1/integrations/shopify/token"},
		{http.MethodDelete, "/api/v1/integrations/shopify/token"},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: status = %d, want 403 from the org gate", tc.method, tc.path, rec.Code)
		}
	}
}
