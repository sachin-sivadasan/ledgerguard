package queue

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

// A panicking processor must leave nothing behind.
//
// `defer logging.Recover(ctx, "queue-process-job")` swallowed the panic and
// returned — but cancelHeartbeat() is a plain call further down, as are the
// Mark* branch and cleanup, so none of them ran. heartbeatCtx derives from the
// POOL context, so the orphaned goroutine kept beating every 10m and extending
// the lock every 1h. Both recovery sweeps `continue` on a live heartbeat and
// StealLock is only reached when the holder has none, so the job was NEVER
// reclaimed: permanently `processing`, lock held forever, 409 on every retry.
// A panicking child also blocks the parent's waitForChildren, and with
// FullSyncWorkers=1 that wedges full syncs for every tenant until the process
// restarts (F96).
//
// It is a regression: before the recover was added (3c81394) a panic crashed
// the process — loud, and self-healing. The hardening traded that for quiet
// survival that wedges.
func TestWorker_PanickingProcessorReleasesEverything(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()

	repo := newWorkerMockRepo()
	lm := NewLockManager(client)
	// Beat fast, so an ORPHANED heartbeat goroutine actually rewrites the key
	// within the test. At the production 10m cadence the key's absence right
	// after a panic proves nothing about whether the goroutine is still alive,
	// and that orphan is the whole mechanism of F96.
	lm.SetIntervalsForTest(40*time.Millisecond, 40*time.Millisecond)
	pt := NewProgressTracker(client, repo, 0, 0)
	registry := NewProcessorRegistry()
	registry.Register(&mockProcessor{
		jobType: "transaction_sync",
		processFunc: func(context.Context, *SyncJobPayload) error {
			panic("boom: nil map write in a processor")
		},
	})

	appID := uuid.New()
	job := &entity.SyncJob{
		ID: uuid.New(), AppID: appID, UserID: uuid.New(),
		PartnerAccountID: uuid.New(), JobType: "transaction_sync",
		Status: entity.SyncJobStatusPending, CreatedAt: time.Now().UTC(),
	}
	repo.jobs[job.ID] = job

	if err := Enqueue(ctx, client, &SyncJobPayload{
		JobID: job.ID, AppID: appID, UserID: job.UserID,
		PartnerAccountID: job.PartnerAccountID, JobType: "transaction_sync",
		EnqueuedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	wp := NewWorkerPool("test", RegularQueueKey, 1, client, repo, lm, pt, registry)
	wp.Start(ctx)
	time.Sleep(700 * time.Millisecond)

	// Everything below runs while the pool is STILL RUNNING, deliberately.
	//
	// heartbeatCtx derives from the pool context, so wp.Stop() cancels an
	// orphaned heartbeat goroutine as a side effect — which hides the leak. In
	// production that context lives for the whole process, which is exactly why
	// the orphan survives there. Stopping the pool before asserting made this
	// test pass with the cancel removed.
	if err := lm.DeleteHeartbeat(ctx, job.ID); err != nil {
		t.Fatalf("DeleteHeartbeat: %v", err)
	}
	time.Sleep(250 * time.Millisecond)
	if hasHB, err := lm.HasHeartbeat(ctx, job.ID); err != nil {
		t.Fatalf("HasHeartbeat: %v", err)
	} else if hasHB {
		t.Error("the heartbeat reappeared after being deleted — the goroutine outlived the panic, and a live heartbeat is what both recovery sweeps skip on")
	}

	defer wp.Stop()

	repo.mu.Lock()
	status := repo.jobs[job.ID].Status
	repo.mu.Unlock()

	// 1. Not left mid-flight. `processing` with a live heartbeat is the state
	//    no sweep will ever reclaim.
	if status == entity.SyncJobStatusProcessing {
		t.Error("the job is still `processing` after its processor panicked — no recovery sweep will ever reclaim it")
	}
	if status != entity.SyncJobStatusFailed {
		t.Errorf("status = %q, want failed", status)
	}

	// 3. The lock must be released, or every retry 409s forever.
	holder, err := lm.GetLockHolder(ctx, appID, "transaction_sync")
	if err != nil {
		t.Fatalf("GetLockHolder: %v", err)
	}
	if holder != "" {
		t.Errorf("the lock is still held by %q after a panic — every retry for this app will 409", holder)
	}
}

// The worker itself must survive, which is why the recover exists at all.
// Losing a worker permanently shrinks the pool for the process's lifetime.
func TestWorker_SurvivesAPanicAndKeepsWorking(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()

	repo := newWorkerMockRepo()
	lm := NewLockManager(client)
	pt := NewProgressTracker(client, repo, 0, 0)
	registry := NewProcessorRegistry()

	var seen int
	registry.Register(&mockProcessor{
		jobType: "transaction_sync",
		processFunc: func(context.Context, *SyncJobPayload) error {
			seen++
			if seen == 1 {
				panic("boom")
			}
			return nil
		},
	})

	mk := func() *entity.SyncJob {
		j := &entity.SyncJob{
			ID: uuid.New(), AppID: uuid.New(), UserID: uuid.New(),
			PartnerAccountID: uuid.New(), JobType: "transaction_sync",
			Status: entity.SyncJobStatusPending, CreatedAt: time.Now().UTC(),
		}
		repo.jobs[j.ID] = j
		if err := Enqueue(ctx, client, &SyncJobPayload{
			JobID: j.ID, AppID: j.AppID, UserID: j.UserID,
			PartnerAccountID: j.PartnerAccountID, JobType: "transaction_sync",
			EnqueuedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatalf("Enqueue: %v", err)
		}
		return j
	}

	first := mk()
	second := mk()

	wp := NewWorkerPool("test", RegularQueueKey, 1, client, repo, lm, pt, registry)
	wp.Start(ctx)
	time.Sleep(1200 * time.Millisecond)
	wp.Stop()

	repo.mu.Lock()
	firstStatus := repo.jobs[first.ID].Status
	secondStatus := repo.jobs[second.ID].Status
	repo.mu.Unlock()

	if firstStatus != entity.SyncJobStatusFailed {
		t.Errorf("the panicking job is %q, want failed", firstStatus)
	}
	if secondStatus != entity.SyncJobStatusCompleted {
		t.Errorf("the job after the panic is %q, want completed — the worker did not survive, which the recover exists to prevent", secondStatus)
	}
}
