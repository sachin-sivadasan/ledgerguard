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
// A stopServer error does NOT short-circuit the rest of the sequence. It is
// captured and returned at the end instead. server.Shutdown most commonly
// errors when ITS OWN deadline expires — i.e. connections are slow to close,
// i.e. exactly the busy-box condition this task exists to fix for. Skipping
// the flush on that path would reopen the same starvation this task closes
// everywhere else: a slow HTTP shutdown is a reason the flush is MORE
// urgent, not a reason to abandon it, because a connection still open when
// Shutdown gave up may have produced audit rows that are now the only
// record of it.
// shutdownPlan is shutdownSequence's parameter list as named fields.
//
// It used to take two positional time.Durations — shutdownTimeout and
// flushTimeout, 30s and 20s at the call site. Swapping them compiles and
// recreates the very overrun this function exists to prevent: a 20s server
// shutdown and a 30s flush budget against Docker's SIGKILL grace period
// means the flush is killed mid-write, which is lost evidence. Keyed
// literals cannot be transposed.
type shutdownPlan struct {
	// ShutdownTimeout bounds StopServer.
	ShutdownTimeout time.Duration
	// StopServer stops accepting new work (http.Server.Shutdown).
	StopServer func(context.Context) error
	// Flush may be nil (no audit service wired) — the flush step is then
	// skipped entirely, and OnFlushResult does not fire (no event to
	// report).
	Flush auditFlusher
	// FlushTimeout is the audit flush's own budget. It must exceed
	// auditWriteTimeout (15s, audit_service.go): a budget shorter than the
	// timeout it is meant to outlast could expire before a single
	// slow-but-legitimate write ever gets the chance to finish.
	FlushTimeout time.Duration
	// OnFlushResult, if set, receives the flush's outcome so the caller can
	// log it.
	OnFlushResult func(waited time.Duration, err error)
	// Drains are the unbounded Stop()s, run last.
	Drains []drainer
}

func shutdownSequence(ctx context.Context, plan shutdownPlan) error {
	shutdownCtx, cancel := context.WithTimeout(ctx, plan.ShutdownTimeout)
	defer cancel()

	stopErr := plan.StopServer(shutdownCtx)

	if plan.Flush != nil {
		flushCtx, flushCancel := context.WithTimeout(ctx, plan.FlushTimeout)
		start := time.Now()
		err := plan.Flush.Flush(flushCtx)
		if plan.OnFlushResult != nil {
			plan.OnFlushResult(time.Since(start), err)
		}
		flushCancel()
	}

	for _, d := range plan.Drains {
		if d != nil {
			d.Stop()
		}
	}
	return stopErr
}
