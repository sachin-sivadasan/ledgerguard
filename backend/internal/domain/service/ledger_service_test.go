package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// Mock implementations
type mockTxRepoForLedger struct {
	transactions []*entity.Transaction
	err          error
	capturedFrom time.Time // records the `from` passed to FindByAppID
}

func (m *mockTxRepoForLedger) Upsert(ctx context.Context, tx *entity.Transaction) error {
	return nil
}

func (m *mockTxRepoForLedger) UpsertBatch(ctx context.Context, txs []*entity.Transaction) error {
	return nil
}

func (m *mockTxRepoForLedger) FindByAppID(ctx context.Context, appID uuid.UUID, from, to time.Time) ([]*entity.Transaction, error) {
	m.capturedFrom = from
	return m.transactions, m.err
}

func (m *mockTxRepoForLedger) FindByShopifyGID(ctx context.Context, shopifyGID string) (*entity.Transaction, error) {
	return nil, nil
}

func (m *mockTxRepoForLedger) CountByAppID(ctx context.Context, appID uuid.UUID) (int64, error) {
	return int64(len(m.transactions)), nil
}

func (m *mockTxRepoForLedger) GetEarningsSummary(ctx context.Context, appID uuid.UUID) (*repository.EarningsSummary, error) {
	return &repository.EarningsSummary{}, nil
}

func (m *mockTxRepoForLedger) GetPendingByAvailableDate(ctx context.Context, appID uuid.UUID) ([]repository.EarningsByDate, error) {
	return nil, nil
}

func (m *mockTxRepoForLedger) GetUpcomingAvailability(ctx context.Context, appID uuid.UUID, days int) ([]repository.EarningsByDate, error) {
	return nil, nil
}

func (m *mockTxRepoForLedger) FindByDomain(ctx context.Context, appID uuid.UUID, domain string, from, to time.Time) ([]*entity.Transaction, error) {
	return nil, m.err
}

func (m *mockTxRepoForLedger) GetEarningsSummaryByDomain(ctx context.Context, appID uuid.UUID, domain string) (*repository.EarningsSummary, error) {
	return &repository.EarningsSummary{}, nil
}
func (m *mockTxRepoForLedger) FindByAppIDPaginated(ctx context.Context, appID uuid.UUID, filters repository.TransactionFilters) (*repository.TransactionPage, error) {
	return &repository.TransactionPage{}, nil
}

type mockSubRepoForLedger struct {
	subscriptions []*entity.Subscription
	upsertCalls   int
	deleteCalls   int
	replaceCalls  int
	err           error
}

func (m *mockSubRepoForLedger) Upsert(ctx context.Context, subscription *entity.Subscription) error {
	m.upsertCalls++
	m.subscriptions = append(m.subscriptions, subscription)
	return m.err
}

func (m *mockSubRepoForLedger) FindByID(ctx context.Context, id uuid.UUID) (*entity.Subscription, error) {
	return nil, nil
}

func (m *mockSubRepoForLedger) FindByAppID(ctx context.Context, appID uuid.UUID) ([]*entity.Subscription, error) {
	return m.subscriptions, m.err
}

func (m *mockSubRepoForLedger) FindByShopifyGID(ctx context.Context, shopifyGID string) (*entity.Subscription, error) {
	return nil, nil
}

func (m *mockSubRepoForLedger) FindByAppIDAndDomain(ctx context.Context, appID uuid.UUID, myshopifyDomain string) (*entity.Subscription, error) {
	return nil, nil
}

func (m *mockSubRepoForLedger) FindByRiskState(ctx context.Context, appID uuid.UUID, riskState valueobject.RiskState) ([]*entity.Subscription, error) {
	return nil, nil
}

// ReplaceForApp stands in for the repository transaction: all or nothing.
func (m *mockSubRepoForLedger) ReplaceForApp(ctx context.Context, appID uuid.UUID, subs []*entity.Subscription) error {
	m.replaceCalls++
	if m.err != nil {
		return m.err
	}
	m.subscriptions = subs
	return nil
}

func (m *mockSubRepoForLedger) DeleteByAppID(ctx context.Context, appID uuid.UUID) error {
	m.deleteCalls++
	m.subscriptions = nil
	return m.err
}

func (m *mockSubRepoForLedger) FindWithFilters(ctx context.Context, appID uuid.UUID, filters repository.SubscriptionFilters) (*repository.SubscriptionPage, error) {
	return &repository.SubscriptionPage{
		Subscriptions: m.subscriptions,
		Total:         len(m.subscriptions),
		Page:          1,
		PageSize:      25,
		TotalPages:    1,
	}, nil
}

func (m *mockSubRepoForLedger) GetSummary(ctx context.Context, appID uuid.UUID) (*repository.SubscriptionSummary, error) {
	return &repository.SubscriptionSummary{}, nil
}

func (m *mockSubRepoForLedger) GetPriceStats(ctx context.Context, appID uuid.UUID) (*repository.PriceStats, error) {
	return &repository.PriceStats{}, nil
}

func (m *mockSubRepoForLedger) SoftDeleteByAppID(ctx context.Context, appID uuid.UUID) error {
	return nil
}

func (m *mockSubRepoForLedger) FindDeletedByAppID(ctx context.Context, appID uuid.UUID) ([]*entity.Subscription, error) {
	return nil, nil
}

func (m *mockSubRepoForLedger) RestoreByID(ctx context.Context, id uuid.UUID) error {
	return nil
}

func TestLedgerService_RebuildFromTransactions_Success(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 2, 26, 12, 0, 0, 0, time.UTC)

	transactions := []*entity.Transaction{
		{
			ID:              uuid.New(),
			AppID:           appID,
			ShopifyGID:      "gid://shopify/Transaction/1",
			MyshopifyDomain: "store1.myshopify.com",
			ChargeType:      valueobject.ChargeTypeRecurring,
			NetAmountCents:  2999,
			Currency:        "USD",
			TransactionDate: now.AddDate(0, -1, 0), // 1 month ago
		},
		{
			ID:              uuid.New(),
			AppID:           appID,
			ShopifyGID:      "gid://shopify/Transaction/2",
			MyshopifyDomain: "store1.myshopify.com",
			ChargeType:      valueobject.ChargeTypeRecurring,
			NetAmountCents:  2999,
			Currency:        "USD",
			TransactionDate: now, // Today
		},
		{
			ID:              uuid.New(),
			AppID:           appID,
			ShopifyGID:      "gid://shopify/Transaction/3",
			MyshopifyDomain: "store2.myshopify.com",
			ChargeType:      valueobject.ChargeTypeRecurring,
			NetAmountCents:  4999,
			Currency:        "USD",
			TransactionDate: now,
		},
	}

	txRepo := &mockTxRepoForLedger{transactions: transactions}
	subRepo := &mockSubRepoForLedger{}

	service := NewLedgerService(txRepo, subRepo)

	result, err := service.RebuildFromTransactions(context.Background(), appID, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.SubscriptionsUpdated != 2 {
		t.Errorf("expected 2 subscriptions, got %d", result.SubscriptionsUpdated)
	}

	// MRR should be sum of both subscriptions (2999 + 4999)
	expectedMRR := int64(2999 + 4999)
	if result.TotalMRRCents != expectedMRR {
		t.Errorf("expected MRR %d, got %d", expectedMRR, result.TotalMRRCents)
	}

	if result.RiskSummary.SafeCount != 2 {
		t.Errorf("expected 2 safe subscriptions, got %d", result.RiskSummary.SafeCount)
	}

	// One transactional replace, not a delete followed by N upserts.
	if subRepo.replaceCalls != 1 {
		t.Errorf("expected 1 ReplaceForApp call, got %d", subRepo.replaceCalls)
	}

	if len(subRepo.subscriptions) != 2 {
		t.Errorf("expected 2 subscriptions stored, got %d", len(subRepo.subscriptions))
	}
}

// TestLedgerService_RebuildFromTransactions_UsesFullHistory verifies the rebuild reads
// the app's ENTIRE stored history (from SyncHistoryStart), not a trailing window — so a
// transaction older than a year is included.
func TestLedgerService_RebuildFromTransactions_UsesFullHistory(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 2, 26, 12, 0, 0, 0, time.UTC)

	txRepo := &mockTxRepoForLedger{transactions: nil}
	service := NewLedgerService(txRepo, &mockSubRepoForLedger{})

	if _, err := service.RebuildFromTransactions(context.Background(), appID, now); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !txRepo.capturedFrom.Equal(SyncHistoryStart) {
		t.Errorf("rebuild should query from SyncHistoryStart (%s), got %s", SyncHistoryStart, txRepo.capturedFrom)
	}
	// SyncHistoryStart must predate a year ago so nothing is truncated to a trailing window.
	if !txRepo.capturedFrom.Before(now.AddDate(-1, 0, 0)) {
		t.Errorf("SyncHistoryStart %s should be well before a 12-month trailing window", txRepo.capturedFrom)
	}
}

func TestLedgerService_RebuildFromTransactions_SeparatesRecurringAndUsage(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 2, 26, 12, 0, 0, 0, time.UTC)

	transactions := []*entity.Transaction{
		{
			ID:              uuid.New(),
			AppID:           appID,
			ShopifyGID:      "gid://shopify/Transaction/1",
			MyshopifyDomain: "store1.myshopify.com",
			ChargeType:      valueobject.ChargeTypeRecurring,
			NetAmountCents:  2999,
			Currency:        "USD",
			TransactionDate: now,
		},
		{
			ID:              uuid.New(),
			AppID:           appID,
			ShopifyGID:      "gid://shopify/Transaction/2",
			MyshopifyDomain: "store1.myshopify.com",
			ChargeType:      valueobject.ChargeTypeUsage,
			NetAmountCents:  500,
			Currency:        "USD",
			TransactionDate: now,
		},
		{
			ID:              uuid.New(),
			AppID:           appID,
			ShopifyGID:      "gid://shopify/Transaction/3",
			MyshopifyDomain: "store1.myshopify.com",
			ChargeType:      valueobject.ChargeTypeUsage,
			NetAmountCents:  300,
			Currency:        "USD",
			TransactionDate: now,
		},
	}

	txRepo := &mockTxRepoForLedger{transactions: transactions}
	subRepo := &mockSubRepoForLedger{}

	service := NewLedgerService(txRepo, subRepo)

	result, err := service.RebuildFromTransactions(context.Background(), appID, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// MRR should only include RECURRING (2999)
	if result.TotalMRRCents != 2999 {
		t.Errorf("expected MRR 2999 (RECURRING only), got %d", result.TotalMRRCents)
	}

	// Usage should be sum of USAGE transactions (500 + 300)
	expectedUsage := int64(500 + 300)
	if result.TotalUsageCents != expectedUsage {
		t.Errorf("expected usage %d, got %d", expectedUsage, result.TotalUsageCents)
	}
}

func TestLedgerService_RebuildFromTransactions_ComputesExpectedRenewalDate(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 2, 26, 12, 0, 0, 0, time.UTC)
	lastChargeDate := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)

	transactions := []*entity.Transaction{
		{
			ID:              uuid.New(),
			AppID:           appID,
			ShopifyGID:      "gid://shopify/Transaction/1",
			MyshopifyDomain: "store1.myshopify.com",
			ChargeType:      valueobject.ChargeTypeRecurring,
			NetAmountCents:  2999,
			Currency:        "USD",
			TransactionDate: lastChargeDate,
		},
	}

	txRepo := &mockTxRepoForLedger{transactions: transactions}
	subRepo := &mockSubRepoForLedger{}

	service := NewLedgerService(txRepo, subRepo)

	_, err := service.RebuildFromTransactions(context.Background(), appID, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(subRepo.subscriptions) != 1 {
		t.Fatalf("expected 1 subscription, got %d", len(subRepo.subscriptions))
	}

	sub := subRepo.subscriptions[0]

	// Check last_recurring_charge_date
	if sub.LastRecurringChargeDate == nil {
		t.Fatal("expected last_recurring_charge_date to be set")
	}
	if !sub.LastRecurringChargeDate.Equal(lastChargeDate) {
		t.Errorf("expected last_recurring_charge_date %v, got %v", lastChargeDate, *sub.LastRecurringChargeDate)
	}

	// Check expected_next_charge_date (should be +1 month)
	if sub.ExpectedNextChargeDate == nil {
		t.Fatal("expected expected_next_charge_date to be set")
	}
	expectedNext := lastChargeDate.AddDate(0, 1, 0) // March 1, 2026
	if !sub.ExpectedNextChargeDate.Equal(expectedNext) {
		t.Errorf("expected expected_next_charge_date %v, got %v", expectedNext, *sub.ExpectedNextChargeDate)
	}
}

func TestLedgerService_RebuildFromTransactions_ClassifiesRiskState(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 2, 26, 12, 0, 0, 0, time.UTC)

	// Transaction from 76 days ago
	// Expected next charge = 76 days ago + 30 days = 46 days ago
	// Days past due = 46 (should be ONE_CYCLE_MISSED: 31-60 range)
	oldChargeDate := now.AddDate(0, 0, -76)

	transactions := []*entity.Transaction{
		{
			ID:              uuid.New(),
			AppID:           appID,
			ShopifyGID:      "gid://shopify/Transaction/1",
			MyshopifyDomain: "store1.myshopify.com",
			ChargeType:      valueobject.ChargeTypeRecurring,
			NetAmountCents:  2999,
			Currency:        "USD",
			TransactionDate: oldChargeDate,
		},
	}

	txRepo := &mockTxRepoForLedger{transactions: transactions}
	subRepo := &mockSubRepoForLedger{}

	service := NewLedgerService(txRepo, subRepo)

	result, err := service.RebuildFromTransactions(context.Background(), appID, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.RiskSummary.OneCycleMissedCount != 1 {
		t.Errorf("expected 1 one_cycle_missed, got %d", result.RiskSummary.OneCycleMissedCount)
	}

	if len(subRepo.subscriptions) != 1 {
		t.Fatalf("expected 1 subscription, got %d", len(subRepo.subscriptions))
	}

	sub := subRepo.subscriptions[0]
	if sub.RiskState != valueobject.RiskStateOneCycleMissed {
		t.Errorf("expected risk state ONE_CYCLE_MISSED, got %s", sub.RiskState)
	}
}

func TestLedgerService_SeparateRevenue(t *testing.T) {
	appID := uuid.New()
	now := time.Now()

	transactions := []*entity.Transaction{
		{ID: uuid.New(), AppID: appID, ChargeType: valueobject.ChargeTypeRecurring, TransactionDate: now},
		{ID: uuid.New(), AppID: appID, ChargeType: valueobject.ChargeTypeUsage, TransactionDate: now},
		{ID: uuid.New(), AppID: appID, ChargeType: valueobject.ChargeTypeRecurring, TransactionDate: now},
		{ID: uuid.New(), AppID: appID, ChargeType: valueobject.ChargeTypeOneTime, TransactionDate: now},
		{ID: uuid.New(), AppID: appID, ChargeType: valueobject.ChargeTypeUsage, TransactionDate: now},
	}

	service := NewLedgerService(nil, nil)

	recurring, usage := service.SeparateRevenue(transactions)

	if len(recurring) != 2 {
		t.Errorf("expected 2 recurring transactions, got %d", len(recurring))
	}

	if len(usage) != 2 {
		t.Errorf("expected 2 usage transactions, got %d", len(usage))
	}
}

func TestLedgerService_RebuildFromTransactions_Deterministic(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 2, 26, 12, 0, 0, 0, time.UTC)

	transactions := []*entity.Transaction{
		{
			ID:              uuid.MustParse("11111111-1111-1111-1111-111111111111"),
			AppID:           appID,
			ShopifyGID:      "gid://shopify/Transaction/1",
			MyshopifyDomain: "store-b.myshopify.com",
			ChargeType:      valueobject.ChargeTypeRecurring,
			NetAmountCents:  2999,
			TransactionDate: now,
		},
		{
			ID:              uuid.MustParse("22222222-2222-2222-2222-222222222222"),
			AppID:           appID,
			ShopifyGID:      "gid://shopify/Transaction/2",
			MyshopifyDomain: "store-a.myshopify.com",
			ChargeType:      valueobject.ChargeTypeRecurring,
			NetAmountCents:  4999,
			TransactionDate: now,
		},
	}

	// Run rebuild twice
	txRepo1 := &mockTxRepoForLedger{transactions: transactions}
	subRepo1 := &mockSubRepoForLedger{}
	service1 := NewLedgerService(txRepo1, subRepo1)
	result1, _ := service1.RebuildFromTransactions(context.Background(), appID, now)

	txRepo2 := &mockTxRepoForLedger{transactions: transactions}
	subRepo2 := &mockSubRepoForLedger{}
	service2 := NewLedgerService(txRepo2, subRepo2)
	result2, _ := service2.RebuildFromTransactions(context.Background(), appID, now)

	// Results should be identical
	if result1.TotalMRRCents != result2.TotalMRRCents {
		t.Errorf("non-deterministic MRR: %d vs %d", result1.TotalMRRCents, result2.TotalMRRCents)
	}

	if result1.SubscriptionsUpdated != result2.SubscriptionsUpdated {
		t.Errorf("non-deterministic subscription count: %d vs %d", result1.SubscriptionsUpdated, result2.SubscriptionsUpdated)
	}

	// Subscriptions should be in same order (sorted by domain)
	if len(subRepo1.subscriptions) != len(subRepo2.subscriptions) {
		t.Fatalf("different subscription counts")
	}

	for i := range subRepo1.subscriptions {
		if subRepo1.subscriptions[i].MyshopifyDomain != subRepo2.subscriptions[i].MyshopifyDomain {
			t.Errorf("non-deterministic order at %d: %s vs %s",
				i,
				subRepo1.subscriptions[i].MyshopifyDomain,
				subRepo2.subscriptions[i].MyshopifyDomain)
		}
	}
}

func TestLedgerService_RebuildFromTransactions_NoTransactions(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 2, 26, 12, 0, 0, 0, time.UTC)

	txRepo := &mockTxRepoForLedger{transactions: []*entity.Transaction{}}
	subRepo := &mockSubRepoForLedger{}

	service := NewLedgerService(txRepo, subRepo)

	result, err := service.RebuildFromTransactions(context.Background(), appID, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.SubscriptionsUpdated != 0 {
		t.Errorf("expected 0 subscriptions, got %d", result.SubscriptionsUpdated)
	}

	if result.TotalMRRCents != 0 {
		t.Errorf("expected MRR 0, got %d", result.TotalMRRCents)
	}
}

// --- Mock snapshot repo for backfill tests ---

type mockSnapshotRepoForLedger struct {
	snapshots []*entity.DailyMetricsSnapshot
	err       error
}

func (m *mockSnapshotRepoForLedger) Upsert(ctx context.Context, snapshot *entity.DailyMetricsSnapshot) error {
	m.snapshots = append(m.snapshots, snapshot)
	return m.err
}

func (m *mockSnapshotRepoForLedger) UpsertBatch(ctx context.Context, snapshots []*entity.DailyMetricsSnapshot) error {
	m.snapshots = append(m.snapshots, snapshots...)
	return m.err
}

func (m *mockSnapshotRepoForLedger) FindByAppIDAndDate(ctx context.Context, appID uuid.UUID, date time.Time) (*entity.DailyMetricsSnapshot, error) {
	return nil, m.err
}

func (m *mockSnapshotRepoForLedger) FindByAppIDRange(ctx context.Context, appID uuid.UUID, from, to time.Time) ([]*entity.DailyMetricsSnapshot, error) {
	return m.snapshots, m.err
}

func (m *mockSnapshotRepoForLedger) FindLatestByAppID(ctx context.Context, appID uuid.UUID) (*entity.DailyMetricsSnapshot, error) {
	if len(m.snapshots) == 0 {
		return nil, m.err
	}
	return m.snapshots[len(m.snapshots)-1], m.err
}

func TestLedgerService_DetectsBillingInterval_Annual(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 2, 26, 12, 0, 0, 0, time.UTC)

	// Two transactions ~365 days apart = annual
	transactions := []*entity.Transaction{
		{
			ID:              uuid.New(),
			AppID:           appID,
			ShopifyGID:      "gid://shopify/Transaction/1",
			MyshopifyDomain: "store1.myshopify.com",
			ChargeType:      valueobject.ChargeTypeRecurring,
			NetAmountCents:  29900,                 // $299/year
			TransactionDate: now.AddDate(-1, 0, 0), // 1 year ago
		},
		{
			ID:              uuid.New(),
			AppID:           appID,
			ShopifyGID:      "gid://shopify/Transaction/2",
			MyshopifyDomain: "store1.myshopify.com",
			ChargeType:      valueobject.ChargeTypeRecurring,
			NetAmountCents:  29900,
			TransactionDate: now,
		},
	}

	txRepo := &mockTxRepoForLedger{transactions: transactions}
	subRepo := &mockSubRepoForLedger{}

	service := NewLedgerService(txRepo, subRepo)

	_, err := service.RebuildFromTransactions(context.Background(), appID, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(subRepo.subscriptions) != 1 {
		t.Fatalf("expected 1 subscription, got %d", len(subRepo.subscriptions))
	}

	sub := subRepo.subscriptions[0]
	if sub.BillingInterval != valueobject.BillingIntervalAnnual {
		t.Errorf("expected ANNUAL billing interval, got %s", sub.BillingInterval)
	}

	// MRR should be annual price / 12
	expectedMRR := int64(29900 / 12)
	if sub.MRRCents() != expectedMRR {
		t.Errorf("expected MRR %d, got %d", expectedMRR, sub.MRRCents())
	}
}

func TestBackfillOptimized_HandlesUnsortedInput(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 3, 5, 12, 0, 0, 0, time.UTC)

	// Deliberately unsorted transactions
	transactions := []*entity.Transaction{
		{ID: uuid.New(), AppID: appID, ShopifyGID: "gid://3", MyshopifyDomain: "store1.myshopify.com", ChargeType: valueobject.ChargeTypeRecurring, NetAmountCents: 2999, Currency: "USD", TransactionDate: now.AddDate(0, 0, -5)},
		{ID: uuid.New(), AppID: appID, ShopifyGID: "gid://1", MyshopifyDomain: "store1.myshopify.com", ChargeType: valueobject.ChargeTypeRecurring, NetAmountCents: 2999, Currency: "USD", TransactionDate: now.AddDate(0, 0, -15)},
		{ID: uuid.New(), AppID: appID, ShopifyGID: "gid://2", MyshopifyDomain: "store1.myshopify.com", ChargeType: valueobject.ChargeTypeRecurring, NetAmountCents: 2999, Currency: "USD", TransactionDate: now.AddDate(0, 0, -10)},
	}

	txRepo := &mockTxRepoForLedger{transactions: transactions}
	subRepo := &mockSubRepoForLedger{}
	snapshotRepo := &mockSnapshotRepoForLedger{}

	svc := NewLedgerService(txRepo, subRepo).WithSnapshotRepository(snapshotRepo)

	count, err := svc.BackfillHistoricalSnapshots(context.Background(), appID, transactions)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should create snapshots for each day from earliest to latest (16 days: -15 to 0 inclusive)
	expectedDays := 11 // days -15 through -5 inclusive
	if count != expectedDays {
		t.Errorf("expected %d snapshots, got %d", expectedDays, count)
	}

	// Snapshots should be in chronological order
	for i := 1; i < len(snapshotRepo.snapshots); i++ {
		if snapshotRepo.snapshots[i].Date.Before(snapshotRepo.snapshots[i-1].Date) {
			t.Errorf("snapshots not in order: %v before %v", snapshotRepo.snapshots[i].Date, snapshotRepo.snapshots[i-1].Date)
		}
	}
}

func TestBackfillOptimized_SkipsFutureDates(t *testing.T) {
	appID := uuid.New()
	now := time.Now().UTC()
	future := now.AddDate(0, 0, 10)

	transactions := []*entity.Transaction{
		{ID: uuid.New(), AppID: appID, ShopifyGID: "gid://1", MyshopifyDomain: "store1.myshopify.com", ChargeType: valueobject.ChargeTypeRecurring, NetAmountCents: 2999, Currency: "USD", TransactionDate: now.AddDate(0, 0, -2)},
		{ID: uuid.New(), AppID: appID, ShopifyGID: "gid://2", MyshopifyDomain: "store1.myshopify.com", ChargeType: valueobject.ChargeTypeRecurring, NetAmountCents: 2999, Currency: "USD", TransactionDate: future},
	}

	txRepo := &mockTxRepoForLedger{transactions: transactions}
	subRepo := &mockSubRepoForLedger{}
	snapshotRepo := &mockSnapshotRepoForLedger{}

	svc := NewLedgerService(txRepo, subRepo).WithSnapshotRepository(snapshotRepo)

	count, err := svc.BackfillHistoricalSnapshots(context.Background(), appID, transactions)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should NOT include future dates
	for _, snap := range snapshotRepo.snapshots {
		if snap.Date.After(now) {
			t.Errorf("snapshot created for future date: %v", snap.Date)
		}
	}

	// Should have 3 snapshots (-2, -1, today)
	if count != 3 {
		t.Errorf("expected 3 snapshots, got %d", count)
	}
}

func TestBackfillOptimized_EmptyTransactions(t *testing.T) {
	appID := uuid.New()

	txRepo := &mockTxRepoForLedger{}
	subRepo := &mockSubRepoForLedger{}
	snapshotRepo := &mockSnapshotRepoForLedger{}

	svc := NewLedgerService(txRepo, subRepo).WithSnapshotRepository(snapshotRepo)

	count, err := svc.BackfillHistoricalSnapshots(context.Background(), appID, []*entity.Transaction{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if count != 0 {
		t.Errorf("expected 0 snapshots for empty transactions, got %d", count)
	}
}

func TestBackfillOptimized_ProducesSameResults(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 3, 5, 12, 0, 0, 0, time.UTC)

	transactions := []*entity.Transaction{
		{ID: uuid.New(), AppID: appID, ShopifyGID: "gid://1", MyshopifyDomain: "store1.myshopify.com", ChargeType: valueobject.ChargeTypeRecurring, NetAmountCents: 2999, Currency: "USD", TransactionDate: now.AddDate(0, 0, -3)},
		{ID: uuid.New(), AppID: appID, ShopifyGID: "gid://2", MyshopifyDomain: "store2.myshopify.com", ChargeType: valueobject.ChargeTypeRecurring, NetAmountCents: 4999, Currency: "USD", TransactionDate: now.AddDate(0, 0, -1)},
	}

	// Run backfill twice with same input
	snapshotRepo1 := &mockSnapshotRepoForLedger{}
	svc1 := NewLedgerService(&mockTxRepoForLedger{transactions: transactions}, &mockSubRepoForLedger{}).WithSnapshotRepository(snapshotRepo1)
	count1, err1 := svc1.BackfillHistoricalSnapshots(context.Background(), appID, transactions)

	snapshotRepo2 := &mockSnapshotRepoForLedger{}
	svc2 := NewLedgerService(&mockTxRepoForLedger{transactions: transactions}, &mockSubRepoForLedger{}).WithSnapshotRepository(snapshotRepo2)
	count2, err2 := svc2.BackfillHistoricalSnapshots(context.Background(), appID, transactions)

	if err1 != nil || err2 != nil {
		t.Fatalf("unexpected errors: %v, %v", err1, err2)
	}

	if count1 != count2 {
		t.Fatalf("non-deterministic count: %d vs %d", count1, count2)
	}

	// Compare snapshot MRR values
	for i := 0; i < len(snapshotRepo1.snapshots); i++ {
		s1 := snapshotRepo1.snapshots[i]
		s2 := snapshotRepo2.snapshots[i]
		if s1.ActiveMRRCents != s2.ActiveMRRCents {
			t.Errorf("day %d: MRR mismatch %d vs %d", i, s1.ActiveMRRCents, s2.ActiveMRRCents)
		}
		if !s1.Date.Equal(s2.Date) {
			t.Errorf("day %d: date mismatch %v vs %v", i, s1.Date, s2.Date)
		}
	}
}

// TestLedgerService_SetsActivatedAtFromFirstRecurringCharge verifies the rebuild sets a
// subscription's ActivatedAt (the real business start) to its EARLIEST recurring charge
// date — distinct from CreatedAt, which is the record-created/rebuild timestamp.
func TestLedgerService_SetsActivatedAtFromFirstRecurringCharge(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 2, 26, 12, 0, 0, 0, time.UTC)
	firstCharge := now.AddDate(0, -3, 0) // 3 months ago = the real start (earliest CreatedDate)

	// CreatedDate ordering is deliberately INVERTED vs TransactionDate to prove the rebuild
	// takes MIN(CreatedDate) (matching migration 000043's backfill), not the
	// recurringTxs[0]-by-TransactionDate row's CreatedDate.
	transactions := []*entity.Transaction{
		{ // latest by TransactionDate, but EARLIEST by CreatedDate (= the real start)
			ID: uuid.New(), AppID: appID, MyshopifyDomain: "store1.myshopify.com",
			ChargeType: valueobject.ChargeTypeRecurring, NetAmountCents: 2999, Currency: "USD",
			TransactionDate: now, CreatedDate: firstCharge,
		},
		{ // earliest by TransactionDate, but LATEST by CreatedDate
			ID: uuid.New(), AppID: appID, MyshopifyDomain: "store1.myshopify.com",
			ChargeType: valueobject.ChargeTypeRecurring, NetAmountCents: 2999, Currency: "USD",
			TransactionDate: firstCharge, CreatedDate: now,
		},
	}
	subRepo := &mockSubRepoForLedger{}
	service := NewLedgerService(&mockTxRepoForLedger{transactions: transactions}, subRepo)
	if _, err := service.RebuildFromTransactions(context.Background(), appID, now); err != nil {
		t.Fatalf("rebuild: %v", err)
	}

	var sub *entity.Subscription
	for _, s := range subRepo.subscriptions {
		if s.MyshopifyDomain == "store1.myshopify.com" {
			sub = s
		}
	}
	if sub == nil {
		t.Fatal("store1 subscription not built")
	}
	if sub.ActivatedAt == nil || !sub.ActivatedAt.Equal(firstCharge) {
		t.Errorf("ActivatedAt: expected first recurring charge %v, got %v", firstCharge, sub.ActivatedAt)
	}
	// CreatedAt is the rebuild/record time (time.Now()), NOT the business start.
	if sub.CreatedAt.Equal(firstCharge) {
		t.Error("CreatedAt should be the record-created time, not the business start date")
	}
	// StartDate() must surface the business start, not CreatedAt.
	if !sub.StartDate().Equal(firstCharge) {
		t.Errorf("StartDate(): expected %v, got %v", firstCharge, sub.StartDate())
	}
}

func (m *mockTxRepoForLedger) GetTransactionSummary(_ context.Context, _ uuid.UUID, _ repository.TransactionFilters) (*repository.TransactionSummary, error) {
	return &repository.TransactionSummary{}, nil
}

// The rebuild must classify risk with the AUTHORITATIVE engine, status first.
//
// entity.Subscription.ClassifyRisk is a TIMING-only classifier: it maps days
// past due and nothing else. ApplyEventStatus uses it correctly, by resolving
// terminal status itself before calling it. The rebuild called the same method
// with no such preamble, so a store Shopify reports as CANCELLED on its latest
// charge was stored SAFE — and every read surface uses the stored value
// (RISK-1b), so the engine's answer never reached a screen.
//
// CLAUDE.md §13 documents the engine's order — status short-circuits BEFORE the
// days-past-due math — and says explicitly that the order is significant. This
// is the rebuild obeying the documented spec (F118, F127).
func TestRebuild_ClassifiesWithTheAuthoritativeEngine(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	appID := uuid.New()

	// Charged four days ago — so the days-past-due path alone says SAFE — but
	// Shopify reports the subscription CANCELLED.
	txs := []*entity.Transaction{{
		ID:                 uuid.New(),
		AppID:              appID,
		ShopifyGID:         "gid://partners/AppCharge/cancelled-but-recent",
		MyshopifyDomain:    "leaving.myshopify.com",
		ShopName:           "Leaving Store",
		ChargeType:         valueobject.ChargeTypeRecurring,
		GrossAmountCents:   4900,
		NetAmountCents:     4900,
		Currency:           "USD",
		TransactionDate:    now.AddDate(0, 0, -4),
		CreatedDate:        now.AddDate(0, 0, -4),
		SubscriptionStatus: "CANCELLED",
		BillingInterval:    "MONTHLY",
	}}

	subRepo := &mockSubRepoForLedger{}
	svc := NewLedgerService(&mockTxRepoForLedger{transactions: txs}, subRepo)

	if _, err := svc.RebuildFromTransactions(context.Background(), appID, now); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if len(subRepo.subscriptions) != 1 {
		t.Fatalf("expected 1 subscription, got %d", len(subRepo.subscriptions))
	}

	got := subRepo.subscriptions[0]
	if got.RiskState != valueobject.RiskStateChurned {
		t.Errorf("a CANCELLED subscription was stored as %s; the timing path alone says SAFE, and the stored value is what every surface reads",
			got.RiskState)
	}

	// And the engine must agree with what was stored, for every status it
	// short-circuits on — not only the terminal one.
	engine := NewRiskEngine()
	if want := engine.ClassifyRisk(got, now); got.RiskState != want {
		t.Errorf("stored %s, engine says %s", got.RiskState, want)
	}
}

// FROZEN means a payment failure, which the engine reports as ONE_CYCLE_MISSED
// however recent the last charge. The timing path alone calls it SAFE. This is
// the second of the three short-circuits and the one most likely to matter: a
// frozen card is exactly the case Revenue at Risk exists to surface.
func TestRebuild_FrozenIsAtRiskEvenWhenRecentlyCharged(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	appID := uuid.New()

	txs := []*entity.Transaction{{
		ID:                 uuid.New(),
		AppID:              appID,
		ShopifyGID:         "gid://partners/AppCharge/frozen-but-recent",
		MyshopifyDomain:    "frozen.myshopify.com",
		ShopName:           "Frozen Store",
		ChargeType:         valueobject.ChargeTypeRecurring,
		GrossAmountCents:   2900,
		NetAmountCents:     2900,
		Currency:           "USD",
		TransactionDate:    now.AddDate(0, 0, -2),
		CreatedDate:        now.AddDate(0, 0, -2),
		SubscriptionStatus: "FROZEN",
		BillingInterval:    "MONTHLY",
	}}

	subRepo := &mockSubRepoForLedger{}
	svc := NewLedgerService(&mockTxRepoForLedger{transactions: txs}, subRepo)

	if _, err := svc.RebuildFromTransactions(context.Background(), appID, now); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if len(subRepo.subscriptions) != 1 {
		t.Fatalf("expected 1 subscription, got %d", len(subRepo.subscriptions))
	}
	if got := subRepo.subscriptions[0].RiskState; got != valueobject.RiskStateOneCycleMissed {
		t.Errorf("a FROZEN subscription was stored as %s, want ONE_CYCLE_MISSED — a failed payment is what Revenue at Risk exists to show", got)
	}
}
