package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
)

// mintRequest drives the real route so the ownership check in
// resolveAppFromRequest is exercised, not bypassed by calling the method.
func mintRequest(t *testing.T, h *AppHandler, appID, userID uuid.UUID, method string) *httptest.ResponseRecorder {
	t.Helper()
	r := chi.NewRouter()
	r.Post("/apps/{appID}/webhook-token", h.MintWebhookToken)
	r.Delete("/apps/{appID}/webhook-token", h.RevokeWebhookToken)

	req := httptest.NewRequest(method, "/apps/"+appID.String()+"/webhook-token", nil)
	req = req.WithContext(middleware.SetUserContext(req.Context(),
		&entity.User{ID: userID}))

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

// The token is a credential: whoever holds it can deliver webhooks that mutate
// subscription state. Minting one for an app you do not own would hand you
// write access to another tenant's data — the F6/F7/F8/F72 shape, on an
// endpoint that creates the credential rather than merely using it.
func TestMintWebhookToken_RefusesAnAppTheCallerDoesNotOwn(t *testing.T) {
	ownerAccount, intruderUser := uuid.New(), uuid.New()
	app := &entity.App{ID: uuid.New(), PartnerAccountID: ownerAccount, Name: "ChatBox"}

	h := newWebhookTokenHandler(app, ownerAccount, map[uuid.UUID]uuid.UUID{
		intruderUser: uuid.New(), // a DIFFERENT partner account
	})

	rec := mintRequest(t, h, app.ID, intruderUser, http.MethodPost)

	if rec.Code == http.StatusOK {
		t.Fatal("a caller who does not own the app was issued its webhook token. " +
			"That is write access to another tenant's subscriptions, handed out by " +
			"the endpoint whose job is to create the credential")
	}
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404 — 403 would confirm the app exists to a "+
			"caller who should not know that", rec.Code)
	}
	if app.WebhookTokenHash != "" {
		t.Error("a token was minted anyway; the refusal happened after the write")
	}
}

func TestMintWebhookToken_ReturnsThePlaintextOnceAndStoresTheHash(t *testing.T) {
	account, user := uuid.New(), uuid.New()
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account, Name: "ChatBox"}
	h := newWebhookTokenHandler(app, account, map[uuid.UUID]uuid.UUID{user: account})

	rec := mintRequest(t, h, app.ID, user, http.MethodPost)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var body struct {
		WebhookURL string `json:"webhook_url"`
		Token      string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if body.Token == "" {
		t.Fatal("no token in the response; the developer has nothing to paste and it " +
			"is unrecoverable")
	}
	if !strings.Contains(body.WebhookURL, body.Token) {
		t.Errorf("webhook_url %q does not contain the token — the developer would paste "+
			"a URL that resolves to nothing", body.WebhookURL)
	}
	if !strings.Contains(body.WebhookURL, "/webhooks/shopify/t/") {
		t.Errorf("webhook_url %q is not the token-scoped path", body.WebhookURL)
	}
	if app.WebhookTokenHash == "" {
		t.Error("nothing was persisted, so the URL just issued will never resolve")
	}
	if app.WebhookTokenHash == body.Token {
		t.Error("the PLAINTEXT was stored, not its hash")
	}
}

// Revoking must clear the hash, or a leaked URL stays live forever — the
// plaintext is unrecoverable, so this is the only way to stop one.
func TestRevokeWebhookToken_ClearsTheHash(t *testing.T) {
	account, user := uuid.New(), uuid.New()
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account}
	if _, err := app.MintWebhookToken(); err != nil {
		t.Fatal(err)
	}
	h := newWebhookTokenHandler(app, account, map[uuid.UUID]uuid.UUID{user: account})

	rec := mintRequest(t, h, app.ID, user, http.MethodDelete)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body = %s", rec.Code, rec.Body.String())
	}
	if app.WebhookTokenHash != "" {
		t.Error("the hash survived revocation, so the leaked URL still works")
	}
}

func TestRevokeWebhookToken_RefusesAnAppTheCallerDoesNotOwn(t *testing.T) {
	ownerAccount, intruder := uuid.New(), uuid.New()
	app := &entity.App{ID: uuid.New(), PartnerAccountID: ownerAccount}
	if _, err := app.MintWebhookToken(); err != nil {
		t.Fatal(err)
	}
	before := app.WebhookTokenHash

	h := newWebhookTokenHandler(app, ownerAccount, map[uuid.UUID]uuid.UUID{intruder: uuid.New()})
	rec := mintRequest(t, h, app.ID, intruder, http.MethodDelete)

	if rec.Code == http.StatusNoContent {
		t.Fatal("a stranger revoked another tenant's webhook token — a denial of service " +
			"on their ingestion, silently")
	}
	if app.WebhookTokenHash != before {
		t.Error("the token was cleared despite the refusal")
	}
}

// The response must never carry the hash. It is not the credential, but it is
// the lookup key, and publishing it serves no purpose.
func TestMintWebhookToken_DoesNotLeakTheHash(t *testing.T) {
	account, user := uuid.New(), uuid.New()
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account}
	h := newWebhookTokenHandler(app, account, map[uuid.UUID]uuid.UUID{user: account})

	rec := mintRequest(t, h, app.ID, user, http.MethodPost)

	if strings.Contains(rec.Body.String(), app.WebhookTokenHash) {
		t.Errorf("the response body contains the stored hash: %s", rec.Body.String())
	}
}

// newWebhookTokenHandler wires an AppHandler over stubs: one app, and a
// user->partner-account map so the ownership check has something real to fail.
func newWebhookTokenHandler(app *entity.App, _ uuid.UUID, userAccounts map[uuid.UUID]uuid.UUID) *AppHandler {
	return NewAppHandler(nil,
		&stubPartnerRepoForToken{userAccounts: userAccounts},
		&stubAppRepoForToken{app: app},
		nil)
}

// --- stubs -----------------------------------------------------------------

type stubPartnerRepoForToken struct {
	repository.PartnerAccountRepository
	userAccounts map[uuid.UUID]uuid.UUID
}

func (s *stubPartnerRepoForToken) FindByUserID(_ context.Context, userID uuid.UUID) (*entity.PartnerAccount, error) {
	id, ok := s.userAccounts[userID]
	if !ok {
		return nil, persistence.ErrPartnerAccountNotFound
	}
	return &entity.PartnerAccount{ID: id, UserID: userID}, nil
}

type stubAppRepoForToken struct {
	repository.AppRepository
	app *entity.App
}

func (s *stubAppRepoForToken) FindByID(_ context.Context, id uuid.UUID) (*entity.App, error) {
	if s.app != nil && s.app.ID == id {
		return s.app, nil
	}
	return nil, persistence.ErrAppNotFound
}

// Mutates the in-memory app, so a test can assert the hash was (or was not)
// written — the ownership tests turn on exactly that.
func (s *stubAppRepoForToken) SetWebhookTokenHash(_ context.Context, id uuid.UUID, hash string) error {
	if s.app == nil || s.app.ID != id {
		return persistence.ErrAppNotFound
	}
	s.app.WebhookTokenHash = hash
	return nil
}
