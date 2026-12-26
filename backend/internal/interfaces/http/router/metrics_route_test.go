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

// TestMetricsNotServedByHealthOnlyRouter: this USED to assert that
// NewHealthOnly never serves /metrics at all — true back when it took no
// PrometheusHandler/InternalMW parameters. That premise is now wrong: two of
// the three Prometheus instruments (FullSyncDuration, RateLimitWaitSeconds)
// are produced INSIDE a worker/scheduler process, so the fix for that defect
// is to serve /metrics from this router too, gated exactly like router.New
// gates it. Updated — not deleted — to assert what is still actually true:
// with no PrometheusHandler/InternalMW supplied (the nil, nil a caller passes
// when, e.g., INTERNAL_KEY is unset), the route is absent, matching
// router.New's own "both non-nil or the route does not exist" contract. This
// is not a weakened guard: it asserts the SAME fail-safe property router.New
// enforces (TestMetricsNotMountedWithoutInternalMW above), just on the other
// mux. The "/metrics IS served, behind the key" case is covered by
// TestHealthOnlyMetricsRequiresInternalKey and
// TestHealthOnlyMetricsReachableWithCorrectKey below.
func TestMetricsNotServedByHealthOnlyRouter(t *testing.T) {
	r := NewHealthOnly(handler.NewHealthHandler(nil), "worker", nil, nil)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	if rec.Code == http.StatusOK {
		t.Fatalf("GET /metrics on the health-only router with no PrometheusHandler/InternalMW = 200, want 404 — "+
			"the route must not exist when the handler/middleware are absent")
	}
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /metrics on the health-only router with no PrometheusHandler/InternalMW = %d, want 404", rec.Code)
	}
}

// TestHealthOnlyMetricsRequiresInternalKey (test 1 of this task): an
// unauthenticated GET /metrics against the REAL NewHealthOnly router, driven
// through the REAL internal-key middleware via httptest — not the handler
// called directly, because the whole question is whether the middleware
// is actually in the request path this mux serves.
func TestHealthOnlyMetricsRequiresInternalKey(t *testing.T) {
	internalKeyMW := lgmw.NewInternalKeyMiddleware("the-real-secret")

	r := NewHealthOnly(handler.NewHealthHandler(nil), "worker", fakePrometheusHandler, internalKeyMW.Authenticate)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	if rec.Code == http.StatusOK {
		t.Fatalf("GUARD FAILED TO DISCOVER ITS SUBJECT: unauthenticated GET /metrics on the health-only "+
			"router returned 200 — got body: %q", rec.Body.String())
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /metrics on the health-only router = %d, want 401 from InternalKeyMiddleware", rec.Code)
	}
}

// TestHealthOnlyMetricsReachableWithCorrectKey (test 2 of this task): proves
// test 1 is not trivially green because the route is entirely absent — a
// request with the correct key must actually reach PrometheusHandler and get
// a non-empty body back.
func TestHealthOnlyMetricsReachableWithCorrectKey(t *testing.T) {
	internalKeyMW := lgmw.NewInternalKeyMiddleware("the-real-secret")

	r := NewHealthOnly(handler.NewHealthHandler(nil), "worker", fakePrometheusHandler, internalKeyMW.Authenticate)

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("X-Internal-Key", "the-real-secret")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics on the health-only router with correct X-Internal-Key = %d, want 200", rec.Code)
	}
	if rec.Body.String() == "" {
		t.Fatalf("GET /metrics on the health-only router with correct key returned an empty body — PrometheusHandler was not reached")
	}
}

// TestHealthOnlyHealthStaysUnauthenticated (test 3 of this task): /health is
// the compose healthcheck's probe (`wget http://localhost:8080/health`,
// every service `restart: unless-stopped`) and must stay reachable with no
// credentials even once /metrics is wired in behind the internal key on the
// SAME mux — a regression here makes every worker/scheduler container
// permanently unhealthy and restart forever.
func TestHealthOnlyHealthStaysUnauthenticated(t *testing.T) {
	internalKeyMW := lgmw.NewInternalKeyMiddleware("the-real-secret")

	r := NewHealthOnly(handler.NewHealthHandler(nil), "worker", fakePrometheusHandler, internalKeyMW.Authenticate)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /health on the health-only router (with /metrics wired behind the internal key) = %d, "+
			"want 200 unauthenticated — this is the compose healthcheck probe", rec.Code)
	}
}
