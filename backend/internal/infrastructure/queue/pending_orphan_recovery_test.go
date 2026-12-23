package queue

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

func pendingJob(age time.Duration, jobType string) *entity.SyncJob {
	return &entity.SyncJob{
		ID:        uuid.New(),
		AppID:     uuid.New(),
		JobType:   jobType,
		Status:    entity.SyncJobStatusPending,
		CreatedAt: time.Now().Add(-age),
	}
}

func queueDepths(t *testing.T, rs *RecoveryService) (int64, int64) {
	t.Helper()
	ctx := context.Background()
	reg, err := rs.client.LLen(ctx, RegularQueueKey).Result()
	if err != nil {
		t.Fatalf("LLen regular: %v", err)
	}
	full, err := rs.client.LLen(ctx, FullSyncQueueKey).Result()
	if err != nil {
		t.Fatalf("LLen full: %v", err)
	}
	return reg, full
}

// A `pending` row with no Redis item behind it blocks its app forever:
// FindActiveByAppIDAndType matches status IN ('pending','processing') with no
// age bound, so EnqueueCatchupSync refuses every later request for that app
// and type — and the nightly catch-up is one full_sync per app (ADR-059), so
// the app stops syncing entirely. Before this, only a process restart cleared
// it; the periodic sweep looked at `processing` rows only (F139).
func TestRecoverOrphanedPending_ReEnqueuesRowWithNoQueueItem(t *testing.T) {
	_, client := setupMiniredis(t)
	repo := newExtendedMockRepo()
	rs := NewRecoveryService(repo, client, NewLockManager(client), time.Minute)

	orphan := pendingJob(3*time.Hour, entity.SyncJobTypeFullSync)
	repo.jobs[orphan.ID] = orphan

	if reg, full := queueDepths(t, rs); reg != 0 || full != 0 {
		t.Fatalf("queues started non-empty (%d, %d)", reg, full)
	}

	rs.recoverStuckJobs(context.Background())

	_, full := queueDepths(t, rs)
	if full != 1 {
		t.Fatalf("full_sync queue holds %d items after recovery, want 1 — the orphaned row is still blocking its app", full)
	}
}

// The full_sync queue is drained by a single worker, so a legitimate backlog
// can leave a row pending for hours. Re-enqueueing one of those would run the
// same sync twice, which is why membership is checked against Redis rather
// than age alone.
func TestRecoverOrphanedPending_LeavesQueuedJobAlone(t *testing.T) {
	_, client := setupMiniredis(t)
	repo := newExtendedMockRepo()
	rs := NewRecoveryService(repo, client, NewLockManager(client), time.Minute)

	backlogged := pendingJob(3*time.Hour, entity.SyncJobTypeFullSync)
	repo.jobs[backlogged.ID] = backlogged

	// Its queue item is still there — it is simply waiting its turn.
	if err := Enqueue(context.Background(), client, &SyncJobPayload{
		JobID:   backlogged.ID,
		AppID:   backlogged.AppID,
		JobType: backlogged.JobType,
	}); err != nil {
		t.Fatalf("seed enqueue: %v", err)
	}

	rs.recoverStuckJobs(context.Background())

	if _, full := queueDepths(t, rs); full != 1 {
		t.Errorf("full_sync queue holds %d items, want 1 — a backlogged job was duplicated", full)
	}
}

// The window between Create and Enqueue is one Redis round trip, and a row
// inside it looks exactly like an orphan. Age is what tells them apart.
func TestRecoverOrphanedPending_IgnoresFreshRow(t *testing.T) {
	_, client := setupMiniredis(t)
	repo := newExtendedMockRepo()
	rs := NewRecoveryService(repo, client, NewLockManager(client), time.Minute)

	fresh := pendingJob(5*time.Second, entity.SyncJobTypeFullSync)
	repo.jobs[fresh.ID] = fresh

	rs.recoverStuckJobs(context.Background())

	if _, full := queueDepths(t, rs); full != 0 {
		t.Errorf("a row created 5s ago was re-enqueued (%d items); the real enqueue is still in flight", full)
	}
}

// The recovered payload must carry the lookback window. It is not derivable
// from anything else on the row, and TransactionProcessor reads 0 as
// SyncHistoryStart — so losing it turns a small nightly delta into a
// full-history re-fetch for every app recovery touches (F138).
func TestRecoverOrphanedPending_CarriesLookbackDays(t *testing.T) {
	_, client := setupMiniredis(t)
	repo := newExtendedMockRepo()
	rs := NewRecoveryService(repo, client, NewLockManager(client), time.Minute)

	orphan := pendingJob(3*time.Hour, entity.SyncJobTypeFullSync)
	orphan.LookbackDays = 7
	repo.jobs[orphan.ID] = orphan

	rs.recoverStuckJobs(context.Background())

	payload, err := Dequeue(context.Background(), client, FullSyncQueueKey, time.Second)
	if err != nil || payload == nil {
		t.Fatalf("nothing was re-enqueued (err=%v)", err)
	}
	if payload.LookbackDays != 7 {
		t.Errorf("recovered payload carries LookbackDays=%d, want 7 — 0 means re-fetch all history", payload.LookbackDays)
	}
	if payload.JobID != orphan.ID {
		t.Errorf("recovered payload is for job %s, want %s", payload.JobID, orphan.ID)
	}
}
