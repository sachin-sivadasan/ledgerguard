package queue

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

// A recovered job must come back with its lookback window intact.
//
// RecoveryService rebuilds the Redis payload field-by-field from the sync_jobs
// row. LookbackDays lived only in the payload, not in the table, so every
// recovery path — a crash, a kill, a deploy, a Redis flush — silently returned
// the job with LookbackDays 0. TransactionProcessor treats 0 as
// SyncHistoryStart, i.e. "fetch the app's entire history".
//
// That is the exact defect this PR exists to prevent, reintroduced on the one
// path nobody watches. A full re-fetch SUCCEEDS; it is just slow and burns
// Partner API quota, and nothing measures either — so it would never have been
// noticed. A deploy during the 03:00 catch-up window is the common trigger
// (F138).
func TestRecoveryService_PreservesTheLookbackWindow(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })

	const lookback = 2
	job := entity.NewSyncJob(uuid.New(), uuid.New(), uuid.New(), entity.SyncJobTypeTransactionSync, 0)
	job.LookbackDays = lookback
	job.Status = entity.SyncJobStatusPending

	repo := &mockSyncJobRepo{}
	rs := NewRecoveryService(repo, client, NewLockManager(client), time.Minute)

	if err := rs.reEnqueueJob(context.Background(), job); err != nil {
		t.Fatalf("reEnqueueJob: %v", err)
	}

	raw, err := client.LRange(context.Background(), QueueKeyForJobType(job.JobType), 0, -1).Result()
	if err != nil || len(raw) != 1 {
		t.Fatalf("expected 1 re-enqueued payload, got %d (err=%v)", len(raw), err)
	}
	var payload SyncJobPayload
	if err := json.Unmarshal([]byte(raw[0]), &payload); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if payload.LookbackDays != lookback {
		t.Errorf("recovered payload has lookback_days %d, want %d — the job comes back as a full-history re-fetch, silently",
			payload.LookbackDays, lookback)
	}
}
