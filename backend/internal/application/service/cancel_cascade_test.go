package service

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"
)

type cancelRepo struct {
	mockSyncJobRepoForProgress
	jobs     map[uuid.UUID]*entity.SyncJob
	children []*entity.SyncJob
	statuses map[uuid.UUID]entity.SyncJobStatus
}

func (r *cancelRepo) FindByID(_ context.Context, id uuid.UUID) (*entity.SyncJob, error) {
	return r.jobs[id], nil
}
func (r *cancelRepo) FindByParentJobID(context.Context, uuid.UUID) ([]*entity.SyncJob, error) {
	return r.children, nil
}
func (r *cancelRepo) UpdateStatus(_ context.Context, id uuid.UUID, st entity.SyncJobStatus) error {
	r.statuses[id] = st
	if j, ok := r.jobs[id]; ok {
		j.Status = st
	}
	return nil
}

// Cancelling a full sync wrote `cancelled` to the PARENT only; children got a
// Redis flag. Their processor returns "job cancelled", the worker skips
// MarkFailed, and cleanup removes the heartbeat — leaving a `processing` row
// with no heartbeat, which is exactly the signature both recovery sweeps
// reclaim. The cancelled work re-ran within 2h or at the next boot (F95).
func TestCancelJob_WritesCancelledToChildren(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	defer mr.Close()
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer client.Close()

	appID := uuid.New()
	parent := &entity.SyncJob{ID: uuid.New(), AppID: appID, JobType: entity.SyncJobTypeFullSync,
		Status: entity.SyncJobStatusProcessing, CreatedAt: time.Now().UTC()}

	running := &entity.SyncJob{ID: uuid.New(), AppID: appID, JobType: entity.SyncJobTypeTransactionSync,
		Status: entity.SyncJobStatusProcessing, ParentJobID: &parent.ID}
	alreadyDone := &entity.SyncJob{ID: uuid.New(), AppID: appID, JobType: entity.SyncJobTypeEventSync,
		Status: entity.SyncJobStatusCompleted, ParentJobID: &parent.ID}

	repo := &cancelRepo{
		jobs:     map[uuid.UUID]*entity.SyncJob{parent.ID: parent},
		children: []*entity.SyncJob{running, alreadyDone},
		statuses: map[uuid.UUID]entity.SyncJobStatus{},
	}
	svc := &QueueSyncService{syncJobRepo: repo, lockManager: queue.NewLockManager(client)}

	if err := svc.CancelJob(context.Background(), parent.ID); err != nil {
		t.Fatalf("CancelJob: %v", err)
	}

	if repo.statuses[running.ID] != entity.SyncJobStatusCancelled {
		t.Errorf("the running child is %q, want cancelled — a `processing` row with no heartbeat is what the recovery sweeps re-run",
			repo.statuses[running.ID])
	}
	// A child that already finished must keep its real outcome.
	if st, written := repo.statuses[alreadyDone.ID]; written {
		t.Errorf("an already-completed child was overwritten with %q", st)
	}
	if repo.statuses[parent.ID] != entity.SyncJobStatusCancelled {
		t.Errorf("the parent is %q, want cancelled", repo.statuses[parent.ID])
	}
}
