package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// stubWebhookAppLookup resolves exactly one hash, like the partial unique index.
type stubWebhookAppLookup struct {
	hash string
	app  *entity.App
	hits []string // every hash it was asked for
}

func (s *stubWebhookAppLookup) FindByWebhookTokenHash(_ context.Context, h string) (*entity.App, error) {
	s.hits = append(s.hits, h)
	if h != "" && h == s.hash {
		return s.app, nil
	}
	// A plain error, not a sentinel. The middleware must refuse on ANY lookup
	// failure — a database outage is not a reason to let a delivery through —
	// and persistence cannot be imported here anyway: it imports middleware.
	return nil, errors.New("app not found")
}

// serve mounts the middleware the way the router does and returns the response
// plus whether the protected handler actually ran.
func serveWebhook(t *testing.T, lookup *stubWebhookAppLookup, token string) (*httptest.ResponseRecorder, bool, *entity.App) {
	t.Helper()
	var ran bool
	var seen *entity.App

	r := chi.NewRouter()
	r.Route("/webhooks/shopify/t/{token}", func(r chi.Router) {
		r.Use(WebhookIdentity(lookup))
		r.Post("/subscriptions", func(w http.ResponseWriter, req *http.Request) {
			ran = true
			seen = AppFromWebhookContext(req.Context())
			w.WriteHeader(http.StatusOK)
		})
	})

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost,
		"/webhooks/shopify/t/"+token+"/subscriptions", strings.NewReader("{}")))
	return rec, ran, seen
}

// The token in the URL is the whole of webhook identity AND authentication
// (F74). The property that matters is not the status code — it is that the
// handler does not run, because these handlers mutate subscription state and
// fire alerts no sync retracts.
func TestWebhookIdentity_UnknownTokenNeverReachesTheHandler(t *testing.T) {
	app := &entity.App{ID: uuid.New(), Name: "ChatBox"}
	lookup := &stubWebhookAppLookup{hash: entity.HashWebhookToken("the-real-token"), app: app}

	rec, ran, _ := serveWebhook(t, lookup, "a-guess")

	if ran {
		t.Error("the handler RAN for an unknown token. A 401 that still processes the " +
			"delivery is not a check; these handlers write subscription state and send " +
			"churn alerts that no later sync retracts")
	}
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

func TestWebhookIdentity_ValidTokenResolvesTheApp(t *testing.T) {
	app := &entity.App{ID: uuid.New(), Name: "ChatBox"}
	lookup := &stubWebhookAppLookup{hash: entity.HashWebhookToken("the-real-token"), app: app}

	rec, ran, seen := serveWebhook(t, lookup, "the-real-token")

	if !ran {
		t.Fatalf("the handler did not run for a VALID token (status %d); the feature "+
			"would be off for everyone", rec.Code)
	}
	if seen == nil {
		t.Fatal("no app on the request context, so the handler still cannot tell which " +
			"app the delivery is about — which is the whole of F74")
	}
	if seen.ID != app.ID {
		t.Errorf("resolved app %s, want %s", seen.ID, app.ID)
	}
}

// The lookup must receive the HASH, never the plaintext. A plaintext comparison
// in Postgres would mean the token was stored recoverably.
func TestWebhookIdentity_LooksUpByHashNotPlaintext(t *testing.T) {
	const tok = "the-real-token"
	lookup := &stubWebhookAppLookup{hash: entity.HashWebhookToken(tok), app: &entity.App{ID: uuid.New()}}

	serveWebhook(t, lookup, tok)

	if len(lookup.hits) == 0 {
		t.Fatal("the lookup was never called; this test proves nothing")
	}
	for _, h := range lookup.hits {
		if h == tok {
			t.Error("the middleware passed the PLAINTEXT token to the repository. The " +
				"column stores a hash, so this could only match if the token were " +
				"stored recoverably")
		}
	}
}

// A 401 body must not echo the path. An error page that quotes the URL hands
// the token to anything that renders or forwards it.
func TestWebhookIdentity_RefusalDoesNotEchoTheToken(t *testing.T) {
	lookup := &stubWebhookAppLookup{hash: entity.HashWebhookToken("real"), app: &entity.App{ID: uuid.New()}}

	rec, _, _ := serveWebhook(t, lookup, "secret-token-value")

	if strings.Contains(rec.Body.String(), "secret-token-value") {
		t.Errorf("the 401 body contains the token: %s", rec.Body.String())
	}
}

// response_logger.go logs r.URL.Path, and the token lives in the path. Without
// redaction every delivery writes a live credential to the log store — and the
// logs are searchable, shipped and retained.
func TestWebhookTokenIsNotLogged(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	ctx := logging.ContextWithLogger(context.Background(), zap.New(core))

	const tok = "Sup3rSecretTokenValue123"

	h := ResponseLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodPost,
		"/webhooks/shopify/t/"+tok+"/subscriptions", nil).WithContext(ctx)
	h.ServeHTTP(httptest.NewRecorder(), req)

	if logs.Len() == 0 {
		t.Fatal("nothing was logged at all; this guard would pass vacuously")
	}
	for _, e := range logs.All() {
		// Check the WHOLE record, not just the path field — a future field
		// could carry the URL too.
		if strings.Contains(e.Message, tok) {
			t.Errorf("the log message contains the token: %q", e.Message)
		}
		for k, v := range e.ContextMap() {
			if s, ok := v.(string); ok && strings.Contains(s, tok) {
				t.Errorf("log field %q contains the webhook token: %q\n"+
					"The token is a live credential and the path is logged on every "+
					"request, so this writes it to disk and ships it to the log store.", k, s)
			}
		}
	}
}

// Redaction must not blind the logs: the route still has to be identifiable.
func TestWebhookTokenRedactionKeepsThePathUseful(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	ctx := logging.ContextWithLogger(context.Background(), zap.New(core))

	h := ResponseLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	req := httptest.NewRequest(http.MethodPost,
		"/webhooks/shopify/t/abc123/subscriptions", nil).WithContext(ctx)
	h.ServeHTTP(httptest.NewRecorder(), req)

	got, _ := logs.All()[0].ContextMap()["path"].(string)
	if !strings.Contains(got, "/webhooks/shopify/t/") || !strings.HasSuffix(got, "/subscriptions") {
		t.Errorf("path logged as %q — redaction removed the route as well as the secret, "+
			"so an operator cannot tell which endpoint was hit", got)
	}
}

// A path with no token segment must be logged unchanged.
func TestResponseLoggerLeavesOrdinaryPathsAlone(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	ctx := logging.ContextWithLogger(context.Background(), zap.New(core))

	h := ResponseLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/123/metrics", nil).WithContext(ctx)
	h.ServeHTTP(httptest.NewRecorder(), req)

	if got, _ := logs.All()[0].ContextMap()["path"].(string); got != "/api/v1/apps/123/metrics" {
		t.Errorf("ordinary path logged as %q; redaction is matching too broadly", got)
	}
}
