package processors

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"
)

// terminateChildren puts every child of any parent into `status`, except the
// first `completed` of them, which are completed. Returns how many it touched.
func (m *mockSyncJobRepo) terminateChildren(completed int, status entity.SyncJobStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	for _, j := range m.jobs {
		if j.ParentJobID == nil {
			continue
		}
		if completed > 0 {
			j.Status = entity.SyncJobStatusCompleted
			completed--
		} else {
			j.Status = status
		}
		j.CompletedAt = &now
	}
}

func runFullSync(t *testing.T, finish func(*mockSyncJobRepo)) (*mockSyncJobRepo, uuid.UUID, error) {
	t.Helper()
	client, lm, pt := setupRedis(t)
	syncJobRepo := newMockSyncJobRepo()

	appID, userID, partnerID := uuid.New(), uuid.New(), uuid.New()
	parent := entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeFullSync, 0)
	syncJobRepo.jobs[parent.ID] = parent

	payload := &queue.SyncJobPayload{
		JobID: parent.ID, AppID: appID, UserID: userID,
		PartnerAccountID: partnerID, JobType: entity.SyncJobTypeFullSync,
		EnqueuedAt: time.Now().UTC(),
	}

	p := NewFullSyncProcessor(syncJobRepo, client, lm, pt)
	p.SetPollInterval(10 * time.Millisecond)
	p.SetChildTimeout(5 * time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	done := make(chan struct{})
	go func() {
		defer close(done)
		// Children are created across three waves; keep settling them until
		// Process returns, otherwise it blocks in a later wave.
		for {
			select {
			case <-done:
				return
			case <-time.After(60 * time.Millisecond):
				finish(syncJobRepo)
			case <-ctx.Done():
				return
			}
		}
	}()

	err := p.Process(ctx, payload)
	return syncJobRepo, parent.ID, err
}

// A CANCELLED child means a wave did not run. The scan matched `failed` only,
// so the parent reported a clean sync over a skipped wave (F141).
func TestFullSync_CancelledChildIsNotACleanSync(t *testing.T) {
	_, _, err := runFullSync(t, func(r *mockSyncJobRepo) {
		r.terminateChildren(1, entity.SyncJobStatusCancelled)
	})

	if !errors.Is(err, queue.ErrPartialFailure) {
		t.Fatalf("Process returned %v; a cancelled child must report partial failure, not success", err)
	}
}

// The whole point: partial_failure has to survive the worker. The processor
// used to write it and return nil, and the worker's MarkCompleted overwrote it
// on the next line — so the status was written on every partial sync and
// observable on none.
func TestFullSync_PartialFailureIsNotSwallowedAsCompleted(t *testing.T) {
	_, _, err := runFullSync(t, func(r *mockSyncJobRepo) {
		r.terminateChildren(1, entity.SyncJobStatusFailed)
	})
	if !errors.Is(err, queue.ErrPartialFailure) {
		t.Fatalf("Process returned %v, want ErrPartialFailure", err)
	}
	// An error that is not the sentinel would make the worker call MarkFailed,
	// which is also wrong: the parent's own work succeeded.
	if err.Error() == "" {
		t.Error("the sentinel carries no detail about which children failed")
	}
}

// All children completed → a clean sync, and no sentinel.
func TestFullSync_AllChildrenCompleteIsClean(t *testing.T) {
	_, _, err := runFullSync(t, func(r *mockSyncJobRepo) {
		r.completeChildren()
	})
	if err != nil {
		t.Fatalf("a sync whose children all completed returned %v", err)
	}
}

// RecoverOnStartup marks a recovered parent's PREVIOUS children failed
// ("parent recovered — will be recreated") before the re-run recreates them.
// FindByParentJobID returns both generations, so scanning all of them reported
// every recovered sync as partial however cleanly the re-run went (F141).
func TestFullSync_IgnoresChildrenFromAnEarlierRun(t *testing.T) {
	client, lm, pt := setupRedis(t)
	syncJobRepo := newMockSyncJobRepo()

	appID, userID, partnerID := uuid.New(), uuid.New(), uuid.New()
	parent := entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeFullSync, 0)
	syncJobRepo.jobs[parent.ID] = parent

	// A previous run's child, left failed by recovery.
	stale := entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeTransactionSync, 0)
	stale.ParentJobID = &parent.ID
	stale.Status = entity.SyncJobStatusFailed
	stale.ErrorMessage = "parent recovered — will be recreated"
	syncJobRepo.jobs[stale.ID] = stale

	payload := &queue.SyncJobPayload{
		JobID: parent.ID, AppID: appID, UserID: userID,
		PartnerAccountID: partnerID, JobType: entity.SyncJobTypeFullSync,
		EnqueuedAt: time.Now().UTC(),
	}
	p := NewFullSyncProcessor(syncJobRepo, client, lm, pt)
	p.SetPollInterval(10 * time.Millisecond)
	p.SetChildTimeout(5 * time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	staleID := stale.ID
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(60 * time.Millisecond):
				// Complete only the children THIS run created; leave the stale
				// one failed.
				syncJobRepo.mu.Lock()
				now := time.Now().UTC()
				for id, j := range syncJobRepo.jobs {
					if j.ParentJobID != nil && id != staleID {
						j.Status = entity.SyncJobStatusCompleted
						j.CompletedAt = &now
					}
				}
				syncJobRepo.mu.Unlock()
			}
		}
	}()
	err := p.Process(ctx, payload)
	close(stop)

	if errors.Is(err, queue.ErrPartialFailure) {
		t.Fatalf("a clean re-run was reported as partial because a PREVIOUS run's child is still recorded as failed: %v", err)
	}
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
