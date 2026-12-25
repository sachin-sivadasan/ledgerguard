package queue

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

// extendedMockRepo adds stateful tracking for recovery tests
type extendedMockRepo struct {
	mockSyncJobRepo
	jobs       map[uuid.UUID]*entity.SyncJob
	statusHist []entity.SyncJobStatus

	// onMarkPendingIfProcessing, when set, runs after MarkPendingIfProcessing
	// updates its target job. It exists so a test can model real wall-clock time
	// elapsing during recovery's per-job work (DB writes, logging) between when
	// pass 1 snapshots heartbeat state for ALL stale jobs and when pass 2 gets
	// around to releasing a LATER job's lock — e.g. a different job's worker
	// posting its heartbeat while recovery is busy re-enqueuing an earlier one.
	onMarkPendingIfProcessing func(id uuid.UUID)

	// onMarkFailed is the same idea for the child-job branch of
	// RecoverOnStartup's second pass, which calls MarkFailed instead of
	// MarkPendingIfProcessing/reEnqueueJob.
	onMarkFailed    func(id uuid.UUID)
	markFailedCalls map[uuid.UUID]int
}

func newExtendedMockRepo() *extendedMockRepo {
	return &extendedMockRepo{
		mockSyncJobRepo: mockSyncJobRepo{progressUpdates: make(map[uuid.UUID][2]int)},
		jobs:            make(map[uuid.UUID]*entity.SyncJob),
		markFailedCalls: make(map[uuid.UUID]int),
	}
}

func (m *extendedMockRepo) MarkFailed(_ context.Context, id uuid.UUID, _ string) error {
	m.markFailedCalls[id]++
	if j, ok := m.jobs[id]; ok {
		j.Status = entity.SyncJobStatusFailed
		m.statusHist = append(m.statusHist, entity.SyncJobStatusFailed)
	}
	if m.onMarkFailed != nil {
		m.onMarkFailed(id)
	}
	return nil
}

// FindByStatus returns matching jobs ordered by CreatedAt ascending. The
// production repository query would have a stable order (e.g. an ORDER BY); this
// mock ranged over a map before, which randomizes Go's iteration order and made
// any test relying on pass-2 processing order flaky.
func (m *extendedMockRepo) FindByStatus(_ context.Context, status entity.SyncJobStatus) ([]*entity.SyncJob, error) {
	var result []*entity.SyncJob
	for _, j := range m.jobs {
		if j.Status == status {
			result = append(result, j)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt.Before(result[j].CreatedAt)
	})
	return result, nil
}

func (m *extendedMockRepo) UpdateStatus(_ context.Context, id uuid.UUID, status entity.SyncJobStatus) error {
	if j, ok := m.jobs[id]; ok {
		j.Status = status
		m.statusHist = append(m.statusHist, status)
	}
	return nil
}

func (m *extendedMockRepo) MarkPendingIfProcessing(_ context.Context, id uuid.UUID) error {
	if j, ok := m.jobs[id]; ok {
		if j.Status == entity.SyncJobStatusProcessing {
			j.Status = entity.SyncJobStatusPending
			j.WorkerID = ""
			j.StartedAt = nil
			m.statusHist = append(m.statusHist, entity.SyncJobStatusPending)
		}
	}
	if m.onMarkPendingIfProcessing != nil {
		m.onMarkPendingIfProcessing(id)
	}
	return nil
}

func TestRecoverOnStartup_ReEnqueuesPendingJobs(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	repo := newExtendedMockRepo()

	// Add a pending job
	pendingJob := &entity.SyncJob{
		ID:               uuid.New(),
		AppID:            uuid.New(),
		UserID:           uuid.New(),
		PartnerAccountID: uuid.New(),
		JobType:          "transaction_sync",
		Status:           entity.SyncJobStatusPending,
		CreatedAt:        time.Now().UTC(),
	}
	repo.jobs[pendingJob.ID] = pendingJob

	rs := NewRecoveryService(repo, client, lm, 10*time.Minute)
	rs.RecoverOnStartup(ctx)

	// Job should have been re-enqueued to Redis
	got, err := Dequeue(ctx, client, RegularQueueKey, 1*time.Second)
	if err != nil {
		t.Fatalf("Dequeue failed: %v", err)
	}
	if got == nil {
		t.Fatal("Expected pending job to be re-enqueued")
	}
	if got.JobID != pendingJob.ID {
		t.Errorf("Job ID mismatch: got %s, want %s", got.JobID, pendingJob.ID)
	}
}

func TestRecoverOnStartup_ReEnqueuesProcessingWithoutHeartbeat(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	repo := newExtendedMockRepo()

	// Add a processing job with no heartbeat
	processingJob := &entity.SyncJob{
		ID:               uuid.New(),
		AppID:            uuid.New(),
		UserID:           uuid.New(),
		PartnerAccountID: uuid.New(),
		JobType:          "transaction_sync",
		Status:           entity.SyncJobStatusProcessing,
		CreatedAt:        time.Now().UTC(),
	}
	repo.jobs[processingJob.ID] = processingJob

	rs := NewRecoveryService(repo, client, lm, 10*time.Minute)
	rs.RecoverOnStartup(ctx)

	// Should be re-enqueued (no heartbeat)
	got, err := Dequeue(ctx, client, RegularQueueKey, 1*time.Second)
	if err != nil {
		t.Fatalf("Dequeue failed: %v", err)
	}
	if got == nil {
		t.Fatal("Expected processing job without heartbeat to be re-enqueued")
	}

	// Status should have been reset to pending
	if processingJob.Status != entity.SyncJobStatusPending {
		t.Errorf("Expected status reset to pending, got %s", processingJob.Status)
	}
}

func TestRecoverOnStartup_SkipsProcessingWithHeartbeat(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	repo := newExtendedMockRepo()

	// Add a processing job WITH heartbeat
	aliveJob := &entity.SyncJob{
		ID:               uuid.New(),
		AppID:            uuid.New(),
		UserID:           uuid.New(),
		PartnerAccountID: uuid.New(),
		JobType:          "transaction_sync",
		Status:           entity.SyncJobStatusProcessing,
		CreatedAt:        time.Now().UTC(),
	}
	repo.jobs[aliveJob.ID] = aliveJob

	// Write heartbeat
	_ = lm.Heartbeat(ctx, aliveJob.ID)

	rs := NewRecoveryService(repo, client, lm, 10*time.Minute)
	rs.RecoverOnStartup(ctx)

	// Queue should be empty — alive job should NOT be re-enqueued
	got, err := Dequeue(ctx, client, RegularQueueKey, 100*time.Millisecond)
	if err != nil {
		t.Fatalf("Dequeue failed: %v", err)
	}
	if got != nil {
		t.Error("Expected alive processing job to NOT be re-enqueued")
	}

	// Status should still be processing
	if aliveJob.Status != entity.SyncJobStatusProcessing {
		t.Errorf("Expected status to remain processing, got %s", aliveJob.Status)
	}
}
