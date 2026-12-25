package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/prometheus/client_golang/prometheus"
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
// discoverInstrumentFieldNames finds every exported field on metrics.Registry
// whose type implements prometheus.Collector — the property that actually
// distinguishes an instrument field (RateLimitWaitSeconds, FullSyncDuration,
// QueueDepth today) from a non-instrument field (the unexported `reg
// *prometheus.Registry`, which is excluded by being unexported, not by name).
// This is the discovery half of the guard: it does not know or care which
// role produces an instrument — only that the instrument EXISTS and must
// therefore have an entry in the hand-written `produces` table below. The
// producing-role mapping itself is not discoverable (see the comment on
// TestMetricsReachableFromTheRoleThatProducesEachInstrument) and stays
// hand-written on purpose.
func discoverInstrumentFieldNames(t *testing.T) []string {
	t.Helper()
	collectorType := reflect.TypeOf((*prometheus.Collector)(nil)).Elem()
	regType := reflect.TypeOf(metrics.Registry{})

	var names []string
	for i := 0; i < regType.NumField(); i++ {
		f := regType.Field(i)
		if f.PkgPath != "" {
			// Unexported (e.g. `reg *prometheus.Registry`) — not part of the
			// public instrument surface this test needs to cover.
			continue
		}
		if f.Type.Implements(collectorType) {
			names = append(names, f.Name)
		}
	}
	if len(names) == 0 {
		t.Fatalf("discovered zero exported fields on metrics.Registry implementing " +
			"prometheus.Collector — either Registry has no instruments left, or this " +
			"predicate stopped matching them; a guard that passes on an empty subject " +
			"set proves nothing, so this must fail loudly rather than let the test below " +
			"pass vacuously")
	}
	return names
}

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

	// Completeness check: the `cases` table above is hand-written (the
	// producing-role mapping cannot be derived from the code — see the
	// doc comment above), but which INSTRUMENTS need an entry is
	// discoverable, and must be discovered rather than assumed to still
	// match the table's 3 entries. A fourth instrument added to
	// metrics.Registry with no `cases` entry must fail HERE, by name,
	// rather than compile, run, and pass silently forever.
	produced := make(map[string]bool, len(cases))
	for _, tc := range cases {
		produced[tc.label] = true
	}
	for _, name := range discoverInstrumentFieldNames(t) {
		if !produced[name] {
			t.Errorf("metrics.Registry has an exported instrument field %q with no "+
				"entry in this test's `cases` (produces) table — a new instrument was "+
				"added with no producing-role mapping, so its reachability from the role "+
				"that produces it is never checked. Add a `cases` entry for %q naming the "+
				"role whose process produces it.", name, name)
		}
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
