// Package metrics wires LedgerGuard's Prometheus instruments.
//
// Nothing read internal/infrastructure/observability (zero importers, grep
// confirmed) and it did not contain the three instruments this task needs, so
// this is a fresh package rather than a revival. observability/ is deleted in
// the same change that adds this package — see IMPLEMENTATION_LOG.md.
//
// Three instruments exist today:
//
//   - RateLimitWaitSeconds: cumulative time a caller spent blocked waiting
//     for the Shopify Partner API rate limiter, labeled by partner_org_id.
//   - FullSyncDuration: wall-clock duration of one full_sync run, labeled by
//     app_id and status.
//   - QueueDepth: current length of a sync queue, labeled by queue.
package metrics

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const namespace = "ledgerguard"

// Registry is the process-wide set of Prometheus instruments LedgerGuard
// exposes on /metrics. It owns its own *prometheus.Registry (not the global
// default one) so tests can build independent, non-interfering instances and
// so a process that never calls NewRegistry registers nothing globally.
type Registry struct {
	reg *prometheus.Registry

	// RateLimitWaitSeconds is cumulative seconds a caller spent blocked
	// inside the Shopify Partner API rate limiter's wait, labeled by
	// partner_org_id. It only increases while a caller is actually blocked
	// (a token available on arrival contributes nothing) — see
	// internal/infrastructure/external/shopify_partner_client.go,
	// tokenBucket.wait.
	//
	// This name and label are deliberately decoupled from today's
	// implementation: phase 3 Task 10 replaces the per-process token bucket
	// with a Redis-backed limiter shared across workers. Whatever measures
	// the wait there should increment this SAME counter under this SAME
	// name — the quantity it measures ("how long did something wait for
	// permission to call the Shopify Partner API, per org") survives that
	// swap even though the implementation producing it will not.
	RateLimitWaitSeconds *prometheus.CounterVec

	// FullSyncDuration is the wall-clock duration of one full_sync run
	// (FullSyncProcessor.Process), labeled by app_id and status
	// ("success"/"failure"). This is "nightly wall-clock per app" — a
	// full_sync is what the nightly catch-up and the queue-based sync both
	// enqueue per app.
	FullSyncDuration *prometheus.HistogramVec

	// QueueDepth reports the current length of a sync queue, labeled by
	// queue ("regular" or "full_sync" — queue.RegularQueueKey /
	// queue.FullSyncQueueKey). It is nil until RegisterQueueDepth is called
	// (no queue configured = nothing to report), and it is a Collector read
	// live at scrape time, not a Gauge polled on a timer, so it is never
	// stale between scrapes.
	QueueDepth *QueueDepthCollector
}

// NewRegistry builds an empty Registry with the two instruments that do not
// depend on runtime wiring (RateLimitWaitSeconds, FullSyncDuration) already
// registered. Call RegisterQueueDepth separately once a queue reader (a redis
// client) exists, or never, if this deployment has no queue.
func NewRegistry() *Registry {
	reg := prometheus.NewRegistry()

	r := &Registry{
		reg: reg,
		RateLimitWaitSeconds: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: namespace,
				Name:      "partner_api_rate_limit_wait_seconds_total",
				Help:      "Cumulative seconds spent blocked waiting for the Shopify Partner API rate limiter, by partner org.",
			},
			[]string{"partner_org_id"},
		),
		FullSyncDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: namespace,
				Name:      "full_sync_duration_seconds",
				Help:      "Wall-clock duration of one full_sync run, by app and outcome.",
				Buckets:   []float64{1, 5, 15, 30, 60, 120, 300, 600, 1800, 3600},
			},
			[]string{"app_id", "status"},
		),
	}

	reg.MustRegister(r.RateLimitWaitSeconds, r.FullSyncDuration)
	return r
}

// RegisterQueueDepth wires the queue-depth Collector against reader (a real
// deployment passes its *redis.Client) and the given queue-key -> label map,
// and registers it on this Registry. Safe to call at most once; a nil reader
// is refused rather than silently registering a Collector that can never
// report anything.
func (r *Registry) RegisterQueueDepth(reader LLener, queues map[string]string) {
	if reader == nil {
		return
	}
	r.QueueDepth = newQueueDepthCollector(reader, queues)
	r.reg.MustRegister(r.QueueDepth)
}

// Handler returns the http.Handler that serves this Registry's metrics in
// Prometheus exposition format. Callers must put this behind an auth
// middleware themselves — Registry has no opinion about HTTP routing.
func (r *Registry) Handler() http.Handler {
	return promhttp.HandlerFor(r.reg, promhttp.HandlerOpts{})
}
