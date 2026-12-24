package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
)

// /me carries the session policy so the idle timeout can be changed with a
// backend env var and a restart.
//
// Compiling it into the Flutter app would mean an app-store release and a full
// rollout to adjust a security control, and the APK cannot be hot-fixed at all.
// A control nobody can adjust without shipping a binary is one that never gets
// adjusted.
func TestGetMe_CarriesTheSessionPolicy(t *testing.T) {
	h := NewMeHandler(SessionPolicy{IdleTimeoutMinutes: 15, WarnBeforeSeconds: 30})

	user := &entity.User{ID: uuid.New(), Email: "dev@example.com"}
	req := httptest.NewRequest(http.MethodGet, "/me", nil)
	req = req.WithContext(middleware.SetUserContext(req.Context(), user))
	rec := httptest.NewRecorder()

	h.GetMe(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		SessionPolicy *struct {
			IdleTimeoutMinutes int `json:"idle_timeout_minutes"`
			WarnBeforeSeconds  int `json:"warn_before_seconds"`
		} `json:"session_policy"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.SessionPolicy == nil {
		t.Fatal("/me carries no session_policy. The client then falls back to its " +
			"compiled default forever and the env var does nothing — the control would " +
			"look configurable and not be.")
	}
	if body.SessionPolicy.IdleTimeoutMinutes != 15 {
		t.Errorf("idle_timeout_minutes = %d, want the configured 15",
			body.SessionPolicy.IdleTimeoutMinutes)
	}
	if body.SessionPolicy.WarnBeforeSeconds != 30 {
		t.Errorf("warn_before_seconds = %d, want the configured 30",
			body.SessionPolicy.WarnBeforeSeconds)
	}
}

// A handler built with a zero policy must still serve a usable one.
//
// Every layer of this feature refuses to let "unset" mean "no timeout": the
// config loader, this handler, and the client's fallback. One of them is
// enough; all three is deliberate, because the failure is silent and the thing
// it removes is a security control.
func TestGetMe_NeverServesAnUnlimitedSession(t *testing.T) {
	h := NewMeHandler(SessionPolicy{}) // zero value, as if someone forgot to pass it

	user := &entity.User{ID: uuid.New(), Email: "dev@example.com"}
	req := httptest.NewRequest(http.MethodGet, "/me", nil)
	req = req.WithContext(middleware.SetUserContext(req.Context(), user))
	rec := httptest.NewRecorder()

	h.GetMe(rec, req)

	var body struct {
		SessionPolicy struct {
			IdleTimeoutMinutes int `json:"idle_timeout_minutes"`
		} `json:"session_policy"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.SessionPolicy.IdleTimeoutMinutes <= 0 {
		t.Errorf("served idle_timeout_minutes = %d. A zero or negative timeout reads to "+
			"the client as 'never sign out', so a handler constructed without a policy "+
			"would silently disable the control.", body.SessionPolicy.IdleTimeoutMinutes)
	}
}
