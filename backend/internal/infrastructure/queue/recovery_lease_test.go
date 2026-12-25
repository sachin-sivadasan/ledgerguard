package queue

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

// TestReleaseSweepLeaseOnlyReleasesForTheOwningHolder pins AcquireSweepLease/
// ReleaseSweepLease's compare-and-delete semantics directly, the same way
// TestReleaseLockIfOwner pins ReleaseLockIfOwner: a holder that does not own
// the lease must not be able to release it out from under the real owner,
// and the real owner's release must actually clear the key so the next
// sweep can acquire it.
func TestReleaseSweepLeaseOnlyReleasesForTheOwningHolder(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	acquired, err := lm.AcquireSweepLease(ctx, "startup", "owner-1", 5*time.Minute)
	if err != nil || !acquired {
		t.Fatalf("expected to acquire lease, got acquired=%v err=%v", acquired, err)
	}

	// A non-owner's release must be a no-op: the lease stays held.
	if err := lm.ReleaseSweepLease(ctx, "startup", "owner-2"); err != nil {
		t.Fatalf("ReleaseSweepLease (non-owner) failed: %v", err)
	}
	if again, err := lm.AcquireSweepLease(ctx, "startup", "owner-2", 5*time.Minute); err != nil || again {
		t.Fatalf("lease was released by a non-owner: acquired=%v err=%v", again, err)
	}

	// The real owner's release must clear it.
	if err := lm.ReleaseSweepLease(ctx, "startup", "owner-1"); err != nil {
		t.Fatalf("ReleaseSweepLease (owner) failed: %v", err)
	}
	if acquired, err := lm.AcquireSweepLease(ctx, "startup", "owner-2", 5*time.Minute); err != nil || !acquired {
		t.Fatalf("lease was not released by its owner: acquired=%v err=%v", acquired, err)
	}
}

// countingRepo wraps extendedMockRepo and counts calls to FindByStatus for
// SyncJobStatusProcessing — the first repository call every sweep entry
// point makes once past the lease gate — so a test can tell whether a given
// sweep actually RAN, as opposed to being skipped because another instance
// already held the lease.
type countingRepo struct {
	*extendedMockRepo
	sweeps *int32
}

func (c *countingRepo) FindByStatus(ctx context.Context, status entity.SyncJobStatus) ([]*entity.SyncJob, error) {
	if status == entity.SyncJobStatusProcessing {
		atomic.AddInt32(c.sweeps, 1)
	}
	return c.extendedMockRepo.FindByStatus(ctx, status)
}

// pendingCountingRepo is countingRepo's counterpart for recoverOrphanedPending,
// whose first repository call past its own lease gate is FindByStatus(Pending)
// rather than FindByStatus(Processing).
type pendingCountingRepo struct {
	*extendedMockRepo
	sweeps *int32
}

func (c *pendingCountingRepo) FindByStatus(ctx context.Context, status entity.SyncJobStatus) ([]*entity.SyncJob, error) {
	if status == entity.SyncJobStatusPending {
		atomic.AddInt32(c.sweeps, 1)
	}
	return c.extendedMockRepo.FindByStatus(ctx, status)
}

// TestOnlyOnePeriodicSweepRunsAtATime is TestOnlyOneSweepRunsAtATime's
// counterpart for the periodic sweep entry point (recoverStuckJobs). It shares
// the single sweepLeaseName lease with every other sweep entry point (see the
// comment on that constant) — there is no separate periodicSweepLease.
// Catches a call-site mutation that reverts recoverStuckJobs to call
// recoverStuckJobsImpl directly, bypassing withSweepLease.
func TestOnlyOnePeriodicSweepRunsAtATime(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	var sweeps int32
	repo1 := &countingRepo{extendedMockRepo: newExtendedMockRepo(), sweeps: &sweeps}
	repo2 := &countingRepo{extendedMockRepo: newExtendedMockRepo(), sweeps: &sweeps}

	rs1 := NewRecoveryService(repo1, client, lm, 10*time.Minute)
	rs2 := NewRecoveryService(repo2, client, lm, 10*time.Minute)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); rs1.recoverStuckJobs(ctx) }()
	go func() { defer wg.Done(); rs2.recoverStuckJobs(ctx) }()
	wg.Wait()

	if got := atomic.LoadInt32(&sweeps); got != 1 {
		t.Fatalf("both instances ran the periodic sweep: got %d runs, want exactly 1", got)
	}
}

// TestOnlyOneOrphanedPendingSweepRunsAtATime is the same shape again for
// recoverOrphanedPending, which also shares sweepLeaseName rather than a
// lease of its own. Catches a call-site mutation that reverts
// recoverOrphanedPending to skip withSweepLease.
func TestOnlyOneOrphanedPendingSweepRunsAtATime(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	var sweeps int32
	repo1 := &pendingCountingRepo{extendedMockRepo: newExtendedMockRepo(), sweeps: &sweeps}
	repo2 := &pendingCountingRepo{extendedMockRepo: newExtendedMockRepo(), sweeps: &sweeps}

	rs1 := NewRecoveryService(repo1, client, lm, 10*time.Minute)
	rs2 := NewRecoveryService(repo2, client, lm, 10*time.Minute)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); rs1.recoverOrphanedPending(ctx) }()
	go func() { defer wg.Done(); rs2.recoverOrphanedPending(ctx) }()
	wg.Wait()

	if got := atomic.LoadInt32(&sweeps); got != 1 {
		t.Fatalf("both instances ran the orphaned-pending sweep: got %d runs, want exactly 1", got)
	}
}

// TestOnlyOneSweepRunsAtATime models two containers booting against the same
// Redis and both calling RecoverOnStartup concurrently. Exactly one may
// actually perform the sweep; the other must find the lease held and return
// without doing the work (and without logging it as an error — not checked
// here, but see the brief: not acquiring is the normal case).
func TestOnlyOneSweepRunsAtATime(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	var sweeps int32
	repo1 := &countingRepo{extendedMockRepo: newExtendedMockRepo(), sweeps: &sweeps}
	repo2 := &countingRepo{extendedMockRepo: newExtendedMockRepo(), sweeps: &sweeps}

	rs1 := NewRecoveryService(repo1, client, lm, 10*time.Minute)
	rs2 := NewRecoveryService(repo2, client, lm, 10*time.Minute)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); rs1.RecoverOnStartup(ctx) }()
	go func() { defer wg.Done(); rs2.RecoverOnStartup(ctx) }()
	wg.Wait()

	if got := atomic.LoadInt32(&sweeps); got != 1 {
		t.Fatalf("both containers ran the startup sweep: got %d runs, want exactly 1", got)
	}
}

// TestSweepLeaseIsReleasedSoTheNextSweepCanRun proves a finished sweep
// releases its lease rather than holding it for its full TTL — otherwise a
// sweeper that finishes quickly would still block the next scheduled sweep
// (the 10-minute periodic one, or a second startup call) for up to
// sweepLeaseTTL.
func TestSweepLeaseIsReleasedSoTheNextSweepCanRun(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	var sweeps int32
	repo := &countingRepo{extendedMockRepo: newExtendedMockRepo(), sweeps: &sweeps}
	rs := NewRecoveryService(repo, client, lm, 10*time.Minute)

	rs.RecoverOnStartup(ctx)
	rs.RecoverOnStartup(ctx)

	if got := atomic.LoadInt32(&sweeps); got != 2 {
		t.Fatalf("second sweep did not run after the first released its lease: got %d runs, want 2", got)
	}
}

// TestPendingRecoveryDoesNotDoubleEnqueueAnAlreadyQueuedJob: a pending row
// whose Redis queue item survived a restart (Redis is RDB-persisted) must
// not be re-enqueued a second time by RecoverOnStartup's pending-jobs pass —
// the same reasoning recoverOrphanedPending already applies via
// queuedJobIDs.
func TestPendingRecoveryDoesNotDoubleEnqueueAnAlreadyQueuedJob(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)
	repo := newExtendedMockRepo()

	job := &entity.SyncJob{
		ID:        uuid.New(),
		AppID:     uuid.New(),
		JobType:   "transaction_sync",
		Status:    entity.SyncJobStatusPending,
		CreatedAt: time.Now().UTC(),
	}
	repo.jobs[job.ID] = job

	// Its queue item is already there, as it would be if Redis's RDB file
	// restored it across a restart.
	if err := Enqueue(ctx, client, &SyncJobPayload{
		JobID:   job.ID,
		AppID:   job.AppID,
		JobType: job.JobType,
	}); err != nil {
		t.Fatalf("seed enqueue: %v", err)
	}

	rs := NewRecoveryService(repo, client, lm, 10*time.Minute)
	rs.RecoverOnStartup(ctx)

	reg, err := client.LLen(ctx, RegularQueueKey).Result()
	if err != nil {
		t.Fatalf("LLen: %v", err)
	}
	if reg != 1 {
		t.Fatalf("regular queue holds %d items for job %s, want 1 — it was double-enqueued", reg, job.ID)
	}
}

// TestOnlyOneSweepRunsAtATimeAcrossStartupAndPeriodic is Review round 1's
// Important 1: three independent lease names meant the startup sweep and
// the periodic sweep did not exclude each other, so container B's
// RecoverOnStartup could run concurrently with container A's ticker-driven
// recoverStuckJobs — both passes re-enqueue the same `pending` rows off a
// `queuedJobIDs` snapshot taken before either enqueues, reintroducing the
// exact double-enqueue Step 6 exists to prevent. The fix collapsed every
// sweep onto one shared lease name; this test races a startup sweep against
// a periodic sweep directly (not two of the same kind) and requires exactly
// one to run.
func TestOnlyOneSweepRunsAtATimeAcrossStartupAndPeriodic(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	var sweeps int32
	repo1 := &countingRepo{extendedMockRepo: newExtendedMockRepo(), sweeps: &sweeps}
	repo2 := &countingRepo{extendedMockRepo: newExtendedMockRepo(), sweeps: &sweeps}

	rs1 := NewRecoveryService(repo1, client, lm, 10*time.Minute) // startup
	rs2 := NewRecoveryService(repo2, client, lm, 10*time.Minute) // periodic

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); rs1.RecoverOnStartup(ctx) }()
	go func() { defer wg.Done(); rs2.recoverStuckJobs(ctx) }()
	wg.Wait()

	if got := atomic.LoadInt32(&sweeps); got != 1 {
		t.Fatalf("a startup sweep and a periodic sweep both ran: got %d runs, want exactly 1", got)
	}
}

// observerLogger returns a *zap.Logger backed by an observer.ObservedLogs so
// a test can assert on what a sweep actually logged, and a context carrying
// that logger (the same seam heartbeatLoop and withSweepLease use via
// logging.ContextWithLogger/FromContext).
func observerLogger() (*zap.Logger, *observer.ObservedLogs) {
	core, logs := observer.New(zapcore.InfoLevel)
	return zap.New(core), logs
}

// TestSweepLeaseDeclineLogsAtInfoNotError pins Review round 1's Minor 5 for
// the decline path: a lease held by another instance is the NORMAL outcome
// for every instance but one, so withSweepLease must log it at Info. Without
// this test, flipping that log call to Error passes the rest of the suite
// unnoticed.
func TestSweepLeaseDeclineLogsAtInfoNotError(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)
	repo := newExtendedMockRepo()
	rs := NewRecoveryService(repo, client, lm, 10*time.Minute)

	// Hold the shared sweep lease out from under rs, as a different
	// instance would.
	acquired, err := lm.AcquireSweepLease(ctx, sweepLeaseName, "other-instance", 5*time.Minute)
	if err != nil || !acquired {
		t.Fatalf("setup: expected to acquire the lease, got acquired=%v err=%v", acquired, err)
	}

	logger, logs := observerLogger()
	rs.RecoverOnStartup(logging.ContextWithLogger(ctx, logger))

	entries := logs.FilterMessageSnippet("another instance holds the sweep lease").All()
	if len(entries) != 1 {
		t.Fatalf("expected exactly one decline log entry, got %d", len(entries))
	}
	if entries[0].Level != zapcore.InfoLevel {
		t.Fatalf("decline logged at %s, want Info — a declined lease is the normal case for every instance but one", entries[0].Level)
	}
	if errEntries := logs.FilterLevelExact(zapcore.ErrorLevel).All(); len(errEntries) != 0 {
		t.Fatalf("decline must never log at Error, got %d error entries: %+v", len(errEntries), errEntries)
	}
}

// TestSweepLogEntriesCarryCorrelationID pins Review round 1's Minor 5 for the
// correlation-id half of the global constraint ("every new background path
// attaches a correlation id"): every log entry a sweep emits — including the
// decline entry itself (Minor 3) — must carry a non-empty request_id field,
// using logging.ContextWithLogger/FromContext the same way heartbeatLoop
// does. Also checks that a winning sweep's entries all share ONE id (Minor
// 4: a periodic tick must mint exactly one id for both
// recoverStuckJobsImpl and recoverOrphanedPendingImpl, not two).
func TestSweepLogEntriesCarryCorrelationID(t *testing.T) {
	t.Run("a winning sweep's entries share one request_id", func(t *testing.T) {
		_, client := setupMiniredis(t)
		ctx := context.Background()
		lm := NewLockManager(client)
		repo := newExtendedMockRepo()

		// An empty repo logs nothing at all — give the sweep a genuinely
		// dead processing job (so recoverStuckJobsImpl itself logs) AND an
		// orphaned pending job with no queue item (so the
		// recoverOrphanedPendingImpl it calls also logs). Without the
		// second job, a mutation that mints a fresh id for the nested call
		// would go undetected: recoverOrphanedPendingImpl returns early,
		// silent, whenever it finds no pending candidates.
		startedAt := time.Now().UTC().Add(-3 * time.Hour)
		deadJob := &entity.SyncJob{
			ID:        uuid.New(),
			AppID:     uuid.New(),
			JobType:   "full_sync",
			Status:    entity.SyncJobStatusProcessing,
			CreatedAt: startedAt,
			StartedAt: &startedAt,
		}
		repo.jobs[deadJob.ID] = deadJob

		orphan := pendingJob(3*time.Hour, entity.SyncJobTypeFullSync)
		repo.jobs[orphan.ID] = orphan

		rs := NewRecoveryService(repo, client, lm, 10*time.Minute)

		logger, logs := observerLogger()
		rs.recoverStuckJobs(logging.ContextWithLogger(ctx, logger))

		all := logs.All()
		if len(all) == 0 {
			t.Fatal("expected at least one log entry from a winning sweep")
		}
		var firstID string
		for _, entry := range all {
			ctxMap := entry.ContextMap()
			id, ok := ctxMap["request_id"]
			if !ok || id == "" {
				t.Fatalf("log entry %q carries no request_id: %+v", entry.Message, ctxMap)
			}
			idStr, _ := id.(string)
			if firstID == "" {
				firstID = idStr
			} else if idStr != firstID {
				t.Fatalf("log entry %q carries request_id %q, want %q — recoverOrphanedPendingImpl minted its own id instead of sharing the periodic sweep's", entry.Message, idStr, firstID)
			}
		}
	})

	t.Run("a declined sweep's own entry carries a request_id", func(t *testing.T) {
		_, client := setupMiniredis(t)
		ctx := context.Background()
		lm := NewLockManager(client)
		repo := newExtendedMockRepo()
		rs := NewRecoveryService(repo, client, lm, 10*time.Minute)

		acquired, err := lm.AcquireSweepLease(ctx, sweepLeaseName, "other-instance", 5*time.Minute)
		if err != nil || !acquired {
			t.Fatalf("setup: expected to acquire the lease, got acquired=%v err=%v", acquired, err)
		}

		logger, logs := observerLogger()
		rs.RecoverOnStartup(logging.ContextWithLogger(ctx, logger))

		entries := logs.FilterMessageSnippet("another instance holds the sweep lease").All()
		if len(entries) != 1 {
			t.Fatalf("expected exactly one decline log entry, got %d", len(entries))
		}
		id, ok := entries[0].ContextMap()["request_id"]
		if !ok || id == "" {
			t.Fatalf("decline log entry carries no request_id: %+v", entries[0].ContextMap())
		}
	})
}

// TestAnOverrunSweepCannotReleaseTheNextSweepsLease pins the sweep lease's
// holder identity.
//
// The holder used to be instanceID() alone — the hostname — while the sweep
// id generated beside it was used only for logging. ReleaseSweepLease is a
// compare-and-delete on that value, so for a sweep that outran
// sweepLeaseTTL the sequence was: the lease expires, the SAME host's next
// sweep acquires it, and the first sweep's deferred release matches on
// hostname and deletes the LIVE sweep's lease. A third sweep could then run
// concurrently with it over the same `pending` rows, which is the
// double-enqueue the lease exists to prevent.
//
// Both sweeps go through withSweepLease, so both mint their holder exactly
// the way production does — the whole bug is that those two holders used to
// be the same string. The overrun is simulated by expiring the lease from
// inside the first sweep's body, which is the state a slow sweep reaches.
func TestAnOverrunSweepCannotReleaseTheNextSweepsLease(t *testing.T) {
	mr, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)
	rs1 := NewRecoveryService(newExtendedMockRepo(), client, lm, 10*time.Minute)
	rs2 := NewRecoveryService(newExtendedMockRepo(), client, lm, 10*time.Minute)

	nextAcquired := make(chan struct{})
	holdNext := make(chan struct{})
	nextDone := make(chan struct{})
	var nextRan atomic.Bool

	rs1.withSweepLease(ctx, func(context.Context) {
		// rs1 has now been running longer than sweepLeaseTTL: its lease is gone.
		mr.FastForward(sweepLeaseTTL + time.Second)

		// The same host's next sweep picks the lease up and is still
		// running when rs1 finishes.
		go func() {
			defer close(nextDone)
			rs2.withSweepLease(ctx, func(context.Context) {
				nextRan.Store(true)
				close(nextAcquired)
				<-holdNext
			})
		}()
		<-nextAcquired
	})
	// rs1's deferred ReleaseSweepLease has now run, while rs2 is mid-sweep.

	if !nextRan.Load() {
		t.Fatal("setup: the next sweep never acquired the expired lease")
	}

	got, err := mr.Get(sweepLeaseKey(sweepLeaseName))
	close(holdNext)
	<-nextDone

	if err != nil {
		t.Fatalf("the overrun sweep deleted the LIVE sweep's lease on its way out "+
			"(key %q is gone); a third sweep can now run concurrently with it",
			sweepLeaseKey(sweepLeaseName))
	}
	if got == "" {
		t.Fatal("sweep lease holder is empty")
	}
}

// TestStartupSweepRetriesWhenTheLeaseIsUnavailable is the crash-loop case.
// Before the sweep lease existed, startup recovery ALWAYS ran. With it, a
// process that dies mid-sweep leaves the lease behind for up to
// sweepLeaseTTL (5m) and a restart inside that window declines and does
// nothing at all — so a container restarting every few seconds recovers
// nothing, and the stuck jobs wait for a 10-minute ticker that the next
// crash interrupts too.
func TestStartupSweepRetriesWhenTheLeaseIsUnavailable(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	var sweeps int32
	repo := &countingRepo{extendedMockRepo: newExtendedMockRepo(), sweeps: &sweeps}
	rs := NewRecoveryService(repo, client, lm, 10*time.Minute)
	rs.SetStartupRetryForTest(10*time.Millisecond, 50)
	defer rs.Stop()

	// The lease a dead process left behind.
	deadHolder := instanceID() + "-" + uuid.NewString()
	if acquired, err := lm.AcquireSweepLease(ctx, sweepLeaseName, deadHolder, sweepLeaseTTL); err != nil || !acquired {
		t.Fatalf("setup: acquired=%v err=%v", acquired, err)
	}

	rs.RecoverOnStartup(ctx)
	if got := atomic.LoadInt32(&sweeps); got != 0 {
		t.Fatalf("the startup sweep ran while the lease was held: %d runs", got)
	}

	// The stale lease lapses. Nothing else re-triggers startup recovery.
	if err := lm.ReleaseSweepLease(ctx, sweepLeaseName, deadHolder); err != nil {
		t.Fatalf("release: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if atomic.LoadInt32(&sweeps) >= 1 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the startup sweep never retried after the stale lease lapsed; a crash-looping " +
		"instance performs no startup recovery at all")
}

// ...and the retry is BOUNDED. A lease that is never released must not keep
// a goroutine retrying forever: the attempts run out, the giving-up is
// logged, and the periodic sweep takes it from there.
func TestStartupSweepRetryIsBounded(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	var sweeps int32
	repo := &countingRepo{extendedMockRepo: newExtendedMockRepo(), sweeps: &sweeps}
	rs := NewRecoveryService(repo, client, lm, 10*time.Minute)
	rs.SetStartupRetryForTest(time.Millisecond, 3)
	defer rs.Stop()

	if acquired, err := lm.AcquireSweepLease(ctx, sweepLeaseName, "another-instance", sweepLeaseTTL); err != nil || !acquired {
		t.Fatalf("setup: acquired=%v err=%v", acquired, err)
	}

	logger, logs := observerLogger()
	rs.RecoverOnStartup(logging.ContextWithLogger(ctx, logger))

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if logs.FilterMessageSnippet("startup sweep never got the lease").Len() == 1 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}

	if n := logs.FilterMessageSnippet("startup sweep never got the lease").Len(); n != 1 {
		t.Fatalf("got %d give-up log entries, want 1 — the retry is not bounded", n)
	}
	if got := atomic.LoadInt32(&sweeps); got != 0 {
		t.Errorf("sweeps = %d, want 0 — the lease was never released", got)
	}
}
