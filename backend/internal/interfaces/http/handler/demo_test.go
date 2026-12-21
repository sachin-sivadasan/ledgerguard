package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
)

// errAppNotFoundForDemoTest is a known not-found sentinel, so resolvePartnerAccount
// maps it to 404 rather than 503.
var errAppNotFoundForDemoTest = persistence.ErrPartnerAccountNotFound

// Demo mode is per partner account, and the account comes from the caller's own
// context — never from the request body. An appID or account id accepted from the
// client here would let any authenticated developer seed (and, worse, DELETE) an
// app under someone else's account, since Disable removes rows.
func TestDemoHandler_RequiresAuthentication(t *testing.T) {
	h := NewDemoHandler(nil, &mockPartnerRepoForApp{})

	for name, call := range map[string]func(http.ResponseWriter, *http.Request){
		"enable":  h.Enable,
		"disable": h.Disable,
	} {
		rec := httptest.NewRecorder()
		call(rec, httptest.NewRequest(http.MethodPost, "/api/v1/demo", nil))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: expected 401 with no user in context, got %d", name, rec.Code)
		}
	}
}

// No partner account means the developer has not connected Shopify yet. Seeding
// a demo app needs no Partner API call, but it does need an account to own the
// row, and inventing one here would create an orphan.
func TestDemoHandler_NoPartnerAccountIsNotAServerError(t *testing.T) {
	h := NewDemoHandler(nil, &mockPartnerRepoForApp{findErr: errAppNotFoundForDemoTest})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/demo", nil)
	user := &entity.User{ID: uuid.New(), Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))

	rec := httptest.NewRecorder()
	h.Enable(rec, req)

	if rec.Code == http.StatusInternalServerError {
		t.Errorf("a missing partner account should not be a 500, got %d", rec.Code)
	}

	var resp map[string]interface{}
	_ = json.NewDecoder(rec.Body).Decode(&resp)
	if _, ok := resp["error"]; !ok {
		t.Error("expected an error body explaining why demo mode could not be enabled")
	}
}
