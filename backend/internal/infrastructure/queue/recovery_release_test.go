package queue

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

// TestRecoveryDoesNotReleaseALockWhoseJobIsAlive pins the exact interleaving the
// defect was built around: the sweep's first pass read "no heartbeat", then a worker
// legitimately acquired the lock and started beating before the second pass deleted
// it. The check-and-delete must happen in one Redis round trip, so the DEL must not
// land once the heartbeat exists.
func TestRecoveryDoesNotReleaseALockWhoseJobIsAlive(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	appID := uuid.New()
	jobID := uuid.New()

	ok, err := lm.AcquireLock(ctx, appID, "full_sync", "live-worker")
	if err != nil {
		t.Fatalf("AcquireLock failed: %v", err)
	}
	if !ok {
		t.Fatal("expected lock to be acquired")
	}

	if err := lm.Heartbeat(ctx, jobID); err != nil {
		t.Fatalf("Heartbeat failed: %v", err)
	}

	released, err := lm.ReleaseLockIfNoHeartbeat(ctx, appID, "full_sync", jobID)
	if err != nil {
		t.Fatalf("ReleaseLockIfNoHeartbeat failed: %v", err)
	}
	if released {
		t.Fatal("expected ReleaseLockIfNoHeartbeat to report no release when heartbeat exists")
	}

	holder, err := lm.GetLockHolder(ctx, appID, "full_sync")
	if err != nil {
		t.Fatalf("GetLockHolder failed: %v", err)
	}
	if holder != "live-worker" {
		t.Fatalf("recovery deleted a live worker's lock: got holder %q, want %q", holder, "live-worker")
	}
}

// TestRecoveryReleasesAnOrphanedLock is the case recovery exists for: no heartbeat,
// so the lock must be released.
func TestRecoveryReleasesAnOrphanedLock(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	appID := uuid.New()
	jobID := uuid.New()

	ok, err := lm.AcquireLock(ctx, appID, "full_sync", "dead-worker")
	if err != nil {
		t.Fatalf("AcquireLock failed: %v", err)
	}
	if !ok {
		t.Fatal("expected lock to be acquired")
	}

	released, err := lm.ReleaseLockIfNoHeartbeat(ctx, appID, "full_sync", jobID)
	if err != nil {
		t.Fatalf("ReleaseLockIfNoHeartbeat failed: %v", err)
	}
	if !released {
		t.Fatal("expected ReleaseLockIfNoHeartbeat to release an orphaned lock")
	}

	holder, err := lm.GetLockHolder(ctx, appID, "full_sync")
	if err != nil {
		t.Fatalf("GetLockHolder failed: %v", err)
	}
	if holder != "" {
		t.Fatalf("expected lock to be released, still held by %q", holder)
	}
}

// TestRecoverOnStartupDoesNotReleaseALockWhoseJobIsAlive exercises the real call
// site — RecoverOnStartup itself — rather than the LockManager primitive in
// isolation.
//
// A naive version of this test (one job, heartbeat present, lock held by a live
// worker, assert it survives RecoverOnStartup) was tried first and does NOT catch
// the call-site mutation: RecoverOnStartup's own pass 1 filters any job whose
// heartbeat is already present into aliveCount and never adds it to staleJobs, so
// pass 2 — the loop containing the ReleaseLockIfNoHeartbeat / ForceReleaseLock
// call — never runs for that job at all, in either the fixed or the mutated
// code. Reverting the call site to ForceReleaseLock and rerunning that version
// still passed, confirming it pins nothing about the call site. That finding is
// reported alongside this fix.
//
// The actual defect's window is real wall-clock time elapsing, between pass 1
// snapshotting heartbeat state for every stale job and pass 2 getting around to
// releasing a LATER job's lock, during which that later job's worker posts its
// heartbeat. This test reproduces that deterministically with two jobs that pass
// 1 both see as stale (neither has a heartbeat yet):
//   - jobA is processed first (FindByStatus is made to return jobs ordered by
//     CreatedAt — see extendedMockRepo.FindByStatus). Recovering it calls
//     reEnqueueJob, which calls MarkPendingIfProcessing — the mock's
//     onMarkPendingIfProcessing hook fires at that point and writes jobB's
//     heartbeat, standing in for "jobB's worker caught up while recovery was busy
//     with jobA."
//   - jobB is processed second. By the time pass 2 reaches it, its heartbeat now
//     exists. Its lock — acquired before RecoverOnStartup runs, modeling the live
//     worker already holding it — must survive.
func TestRecoverOnStartupDoesNotReleaseALockWhoseJobIsAlive(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	repo := newExtendedMockRepo()

	now := time.Now().UTC()
	jobA := &entity.SyncJob{
		ID:               uuid.New(),
		AppID:            uuid.New(),
		UserID:           uuid.New(),
		PartnerAccountID: uuid.New(),
		JobType:          "full_sync",
		Status:           entity.SyncJobStatusProcessing,
		CreatedAt:        now,
	}
	jobB := &entity.SyncJob{
		ID:               uuid.New(),
		AppID:            uuid.New(),
		UserID:           uuid.New(),
		PartnerAccountID: uuid.New(),
		JobType:          "full_sync",
		Status:           entity.SyncJobStatusProcessing,
		CreatedAt:        now.Add(time.Second), // sorts after jobA
	}
	repo.jobs[jobA.ID] = jobA
	repo.jobs[jobB.ID] = jobB

	// jobB's lock is held by a live worker before recovery ever runs. jobB has no
	// heartbeat yet, so pass 1 will (correctly, at that instant) see it as stale.
	ok, err := lm.AcquireLock(ctx, jobB.AppID, jobB.JobType, "live-worker")
	if err != nil {
		t.Fatalf("AcquireLock failed: %v", err)
	}
	if !ok {
		t.Fatal("expected lock to be acquired")
	}

	// While recovery is busy re-enqueuing jobA, jobB's worker posts its first
	// heartbeat — the real race this fix closes.
	repo.onMarkPendingIfProcessing = func(id uuid.UUID) {
		if id == jobA.ID {
			if err := lm.Heartbeat(ctx, jobB.ID); err != nil {
				t.Fatalf("Heartbeat failed: %v", err)
			}
		}
	}

	rs := NewRecoveryService(repo, client, lm, 10*time.Minute)
	rs.RecoverOnStartup(ctx)

	holder, err := lm.GetLockHolder(ctx, jobB.AppID, jobB.JobType)
	if err != nil {
		t.Fatalf("GetLockHolder failed: %v", err)
	}
	if holder != "live-worker" {
		t.Fatalf("RecoverOnStartup deleted jobB's lock after its worker posted a heartbeat mid-sweep: got holder %q, want %q", holder, "live-worker")
	}
}
