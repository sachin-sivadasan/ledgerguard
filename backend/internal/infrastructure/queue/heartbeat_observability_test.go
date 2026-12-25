package queue

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// A lost lock and a failed heartbeat used to vanish into a bare `_ = ...`.
// That left a worker beating a heart nobody could reclaim: once the lock
// moved to another holder, or Redis stopped answering, there was no signal
// anywhere that the job's safety net had come apart.

// TestLockExtensionFailureIsObserved: the lock is held by SOMEONE ELSE, so
// ExtendLockIfOwner correctly returns (false, nil) — the script ran fine and
// told us plainly we are no longer the owner. The heartbeat loop must report
// that loss rather than silently keep beating on a dead claim.
func TestLockExtensionFailureIsObserved(t *testing.T) {
	_, client := setupMiniredis(t)

	repo := newWorkerMockRepo()
	lm := NewLockManager(client)
	// Park the heartbeat ticker (1h) so only the lock-extension tick (fast)
	// can fire during this test.
	lm.SetIntervalsForTest(time.Hour, 20*time.Millisecond)
	pt := NewProgressTracker(client, repo, 0, 0)
	registry := NewProcessorRegistry()
	wp := NewWorkerPool("test", RegularQueueKey, 1, client, repo, lm, pt, registry)

	jobID := uuid.New()
	appID := uuid.New()
	syncType := "transaction_sync"

	// Seed the lock as held by another worker, so "self-worker"'s
	// ExtendLockIfOwner call is a clean ownership mismatch.
	if locked, err := lm.AcquireLock(context.Background(), appID, syncType, "other-worker"); err != nil || !locked {
		t.Fatalf("failed to seed lock held by another worker: locked=%v err=%v", locked, err)
	}

	lost := make(chan uuid.UUID, 4)
	wp.SetLockLostHookForTest(func(id uuid.UUID) { lost <- id })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go wp.heartbeatLoop(ctx, jobID, appID, syncType, "self-worker")

	select {
	case got := <-lost:
		if got != jobID {
			t.Fatalf("lock-lost hook fired with job %s, want %s", got, jobID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the lock-lost hook to fire")
	}
	cancel() // stop the loop promptly so it doesn't keep firing after we assert
}

// TestHeartbeatErrorIsLogged: miniredis closed mid-flight makes the loop's
// very first (synchronous) heartbeat write fail. That failure must surface
// as an Error-level log entry carrying the job id, not be discarded.
func TestHeartbeatErrorIsLogged(t *testing.T) {
	mr, client := setupMiniredis(t)

	repo := newWorkerMockRepo()
	lm := NewLockManager(client)
	// Keep both tickers parked at 1h — we only want the loop's initial,
	// synchronous beat() call (which runs before the ticker select loop) to
	// fire during this test.
	lm.SetIntervalsForTest(time.Hour, time.Hour)
	pt := NewProgressTracker(client, repo, 0, 0)
	registry := NewProcessorRegistry()
	wp := NewWorkerPool("test", RegularQueueKey, 1, client, repo, lm, pt, registry)

	core, logs := observer.New(zap.ErrorLevel)
	ctx := logging.ContextWithLogger(context.Background(), zap.New(core))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobID := uuid.New()
	appID := uuid.New()

	// Close the backing Redis mid-flight: the lock manager's connection
	// outlives the server, so the very next command returns an error.
	mr.Close()

	done := make(chan struct{})
	go func() {
		wp.heartbeatLoop(ctx, jobID, appID, "transaction_sync", "self-worker")
		close(done)
	}()

	// The initial beat() runs synchronously at the top of heartbeatLoop,
	// before either ticker (both parked at 1h) can fire. Give it time to run
	// and log, then stop the loop.
	time.Sleep(100 * time.Millisecond)
	cancel()
	<-done

	entries := logs.FilterLevelExact(zap.ErrorLevel).FilterMessageSnippet("heartbeat")
	if entries.Len() != 1 {
		t.Fatalf("got %d error log entries containing %q, want 1: %+v", entries.Len(), "heartbeat", logs.All())
	}
	fields := entries.All()[0].ContextMap()
	if fields["job_id"] != jobID.String() {
		t.Errorf("job_id = %v, want %v", fields["job_id"], jobID.String())
	}
	if fields["app_id"] != appID.String() {
		t.Errorf("app_id = %v, want %v", fields["app_id"], appID.String())
	}
	if fields["worker_id"] != "self-worker" {
		t.Errorf("worker_id = %v, want %v", fields["worker_id"], "self-worker")
	}
}
