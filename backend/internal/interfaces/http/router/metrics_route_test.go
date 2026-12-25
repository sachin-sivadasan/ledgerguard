package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/handler"
	lgmw "github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
)

// fakePrometheusHandler stands in for metrics.Registry.Handler() — the test
// only needs to tell "the real handler ran" from "it didn't", not render
// real exposition text.
var fakePrometheusHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("# fake prometheus exposition\n"))
})

// TestMetricsRouteRequiresInternalKey exercises the REAL router + REAL
// InternalKeyMiddleware stack (router.New -> r.With(cfg.InternalMW) ->
// promhttp handler), not the handler called directly — the whole question
// this task cares about is whether the middleware is actually wired into the
// path an HTTP request takes, which calling the handler in isolation cannot
// prove either way.
func TestMetricsRouteRequiresInternalKey(t *testing.T) {
	internalKeyMW := lgmw.NewInternalKeyMiddleware("the-real-secret")

	mux := New(Config{
		HealthHandler:     handler.NewHealthHandler(nil),
		PrometheusHandler: fakePrometheusHandler,
		InternalMW:        internalKeyMW.Authenticate,
	})

	t.Run("unauthenticated request is refused", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))

		if rec.Code == http.StatusOK {
			t.Fatalf("GUARD FAILED TO DISCOVER ITS SUBJECT: unauthenticated GET /metrics returned 200 — "+
				"this route is public to the internet (nginx proxies location /), and it leaks tenant "+
				"counts, sync volumes and timings. Got body: %q", rec.Body.String())
		}
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated GET /metrics = %d, want 401 from InternalKeyMiddleware", rec.Code)
		}
	})

	t.Run("wrong key is refused", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		req.Header.Set("X-Internal-Key", "not-the-secret")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("GET /metrics with wrong X-Internal-Key = %d, want 401", rec.Code)
		}
	})

	t.Run("correct key reaches the real handler", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		req.Header.Set("X-Internal-Key", "the-real-secret")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("GET /metrics with correct X-Internal-Key = %d, want 200", rec.Code)
		}
		if rec.Body.String() == "" {
			t.Fatalf("GET /metrics with correct key returned an empty body — PrometheusHandler was not reached")
		}
	})
}

// TestMetricsNotMountedWithoutInternalMW: a deployment with no INTERNAL_KEY
// configured (internalMW nil in main.go) must get no /metrics at all, not an
// unguarded one. This is the fail-safe direction: missing auth removes the
// route rather than serving it open.
func TestMetricsNotMountedWithoutInternalMW(t *testing.T) {
	mux := New(Config{
		HealthHandler:     handler.NewHealthHandler(nil),
		PrometheusHandler: fakePrometheusHandler,
		InternalMW:        nil,
	})

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	if rec.Code == http.StatusOK {
		t.Fatalf("GET /metrics = 200 with no InternalMW configured — the route must not exist without auth to put in front of it")
	}
}

// TestMetricsNotServedByHealthOnlyRouter: worker and scheduler roles get
// router.NewHealthOnly, never router.New (see cmd/server/main.go,
// role.ServesOnlyHealth()). This guard proves that surface independently of
// that wiring decision — a /metrics mounted directly on NewHealthOnly (the
// "non-api role" mutation this task's checklist calls for) must make this
// test fail, since NewHealthOnly does not accept a PrometheusHandler at all.
func TestMetricsNotServedByHealthOnlyRouter(t *testing.T) {
	r := NewHealthOnly(handler.NewHealthHandler(nil), "worker")

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	if rec.Code == http.StatusOK {
		t.Fatalf("GET /metrics on the health-only router (worker/scheduler role) = 200, want 404 — "+
			"this role must not serve /metrics at all")
	}
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /metrics on the health-only router = %d, want 404", rec.Code)
	}
}
