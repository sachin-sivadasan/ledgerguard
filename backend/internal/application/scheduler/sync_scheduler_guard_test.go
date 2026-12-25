package scheduler

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
)

// TestSyncSchedulerRefusesToStart verifies that SyncScheduler.Start returns an error
// naming QUEUE_ENABLED and stating that SyncService has no mutual exclusion.
//
// SyncService is dead code when Queue.Enabled=true; it only runs when
// Queue.Enabled=false. Because SyncService contains no lock manager, running it
// unsafely as a scheduler would corrupt the ledger in a multi-instance setup.
// The refusal guards the deployment against one env-var flip away from that defect.
func TestSyncSchedulerRefusesToStart(t *testing.T) {
	ctx := context.Background()
	repo := &stubPartnerRepoForSync{}

	// SyncService is passed nil because Start() now refuses immediately without
	// using it. This test verifies the guard is in place.
	scheduler := NewSyncScheduler(nil, repo)
	err := scheduler.Start(ctx)

	if err == nil {
		t.Fatal("Start() returned nil; it must refuse to start")
	}

	errMsg := err.Error()

	// Verify the error message names QUEUE_ENABLED.
	if !strings.Contains(errMsg, "QUEUE_ENABLED") {
		t.Errorf("error message must name 'QUEUE_ENABLED' but got: %s", errMsg)
	}

	// Verify the error message states the reason: no mutual exclusion.
	if !strings.Contains(errMsg, "no mutual exclusion") {
		t.Errorf("error message must state 'no mutual exclusion' but got: %s", errMsg)
	}
}

// Minimal stub implementations for PartnerAccountRepository.
type stubPartnerRepoForSync struct{}

func (s *stubPartnerRepoForSync) Create(ctx context.Context, a *entity.PartnerAccount) error {
	return nil
}

func (s *stubPartnerRepoForSync) Update(ctx context.Context, a *entity.PartnerAccount) error {
	return nil
}

func (s *stubPartnerRepoForSync) Delete(ctx context.Context, userID uuid.UUID) error {
	return nil
}

func (s *stubPartnerRepoForSync) FindByID(ctx context.Context, id uuid.UUID) (*entity.PartnerAccount, error) {
	return nil, nil
}

func (s *stubPartnerRepoForSync) FindByUserID(ctx context.Context, userID uuid.UUID) (*entity.PartnerAccount, error) {
	return nil, nil
}

func (s *stubPartnerRepoForSync) FindByOrgID(ctx context.Context, orgID uuid.UUID) (*entity.PartnerAccount, error) {
	return nil, nil
}

func (s *stubPartnerRepoForSync) FindByPartnerID(ctx context.Context, partnerID string) (*entity.PartnerAccount, error) {
	return nil, nil
}

func (s *stubPartnerRepoForSync) GetAllIDs(ctx context.Context) ([]uuid.UUID, error) {
	return nil, nil
}

var _ repository.PartnerAccountRepository = (*stubPartnerRepoForSync)(nil)

// TestSyncSchedulerStop_NeverStartedReturnsImmediately pins NON-BLOCKING
// finding 1 from the whole-branch review: Start() always refuses (see its
// comment), so run() never runs and doneCh is never closed. Stop() used to
// unconditionally close(stopCh) and then block on <-doneCh — a guaranteed
// deadlock for any caller that reaches Stop() without run() having started.
// That was unreachable in practice only because main.go's refusal from
// Start() aborts boot before the drain list (which calls Stop() with no
// timeout) is ever built. This test calls Stop() directly, with nothing else
// running, and requires it to return.
func TestSyncSchedulerStop_NeverStartedReturnsImmediately(t *testing.T) {
	repo := &stubPartnerRepoForSync{}
	scheduler := NewSyncScheduler(nil, repo)

	done := make(chan struct{})
	go func() {
		scheduler.Stop()
		close(done)
	}()

	select {
	case <-done:
		// Stop() returned — correct.
	case <-time.After(2 * time.Second):
		t.Fatal("Stop() deadlocked on a scheduler whose run() never started")
	}
}

// TestSyncSchedulerStop_AfterRunStopsCleanly is the companion case: once
// run() has actually started (and so will eventually close doneCh), Stop()
// must still synchronize with its shutdown rather than returning early for
// every caller.
func TestSyncSchedulerStop_AfterRunStopsCleanly(t *testing.T) {
	repo := &stubPartnerRepoForSync{}
	scheduler := NewSyncScheduler(nil, repo)
	// A long interval: a 12h ticker never fires during the test, so the
	// first (synchronous) tick and the stopCh case are the only paths that
	// can execute.
	scheduler.syncService = nil

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	runDone := make(chan struct{})
	go func() {
		scheduler.run(ctx)
		close(runDone)
	}()

	// Give run() a moment to reach the started.Store(true) and the select loop.
	time.Sleep(20 * time.Millisecond)

	stopDone := make(chan struct{})
	go func() {
		scheduler.Stop()
		close(stopDone)
	}()

	select {
	case <-stopDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop() did not return after a started scheduler was stopped")
	}

	select {
	case <-runDone:
	case <-time.After(2 * time.Second):
		t.Fatal("run() did not exit after Stop() closed stopCh")
	}
}
