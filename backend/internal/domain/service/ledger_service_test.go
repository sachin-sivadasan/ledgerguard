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

// A store with ONE annual charge must be stored ANNUAL, so its MRR is the
// annual price over twelve and not the annual price itself.
//
// detectBillingInterval needs two or more charges to measure a gap and returns
// MONTHLY below that. Before F132 the transaction carried no interval — the
// Partner API query did not request the billingInterval Shopify exposes — so a
// developer's first annual customer was stored MONTHLY and counted at twelve
// times their real monthly value. One charge is exactly the case with too little
// history for anyone to notice by.
func TestRebuild_SingleAnnualChargeIsNotTreatedAsMonthly(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	appID := uuid.New()

	txs := []*entity.Transaction{{
		ID:               uuid.New(),
		AppID:            appID,
		ShopifyGID:       "gid://partners/AppCharge/annual-1",
		MyshopifyDomain:  "yearly.myshopify.com",
		ShopName:         "Yearly Store",
		ChargeType:       valueobject.ChargeTypeRecurring,
		GrossAmountCents: 49000, // $490/year
		NetAmountCents:   49000,
		Currency:         "USD",
		TransactionDate:  now.AddDate(0, 0, -20),
		CreatedDate:      now.AddDate(0, 0, -20),
		BillingInterval:  "ANNUAL",
	}}

	subRepo := &mockSubRepoForLedger{}
	svc := NewLedgerService(&mockTxRepoForLedger{transactions: txs}, subRepo)

	if _, err := svc.RebuildFromTransactions(context.Background(), appID, now); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if len(subRepo.subscriptions) != 1 {
		t.Fatalf("expected 1 subscription, got %d", len(subRepo.subscriptions))
	}

	sub := subRepo.subscriptions[0]
	if sub.BillingInterval != valueobject.BillingIntervalAnnual {
		t.Errorf("billing interval = %s, want ANNUAL — detectBillingInterval cannot measure a gap from one charge and defaults to MONTHLY", sub.BillingInterval)
	}
	if got, want := sub.MRRCents(), int64(49000/12); got != want {
		t.Errorf("MRR = %d, want %d — an annual price counted as monthly overstates this store's MRR twelve-fold", got, want)
	}
}

// EVERY_30_DAYS is the other half of the AppPricingInterval enum and must map to
// MONTHLY. Nothing asserted it, and an unmapped value falls through to the
// detection path, which is the behaviour F132 set out to remove.
func TestRebuild_Every30DaysMapsToMonthly(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	appID := uuid.New()

	txs := []*entity.Transaction{{
		ID:               uuid.New(),
		AppID:            appID,
		ShopifyGID:       "gid://partners/AppCharge/monthly-1",
		MyshopifyDomain:  "monthly.myshopify.com",
		ShopName:         "Monthly Store",
		ChargeType:       valueobject.ChargeTypeRecurring,
		GrossAmountCents: 4900,
		NetAmountCents:   4900,
		Currency:         "USD",
		TransactionDate:  now.AddDate(0, 0, -5),
		CreatedDate:      now.AddDate(0, 0, -5),
		BillingInterval:  "EVERY_30_DAYS",
	}}

	subRepo := &mockSubRepoForLedger{}
	svc := NewLedgerService(&mockTxRepoForLedger{transactions: txs}, subRepo)

	if _, err := svc.RebuildFromTransactions(context.Background(), appID, now); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if len(subRepo.subscriptions) != 1 {
		t.Fatalf("expected 1 subscription, got %d", len(subRepo.subscriptions))
	}
	if got := subRepo.subscriptions[0].BillingInterval; got != valueobject.BillingIntervalMonthly {
		t.Errorf("billing interval = %s, want MONTHLY — EVERY_30_DAYS is the Partner API's own spelling", got)
	}
}

// TestRebuild_TotalMRRReconcilesWithActiveAndAtRisk is F22: TotalMRRCents used
// to be summed from sub.IsActive() (Status == "ACTIVE"), and Status is one of
// the rebuild's dead carrier fields — nothing in this path ever sets it to
// anything else — so every subscription passed that gate, CHURNED-by-timing
// ones included. metrics_engine.go's CalculateActiveMRR (SAFE only) and
// CalculateRevenueAtRisk (ONE/TWO_CYCLES_MISSED only) both correctly exclude
// a churned store, so the dashboard's TotalMRRCents and the published
// Active-MRR/At-Risk-MRR snapshot columns disagreed by exactly that store's
// MRR, with nothing in any report explaining the gap.
//
// Three stores: one charged yesterday (SAFE), one charged 45 days ago
// (ONE_CYCLE_MISSED, "at risk"), one charged 120 days ago (CHURNED by
// timing — 90+ days past due — while Status defaults to "ACTIVE" because
// nothing in a Partner-API-derived transaction ever sets it). The fix makes
// TotalMRRCents == ActiveMRRCents + RevenueAtRiskCents, i.e. it excludes the
// CHURNED store's MRR exactly like the other two published figures do.
func TestRebuild_TotalMRRReconcilesWithActiveAndAtRisk(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

	mk := func(domain string, amount int64, daysAgo int) *entity.Transaction {
		d := now.AddDate(0, 0, -daysAgo)
		return &entity.Transaction{
			ID:               uuid.New(),
			AppID:            appID,
			ShopifyGID:       "gid://partners/AppCharge/" + domain,
			MyshopifyDomain:  domain,
			ChargeType:       valueobject.ChargeTypeRecurring,
			GrossAmountCents: amount,
			NetAmountCents:   amount,
			Currency:         "USD",
			TransactionDate:  d,
			CreatedDate:      d,
		}
	}

	// Risk is daysPastDue against ExpectedNextChargeDate (= last charge +
	// one MONTHLY interval, the default for a single-charge store), not raw
	// days since the last charge: SAFE <=30, ONE_CYCLE_MISSED <=60,
	// TWO_CYCLES_MISSED <=90, CHURNED >90 days past due.
	transactions := []*entity.Transaction{
		mk("safe.myshopify.com", 1000, 1),      // daysPastDue < 0 -> SAFE
		mk("atrisk.myshopify.com", 2000, 75),   // daysPastDue 45 -> ONE_CYCLE_MISSED
		mk("churned.myshopify.com", 4000, 150), // daysPastDue 120 -> CHURNED by timing, Status left "ACTIVE"
	}

	txRepo := &mockTxRepoForLedger{transactions: transactions}
	subRepo := &mockSubRepoForLedger{}
	snapshotRepo := &mockSnapshotRepoForLedger{}
	svc := NewLedgerService(txRepo, subRepo).WithSnapshotRepository(snapshotRepo)

	result, err := svc.RebuildFromTransactions(context.Background(), appID, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.RiskSummary.SafeCount != 1 || result.RiskSummary.OneCycleMissedCount != 1 || result.RiskSummary.ChurnedCount != 1 {
		t.Fatalf("expected 1 safe, 1 at-risk, 1 churned, got %+v", result.RiskSummary)
	}

	if result.Snapshot == nil {
		t.Fatal("expected a snapshot to be computed")
	}
	activeMRR := result.Snapshot.ActiveMRRCents
	atRiskMRR := result.Snapshot.RevenueAtRiskCents

	if activeMRR != 1000 {
		t.Errorf("ActiveMRRCents = %d, want 1000 (SAFE store only)", activeMRR)
	}
	if atRiskMRR != 2000 {
		t.Errorf("RevenueAtRiskCents = %d, want 2000 (ONE_CYCLE_MISSED store only)", atRiskMRR)
	}

	// The reconciliation: TotalMRRCents must equal the sum of the two
	// published figures, which means the CHURNED store's 4000 must NOT be
	// in it.
	want := activeMRR + atRiskMRR
	if result.TotalMRRCents != want {
		t.Errorf("TotalMRRCents = %d, want %d (ActiveMRRCents + RevenueAtRiskCents) — got a figure that disagrees with its own published parts by %d, the churned store's MRR",
			result.TotalMRRCents, want, result.TotalMRRCents-want)
	}
	if result.TotalMRRCents == want+4000 {
		t.Error("TotalMRRCents includes the churned store's 4000 — F22 regressed")
	}
}

// TestRebuild_ModalRecurringPrice is F16/F30: BasePriceCents used to be the
// LAST recurring charge's amount unconditionally, so a single prorated
// mid-cycle charge became the subscription's permanent "price" (and, via
// plan_label.go's planKey, silently reverted a developer-named plan to an
// unnamed pseudo-label). The fix takes the MODAL (most frequent) recurring
// amount instead: four charges at 2900, one prorated outlier at 1450 (the
// LAST one chronologically) must still produce BasePriceCents == 2900, not
// 1450.
func TestRebuild_ModalRecurringPrice(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	domain := "prorated.myshopify.com"

	mk := func(amount int64, monthsAgo int) *entity.Transaction {
		d := now.AddDate(0, -monthsAgo, 0)
		return &entity.Transaction{
			ID:               uuid.New(),
			AppID:            appID,
			ShopifyGID:       uuid.New().String(),
			MyshopifyDomain:  domain,
			ChargeType:       valueobject.ChargeTypeRecurring,
			GrossAmountCents: amount,
			NetAmountCents:   amount,
			Currency:         "USD",
			TransactionDate:  d,
			CreatedDate:      d,
		}
	}

	transactions := []*entity.Transaction{
		mk(2900, 4),
		mk(2900, 3),
		mk(2900, 2),
		mk(1450, 0), // most recent charge: a prorated partial, NOT the plan price
	}

	txRepo := &mockTxRepoForLedger{transactions: transactions}
	subRepo := &mockSubRepoForLedger{}
	svc := NewLedgerService(txRepo, subRepo)

	if _, err := svc.RebuildFromTransactions(context.Background(), appID, now); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(subRepo.subscriptions) != 1 {
		t.Fatalf("expected 1 subscription, got %d", len(subRepo.subscriptions))
	}
	if got := subRepo.subscriptions[0].BasePriceCents; got != 2900 {
		t.Errorf("BasePriceCents = %d, want 2900 (the modal/plan price) — the last charge (1450, a prorated partial) won instead (F16/F30 regressed)", got)
	}
}

// TestRebuild_ModalRecurringPrice_TieBreaksToHigherAmount covers a genuine
// mid-life plan change: two charges at the old price, two at the new,
// HIGHER price. A tie in frequency resolves toward the HIGHER amount
// (corrected 2026-12-30 — see modalRecurringPriceCents' comment for why
// recency was reverted), so an actual upgrade still wins once it has billed
// as often as the old price.
func TestRebuild_ModalRecurringPrice_TieBreaksToHigherAmount(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	domain := "upgraded.myshopify.com"

	mk := func(amount int64, monthsAgo int) *entity.Transaction {
		d := now.AddDate(0, -monthsAgo, 0)
		return &entity.Transaction{
			ID:               uuid.New(),
			AppID:            appID,
			ShopifyGID:       uuid.New().String(),
			MyshopifyDomain:  domain,
			ChargeType:       valueobject.ChargeTypeRecurring,
			GrossAmountCents: amount,
			NetAmountCents:   amount,
			Currency:         "USD",
			TransactionDate:  d,
			CreatedDate:      d,
		}
	}

	transactions := []*entity.Transaction{
		mk(1900, 3), // old plan
		mk(1900, 2), // old plan
		mk(2900, 1), // new plan (upgrade)
		mk(2900, 0), // new plan (upgrade)
	}

	txRepo := &mockTxRepoForLedger{transactions: transactions}
	subRepo := &mockSubRepoForLedger{}
	svc := NewLedgerService(txRepo, subRepo)

	if _, err := svc.RebuildFromTransactions(context.Background(), appID, now); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(subRepo.subscriptions) != 1 {
		t.Fatalf("expected 1 subscription, got %d", len(subRepo.subscriptions))
	}
	if got := subRepo.subscriptions[0].BasePriceCents; got != 2900 {
		t.Errorf("BasePriceCents = %d, want 2900 (tied frequency resolves to the more recent price)", got)
	}
}

// TestRebuild_ModalRecurringPrice_AllNegativeFallsBackToLast covers the one
// unresolvable case: every recurring charge for this store is a
// refund/adjustment (non-positive). There is no positive amount anywhere to
// call a "price" — the fix falls back to the last charge's own amount
// (the pre-fix behaviour), honestly wrong rather than a fabricated guess.
func TestRebuild_ModalRecurringPrice_AllNegativeFallsBackToLast(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	domain := "allrefunds.myshopify.com"

	mk := func(amount int64, monthsAgo int) *entity.Transaction {
		d := now.AddDate(0, -monthsAgo, 0)
		return &entity.Transaction{
			ID:               uuid.New(),
			AppID:            appID,
			ShopifyGID:       uuid.New().String(),
			MyshopifyDomain:  domain,
			ChargeType:       valueobject.ChargeTypeRecurring,
			GrossAmountCents: amount,
			NetAmountCents:   amount,
			Currency:         "USD",
			TransactionDate:  d,
			CreatedDate:      d,
		}
	}

	transactions := []*entity.Transaction{
		mk(-500, 2),
		mk(-900, 0), // last recurring charge
	}

	txRepo := &mockTxRepoForLedger{transactions: transactions}
	subRepo := &mockSubRepoForLedger{}
	svc := NewLedgerService(txRepo, subRepo)

	if _, err := svc.RebuildFromTransactions(context.Background(), appID, now); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(subRepo.subscriptions) != 1 {
		t.Fatalf("expected 1 subscription, got %d", len(subRepo.subscriptions))
	}
	if got := subRepo.subscriptions[0].BasePriceCents; got != -900 {
		t.Errorf("BasePriceCents = %d, want -900 (the last charge, the only fallback available for an all-negative history)", got)
	}
}

// --- modalRecurringPriceCents: direct unit tests for the 1-vs-1 tie case ---
//
// The full-rebuild tests above (TestRebuild_ModalRecurringPrice and siblings)
// exercise the 4-vs-1 majority and the 2-vs-2 genuine-upgrade tie. Neither
// covers 1-vs-1 — exactly two recurring charges at two different amounts,
// which ties on frequency by construction and is the single most common
// real shape (a newly-synced store with its second charge landed). These
// test the function directly rather than through the full rebuild pipeline.

func mkRecurringTx(amount int64, daysAgo int, now time.Time) *entity.Transaction {
	d := now.AddDate(0, 0, -daysAgo)
	return &entity.Transaction{
		ID:               uuid.New(),
		ChargeType:       valueobject.ChargeTypeRecurring,
		GrossAmountCents: amount,
		NetAmountCents:   amount,
		Currency:         "USD",
		TransactionDate:  d,
	}
}

// TestModalRecurringPriceCents_OneVsOne_Prorated is the decisive case this
// Critical finding is about: a full-price charge billed first, followed by a
// SMALLER, more recent mid-cycle proration. Both have count 1, so it is a
// tie. The chosen rule (prefer the higher amount on a tie) must pick the
// full price (2900), not the prorated amount (980) that happens to be more
// recent. Under the reverted recency rule this fails and picks 980 — see the
// decisive mutation in the task report.
func TestModalRecurringPriceCents_OneVsOne_Prorated(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	txs := []*entity.Transaction{
		mkRecurringTx(2900, 20, now), // full price, older
		mkRecurringTx(980, 1, now),   // prorated partial, MORE RECENT
	}
	if got := modalRecurringPriceCents(txs); got != 2900 {
		t.Errorf("modalRecurringPriceCents = %d, want 2900 (the full price) — the more "+
			"recent prorated charge (980) won instead, reintroducing F16 for the most "+
			"common real shape: a new subscription's second charge", got)
	}
}

// TestModalRecurringPriceCents_OneVsOne_GenuineUpgrade: an upgrade where the
// new, higher price is also the more recent one. Both the reverted recency
// rule and the chosen higher-amount rule agree here — included for
// completeness per the task's required test list, not because it
// discriminates between the two rules.
func TestModalRecurringPriceCents_OneVsOne_GenuineUpgrade(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	txs := []*entity.Transaction{
		mkRecurringTx(1900, 20, now), // old plan, older
		mkRecurringTx(2900, 1, now),  // new plan, more recent, HIGHER
	}
	if got := modalRecurringPriceCents(txs); got != 2900 {
		t.Errorf("modalRecurringPriceCents = %d, want 2900 (the new, higher, more recent price)", got)
	}
}

// TestModalRecurringPriceCents_OneVsOne_Downgrade_StaleForOneCycle pins the
// chosen rule's own documented failure mode (see modalRecurringPriceCents'
// comment): a genuine downgrade that has billed its new, lower price exactly
// once ties 1-vs-1 against the single historical charge at the old, higher
// price, and this rule reads the OLD higher price until the new price bills
// a second time. This is not a bug to fix — it is the accepted, self-healing
// (within one more billing cycle) cost of preferring the higher amount on a
// tie, documented here so a future reader does not "fix" it back into F16.
func TestModalRecurringPriceCents_OneVsOne_Downgrade_StaleForOneCycle(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	txs := []*entity.Transaction{
		mkRecurringTx(2900, 20, now), // old plan, older, HIGHER
		mkRecurringTx(1900, 1, now),  // new plan (genuine downgrade), more recent, lower
	}
	if got := modalRecurringPriceCents(txs); got != 2900 {
		t.Errorf("modalRecurringPriceCents = %d, want 2900 (the stale old price — this is "+
			"the documented, self-healing failure mode of the higher-amount tiebreak, not "+
			"a regression)", got)
	}
}

// TestModalRecurringPriceCents_SingleCharge: exactly one recurring charge —
// no tie is possible, it is simply the price.
func TestModalRecurringPriceCents_SingleCharge(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	txs := []*entity.Transaction{
		mkRecurringTx(2900, 5, now),
	}
	if got := modalRecurringPriceCents(txs); got != 2900 {
		t.Errorf("modalRecurringPriceCents = %d, want 2900", got)
	}
}

// TestModalRecurringPriceCents_ZeroPositiveRecurring: every recurring charge
// is non-positive (refunds/adjustments only) — there is no positive amount
// anywhere to call a price, so this falls back to the LAST charge's own
// (negative) amount rather than inventing one.
func TestModalRecurringPriceCents_ZeroPositiveRecurring(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	txs := []*entity.Transaction{
		mkRecurringTx(-500, 20, now),
		mkRecurringTx(-900, 1, now), // last chronologically
	}
	if got := modalRecurringPriceCents(txs); got != -900 {
		t.Errorf("modalRecurringPriceCents = %d, want -900 (the last charge, the only "+
			"fallback available for an all-non-positive history)", got)
	}
}
