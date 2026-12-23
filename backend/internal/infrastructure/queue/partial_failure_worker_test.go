package queue

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

// runWorkerOnce runs one job through a real worker pool with a processor that
// returns procErr, and reports the status the job ended in.
func runWorkerOnce(t *testing.T, procErr error) entity.SyncJobStatus {
	t.Helper()
	_, client := setupMiniredis(t)
	ctx := context.Background()

	repo := newWorkerMockRepo()
	lm := NewLockManager(client)
	pt := NewProgressTracker(client, repo, 0, 0)
	registry := NewProcessorRegistry()
	registry.Register(&mockProcessor{jobType: "full_sync", processErr: procErr})

	job := &entity.SyncJob{
		ID: uuid.New(), AppID: uuid.New(), UserID: uuid.New(),
		PartnerAccountID: uuid.New(), JobType: "full_sync",
		Status: entity.SyncJobStatusPending, CreatedAt: time.Now().UTC(),
	}
	repo.jobs[job.ID] = job

	if err := Enqueue(ctx, client, &SyncJobPayload{
		JobID: job.ID, AppID: job.AppID, UserID: job.UserID,
		PartnerAccountID: job.PartnerAccountID, JobType: "full_sync",
		EnqueuedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	wp := NewWorkerPool("test", FullSyncQueueKey, 1, client, repo, lm, pt, registry)
	wp.Start(ctx)
	time.Sleep(500 * time.Millisecond)
	wp.Stop()

	repo.mu.Lock()
	defer repo.mu.Unlock()
	return repo.jobs[job.ID].Status
}

// partial_failure was written by FullSyncProcessor and then immediately
// overwritten: Process set the status and returned UpdateStatus's nil, so the
// worker took the success branch and called MarkCompleted on the next line.
// The status was therefore written on every partial sync and observable on
// none — which is why nothing read it (F141).
func TestWorker_PartialFailureSurvives(t *testing.T) {
	got := runWorkerOnce(t, fmt.Errorf("2 of 6 children did not complete: %w", ErrPartialFailure))

	if got == entity.SyncJobStatusCompleted {
		t.Fatal("a partial sync was recorded as completed — the worker overwrote the status")
	}
	if got != entity.SyncJobStatusPartialFailure {
		t.Errorf("status = %q, want partial_failure", got)
	}
}

// A partial failure is not a failed job: the parent's own work succeeded. If
// the worker took the generic error path it would record `failed`, which would
// make a sync that produced most of its data look like one that produced none.
func TestWorker_PartialFailureIsNotFailed(t *testing.T) {
	if got := runWorkerOnce(t, fmt.Errorf("wrapped: %w", ErrPartialFailure)); got == entity.SyncJobStatusFailed {
		t.Error("a partial failure was recorded as a total failure")
	}
}

// An ordinary error must still produce `failed` — the new branch must not
// swallow real failures.
func TestWorker_OrdinaryErrorStillFails(t *testing.T) {
	if got := runWorkerOnce(t, fmt.Errorf("partner api 500")); got != entity.SyncJobStatusFailed {
		t.Errorf("an ordinary processor error produced %q, want failed", got)
	}
}

func TestWorker_SuccessStillCompletes(t *testing.T) {
	if got := runWorkerOnce(t, nil); got != entity.SyncJobStatusCompleted {
		t.Errorf("a clean run produced %q, want completed", got)
	}
}
