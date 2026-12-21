package service

import (
	"context"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// mockSubscriptionRepoForDemo records what ReplaceForApp was handed, which is
// what the ledger rebuild stores and therefore what the demo app shows. Shared by
// the fixture and DemoService tests.
type mockSubscriptionRepoForDemo struct {
	replaced      []*entity.Subscription
	replaceCalls  int
	deletedAppIDs []uuid.UUID
	replaceErr    error
}

func (m *mockSubscriptionRepoForDemo) ReplaceForApp(ctx context.Context, appID uuid.UUID, subs []*entity.Subscription) error {
	m.replaceCalls++
	if m.replaceErr != nil {
		return m.replaceErr
	}
	m.replaced = subs
	return nil
}

func (m *mockSubscriptionRepoForDemo) DeleteByAppID(ctx context.Context, appID uuid.UUID) error {
	m.deletedAppIDs = append(m.deletedAppIDs, appID)
	m.replaced = nil
	return nil
}

func (m *mockSubscriptionRepoForDemo) Upsert(ctx context.Context, s *entity.Subscription) error {
	return nil
}

func (m *mockSubscriptionRepoForDemo) FindByID(ctx context.Context, id uuid.UUID) (*entity.Subscription, error) {
	return nil, nil
}

func (m *mockSubscriptionRepoForDemo) FindByAppID(ctx context.Context, appID uuid.UUID) ([]*entity.Subscription, error) {
	var out []*entity.Subscription
	for _, s := range m.replaced {
		if s.AppID == appID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *mockSubscriptionRepoForDemo) FindByShopifyGID(ctx context.Context, gid string) (*entity.Subscription, error) {
	return nil, nil
}

func (m *mockSubscriptionRepoForDemo) FindByAppIDAndDomain(ctx context.Context, appID uuid.UUID, domain string) (*entity.Subscription, error) {
	return nil, nil
}

func (m *mockSubscriptionRepoForDemo) FindByRiskState(ctx context.Context, appID uuid.UUID, rs valueobject.RiskState) ([]*entity.Subscription, error) {
	return nil, nil
}

func (m *mockSubscriptionRepoForDemo) SoftDeleteByAppID(ctx context.Context, appID uuid.UUID) error {
	return nil
}

func (m *mockSubscriptionRepoForDemo) FindDeletedByAppID(ctx context.Context, appID uuid.UUID) ([]*entity.Subscription, error) {
	return nil, nil
}

func (m *mockSubscriptionRepoForDemo) RestoreByID(ctx context.Context, id uuid.UUID) error {
	return nil
}

func (m *mockSubscriptionRepoForDemo) FindWithFilters(ctx context.Context, appID uuid.UUID, f repository.SubscriptionFilters) (*repository.SubscriptionPage, error) {
	return &repository.SubscriptionPage{}, nil
}

func (m *mockSubscriptionRepoForDemo) GetSummary(ctx context.Context, appID uuid.UUID) (*repository.SubscriptionSummary, error) {
	return &repository.SubscriptionSummary{}, nil
}

func (m *mockSubscriptionRepoForDemo) GetPriceStats(ctx context.Context, appID uuid.UUID) (*repository.PriceStats, error) {
	return &repository.PriceStats{}, nil
}
