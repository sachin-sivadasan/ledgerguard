package external

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/redis/go-redis/v9"
)

// setupMiniredisForLimiter starts one miniredis server and returns a fresh
// *redis.Client pointed at it. Two "instances" in these tests are two
// RedisRateLimiter values built from two separately-constructed
// *redis.Client connections to the SAME miniredis — i.e. two processes
// sharing one Redis, not two miniredis servers (matching how this repo's
// existing queue tests simulate sharing).
func setupMiniredisForLimiter(t *testing.T) *miniredis.Miniredis {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("failed to start miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	return mr
}

func newClientTo(t *testing.T, addr string) *redis.Client {
	t.Helper()
	c := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() { c.Close() })
	return c
}

// Two RedisRateLimiter "instances" (two separate redis.Client connections)
// sharing one miniredis must see ONE fleet-wide budget per org, not two
// private ones. This is the exact defect PartnerRateLimiter's doc comment
// describes: the in-process tokenBucket gave every process its own full
// burst, so two processes spent 2x the real Shopify budget without either
// one ever seeing a wait.
func TestRedisRateLimiter_SharesBudgetAcrossInstances(t *testing.T) {
	mr := setupMiniredisForLimiter(t)

	// Burst of 2, refill so slow (1 token per 1000s) that within this
	// test's deadline no meaningful refill happens — any token beyond the
	// initial 2 can only come from a double-filled (i.e. NOT shared) bucket.
	const burst = 2
	const rps = 0.001

	instanceA := NewRedisRateLimiter(newClientTo(t, mr.Addr()), rps, burst)
	instanceB := NewRedisRateLimiter(newClientTo(t, mr.Addr()), rps, burst)

	ctx := context.Background()

	// Instance A consumes both tokens in the shared budget.
	if err := instanceA.Wait(ctx, "org-shared"); err != nil {
		t.Fatalf("unexpected error on first wait: %v", err)
	}
	if err := instanceA.Wait(ctx, "org-shared"); err != nil {
		t.Fatalf("unexpected error on second wait: %v", err)
	}

	// Instance B — a DIFFERENT process/connection — must find the budget
	// already exhausted. A short deadline proves it: if the bucket were
	// per-instance (the defect this task fixes), instance B would have its
	// own full burst and this would return nil immediately.
	blockedCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()

	start := time.Now()
	err := instanceB.Wait(blockedCtx, "org-shared")
	elapsed := time.Since(start)

	if err == nil {
		t.Fatalf("GUARD FAILED TO DISCOVER ITS SUBJECT: instance B's Wait returned nil "+
			"(a free token) after instance A exhausted the shared burst of %d — "+
			"the two instances are not sharing one budget (elapsed %v)", burst, elapsed)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded (blocked on the shared, exhausted "+
			"bucket), got: %v", err)
	}
	if elapsed < 100*time.Millisecond {
		t.Fatalf("instance B returned after only %v — too fast to have actually "+
			"waited on the shared bucket; test setup is broken, not the subject under test",
			elapsed)
	}
}

// A Redis failure must fail CLOSED (decision 1): Wait must return a non-nil
// error, never let the request proceed as if unrated.
func TestRedisRateLimiter_FailsClosedOnRedisError(t *testing.T) {
	mr := setupMiniredisForLimiter(t)
	// MaxRetries: -1 disables go-redis's own dial-retry loop, so this test
	// fails fast instead of spending several seconds retrying a connection
	// we have deliberately killed.
	client := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1})
	t.Cleanup(func() { client.Close() })

	limiter := NewRedisRateLimiter(client, 10, 10)

	// Kill the backing store out from under the limiter.
	mr.Close()

	err := limiter.Wait(context.Background(), "org-x")
	if err == nil {
		t.Fatalf("GUARD FAILED TO DISCOVER ITS SUBJECT: Wait returned nil after the " +
			"backing Redis was closed — a Redis failure must fail closed (return an " +
			"error), not let the request through unlimited")
	}
}

// Penalize must affect every instance sharing the org's bucket (decision 5:
// fleet-wide, not per-instance backoff) — an instance that never saw the 429
// itself must still be held back.
func TestRedisRateLimiter_PenaltyBlocksFleet(t *testing.T) {
	mr := setupMiniredisForLimiter(t)

	// Generous burst/rps so ordinary token contention cannot explain any
	// observed delay — only the penalty can.
	instanceA := NewRedisRateLimiter(newClientTo(t, mr.Addr()), 1000, 1000)
	instanceB := NewRedisRateLimiter(newClientTo(t, mr.Addr()), 1000, 1000)

	const penalty = 150 * time.Millisecond

	if err := instanceA.Penalize(context.Background(), "org-penalized", penalty); err != nil {
		t.Fatalf("unexpected error from Penalize: %v", err)
	}

	start := time.Now()
	if err := instanceB.Wait(context.Background(), "org-penalized"); err != nil {
		t.Fatalf("unexpected error from instance B's Wait: %v", err)
	}
	elapsed := time.Since(start)

	if elapsed < penalty/2 {
		t.Fatalf("GUARD FAILED TO DISCOVER ITS SUBJECT: instance B (which never called "+
			"Penalize) returned after only %v against a %v fleet-wide penalty set by "+
			"instance A — the penalty is not fleet-wide", elapsed, penalty)
	}

	// A different org must be unaffected.
	start = time.Now()
	if err := instanceB.Wait(context.Background(), "org-unaffected"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if elapsed := time.Since(start); elapsed > penalty/2 {
		t.Fatalf("org-unaffected's Wait took %v — the penalty leaked across orgs", elapsed)
	}
}

// Penalize(..., 0) and negative durations must be no-ops, not errors — a
// caller may compute a zero/negative duration (e.g. an already-elapsed
// Retry-After) and should not have to guard against it itself.
func TestRedisRateLimiter_PenalizeZeroIsNoop(t *testing.T) {
	mr := setupMiniredisForLimiter(t)
	limiter := NewRedisRateLimiter(newClientTo(t, mr.Addr()), 1000, 1000)

	if err := limiter.Penalize(context.Background(), "org-z", 0); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := limiter.Penalize(context.Background(), "org-z", -time.Second); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := limiter.Wait(context.Background(), "org-z"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// The wait metric must keep reporting to the SAME series
// (WithRateLimitWaitMetric's CounterVec, labeled "partner_org_id") that the
// in-process tokenBucket already used, so the metric is continuous across
// this change rather than resetting under a new name.
func TestRedisRateLimiter_WaitMetricContinuityWithExistingSeries(t *testing.T) {
	mr := setupMiniredisForLimiter(t)

	counter := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "test_partner_api_rate_limit_wait_seconds_total",
	}, []string{"partner_org_id"})

	limiter := NewRedisRateLimiter(newClientTo(t, mr.Addr()), 20, 1,
		WithRedisRateLimiterMetric(counter))

	ctx := context.Background()
	if err := limiter.Wait(ctx, "org-metric"); err != nil { // consumes the only token
		t.Fatalf("unexpected error: %v", err)
	}
	if got := testutil.ToFloat64(counter.WithLabelValues("org-metric")); got != 0 {
		t.Fatalf("counter moved to %v before any blocking occurred", got)
	}

	if err := limiter.Wait(ctx, "org-metric"); err != nil { // must block (~50ms at rps=20)
		t.Fatalf("unexpected error: %v", err)
	}

	got := testutil.ToFloat64(counter.WithLabelValues("org-metric"))
	if got <= 0 {
		t.Fatalf("GUARD FAILED TO DISCOVER ITS SUBJECT: partner_org_id=org-metric "+
			"recorded %v after RedisRateLimiter genuinely blocked — the metric did not "+
			"receive the wait", got)
	}

	// Empty org falls back to the same "unknown" label the in-process
	// limiter (ShopifyPartnerClient.waitCounterFor) uses — the label set
	// must not fork between the two implementations.
	if err := limiter.Wait(ctx, ""); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := limiter.Wait(ctx, ""); err != nil { // blocks
		t.Fatalf("unexpected error: %v", err)
	}
	if got := testutil.ToFloat64(counter.WithLabelValues("unknown")); got <= 0 {
		t.Fatalf("GUARD FAILED TO DISCOVER ITS SUBJECT: empty orgID did not report under "+
			"the \"unknown\" label (got %v) — label set diverges from the in-process "+
			"limiter's waitCounterFor", got)
	}
}

// fakeRateLimiter records every orgID Wait was called with, so tests can
// assert executeWithRetry passes the right one through — including the
// empty-string fallback (decision 6).
type fakeRateLimiter struct {
	mu      sync.Mutex
	waitOrg []string
	waitErr error

	penalizeCalls []struct {
		orgID string
		d     time.Duration
	}
}

func (f *fakeRateLimiter) Wait(ctx context.Context, orgID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.waitOrg = append(f.waitOrg, orgID)
	return f.waitErr
}

func (f *fakeRateLimiter) Penalize(ctx context.Context, orgID string, d time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.penalizeCalls = append(f.penalizeCalls, struct {
		orgID string
		d     time.Duration
	}{orgID, d})
	return nil
}

// executeWithRetry must call the installed PartnerRateLimiter with
// orgID == "" when the context carries none — the AppHandler path (decision
// 6) — and must call it with the real org ID when the context carries one
// (the four processors that set it via WithOrganizationID).
func TestExecuteWithRetry_PassesOrgIDThroughToLimiter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"data":{}}`))
	}))
	defer server.Close()

	fake := &fakeRateLimiter{}
	client := &ShopifyPartnerClient{
		httpClient:     server.Client(),
		baseURL:        server.URL,
		config:         DefaultRateLimiterConfig(),
		partnerLimiter: fake,
	}

	req, err := http.NewRequest(http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatalf("failed to build request: %v", err)
	}

	// No org in context — AppHandler's path.
	if _, _, err := client.executeWithRetry(context.Background(), req); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Org set in context — a processor's path.
	ctxWithOrg := WithOrganizationID(context.Background(), "org-777")
	if _, _, err := client.executeWithRetry(ctxWithOrg, req); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.waitOrg) != 2 {
		t.Fatalf("expected 2 Wait calls, got %d: %v", len(fake.waitOrg), fake.waitOrg)
	}
	if fake.waitOrg[0] != "" {
		t.Fatalf("GUARD FAILED TO DISCOVER ITS SUBJECT: expected empty orgID for the "+
			"no-context-org call (AppHandler's path), got %q", fake.waitOrg[0])
	}
	if fake.waitOrg[1] != "org-777" {
		t.Fatalf("expected orgID %q for the WithOrganizationID call, got %q",
			"org-777", fake.waitOrg[1])
	}
}

// A 429 must call Penalize on the installed limiter with the request's
// orgID, so the fleet-wide penalty lands on the right bucket.
func TestExecuteWithRetry_429PenalizesTheInstalledLimiter(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"data":{}}`))
	}))
	defer server.Close()

	fake := &fakeRateLimiter{}
	client := &ShopifyPartnerClient{
		httpClient: server.Client(),
		baseURL:    server.URL,
		config: RateLimiterConfig{
			MaxRetries:  3,
			BaseBackoff: 10 * time.Millisecond,
			MaxBackoff:  50 * time.Millisecond,
		},
		partnerLimiter: fake,
	}

	req, err := http.NewRequest(http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatalf("failed to build request: %v", err)
	}
	ctx := WithOrganizationID(context.Background(), "org-429")

	if _, _, err := client.executeWithRetry(ctx, req); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.penalizeCalls) != 1 {
		t.Fatalf("GUARD FAILED TO DISCOVER ITS SUBJECT: expected exactly 1 Penalize call "+
			"after one 429, got %d", len(fake.penalizeCalls))
	}
	if fake.penalizeCalls[0].orgID != "org-429" {
		t.Fatalf("expected Penalize for org-429, got %q", fake.penalizeCalls[0].orgID)
	}
}
