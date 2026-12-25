package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/handler"
)

func testRedis(t *testing.T) *redis.Client {
	t.Helper()
	mr := miniredis.RunT(t)
	c := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// A published trigger lands on the shared lg: queue with an id the caller can
// follow it by.
func TestPublishAdminTrigger_EnqueuesWithJobID(t *testing.T) {
	rdb := testRedis(t)
	ctx := context.Background()

	jobID, err := publishAdminTrigger(ctx, rdb, handler.AdminTriggerKindDailyCatchup,
		map[string]any{"lookback_days": 5})
	if err != nil {
		t.Fatalf("publish failed: %v", err)
	}
	if jobID == "" {
		t.Fatal("publish returned an empty job id; the caller has nothing to follow")
	}

	n, err := rdb.LLen(ctx, queue.AdminTriggerQueueKey).Result()
	if err != nil || n != 1 {
		t.Fatalf("queue depth = %d (err %v), want 1 on %s", n, err, queue.AdminTriggerQueueKey)
	}

	raw, err := rdb.LIndex(ctx, queue.AdminTriggerQueueKey, 0).Result()
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	var got adminTrigger
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("payload is not readable: %v (%s)", err, raw)
	}
	if got.JobID != jobID {
		t.Errorf("payload job_id = %q, want the returned %q", got.JobID, jobID)
	}
	if got.Kind != handler.AdminTriggerKindDailyCatchup {
		t.Errorf("kind = %q", got.Kind)
	}
	if intParam(got.Params, "lookback_days", -1) != 5 {
		t.Errorf("lookback_days did not survive the hop: %v", got.Params)
	}
	if got.EnqueuedAt.IsZero() {
		t.Error("enqueued_at is zero")
	}
}

// The load-bearing property of publishing: with NO consumer running the
// request still returns. LPUSH does not wait for a reader, which is what lets
// an operator trigger a job on a deployment whose scheduler role is down (or
// absent) instead of hanging until the 15s WriteTimeout.
func TestPublishAdminTrigger_DoesNotBlockWithoutAConsumer(t *testing.T) {
	rdb := testRedis(t)

	start := time.Now()
	for i := 0; i < 5; i++ {
		if _, err := publishAdminTrigger(context.Background(), rdb,
			handler.AdminTriggerKindDailySummary, map[string]any{"hour": i}); err != nil {
			t.Fatalf("publish %d failed with no consumer running: %v", i, err)
		}
	}
	if elapsed := time.Since(start); elapsed > adminTriggerBlockTimeout {
		t.Fatalf("publishing 5 triggers with no consumer took %v (> %v); publishing "+
			"must not wait on a consumer", elapsed, adminTriggerBlockTimeout)
	}

	if n, _ := rdb.LLen(context.Background(), queue.AdminTriggerQueueKey).Result(); n != 5 {
		t.Errorf("queue depth = %d, want 5 held for a consumer that is not running", n)
	}
}

// Nobody consuming must not mean unbounded growth — and must not mean a silent
// drop either. At the cap the publish is REFUSED: the operator is told at the
// time instead of being told 202 and having the trigger discarded.
func TestPublishAdminTrigger_RefusesAtTheCapInsteadOfDropping(t *testing.T) {
	rdb := testRedis(t)
	ctx := context.Background()

	for i := 0; i < queue.AdminTriggerQueueMaxDepth; i++ {
		if _, err := publishAdminTrigger(ctx, rdb, handler.AdminTriggerKindDailySummary,
			map[string]any{"hour": i % 24}); err != nil {
			t.Fatalf("publish %d below the cap: %v", i, err)
		}
	}

	// One past the cap.
	id, err := publishAdminTrigger(ctx, rdb, handler.AdminTriggerKindDailySummary, nil)
	if err == nil {
		t.Fatalf("publish at the cap returned job id %q and no error; it must refuse "+
			"rather than silently make room", id)
	}
	if !errors.Is(err, handler.ErrAdminTriggerQueueFull) {
		t.Fatalf("publish at the cap returned %v, want ErrAdminTriggerQueueFull so "+
			"the handler can answer 503 rather than 502", err)
	}
	if id != "" {
		t.Errorf("a refused publish returned job id %q; there is no job to follow", id)
	}

	n, _ := rdb.LLen(ctx, queue.AdminTriggerQueueKey).Result()
	if n != int64(queue.AdminTriggerQueueMaxDepth) {
		t.Fatalf("queue depth = %d, want it held at %d", n, queue.AdminTriggerQueueMaxDepth)
	}
}

// The other half, asserted on its own so it is not shadowed by the refusal
// check above: whatever an over-cap publish does, it must not discard the entry
// at the TAIL — the one the consumer will BRPOP next.
//
// LPUSH prepends and the consumer pops the tail, so the old `LTRIM 0 max-1`
// dropped precisely the trigger about to execute, after answering 202 with a
// job id. This test ignores the publish results on purpose: it is about what
// happens to the queue, not about what the caller was told.
func TestPublishAdminTrigger_NeverDiscardsTheNextTriggerToRun(t *testing.T) {
	rdb := testRedis(t)
	ctx := context.Background()

	firstJobID, err := publishAdminTrigger(ctx, rdb, handler.AdminTriggerKindDailyCatchup,
		map[string]any{"lookback_days": 9})
	if err != nil {
		t.Fatalf("first publish: %v", err)
	}
	for i := 1; i < queue.AdminTriggerQueueMaxDepth+5; i++ {
		_, _ = publishAdminTrigger(ctx, rdb, handler.AdminTriggerKindDailySummary,
			map[string]any{"hour": i % 24})
	}

	oldest, err := rdb.LIndex(ctx, queue.AdminTriggerQueueKey, -1).Result()
	if err != nil {
		t.Fatalf("read the tail: %v", err)
	}
	var tail adminTrigger
	if err := json.Unmarshal([]byte(oldest), &tail); err != nil {
		t.Fatalf("tail is not readable: %v", err)
	}
	if tail.JobID != firstJobID {
		t.Fatalf("the entry at the tail is %q (kind %q), want the first published %q; "+
			"an over-cap publish discarded the trigger that was about to run",
			tail.JobID, tail.Kind, firstJobID)
	}
	if n, _ := rdb.LLen(ctx, queue.AdminTriggerQueueKey).Result(); n != int64(queue.AdminTriggerQueueMaxDepth) {
		t.Errorf("queue depth = %d, want %d", n, queue.AdminTriggerQueueMaxDepth)
	}
}

// --- the consumer -----------------------------------------------------------

type fakeSummaryRunner struct {
	hours  []int
	forces []bool
}

func (f *fakeSummaryRunner) RunForHour(_ context.Context, hour int, force bool) int {
	f.hours = append(f.hours, hour)
	f.forces = append(f.forces, force)
	return 7
}

type fakeCatchupRunner struct{ lookbacks []int }

func (f *fakeCatchupRunner) RunOnce(_ context.Context, lookbackDays int) int {
	f.lookbacks = append(f.lookbacks, lookbackDays)
	return 3
}

// The scheduler role's consumer runs the scheduler the trigger NAMES, with the
// parameter it carried — end to end over Redis, publisher to runner.
func TestAdminTriggerConsumer_RunsTheNamedScheduler(t *testing.T) {
	rdb := testRedis(t)
	ctx := context.Background()

	summary := &fakeSummaryRunner{}
	catchup := &fakeCatchupRunner{}
	c := newAdminTriggerConsumer(rdb).WithDailySummary(summary).WithDailyCatchup(catchup)

	if _, err := publishAdminTrigger(ctx, rdb, handler.AdminTriggerKindDailySummary,
		map[string]any{"hour": 8}); err != nil {
		t.Fatalf("publish summary: %v", err)
	}
	if _, err := publishAdminTrigger(ctx, rdb, handler.AdminTriggerKindDailyCatchup,
		map[string]any{"lookback_days": 5}); err != nil {
		t.Fatalf("publish catchup: %v", err)
	}

	// Two triggers, drained in FIFO order (LPUSH + BRPOP).
	c.drainOnce(ctx)
	c.drainOnce(ctx)

	if len(summary.hours) != 1 || summary.hours[0] != 8 {
		t.Errorf("notification scheduler ran for hours %v, want exactly [8]", summary.hours)
	}
	if len(catchup.lookbacks) != 1 || catchup.lookbacks[0] != 5 {
		t.Errorf("catchup scheduler ran with lookbacks %v, want exactly [5]", catchup.lookbacks)
	}
}

// force must survive the Redis hop and reach RunForHour — this is what lets
// the admin ?force=true endpoint actually bypass the sent_notifications
// claim in the scheduler role's process, not just in the API role that
// published it.
func TestAdminTriggerConsumer_PassesForceThrough(t *testing.T) {
	rdb := testRedis(t)
	ctx := context.Background()

	summary := &fakeSummaryRunner{}
	c := newAdminTriggerConsumer(rdb).WithDailySummary(summary)

	if _, err := publishAdminTrigger(ctx, rdb, handler.AdminTriggerKindDailySummary,
		map[string]any{"hour": 9, "force": true}); err != nil {
		t.Fatalf("publish: %v", err)
	}
	c.drainOnce(ctx)

	if len(summary.forces) != 1 || !summary.forces[0] {
		t.Errorf("RunForHour's force = %v, want [true]", summary.forces)
	}
}

// Omitted force must default to false — an ordinary scheduled trigger must
// never accidentally bypass the dedupe claim.
func TestAdminTriggerConsumer_ForceDefaultsFalse(t *testing.T) {
	rdb := testRedis(t)
	ctx := context.Background()

	summary := &fakeSummaryRunner{}
	c := newAdminTriggerConsumer(rdb).WithDailySummary(summary)

	if _, err := publishAdminTrigger(ctx, rdb, handler.AdminTriggerKindDailySummary,
		map[string]any{"hour": 9}); err != nil {
		t.Fatalf("publish: %v", err)
	}
	c.drainOnce(ctx)

	if len(summary.forces) != 1 || summary.forces[0] {
		t.Errorf("RunForHour's force = %v, want [false]", summary.forces)
	}
}

// A kind neither side understands is dropped and logged, never routed to the
// wrong scheduler.
func TestAdminTriggerConsumer_UnknownKindRunsNothing(t *testing.T) {
	rdb := testRedis(t)
	ctx := context.Background()

	summary := &fakeSummaryRunner{}
	catchup := &fakeCatchupRunner{}
	c := newAdminTriggerConsumer(rdb).WithDailySummary(summary).WithDailyCatchup(catchup)

	if _, err := publishAdminTrigger(ctx, rdb, "rebuild_the_universe", nil); err != nil {
		t.Fatalf("publish: %v", err)
	}
	c.drainOnce(ctx)

	if len(summary.hours) != 0 || len(catchup.lookbacks) != 0 {
		t.Errorf("an unknown kind ran a scheduler: summary=%v catchup=%v",
			summary.hours, catchup.lookbacks)
	}
}

// A trigger whose runner is absent in this process is dropped, not panicked
// on. Reachable in production: the scheduler role boots without a database, so
// dailyCatchupScheduler is nil while the consumer still runs.
func TestAdminTriggerConsumer_MissingRunnerDoesNotPanic(t *testing.T) {
	rdb := testRedis(t)
	ctx := context.Background()

	c := newAdminTriggerConsumer(rdb) // no runners wired
	if _, err := publishAdminTrigger(ctx, rdb, handler.AdminTriggerKindDailyCatchup, nil); err != nil {
		t.Fatalf("publish: %v", err)
	}
	c.drainOnce(ctx)
}

// An empty queue times out and returns rather than erroring or spinning.
func TestAdminTriggerConsumer_IdleQueueReturns(t *testing.T) {
	rdb := testRedis(t)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	c := newAdminTriggerConsumer(rdb)
	done := make(chan struct{})
	go func() {
		c.drainOnce(ctx)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(adminTriggerBlockTimeout + time.Second):
		t.Fatal("drainOnce did not return on an idle queue")
	}
}

// Defaults applied by the consumer must match the handler's, so "unspecified"
// cannot mean two different things on the two sides of the queue.
func TestIntParam(t *testing.T) {
	cases := []struct {
		name   string
		params map[string]any
		want   int
	}{
		{"missing", nil, 42},
		{"json float", map[string]any{"k": float64(5)}, 5},
		{"native int", map[string]any{"k": 5}, 5},
		{"json.Number", map[string]any{"k": json.Number("5")}, 5},
		{"unusable", map[string]any{"k": "five"}, 42},
	}
	for _, tc := range cases {
		if got := intParam(tc.params, "k", 42); got != tc.want {
			t.Errorf("%s: intParam = %d, want %d", tc.name, got, tc.want)
		}
	}
}
