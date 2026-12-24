package service

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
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

// ReplaceForApp replaces only THIS app's rows, as the real one does ("upsert
// each by (app_id, myshopify_domain), then delete the rows whose domain is no
// longer present" — scoped by app_id throughout). An unscoped mock would assign
// over every app's subscriptions, so a bug that clobbered a real app's rows
// would look identical to correct behaviour here, which is the exact failure
// class TestDemoService_NeverTouchesARealApp claims to guard.
func (m *mockSubscriptionRepoForDemo) ReplaceForApp(ctx context.Context, appID uuid.UUID, subs []*entity.Subscription) error {
	m.replaceCalls++
	if m.replaceErr != nil {
		return m.replaceErr
	}
	kept := make([]*entity.Subscription, 0, len(m.replaced)+len(subs))
	for _, s := range m.replaced {
		if s.AppID != appID {
			kept = append(kept, s)
		}
	}
	m.replaced = append(kept, subs...)
	return nil
}

func (m *mockSubscriptionRepoForDemo) DeleteByAppID(ctx context.Context, appID uuid.UUID) error {
	m.deletedAppIDs = append(m.deletedAppIDs, appID)
	kept := m.replaced[:0]
	for _, s := range m.replaced {
		if s.AppID != appID {
			kept = append(kept, s)
		}
	}
	m.replaced = kept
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

// mockTxRepoForDemo stores what UpsertBatch is handed and serves it back from
// FindByAppID, so the ledger rebuild in a DemoService test reads the same rows
// the seeder wrote — the real sequence, where the rebuild re-reads from the
// database rather than from the slice the caller happens to hold.
type mockTxRepoForDemo struct {
	transactions []*entity.Transaction
	batchCalls   int
	upsertErr    error
}

func (m *mockTxRepoForDemo) UpsertBatch(ctx context.Context, txs []*entity.Transaction) error {
	m.batchCalls++
	if m.upsertErr != nil {
		return m.upsertErr
	}
	m.transactions = append(m.transactions, txs...)
	return nil
}

func (m *mockTxRepoForDemo) FindByAppID(ctx context.Context, appID uuid.UUID, from, to time.Time) ([]*entity.Transaction, error) {
	var out []*entity.Transaction
	for _, tx := range m.transactions {
		if tx.AppID == appID && !tx.TransactionDate.Before(from) && !tx.TransactionDate.After(to) {
			out = append(out, tx)
		}
	}
	return out, nil
}

func (m *mockTxRepoForDemo) Upsert(ctx context.Context, tx *entity.Transaction) error {
	return m.upsertErr
}

func (m *mockTxRepoForDemo) FindByShopifyGID(ctx context.Context, gid string) (*entity.Transaction, error) {
	return nil, nil
}

func (m *mockTxRepoForDemo) CountByAppID(ctx context.Context, appID uuid.UUID) (int64, error) {
	return int64(len(m.transactions)), nil
}

func (m *mockTxRepoForDemo) GetEarningsSummary(ctx context.Context, appID uuid.UUID) (*repository.EarningsSummary, error) {
	return &repository.EarningsSummary{}, nil
}

func (m *mockTxRepoForDemo) GetPendingByAvailableDate(ctx context.Context, appID uuid.UUID) ([]repository.EarningsByDate, error) {
	return nil, nil
}

func (m *mockTxRepoForDemo) GetUpcomingAvailability(ctx context.Context, appID uuid.UUID, days int) ([]repository.EarningsByDate, error) {
	return nil, nil
}

func (m *mockTxRepoForDemo) FindByDomain(ctx context.Context, appID uuid.UUID, domain string, from, to time.Time) ([]*entity.Transaction, error) {
	return nil, nil
}

func (m *mockTxRepoForDemo) GetEarningsSummaryByDomain(ctx context.Context, appID uuid.UUID, domain string) (*repository.EarningsSummary, error) {
	return &repository.EarningsSummary{}, nil
}

func (m *mockTxRepoForDemo) FindByAppIDPaginated(ctx context.Context, appID uuid.UUID, f repository.TransactionFilters) (*repository.TransactionPage, error) {
	return &repository.TransactionPage{}, nil
}

func (m *mockTxRepoForDemo) GetTransactionSummary(ctx context.Context, appID uuid.UUID, f repository.TransactionFilters) (*repository.TransactionSummary, error) {
	return &repository.TransactionSummary{}, nil
}

// mockAppRepoForDemo is an in-memory apps table, because DemoService's whole job
// is creating and deleting one row in it and leaving every other row alone.
type mockAppRepoForDemo struct {
	apps      []*entity.App
	createErr error
	deleted   []uuid.UUID
	// cascade emulates the ON DELETE CASCADE that transactions, subscriptions and
	// daily_metrics_snapshot carry off apps(id) (migrations 000004, 000005,
	// 000006). DemoService writes no delete for those tables and must not: the
	// schema removes them. Without this hook the mock silently keeps a deleted
	// app's children, so a test would pass against an in-memory world that the
	// real one does not match -- in either direction.
	cascade func(appID uuid.UUID)
}

func (m *mockAppRepoForDemo) Create(ctx context.Context, app *entity.App) error {
	if m.createErr != nil {
		return m.createErr
	}
	m.apps = append(m.apps, app)
	return nil
}

func (m *mockAppRepoForDemo) Delete(ctx context.Context, id uuid.UUID) error {
	m.deleted = append(m.deleted, id)
	if m.cascade != nil {
		m.cascade(id)
	}
	kept := m.apps[:0]
	for _, a := range m.apps {
		if a.ID != id {
			kept = append(kept, a)
		}
	}
	m.apps = kept
	return nil
}

func (m *mockAppRepoForDemo) FindByID(ctx context.Context, id uuid.UUID) (*entity.App, error) {
	for _, a := range m.apps {
		if a.ID == id {
			return a, nil
		}
	}
	return nil, persistence.ErrAppNotFound
}

func (m *mockAppRepoForDemo) FindByPartnerAccountID(ctx context.Context, partnerAccountID uuid.UUID) ([]*entity.App, error) {
	var out []*entity.App
	for _, a := range m.apps {
		if a.PartnerAccountID == partnerAccountID {
			out = append(out, a)
		}
	}
	return out, nil
}

func (m *mockAppRepoForDemo) FindByPartnerAppID(ctx context.Context, partnerAccountID uuid.UUID, partnerAppID string) (*entity.App, error) {
	for _, a := range m.apps {
		if a.PartnerAccountID == partnerAccountID && a.PartnerAppID == partnerAppID {
			return a, nil
		}
	}
	return nil, persistence.ErrAppNotFound
}

func (m *mockAppRepoForDemo) FindAllByPartnerAppID(ctx context.Context, partnerAppID string) ([]*entity.App, error) {
	var out []*entity.App
	for _, a := range m.apps {
		if a.PartnerAppID == partnerAppID {
			out = append(out, a)
		}
	}
	return out, nil
}

func (m *mockAppRepoForDemo) Update(ctx context.Context, app *entity.App) error { return nil }

// mockSnapshotRepoForDemo records every snapshot write. The count matters:
// RebuildFromTransactions writes exactly ONE snapshot, and the trend series comes
// from the separate BackfillHistoricalSnapshots.
type mockSnapshotRepoForDemo struct {
	snapshots  []*entity.DailyMetricsSnapshot
	batchCalls int
	upsertErr  error
}

func (m *mockSnapshotRepoForDemo) Upsert(ctx context.Context, s *entity.DailyMetricsSnapshot) error {
	if m.upsertErr != nil {
		return m.upsertErr
	}
	m.snapshots = append(m.snapshots, s)
	return nil
}

func (m *mockSnapshotRepoForDemo) UpsertBatch(ctx context.Context, snaps []*entity.DailyMetricsSnapshot) error {
	m.batchCalls++
	if m.upsertErr != nil {
		return m.upsertErr
	}
	m.snapshots = append(m.snapshots, snaps...)
	return nil
}

func (m *mockSnapshotRepoForDemo) FindByAppIDAndDate(ctx context.Context, appID uuid.UUID, date time.Time) (*entity.DailyMetricsSnapshot, error) {
	return nil, nil
}

func (m *mockSnapshotRepoForDemo) FindByAppIDRange(ctx context.Context, appID uuid.UUID, from, to time.Time) ([]*entity.DailyMetricsSnapshot, error) {
	var out []*entity.DailyMetricsSnapshot
	for _, s := range m.snapshots {
		if s.AppID == appID && !s.Date.Before(from) && !s.Date.After(to) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *mockSnapshotRepoForDemo) FindLatestByAppID(ctx context.Context, appID uuid.UUID) (*entity.DailyMetricsSnapshot, error) {
	return nil, nil
}

// mockReadModelCleaner stands in for the Revenue API's api_subscription_status
// table — the one place demo rows could outlive the toggle being switched off.
type mockReadModelCleaner struct {
	cleared []uuid.UUID
}

func (m *mockReadModelCleaner) DeleteByAppID(ctx context.Context, appID uuid.UUID) error {
	m.cleared = append(m.cleared, appID)
	return nil
}

func (m *mockAppRepoForDemo) UpdateInstallCount(ctx context.Context, appID uuid.UUID, count int) error {
	return nil
}

// Webhook identity (F74) is not exercised by these tests; a token never resolves
// and nothing mints one, which is the production default.
func (m *mockAppRepoForDemo) FindByWebhookTokenHash(context.Context, string) (*entity.App, error) {
	return nil, persistence.ErrAppNotFound
}
func (m *mockAppRepoForDemo) SetWebhookTokenHash(context.Context, uuid.UUID, string) error {
	return nil
}
