package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type okDB struct{}

func (okDB) Ping(context.Context) error { return nil }

func healthBody(t *testing.T, h *HealthHandler) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.Health(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("health body is not JSON: %v (%s)", err, rec.Body.String())
	}
	return rec.Code, body
}

// Without firebase-credentials.json, NewFirebaseAuthService fails, main.go
// continues, authMW stays nil, and all twenty guarded route groups are never
// registered. The box boots, /health answered 200 "ok", and the only symptom
// was 404s that the client rendered as "Connect Your First App" (F88).
//
// The file is bind-mounted, gitignored, and in no database dump — so it is
// exactly the thing a rebuild forgets. Health has to say so, for the same
// reason it already fails on a dirty schema: the monitor is the only thing
// watching.
func TestHealth_ReportsMissingAuthAsDegraded(t *testing.T) {
	h := NewHealthHandler(okDB{}).WithAuthConfigured(false)

	code, body := healthBody(t, h)

	if code != http.StatusServiceUnavailable {
		t.Errorf("status %d with no auth configured, want 503 — a green /health is what made this silent", code)
	}
	if body["status"] != "degraded" {
		t.Errorf("status field = %v, want degraded", body["status"])
	}
	auth, _ := body["auth"].(string)
	if auth == "" {
		t.Fatal("no auth field — an operator reading /health cannot tell this host has no authenticated routes")
	}
	// The message has to name the consequence, not just the cause: "firebase
	// not configured" reads as optional, which is how it was treated.
	if !strings.Contains(strings.ToLower(auth), "route") {
		t.Errorf("auth = %q; it should say that authenticated routes are absent, not merely that Firebase is unconfigured", auth)
	}
}

func TestHealth_OkWhenAuthConfigured(t *testing.T) {
	code, body := healthBody(t, NewHealthHandler(okDB{}).WithAuthConfigured(true))
	if code != http.StatusOK {
		t.Errorf("status %d, want 200", code)
	}
	if body["status"] != "ok" {
		t.Errorf("status = %v, want ok", body["status"])
	}
}

// Handlers built without the new setter must behave exactly as before, or
// every existing deployment's health check changes meaning on upgrade.
func TestHealth_DefaultsToAuthConfigured(t *testing.T) {
	code, body := healthBody(t, NewHealthHandler(okDB{}))
	if code != http.StatusOK {
		t.Errorf("status %d for a handler built the old way, want 200", code)
	}
	if _, present := body["auth"]; present {
		t.Errorf("auth field appeared without being set: %v", body["auth"])
	}
}
