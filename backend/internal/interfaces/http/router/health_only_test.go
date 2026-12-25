package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/handler"
)

// TestHealthOnlyRouterServesHealth: the compose health check probes
// /health on every service, including the non-api roles.
func TestHealthOnlyRouterServesHealth(t *testing.T) {
	r := NewHealthOnly(handler.NewHealthHandler(nil), "worker", nil, nil)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /health on the health-only router = %d, want 200; a "+
			"non-api role with no healthy /health restarts forever under "+
			"restart: unless-stopped", rec.Code)
	}
}

// TestHealthOnlyRouterServesNothingElse: a worker or scheduler instance must
// not expose the API surface. Asserted over a sample of real route prefixes
// rather than one path, because the risk is a whole group being mounted.
func TestHealthOnlyRouterServesNothingElse(t *testing.T) {
	r := NewHealthOnly(handler.NewHealthHandler(nil), "scheduler", nil, nil)

	for _, path := range []string{
		"/api/v1/apps",
		"/api/v1/admin/users",
		"/api/v1/admin/sync/daily-catchup",
		"/api/v1/me",
		"/graphql",
		"/webhooks/shopify/t/abc",
	} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s on the health-only router = %d, want 404", path, rec.Code)
		}
	}
}

// TestHealthOnlyRouterNotFoundNamesTheRole: the 404 body says which role this
// process runs, so "the API returns 404" is diagnosable as "you reached a
// worker" rather than looking like a missing resource.
func TestHealthOnlyRouterNotFoundNamesTheRole(t *testing.T) {
	r := NewHealthOnly(handler.NewHealthHandler(nil), "worker", nil, nil)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil))

	if body := rec.Body.String(); !strings.Contains(body, "worker") {
		t.Errorf("404 body %q does not name the role", body)
	}
}
