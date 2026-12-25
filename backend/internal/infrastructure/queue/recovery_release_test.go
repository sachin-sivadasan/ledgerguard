package queue

import (
	"context"
	"encoding/json"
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

	released, err := lm.ReleaseLockIfJobDead(ctx, appID, "full_sync", jobID, "worker-1")
	if err != nil {
		t.Fatalf("ReleaseLockIfJobDead failed: %v", err)
	}
	if released {
		t.Fatal("expected ReleaseLockIfJobDead to report no release when heartbeat exists")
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

	// "dead-worker" is the holder the lock actually carries: the release is
	// now conditional on owning it, not only on the heartbeat being gone.
	released, err := lm.ReleaseLockIfJobDead(ctx, appID, "full_sync", jobID, "dead-worker")
	if err != nil {
		t.Fatalf("ReleaseLockIfJobDead failed: %v", err)
	}
	if !released {
		t.Fatal("expected ReleaseLockIfJobDead to release an orphaned lock")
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
// pass 2 — the loop containing the ReleaseLockIfJobDead / ForceReleaseLock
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
//     worker already holding it — must survive, AND (review round 1, Finding 1)
//     jobB's heartbeat must still exist and jobB must NOT be re-enqueued: before
//     this fix, all three call sites discarded ReleaseLockIfJobDead's bool and
//     ran DeleteHeartbeat + reEnqueueJob unconditionally, so even though the lock
//     itself survived, the decline was silently followed by erasing jobB's
//     heartbeat and flipping its row to pending — which every other heartbeat-keyed
//     decision (notably the worker-steal path, worker.go:259-270) would then read
//     as "dead" for up to heartbeatInterval (10 minutes), handing jobB's lock to a
//     second worker through a completely different code path.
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

	// Finding 1: a declined release must not erase the heartbeat that justified
	// the decline. If this were wiped, every other heartbeat-keyed decision
	// (including the worker-steal path) would read jobB as dead for up to
	// heartbeatInterval.
	hasHB, err := lm.HasHeartbeat(ctx, jobB.ID)
	if err != nil {
		t.Fatalf("HasHeartbeat failed: %v", err)
	}
	if !hasHB {
		t.Fatal("RecoverOnStartup deleted jobB's heartbeat even though its lock release was declined")
	}

	// Finding 1: a declined release must not re-enqueue the job either — jobB's
	// own worker is still running it. Read both queues directly (LRange) rather
	// than Dequeue, which blocks for at least 1s per empty check under miniredis.
	for _, key := range []string{RegularQueueKey, FullSyncQueueKey} {
		items, err := client.LRange(ctx, key, 0, -1).Result()
		if err != nil {
			t.Fatalf("LRange(%s) failed: %v", key, err)
		}
		for _, item := range items {
			var payload SyncJobPayload
			if err := json.Unmarshal([]byte(item), &payload); err != nil {
				t.Fatalf("unmarshal queue item from %s failed: %v", key, err)
			}
			if payload.JobID == jobB.ID {
				t.Fatalf("RecoverOnStartup re-enqueued jobB even though its heartbeat is live")
			}
		}
	}

	// jobB's DB row must also still show Processing — it was never flipped back
	// to pending.
	if jobB.Status != entity.SyncJobStatusProcessing {
		t.Fatalf("jobB's status was changed to %q even though its lock release was declined", jobB.Status)
	}
}

// TestRecoverOnStartupDoesNotFailAChildJobWhoseJobIsAlive pins the OTHER
// release call in RecoverOnStartup's second pass — the child-job branch
// (:92), which releases the lock and calls MarkFailed instead of
// reEnqueueJob. Review round 1, Finding 2 noted the reviewer mutated :93 (the
// old line number) together with :230 and the whole suite stayed green; this
// closes that half of the gap using the same cross-job trick as
// TestRecoverOnStartupDoesNotReleaseALockWhoseJobIsAlive, adapted because the
// child branch has no reEnqueueJob/MarkPendingIfProcessing call to hook —
// only MarkFailed.
//
//   - parentJob has no ParentJobID and no heartbeat; pass 1 marks it stale, so
//     pass 2 processes it through the MAIN branch first (CreatedAt earliest),
//     calling reEnqueueJob -> MarkPendingIfProcessing, which fires the
//     onMarkPendingIfProcessing hook to write childB's heartbeat.
//   - childA has ParentJobID = parentJob.ID and no heartbeat ever — genuinely
//     dead, goes through the child branch, gets MarkFailed.
//   - childB also has ParentJobID = parentJob.ID, and its lock is held by a
//     live worker before RecoverOnStartup runs. By the time pass 2 reaches
//     childB (CreatedAt latest), its heartbeat now exists (written during
//     parentJob's processing). childB's lock must survive AND MarkFailed must
//     NOT be called for it — it is alive, not failed, regardless of what its
//     parent is doing.
func TestRecoverOnStartupDoesNotFailAChildJobWhoseJobIsAlive(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)
	repo := newExtendedMockRepo()

	now := time.Now().UTC()
	parentJob := &entity.SyncJob{
		ID:               uuid.New(),
		AppID:            uuid.New(),
		UserID:           uuid.New(),
		PartnerAccountID: uuid.New(),
		JobType:          "full_sync",
		Status:           entity.SyncJobStatusProcessing,
		CreatedAt:        now,
	}
	childA := &entity.SyncJob{
		ID:               uuid.New(),
		AppID:            uuid.New(),
		UserID:           uuid.New(),
		PartnerAccountID: uuid.New(),
		JobType:          "regular_sync",
		Status:           entity.SyncJobStatusProcessing,
		ParentJobID:      &parentJob.ID,
		CreatedAt:        now.Add(time.Second),
	}
	childB := &entity.SyncJob{
		ID:               uuid.New(),
		AppID:            uuid.New(),
		UserID:           uuid.New(),
		PartnerAccountID: uuid.New(),
		JobType:          "regular_sync",
		Status:           entity.SyncJobStatusProcessing,
		ParentJobID:      &parentJob.ID,
		CreatedAt:        now.Add(2 * time.Second),
	}
	repo.jobs[parentJob.ID] = parentJob
	repo.jobs[childA.ID] = childA
	repo.jobs[childB.ID] = childB

	ok, err := lm.AcquireLock(ctx, childB.AppID, childB.JobType, "live-worker")
	if err != nil {
		t.Fatalf("AcquireLock failed: %v", err)
	}
	if !ok {
		t.Fatal("expected lock to be acquired")
	}

	repo.onMarkPendingIfProcessing = func(id uuid.UUID) {
		if id == parentJob.ID {
			if err := lm.Heartbeat(ctx, childB.ID); err != nil {
				t.Fatalf("Heartbeat failed: %v", err)
			}
		}
	}

	rs := NewRecoveryService(repo, client, lm, 10*time.Minute)
	rs.RecoverOnStartup(ctx)

	holder, err := lm.GetLockHolder(ctx, childB.AppID, childB.JobType)
	if err != nil {
		t.Fatalf("GetLockHolder failed: %v", err)
	}
	if holder != "live-worker" {
		t.Fatalf("RecoverOnStartup deleted childB's lock after its worker posted a heartbeat mid-sweep: got holder %q, want %q", holder, "live-worker")
	}
	if repo.markFailedCalls[childB.ID] != 0 {
		t.Fatalf("RecoverOnStartup called MarkFailed on childB even though its heartbeat is live (called %d times)", repo.markFailedCalls[childB.ID])
	}
	if childB.Status != entity.SyncJobStatusProcessing {
		t.Fatalf("childB's status was changed to %q even though it is alive", childB.Status)
	}
	// Sanity: childA, which really is dead, must still have been marked failed —
	// otherwise this test would pass for the wrong reason (nothing in the child
	// branch running at all).
	if repo.markFailedCalls[childA.ID] != 1 {
		t.Fatalf("expected childA (genuinely dead) to be marked failed exactly once, got %d", repo.markFailedCalls[childA.ID])
	}
}

// --- recoverStuckJobs (the periodic sweep) ---
//
// recoverStuckJobs has NO prior test coverage of its processing-job recovery
// branch at all (only recoverOrphanedPending, the pending-row half of the same
// function, was tested). The two tests below fix that gap and exercise the
// shared releaseIfDead helper through this call site specifically.
//
// Review round 1, Finding 2, asked for a test proving recoverStuckJobs:230 is
// pinned the way RecoverOnStartup:98/104 now are — i.e. one that goes red when
// :230 is reverted from ReleaseLockIfJobDead to ForceReleaseLock. That test
// is deliberately NOT included here, and here is why, checked empirically
// (see the mutation note in the commit body):
//
// RecoverOnStartup has two SEPARATE passes: pass 1 snapshots HasHeartbeat for
// every processing job into staleJobs, and pass 2 — which does real per-job
// work (MarkFailed/MarkPendingIfProcessing/Enqueue, each a DB or Redis round
// trip) — revisits that list afterwards. That gap is what let a LATER job's
// heartbeat legitimately appear between the snapshot and its own release call,
// and it is exactly what TestRecoverOnStartupDoesNotReleaseALockWhoseJobIsAlive
// exploits with jobA's processing fronting jobB's heartbeat write.
//
// recoverStuckJobs has no such snapshot phase. For a single job it runs grace
// check -> lockTTL check -> rs.lockManager.HasHeartbeat (:226) -> releaseIfDead
// (:230) back-to-back in ONE loop iteration, with nothing else — no other
// job's work — able to land between :226 and :230. And the loop fully
// completes one job's iteration (including its own reEnqueueJob) before
// starting the next job's, so even the "jobA's processing writes jobB's
// heartbeat" trick doesn't help: by the time jobB's OWN :226 check runs, jobA's
// iteration (and any side effect it triggered) has already finished, so jobB's
// heartbeat would already read true at :226 and `continue` before :230 is ever
// reached — the same "naive one-job test proves nothing" failure mode found
// and rejected in commit a2473c7 and 371e5c2, this time with no cross-job
// trick available to fix it, because there's no earlier-snapshot/later-revisit
// gap to put the trick in.
//
// Net effect: for recoverStuckJobs, :226 and :230 check the same heartbeat key
// for the same job with no reachable intervening state change in a
// single-threaded, deterministic test — so ForceReleaseLock and
// ReleaseLockIfJobDead are OBSERVATIONALLY EQUIVALENT there under any test
// this package can write without either (a) real concurrent goroutines racing
// against miniredis (flaky, and would prove a specific timing won, not the
// absence of the bug) or (b) adding a test-only seam to recoverStuckJobs
// itself (a production code change made solely for testability, not asked
// for, and arguably its own new surface to keep correct). Reverting :230 to
// ForceReleaseLock was confirmed to compile and leave the dead-job test below
// passing unchanged (see commit body) — consistent with this being a real,
// structural non-finding rather than a gap papered over with a misleading
// green test. The atomic check at :230 is still correct to keep: its value is
// cross-process defense-in-depth (a genuinely different worker process racing
// against this specific sweep's own two statements), which is exactly what a
// single-process unit test cannot observe.

// TestRecoverStuckJobsReleasesALockForAGenuinelyDeadJob is the base case:
// StartedAt old enough to clear both the grace period and lockTTL, no
// heartbeat ever. recoverStuckJobs must release the lock and re-enqueue it.
func TestRecoverStuckJobsReleasesALockForAGenuinelyDeadJob(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)
	repo := newExtendedMockRepo()

	startedAt := time.Now().UTC().Add(-3 * time.Hour) // past recoveryGracePeriod and lockTTL
	deadJob := &entity.SyncJob{
		ID:               uuid.New(),
		AppID:            uuid.New(),
		UserID:           uuid.New(),
		PartnerAccountID: uuid.New(),
		JobType:          "full_sync",
		Status:           entity.SyncJobStatusProcessing,
		CreatedAt:        startedAt,
		StartedAt:        &startedAt,
		// The row records which worker took the lock — that is what makes
		// releasing it provably safe (and what the sweep now passes).
		WorkerID: "dead-worker",
	}
	repo.jobs[deadJob.ID] = deadJob

	ok, err := lm.AcquireLock(ctx, deadJob.AppID, deadJob.JobType, "dead-worker")
	if err != nil {
		t.Fatalf("AcquireLock failed: %v", err)
	}
	if !ok {
		t.Fatal("expected lock to be acquired")
	}

	rs := NewRecoveryService(repo, client, lm, 10*time.Minute)
	rs.recoverStuckJobs(ctx)

	holder, err := lm.GetLockHolder(ctx, deadJob.AppID, deadJob.JobType)
	if err != nil {
		t.Fatalf("GetLockHolder failed: %v", err)
	}
	if holder != "" {
		t.Fatalf("expected a genuinely dead job's lock to be released, still held by %q", holder)
	}
	if deadJob.Status != entity.SyncJobStatusPending {
		t.Fatalf("expected dead job to be reset to pending, got %q", deadJob.Status)
	}
}

// TestRecoverStuckJobsDoesNotReleaseALockWhoseJobIsAlive: StartedAt old enough
// to clear the grace period and lockTTL, but with a live heartbeat throughout.
// recoverStuckJobs must leave the lock, the heartbeat, and the job's status
// alone. See the comment block above: this does NOT exercise the :230 call
// site (the :226 HasHeartbeat gate short-circuits first), and is included for
// basic regression coverage of releaseIfDead's declined path through this
// call site, not as a call-site pin.
func TestRecoverStuckJobsDoesNotReleaseALockWhoseJobIsAlive(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)
	repo := newExtendedMockRepo()

	startedAt := time.Now().UTC().Add(-3 * time.Hour)
	aliveJob := &entity.SyncJob{
		ID:               uuid.New(),
		AppID:            uuid.New(),
		UserID:           uuid.New(),
		PartnerAccountID: uuid.New(),
		JobType:          "full_sync",
		Status:           entity.SyncJobStatusProcessing,
		CreatedAt:        startedAt,
		StartedAt:        &startedAt,
	}
	repo.jobs[aliveJob.ID] = aliveJob

	if err := lm.Heartbeat(ctx, aliveJob.ID); err != nil {
		t.Fatalf("Heartbeat failed: %v", err)
	}
	ok, err := lm.AcquireLock(ctx, aliveJob.AppID, aliveJob.JobType, "live-worker")
	if err != nil {
		t.Fatalf("AcquireLock failed: %v", err)
	}
	if !ok {
		t.Fatal("expected lock to be acquired")
	}

	rs := NewRecoveryService(repo, client, lm, 10*time.Minute)
	rs.recoverStuckJobs(ctx)

	holder, err := lm.GetLockHolder(ctx, aliveJob.AppID, aliveJob.JobType)
	if err != nil {
		t.Fatalf("GetLockHolder failed: %v", err)
	}
	if holder != "live-worker" {
		t.Fatalf("recoverStuckJobs deleted a live worker's lock: got holder %q, want %q", holder, "live-worker")
	}
	hasHB, err := lm.HasHeartbeat(ctx, aliveJob.ID)
	if err != nil {
		t.Fatalf("HasHeartbeat failed: %v", err)
	}
	if !hasHB {
		t.Fatal("recoverStuckJobs deleted a live job's heartbeat")
	}
	if aliveJob.Status != entity.SyncJobStatusProcessing {
		t.Fatalf("recoverStuckJobs changed a live job's status to %q", aliveJob.Status)
	}
}

// TestReleaseLockIfJobDeadDoesNotDeleteAnotherJobsLock is the half the
// heartbeat check cannot see. The lock key is (appID, syncType), NOT
// (job) — so once the examined job's heartbeat has lapsed, a DIFFERENT job
// for the same app and type can already hold that key, and the old
// unconditional DEL removed a live worker's lock while it was mid-rebuild.
//
// jobDead must still be true (the examined job IS dead, and the caller must
// still re-enqueue it) while the live holder's lock survives untouched —
// those two meanings were conflated once already, which is why the result
// is named.
func TestReleaseLockIfJobDeadDoesNotDeleteAnotherJobsLock(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	appID := uuid.New()
	deadJobID := uuid.New()

	// The successor job took the lock after the dead one's heartbeat lapsed.
	if ok, err := lm.AcquireLock(ctx, appID, "full_sync", "successor-worker"); err != nil || !ok {
		t.Fatalf("AcquireLock: ok=%v err=%v", ok, err)
	}

	jobDead, err := lm.ReleaseLockIfJobDead(ctx, appID, "full_sync", deadJobID, "dead-worker")
	if err != nil {
		t.Fatalf("ReleaseLockIfJobDead: %v", err)
	}
	if !jobDead {
		t.Error("jobDead = false; the examined job has no heartbeat and must still be recoverable — " +
			"this bool means \"the heartbeat was absent\", not \"a key was deleted\"")
	}

	holder, err := lm.GetLockHolder(ctx, appID, "full_sync")
	if err != nil {
		t.Fatalf("GetLockHolder: %v", err)
	}
	if holder != "successor-worker" {
		t.Fatalf("the sweep deleted a lock it never owned: holder = %q, want %q — a live worker "+
			"for this app is now unlocked mid-rebuild", holder, "successor-worker")
	}
}

// A job that never reached MarkStarted recorded no worker id. There is then
// nothing that can prove the lock is its, so the release deletes NOTHING —
// a lock we cannot prove we own is not ours to remove, and a genuinely
// stale key expires on its own lockTTL. The recovery itself still proceeds:
// jobDead stays true.
func TestReleaseLockIfJobDeadWithNoWorkerIDDeletesNothing(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	appID := uuid.New()
	if ok, err := lm.AcquireLock(ctx, appID, "full_sync", "some-worker"); err != nil || !ok {
		t.Fatalf("AcquireLock: ok=%v err=%v", ok, err)
	}

	jobDead, err := lm.ReleaseLockIfJobDead(ctx, appID, "full_sync", uuid.New(), "")
	if err != nil {
		t.Fatalf("ReleaseLockIfJobDead: %v", err)
	}
	if !jobDead {
		t.Error("jobDead = false; a job with no worker id is still recoverable — only the DELETE is skipped")
	}

	holder, err := lm.GetLockHolder(ctx, appID, "full_sync")
	if err != nil {
		t.Fatalf("GetLockHolder: %v", err)
	}
	if holder != "some-worker" {
		t.Fatalf("a lock was deleted on behalf of a job with no worker id: holder = %q, want %q", holder, "some-worker")
	}
}
