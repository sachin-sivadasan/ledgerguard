package processors

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/external"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"
)

type recordingReadModelBuilder struct {
	mu      sync.Mutex
	appIDs  []uuid.UUID
	failErr error
}

func (b *recordingReadModelBuilder) RebuildForApp(_ context.Context, appID uuid.UUID) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.appIDs = append(b.appIDs, appID)
	return b.failErr
}

func (b *recordingReadModelBuilder) calls() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.appIDs)
}

// statusSyncFixture builds a status_sync run over one ACTIVE, currently-paid
// subscription, driven by whatever events the caller supplies.
func statusSyncFixture(t *testing.T, events []external.AppEvent) (*StatusProcessor, *mockSubRepo, *recordingReadModelBuilder, *queue.SyncJobPayload, uuid.UUID) {
	t.Helper()
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, partnerRepo, decryptor := setupProcessorContext(t)

	now := time.Now().UTC()
	lastCharge := now.AddDate(0, 0, -3)
	nextCharge := now.AddDate(0, 0, 27)

	syncJobRepo := newMockSyncJobRepo()
	subRepo := &mockSubRepo{
		subs: []*entity.Subscription{{
			ID:                      uuid.New(),
			AppID:                   appID,
			ShopifyShopGID:          "gid://shopify/Shop/1",
			Status:                  "ACTIVE",
			RiskState:               valueobject.RiskStateSafe,
			BasePriceCents:          4900,
			BillingInterval:         valueobject.BillingIntervalMonthly,
			LastRecurringChargeDate: &lastCharge,
			ExpectedNextChargeDate:  &nextCharge,
		}},
	}

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeStatusSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeStatusSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	builder := &recordingReadModelBuilder{}
	p := NewStatusProcessor(&mockEventFetcher{events: events}, subRepo, appRepo, partnerRepo,
		decryptor, syncJobRepo, lm, pt).WithReadModelBuilder(builder)

	return p, subRepo, builder, payload, appID
}

// The Revenue API read model is built in transaction_sync (Wave 1) and was
// never rebuilt after status_sync (Wave 2) corrected anything. So a store this
// wave moves to FROZEN was still published to paying API consumers as
// is_paid_current_cycle = true, until the NEXT night's Wave 1 (F136).
func TestStatusProcessor_RepublishesReadModelAfterCorrection(t *testing.T) {
	now := time.Now().UTC()
	p, subRepo, builder, payload, appID := statusSyncFixture(t, []external.AppEvent{
		{Type: "SUBSCRIPTION_CHARGE_FROZEN", OccurredAt: now.Add(-1 * time.Hour)},
	})

	if err := p.Process(context.Background(), payload); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// Guard: if the wave corrected nothing, this test proves nothing about
	// republishing.
	if len(subRepo.upserted) == 0 || subRepo.upserted[0].Status != "FROZEN" {
		t.Fatalf("the wave did not actually correct a status (upserts=%d); the republish assertion would be vacuous", len(subRepo.upserted))
	}

	if builder.calls() != 1 {
		t.Fatalf("read model rebuilt %d times after a status correction, want 1 — API consumers keep reading the pre-correction values", builder.calls())
	}
	if builder.appIDs[0] != appID {
		t.Errorf("rebuilt app %s, want %s", builder.appIDs[0], appID)
	}
}

// Nothing changed → the read model already matches, and a rebuild per app per
// night is not free.
func TestStatusProcessor_SkipsRepublishWhenNothingChanged(t *testing.T) {
	now := time.Now().UTC()
	// An ACTIVE event against an already-ACTIVE subscription: no correction.
	p, subRepo, builder, payload, _ := statusSyncFixture(t, []external.AppEvent{
		{Type: "SUBSCRIPTION_CHARGE_ACTIVATED", OccurredAt: now.Add(-1 * time.Hour)},
	})

	if err := p.Process(context.Background(), payload); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(subRepo.upserted) != 0 {
		t.Skipf("fixture produced a write (%d); this test only means something when the wave is a no-op", len(subRepo.upserted))
	}
	if builder.calls() != 0 {
		t.Errorf("read model rebuilt %d times for a wave that changed nothing", builder.calls())
	}
}

// A failed republish must not fail the sync — matching Wave 1 — but the status
// correction itself must still have been persisted.
func TestStatusProcessor_RepublishFailureIsNonFatal(t *testing.T) {
	now := time.Now().UTC()
	p, subRepo, builder, payload, _ := statusSyncFixture(t, []external.AppEvent{
		{Type: "SUBSCRIPTION_CHARGE_FROZEN", OccurredAt: now.Add(-1 * time.Hour)},
	})
	builder.failErr = errors.New("read model db down")

	if err := p.Process(context.Background(), payload); err != nil {
		t.Fatalf("a read-model failure failed the whole status sync: %v", err)
	}
	if len(subRepo.upserted) == 0 || subRepo.upserted[0].Status != "FROZEN" {
		t.Error("the status correction was lost when the republish failed")
	}
}
