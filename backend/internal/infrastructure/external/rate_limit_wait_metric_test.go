package external

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

// "Cumulative time blocked inside tokenBucket.wait" — the token bucket must
// NOT increment the counter when a token is already available (no blocking
// occurred: incrementing by ~0 would be indistinguishable from "working
// correctly" and would mask a counter wired to the wrong thing), and MUST
// increment it, by roughly the real elapsed time, when a caller is actually
// made to wait.
func TestTokenBucketWait_RecordsBlockedTimeOnlyWhenBlocked(t *testing.T) {
	counter := prometheus.NewCounter(prometheus.CounterOpts{Name: "test_rate_limit_wait_seconds"})

	// Fast path: plenty of burst, no contention — wait() must return
	// immediately and record nothing.
	fast := newTokenBucket(1000, 10)
	fast.setWaitRecorder(counter)
	if err := fast.wait(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := testutil.ToFloat64(counter); got != 0 {
		t.Fatalf("GUARD FAILED TO DISCOVER ITS SUBJECT: counter = %v after a non-blocking wait, want 0 — a counter that moves on the fast path cannot tell contention from ordinary traffic", got)
	}

	// Slow path: burst of 1, refill slow enough that the second call must
	// genuinely sleep. refillRate=20/s => ~50ms wait, long enough to assert
	// against without making the test slow or flaky.
	slow := newTokenBucket(20, 1)
	slow.setWaitRecorder(counter)
	if err := slow.wait(context.Background()); err != nil { // consumes the only token
		t.Fatalf("unexpected error consuming the burst token: %v", err)
	}
	if got := testutil.ToFloat64(counter); got != 0 {
		t.Fatalf("counter moved to %v after consuming the burst token (no block yet)", got)
	}

	start := time.Now()
	if err := slow.wait(context.Background()); err != nil {
		t.Fatalf("unexpected error on the blocking wait: %v", err)
	}
	elapsed := time.Since(start)
	if elapsed < 20*time.Millisecond {
		t.Fatalf("second wait() returned in %v — too fast to have actually blocked; test setup is broken, not the subject under test", elapsed)
	}

	got := testutil.ToFloat64(counter)
	if got <= 0 {
		t.Fatalf("GUARD FAILED TO DISCOVER ITS SUBJECT: limiter counter did not increase after tokenBucket.wait genuinely blocked for %v; got counter=%v", elapsed, got)
	}
	// Sanity bound: the recorded wait should be in the right order of
	// magnitude, not e.g. counting the whole test run.
	if got > 1.0 {
		t.Fatalf("recorded wait %v seconds is implausibly large for a ~50ms block", got)
	}
}

// WithRateLimitWaitMetric must label by partner org, and the per-org buckets
// getLimiterForPartner hands out must each report to their own org's series,
// not share one counter across orgs.
func TestShopifyPartnerClient_RateLimitWaitLabeledByOrg(t *testing.T) {
	counter := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "test_partner_api_rate_limit_wait_seconds_total",
	}, []string{"partner_org_id"})

	c := NewShopifyPartnerClient(
		// WithRequestsPerSecond couples burst size to RPS (burst == RPS),
		// so a low enough RPS to force blocking quickly also leaves no
		// burst to exhaust first. WithRateLimiterConfig sets both
		// independently: burst=1 so the second wait() on a bucket always
		// blocks, RPS=20 so that block is ~50ms, not ~1s.
		WithRateLimiterConfig(RateLimiterConfig{
			RequestsPerSecond: 20,
			BurstSize:         1,
			MaxRetries:        3,
			BaseBackoff:       time.Second,
			MaxBackoff:        30 * time.Second,
		}),
		WithRateLimitWaitMetric(counter),
	)

	limiterA := c.getLimiterForPartner("org-a")
	limiterB := c.getLimiterForPartner("org-b")

	// Exhaust org-a's burst, then force it to block; org-b must stay silent.
	if err := limiterA.wait(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := limiterA.wait(context.Background()); err != nil { // blocks
		t.Fatalf("unexpected error: %v", err)
	}

	gotA := testutil.ToFloat64(counter.WithLabelValues("org-a"))
	if gotA <= 0 {
		t.Fatalf("GUARD FAILED TO DISCOVER ITS SUBJECT: org-a's limiter blocked but partner_org_id=org-a recorded %v", gotA)
	}
	gotB := testutil.ToFloat64(counter.WithLabelValues("org-b"))
	if gotB != 0 {
		t.Fatalf("partner_org_id=org-b recorded %v after only org-a's limiter blocked — labels are crossed", gotB)
	}
	_ = limiterB
}
