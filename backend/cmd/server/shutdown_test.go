package main

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// slowDrainer simulates a worker pool whose Stop() blocks on an unbounded
// wg.Wait() for longer than any reasonable flush budget — exactly
// WorkerPool.Stop's shape (worker.go).
type slowDrainer struct {
	drainFor time.Duration
	stopped  chan struct{}
}

func newSlowDrainer(drainFor time.Duration) *slowDrainer {
	return &slowDrainer{drainFor: drainFor, stopped: make(chan struct{})}
}

func (d *slowDrainer) Stop() {
	time.Sleep(d.drainFor)
	close(d.stopped)
}

// fakeAuditFlusher simulates AuditService.Flush: it reports back how long it
// was asked to wait, and whether its own ctx had already expired.
type fakeAuditFlusher struct {
	flushFor time.Duration
	mu       sync.Mutex
	called   bool
	gotCtx   context.Context
}

func (f *fakeAuditFlusher) Flush(ctx context.Context) error {
	f.mu.Lock()
	f.called = true
	f.gotCtx = ctx
	f.mu.Unlock()

	select {
	case <-time.After(f.flushFor):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// TestAuditFlushCompletesWhenWorkersAreStillDraining pins the ordering this
// task fixes: the audit flush must not sit behind the unbounded
// worker-pool/scheduler drains. A pool that takes far longer than the flush
// budget must not prevent — or even delay — the flush from completing.
func TestAuditFlushCompletesWhenWorkersAreStillDraining(t *testing.T) {
	flush := &fakeAuditFlusher{flushFor: 50 * time.Millisecond}
	pool := newSlowDrainer(2 * time.Second) // far longer than the flush budget

	var flushErr error
	var flushWaited time.Duration
	var flushFinishedAt time.Duration // wall-clock offset from start, NOT the flush's own internal duration
	flushDone := make(chan struct{})

	start := time.Now()
	err := shutdownSequence(context.Background(), shutdownPlan{
		ShutdownTimeout: 5 * time.Second,
		StopServer:      func(context.Context) error { return nil },
		Flush:           flush,
		FlushTimeout:    500 * time.Millisecond, // far shorter than pool.drainFor
		OnFlushResult: func(waited time.Duration, e error) {
			flushWaited = waited
			flushErr = e
			flushFinishedAt = time.Since(start)
			close(flushDone)
		},
		Drains: []drainer{pool},
	})
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("shutdownSequence returned an error: %v", err)
	}

	select {
	case <-flushDone:
	case <-time.After(3 * time.Second):
		t.Fatal("audit flush callback never ran")
	}

	if flushErr != nil {
		t.Errorf("expected the flush to succeed, got: %v", flushErr)
	}
	if flushWaited >= pool.drainFor {
		t.Errorf("flush's own internal wait was %v — as long as the pool's drain (%v)", flushWaited, pool.drainFor)
	}

	// The real regression: flushing AFTER the drain means flushFinishedAt is
	// pinned to pool.drainFor regardless of how fast the flush itself is.
	// Catching that requires comparing wall-clock completion time, not the
	// flush's own reported duration (flushWaited) — a flush measured from
	// after the drain already finished still reports a short duration.
	if flushFinishedAt >= pool.drainFor {
		t.Errorf("audit flush did not complete until %v after the drain's %v had elapsed — starved by the drain", flushFinishedAt, pool.drainFor)
	}

	// The whole sequence necessarily waits for the pool's drain too (it runs
	// last), but the FLUSH itself must have finished long before that, not
	// merely by the time shutdownSequence as a whole returns.
	if elapsed < pool.drainFor {
		t.Fatalf("sequence returned before the drain finished — drains did not run: %v < %v", elapsed, pool.drainFor)
	}

	select {
	case <-pool.stopped:
	default:
		t.Error("expected the pool's Stop() to have been called by shutdownSequence")
	}
}

// TestShutdownSequence_FlushBudgetBoundsTheWait proves the flush does not
// wait past its own budget even when the underlying flush never finishes —
// the regression this guards is a flush with no deadline of its own, not
// just one that runs too late.
func TestShutdownSequence_FlushBudgetBoundsTheWait(t *testing.T) {
	flush := &fakeAuditFlusher{flushFor: 10 * time.Second} // never finishes in time
	flushBudget := 100 * time.Millisecond

	var flushErr error
	flushDone := make(chan struct{})

	start := time.Now()
	err := shutdownSequence(context.Background(), shutdownPlan{
		ShutdownTimeout: 5 * time.Second,
		StopServer:      func(context.Context) error { return nil },
		Flush:           flush,
		FlushTimeout:    flushBudget,
		OnFlushResult: func(waited time.Duration, e error) {
			flushErr = e
			close(flushDone)
		},
	})
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("shutdownSequence returned an error: %v", err)
	}

	<-flushDone

	if !errors.Is(flushErr, context.DeadlineExceeded) {
		t.Errorf("expected flush to be abandoned at its budget, got: %v", flushErr)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("shutdownSequence took %v — did not respect the flush budget", elapsed)
	}
}

// TestShutdownSequence_FlushesEvenWhenStopServerFails guards against the
// opposite defect this task exists to fix: server.Shutdown most commonly
// errors when ITS OWN deadline expires — i.e. on a busy box, the very
// condition that starved the audit flush before this task. A stopServer
// error must not skip the flush or the drains; it must still be returned to
// the caller once the rest of the sequence has run.
func TestShutdownSequence_FlushesEvenWhenStopServerFails(t *testing.T) {
	wantErr := errors.New("boom")
	flush := &fakeAuditFlusher{flushFor: 0}
	pool := newSlowDrainer(0)

	var flushErr error
	flushRan := false

	err := shutdownSequence(context.Background(), shutdownPlan{
		ShutdownTimeout: time.Second,
		StopServer:      func(context.Context) error { return wantErr },
		Flush:           flush,
		FlushTimeout:    time.Second,
		OnFlushResult: func(_ time.Duration, e error) {
			flushRan = true
			flushErr = e
		},
		Drains: []drainer{pool},
	})

	if !errors.Is(err, wantErr) {
		t.Fatalf("expected the stopServer error (%v) to still be returned, got %v", wantErr, err)
	}

	flush.mu.Lock()
	called := flush.called
	flush.mu.Unlock()
	if !called {
		t.Error("flush must still run when the server fails to stop")
	}
	if !flushRan {
		t.Error("onFlushResult must still fire when the server fails to stop")
	}
	if flushErr != nil {
		t.Errorf("expected the flush itself to succeed, got: %v", flushErr)
	}

	select {
	case <-pool.stopped:
	default:
		t.Error("drains must still run when the server fails to stop")
	}
}

// TestShutdownSequence_NilFlusherSkipsFlush confirms a nil audit flusher
// (no audit service wired) is a no-op, not a nil-pointer panic.
func TestShutdownSequence_NilFlusherSkipsFlush(t *testing.T) {
	pool := newSlowDrainer(0)
	callbackRan := false

	err := shutdownSequence(context.Background(), shutdownPlan{
		ShutdownTimeout: time.Second,
		StopServer:      func(context.Context) error { return nil },
		Flush:           nil,
		FlushTimeout:    time.Second,
		OnFlushResult:   func(time.Duration, error) { callbackRan = true },
		Drains:          []drainer{pool},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if callbackRan {
		t.Error("onFlushResult must not run when there is no flusher")
	}
	select {
	case <-pool.stopped:
	default:
		t.Error("drains should still run when there is no audit flusher")
	}
}
