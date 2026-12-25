package queue

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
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
// counterpart for the periodic sweep entry point (recoverStuckJobs), wired to
// its own lease (periodicSweepLease) independently of RecoverOnStartup's.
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
// recoverOrphanedPending's own lease (pendingSweepLease). Catches a call-site
// mutation that reverts recoverOrphanedPending to skip withSweepLease.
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
