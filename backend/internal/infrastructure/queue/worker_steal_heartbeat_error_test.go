package queue

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2/server"
	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

// TestWorkerSteal_HasHeartbeatErrorDoesNotSteal pins BLOCKING-1 from the
// whole-branch review: a HasHeartbeat error must NOT be read as "no
// heartbeat", because StealLock only compares the holder token — which still
// matches a live holder — and would otherwise succeed against a job that is
// actually still running. This mirrors releaseIfDead's policy in
// recovery.go ("a release this call cannot confirm is not a release"): here,
// a steal this call cannot confirm is safe must not proceed.
//
// We force exactly the HasHeartbeat EXISTS call to fail (via a miniredis
// pre-hook keyed on the heartbeat key), while every other Redis call
// (AcquireLock, GetLockHolder) succeeds normally — so the failure is
// isolated to the one check this test is about.
func TestWorkerSteal_HasHeartbeatErrorDoesNotSteal(t *testing.T) {
	mr, client := setupMiniredis(t)
	ctx := context.Background()

	repo := newWorkerMockRepo()
	lm := NewLockManager(client)
	pt := NewProgressTracker(client, repo, 0, 0)
	registry := NewProcessorRegistry()

	appID := uuid.New()

	proc := &mockProcessor{jobType: "transaction_sync"}
	registry.Register(proc)

	// Other job holds the lock. Deliberately give it NO heartbeat — absent
	// the injected fault, this is exactly the "steal" case (dead holder).
	otherJobID := uuid.New()
	otherJob := &entity.SyncJob{
		ID:      otherJobID,
		AppID:   appID,
		JobType: "transaction_sync",
		Status:  entity.SyncJobStatusProcessing,
	}
	repo.jobs[otherJobID] = otherJob
	if _, err := lm.AcquireLock(ctx, appID, "transaction_sync", "other-worker"); err != nil {
		t.Fatalf("AcquireLock failed: %v", err)
	}
	// No heartbeat written for otherJobID.

	// Fault-inject: make the EXISTS command on otherJobID's heartbeat key
	// fail, as if Redis returned an error for that one lookup.
	hbKey := heartbeatKey(otherJobID)
	mr.Server().SetPreHook(func(c *server.Peer, cmd string, args ...string) bool {
		if cmd == "EXISTS" && len(args) > 0 && args[0] == hbKey {
			c.WriteError("simulated redis error")
			return true
		}
		return false
	})

	job := &entity.SyncJob{
		ID:        uuid.New(),
		AppID:     appID,
		UserID:    uuid.New(),
		JobType:   "transaction_sync",
		Status:    entity.SyncJobStatusPending,
		CreatedAt: time.Now().UTC(),
	}
	repo.jobs[job.ID] = job

	payload := &SyncJobPayload{
		JobID:      job.ID,
		AppID:      appID,
		UserID:     job.UserID,
		JobType:    "transaction_sync",
		EnqueuedAt: time.Now().UTC(),
	}

	wp := NewWorkerPool("test", RegularQueueKey, 1, client, repo, lm, pt, registry)
	wp.processJob(ctx, "test-worker-0", payload)

	// The steal must NOT have happened: the lock holder is still "other-worker".
	mr.Server().SetPreHook(nil) // lift the fault before reading state back
	holder, err := lm.GetLockHolder(ctx, appID, "transaction_sync")
	if err != nil {
		t.Fatalf("GetLockHolder failed: %v", err)
	}
	if holder != "other-worker" {
		t.Fatalf("lock was stolen despite a HasHeartbeat error: holder = %q, want %q", holder, "other-worker")
	}

	// The processor must not have run against a lock we don't hold.
	if proc.called != 0 {
		t.Fatalf("processor ran %d time(s) after a failed steal", proc.called)
	}

	// The new job should have been re-enqueued rather than processed.
	if repo.jobs[job.ID].Status != entity.SyncJobStatusPending {
		t.Errorf("expected job left pending (re-enqueued), got %s", repo.jobs[job.ID].Status)
	}
}
