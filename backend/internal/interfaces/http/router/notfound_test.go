package router_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/router"
)

func get(t *testing.T, r http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code, rec.Body.String()
}

// With no auth middleware, every authenticated route group is skipped and the
// paths simply do not exist. chi then answered a bare `404 page not found` in
// text/plain, which the Flutter client rendered as "Connect Your First App" —
// so a host with no credentials file looked like a new account (F88, F53).
//
// A 404 is a claim about the resource. "This host has no authenticated routes"
// is a claim about the host, and the two must not look the same.
func TestRouter_ApiPathWithoutAuthIsNot404(t *testing.T) {
	r := router.New(router.Config{}) // no AuthMW — exactly the F88 boot

	code, body := get(t, r, "/api/v1/apps")

	if code == http.StatusNotFound {
		t.Fatalf("/api/v1/apps answered 404 with auth unconfigured; a rebuilt host is indistinguishable from an empty account.\nbody: %s", body)
	}
	if code != http.StatusServiceUnavailable {
		t.Errorf("status %d, want 503", code)
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(body), &parsed); err != nil {
		t.Fatalf("body is not JSON: %q", body)
	}
	msg, _ := parsed["error"].(string)
	if !strings.Contains(strings.ToLower(msg), "firebase") {
		t.Errorf("error = %q; it must name the missing credentials, since that is the only actionable part", msg)
	}
}

// A genuinely unknown path is still a 404 — the 503 is specifically about
// routes that exist in the code and were not registered.
func TestRouter_UnknownPathIsStill404(t *testing.T) {
	r := router.New(router.Config{})

	if code, _ := get(t, r, "/no-such-thing"); code != http.StatusNotFound {
		t.Errorf("status %d for an unknown non-API path, want 404", code)
	}
}

// With auth wired, a missing API path is a real 404 again: the route group was
// registered and the path still is not in it.
func TestRouter_WithAuthMissingApiPathIs404(t *testing.T) {
	passthrough := func(next http.Handler) http.Handler { return next }
	r := router.New(router.Config{AuthMW: passthrough})

	if code, body := get(t, r, "/api/v1/definitely-not-a-route"); code != http.StatusNotFound {
		t.Errorf("status %d with auth configured, want 404 (body: %s)", code, body)
	}
}
