package main

import (
	"context"
	"time"
)

// drainer is the minimal interface shared by the queue worker pools and the
// long-running schedulers stopped at the end of the shutdown sequence: each
// Stop() blocks until whatever it owns has drained, with no timeout of its
// own. WorkerPool.Stop (worker.go) is the sharpest example — it does an
// unbounded wg.Wait() that can take arbitrarily long on a busy box.
type drainer interface {
	Stop()
}

// drainerFunc adapts a plain func() to drainer, so callers can wrap a
// Stop method together with its own logging without defining a named type
// per subsystem.
type drainerFunc func()

func (f drainerFunc) Stop() { f() }

// auditFlusher is the minimal interface AuditService.Flush is used through
// here, so the sequencing below is testable without a real AuditService.
type auditFlusher interface {
	Flush(ctx context.Context) error
}

// shutdownSequence runs the ordered part of shutdown this task exists to
// fix: stop accepting new work, flush the audit log against its own bounded
// budget, and only THEN run the unbounded drains.
//
// This order is load-bearing. The audit flush used to run AFTER the
// unbounded drains (worker pools, schedulers) with only a 10s budget against
// Docker's default 10s SIGKILL grace period — so on a busy box the flush
// never got to run at all, and the "rows were lost" log line meant to catch
// that was itself never emitted. Flushing before the drains means a
// slow-draining pool can no longer starve it. Losing audit writes is lost
// evidence, not a tidiness problem.
//
// flush may be nil (no audit service wired) — the flush step is then
// skipped entirely. onFlushResult, if set, is called with the flush's
// outcome so the caller can log it; it runs even when flush is nil only if
// flush is non-nil (no event to report otherwise).
func shutdownSequence(
	ctx context.Context,
	shutdownTimeout time.Duration,
	stopServer func(context.Context) error,
	flush auditFlusher,
	flushTimeout time.Duration,
	onFlushResult func(waited time.Duration, err error),
	drains []drainer,
) error {
	shutdownCtx, cancel := context.WithTimeout(ctx, shutdownTimeout)
	defer cancel()

	if err := stopServer(shutdownCtx); err != nil {
		return err
	}

	if flush != nil {
		flushCtx, flushCancel := context.WithTimeout(ctx, flushTimeout)
		start := time.Now()
		err := flush.Flush(flushCtx)
		if onFlushResult != nil {
			onFlushResult(time.Since(start), err)
		}
		flushCancel()
	}

	for _, d := range drains {
		if d != nil {
			d.Stop()
		}
	}
	return nil
}
