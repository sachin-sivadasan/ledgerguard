package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/metrics"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/handler"
	lgmw "github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/router"
)

// buildRouterForRole mirrors main.go's actual role -> mux decision
// (role.ServesOnlyHealth() -> router.NewHealthOnly, else router.New), wired
// with the SAME PrometheusHandler and InternalMW main.go passes to both. A
// test that called router.New or router.NewHealthOnly directly without going
// through this branch would not be testing the wiring decision this task is
// about — only the mux it happened to pick.
func buildRouterForRole(role Role, reg *metrics.Registry, internalMW func(http.Handler) http.Handler) http.Handler {
	healthHandler := handler.NewHealthHandler(nil)
	if role.ServesOnlyHealth() {
		return router.NewHealthOnly(healthHandler, string(role), reg.Handler(), internalMW)
	}
	return router.New(router.Config{
		HealthHandler:     healthHandler,
		PrometheusHandler: reg.Handler(),
		InternalMW:        internalMW,
	})
}

// TestMetricsReachableFromTheRoleThatProducesEachInstrument is the guard this
// task's defect would have failed: for each of the three Prometheus
// instruments in internal/infrastructure/metrics, the role whose process
// actually PRODUCES it must also be able to scrape it from its own /metrics.
//
// Both axes are DISCOVERED rather than hand-picked for the happy path:
//   - the roles come from allRoles() (roles.go), so a role added there is
//     covered without editing this test (same technique
//     TestEveryRoleHasAListener in roles_test.go uses);
//   - which role "produces" an instrument is necessarily a static fact about
//     the code, not something discoverable at runtime — see the per-case
//     comments below for the exact call sites that justify each `produces`
//     predicate. A purely structural (AST-based) version of "produces" was
//     not attempted: unlike roles_test.go's predicate discovery (which reads
//     method signatures), "which role runs the code path that calls
//     Observe()/Add() on this instrument" is a dataflow fact through queue
//     processor registration and goroutine startup, not a shape grep can
//     recover. What IS discovered, and is the part that actually catches the
//     regression, is the role list itself and the router each role would
//     really get wired up with (buildRouterForRole, above, matches main.go's
//     own branch).
//
// Before this task, worker and scheduler got router.NewHealthOnly with no
// /metrics route AT ALL (2-arg signature, unconditionally 404 on /metrics).
// RateLimitWaitSeconds and FullSyncDuration are produced inside the worker
// process (see the case comments), so every worker/all subtest below would
// have failed at BASE — confirmed directly by mutation 2 (see
// task-8-fix1-report.md): reverting health_only.go's /metrics mount
// reproduces exactly that failure.
func TestMetricsReachableFromTheRoleThatProducesEachInstrument(t *testing.T) {
	mr := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	if err := redisClient.RPush(context.Background(), "lg:sync:queue", "job-1").Err(); err != nil {
		t.Fatalf("seed queue: %v", err)
	}

	reg := metrics.NewRegistry()
	reg.RegisterQueueDepth(redisClient, map[string]string{"lg:sync:queue": "regular"})
	// Simulate each instrument actually having been written to once, the way
	// its real producer would — a CounterVec/HistogramVec with no recorded
	// label combination emits NOTHING from Collect(), so without this the
	// test would pass even if the metric name never appeared anywhere.
	reg.RateLimitWaitSeconds.WithLabelValues("org-1").Add(1.5)
	reg.FullSyncDuration.WithLabelValues("app-1", "success").Observe(12.3)

	internalKeyMW := lgmw.NewInternalKeyMiddleware("the-real-secret")

	cases := []struct {
		label      string
		metricName string
		produces   func(r Role) bool
	}{
		{
			label:      "RateLimitWaitSeconds",
			metricName: "ledgerguard_partner_api_rate_limit_wait_seconds_total",
			// internal/infrastructure/external/shopify_partner_client.go's
			// rate limiter is exercised by Partner API calls made while
			// processing queue jobs, which only run under a started worker
			// pool — Role.RunsWorkers() (worker, all). cmd/server/main.go
			// gates WorkerPool.Start on exactly that predicate.
			produces: func(r Role) bool { return r.RunsWorkers() },
		},
		{
			label:      "FullSyncDuration",
			metricName: "ledgerguard_full_sync_duration_seconds",
			// internal/infrastructure/queue/processors/full_sync_processor.go:58
			// (FullSyncProcessor.Process) runs only inside a started worker
			// pool — same RunsWorkers() gate as above.
			produces: func(r Role) bool { return r.RunsWorkers() },
		},
		{
			label:      "QueueDepth",
			metricName: "ledgerguard_queue_depth",
			// QueueDepthCollector reads redis live at SCRAPE time, not from
			// a role-specific write path: main.go calls
			// metricsRegistry.RegisterQueueDepth unconditionally whenever a
			// redis client exists, before ROLE is ever consulted. So the
			// "producer" is every role with a listener at all — there is no
			// role this is role-specific to, which TestEveryRoleHasAListener
			// (roles_test.go) already establishes is every declared role.
			produces: func(r Role) bool { return r.ServesHTTP() || r.ServesOnlyHealth() },
		},
	}

	checked := 0
	for _, tc := range cases {
		for _, role := range allRoles() {
			if !tc.produces(role) {
				continue
			}
			checked++
			t.Run(tc.label+"/"+string(role), func(t *testing.T) {
				mux := buildRouterForRole(role, reg, internalKeyMW.Authenticate)

				req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
				req.Header.Set("X-Internal-Key", "the-real-secret")
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, req)

				if rec.Code != http.StatusOK {
					t.Fatalf("role=%s: GET /metrics = %d, want 200 — %s is produced inside this "+
						"role's process but its /metrics is not reachable there, so the series "+
						"reads as permanently absent on the only process that can scrape it",
						role, rec.Code, tc.label)
				}
				if !strings.Contains(rec.Body.String(), tc.metricName) {
					t.Fatalf("role=%s: /metrics body does not contain %q — %s is not actually "+
						"exposed by this role's /metrics", role, tc.metricName, tc.label)
				}
			})
		}
	}

	if checked == 0 {
		t.Fatalf("no (instrument, role) pairs were found to check — the discovery found an " +
			"empty set, which would make this test a vacuous pass rather than a guard")
	}
}
