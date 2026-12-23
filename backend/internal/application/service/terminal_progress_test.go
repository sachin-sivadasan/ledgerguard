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

// A terminal job's final message — "nothing to do", or the "N shops failed"
// count behind a partial_failure — was destroyed two independent ways, so
// there was no one-line fix (F97):
//
//  1. Progress.Message has no DB column: ForceUpdate persists only
//     Total/Completed, so the message lives only in Redis.
//  2. GetJobProgress overlaid Redis ONLY while status == processing, and
//     cleanup deleted the Redis key at termination.
//
// Either alone loses it. Both are asserted.
func terminalProgressFixture(t *testing.T, status entity.SyncJobStatus) (*QueueSyncService, *queue.ProgressTracker, uuid.UUID, *mockSyncJobRepoForProgress) {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { client.Close() })

	jobID := uuid.New()
	repo := &mockSyncJobRepoForProgress{job: &entity.SyncJob{
		ID: jobID, AppID: uuid.New(), JobType: entity.SyncJobTypeStatusSync,
		Status: status, TotalItems: 10, CompletedItems: 7,
		CreatedAt: time.Now().UTC(),
	}}
	pt := queue.NewProgressTracker(client, repo, 0, 0)

	svc := &QueueSyncService{syncJobRepo: repo, progress: pt}
	return svc, pt, jobID, repo
}

// The message must survive the job that produced it.
func TestGetJobProgress_TerminalJobKeepsItsMessage(t *testing.T) {
	for _, status := range []entity.SyncJobStatus{
		entity.SyncJobStatusCompleted,
		entity.SyncJobStatusFailed,
		entity.SyncJobStatusPartialFailure,
	} {
		t.Run(string(status), func(t *testing.T) {
			svc, pt, jobID, _ := terminalProgressFixture(t, status)

			pt.ForceUpdate(context.Background(), jobID, queue.Progress{
				Total: 10, Completed: 7,
				Message: "Updated 7 statuses, 3 shops failed (see logs)",
			})

			got, err := svc.GetJobProgress(context.Background(), jobID)
			if err != nil {
				t.Fatalf("GetJobProgress: %v", err)
			}
			if got.Message == "" {
				t.Errorf("a %s job lost its final message; the \"3 shops failed\" count is unreadable", status)
			}
		})
	}
}

// Cause 2, isolated: the overlay used to be gated on `processing`.
func TestGetJobProgress_OverlaysRedisForTerminalStatuses(t *testing.T) {
	svc, pt, jobID, _ := terminalProgressFixture(t, entity.SyncJobStatusCompleted)

	pt.ForceUpdate(context.Background(), jobID, queue.Progress{
		Total: 10, Completed: 7, Message: "Nothing to do",
	})

	got, err := svc.GetJobProgress(context.Background(), jobID)
	if err != nil {
		t.Fatalf("GetJobProgress: %v", err)
	}
	if got.Message != "Nothing to do" {
		t.Errorf("message = %q; the overlay did not apply to a terminal status", got.Message)
	}
}

// When Redis has expired (past the 2h TTL) the response must fall back to the
// DB's counts rather than blanking them.
func TestGetJobProgress_FallsBackToTheDBWhenRedisIsGone(t *testing.T) {
	svc, _, jobID, _ := terminalProgressFixture(t, entity.SyncJobStatusCompleted)

	got, err := svc.GetJobProgress(context.Background(), jobID)
	if err != nil {
		t.Fatalf("GetJobProgress: %v", err)
	}
	if got.Total != 10 || got.Completed != 7 {
		t.Errorf("got %d/%d with no Redis key, want the DB's 10/7", got.Completed, got.Total)
	}
}
