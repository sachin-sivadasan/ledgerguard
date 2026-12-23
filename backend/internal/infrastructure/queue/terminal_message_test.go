package queue

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

// Cause 1 of F97 in isolation.
//
// cleanup used to delete the progress key at termination, destroying the
// job's final message at exactly the moment it became worth asking about -
// "nothing to do", or the "N shops failed" count behind a partial_failure.
// Progress.Message has no DB column, so the key's 2h TTL is that message's
// entire lifetime.
//
// The other cause (GetJobProgress overlaying Redis only while processing) is
// asserted separately in the service package: either alone loses the message,
// which is why the finding says there is no one-line fix.
func TestCleanupLeavesProgressKey(t *testing.T) {
	_, client := setupMiniredis(t)
	repo := newWorkerMockRepo()
	pt := NewProgressTracker(client, repo, 0, 0)
	jobID := uuid.New()
	pt.ForceUpdate(context.Background(), jobID, Progress{Total: 1, Completed: 1, Message: "Nothing to do"})

	wp := &WorkerPool{progress: pt, lockManager: NewLockManager(client), syncJobRepo: repo}
	wp.cleanup(context.Background(), jobID, &SyncJobPayload{JobID: jobID, AppID: uuid.New(), JobType: "x"}, "w1")

	p, err := pt.GetProgress(context.Background(), jobID)
	if err != nil {
		t.Fatalf("GetProgress: %v", err)
	}
	if p == nil || p.Message != "Nothing to do" {
		t.Errorf("cleanup destroyed the terminal message (got %+v)", p)
	}
}

// A cancelled job must end TERMINAL, not `processing`.
//
// Skipping MarkFailed is right — a cancelled job did not fail — but writing
// nothing left the row `processing`, and cleanup then removed the heartbeat.
// That pair is exactly what both recovery sweeps reclaim, so the cancelled
// work re-ran within 2h or at the next boot (F95).
func TestWorker_CancelledJobEndsTerminal(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()

	repo := newWorkerMockRepo()
	lm := NewLockManager(client)
	pt := NewProgressTracker(client, repo, 0, 0)
	registry := NewProcessorRegistry()
	registry.Register(&mockProcessor{
		jobType: "transaction_sync",
		processFunc: func(context.Context, *SyncJobPayload) error {
			return errors.New("job cancelled")
		},
	})

	job := &entity.SyncJob{
		ID: uuid.New(), AppID: uuid.New(), UserID: uuid.New(),
		PartnerAccountID: uuid.New(), JobType: "transaction_sync",
		Status: entity.SyncJobStatusPending, CreatedAt: time.Now().UTC(),
	}
	repo.jobs[job.ID] = job

	// The cancellation flag is what the worker checks.
	if err := lm.RequestCancellation(ctx, job.ID); err != nil {
		t.Fatalf("RequestCancellation: %v", err)
	}
	if err := Enqueue(ctx, client, &SyncJobPayload{
		JobID: job.ID, AppID: job.AppID, UserID: job.UserID,
		PartnerAccountID: job.PartnerAccountID, JobType: "transaction_sync",
		EnqueuedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	wp := NewWorkerPool("test", RegularQueueKey, 1, client, repo, lm, pt, registry)
	wp.Start(ctx)
	time.Sleep(700 * time.Millisecond)
	wp.Stop()

	repo.mu.Lock()
	status := repo.jobs[job.ID].Status
	repo.mu.Unlock()

	if status == entity.SyncJobStatusProcessing {
		t.Error("a cancelled job was left `processing`; with its heartbeat gone, both recovery sweeps will re-run it")
	}
	if status == entity.SyncJobStatusFailed {
		t.Error("a cancelled job was recorded as failed")
	}
	if status != entity.SyncJobStatusCancelled {
		t.Errorf("status = %q, want cancelled", status)
	}
}
