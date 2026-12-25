package scheduler

import (
	"context"
	"strings"
	"testing"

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
