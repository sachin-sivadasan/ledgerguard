package service

import (
	"context"
	"errors"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	domainservice "github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// Mock implementations
type mockTransactionFetcher struct {
	transactions []*entity.Transaction
	err          error
}

func (m *mockTransactionFetcher) FetchTransactions(ctx context.Context, accessToken string, appID uuid.UUID, from, to time.Time) ([]*entity.Transaction, error) {
	return m.transactions, m.err
}

type mockTransactionRepo struct {
	upsertCalls    int
	upsertBatchTxs []*entity.Transaction
	err            error
}

func (m *mockTransactionRepo) Upsert(ctx context.Context, tx *entity.Transaction) error {
	m.upsertCalls++
	return m.err
}

func (m *mockTransactionRepo) UpsertBatch(ctx context.Context, txs []*entity.Transaction) error {
	m.upsertBatchTxs = txs
	return m.err
}

func (m *mockTransactionRepo) FindByAppID(ctx context.Context, appID uuid.UUID, from, to time.Time) ([]*entity.Transaction, error) {
	return nil, nil
}

func (m *mockTransactionRepo) FindByShopifyGID(ctx context.Context, shopifyGID string) (*entity.Transaction, error) {
	return nil, nil
}

func (m *mockTransactionRepo) CountByAppID(ctx context.Context, appID uuid.UUID) (int64, error) {
	return int64(len(m.upsertBatchTxs)), nil
}

func (m *mockTransactionRepo) GetEarningsSummary(ctx context.Context, appID uuid.UUID) (*repository.EarningsSummary, error) {
	return &repository.EarningsSummary{}, nil
}

func (m *mockTransactionRepo) GetPendingByAvailableDate(ctx context.Context, appID uuid.UUID) ([]repository.EarningsByDate, error) {
	return nil, nil
}

func (m *mockTransactionRepo) GetUpcomingAvailability(ctx context.Context, appID uuid.UUID, days int) ([]repository.EarningsByDate, error) {
	return nil, nil
}

func (m *mockTransactionRepo) FindByDomain(ctx context.Context, appID uuid.UUID, domain string, from, to time.Time) ([]*entity.Transaction, error) {
	return nil, nil
}

func (m *mockTransactionRepo) GetEarningsSummaryByDomain(ctx context.Context, appID uuid.UUID, domain string) (*repository.EarningsSummary, error) {
	return &repository.EarningsSummary{}, nil
}
func (m *mockTransactionRepo) FindByAppIDPaginated(ctx context.Context, appID uuid.UUID, filters repository.TransactionFilters) (*repository.TransactionPage, error) {
	return &repository.TransactionPage{}, nil
}

type mockAppRepoForSync struct {
	app *entity.App
	err error
}

func (m *mockAppRepoForSync) Create(ctx context.Context, app *entity.App) error {
	return nil
}

func (m *mockAppRepoForSync) FindByID(ctx context.Context, id uuid.UUID) (*entity.App, error) {
	return m.app, m.err
}

func (m *mockAppRepoForSync) FindByPartnerAccountID(ctx context.Context, partnerAccountID uuid.UUID) ([]*entity.App, error) {
	if m.app != nil {
		return []*entity.App{m.app}, nil
	}
	return nil, m.err
}

func (m *mockAppRepoForSync) FindByPartnerAppID(ctx context.Context, partnerAccountID uuid.UUID, partnerAppID string) (*entity.App, error) {
	return m.app, m.err
}

func (m *mockAppRepoForSync) Update(ctx context.Context, app *entity.App) error {
	return nil
}

func (m *mockAppRepoForSync) Delete(ctx context.Context, id uuid.UUID) error {
	return nil
}

func (m *mockAppRepoForSync) FindAllByPartnerAppID(ctx context.Context, partnerAppID string) ([]*entity.App, error) {
	if m.app != nil {
		return []*entity.App{m.app}, nil
	}
	return nil, m.err
}

type mockPartnerRepoForSync struct {
	account *entity.PartnerAccount
	err     error
}

func (m *mockPartnerRepoForSync) Create(ctx context.Context, account *entity.PartnerAccount) error {
	return nil
}

func (m *mockPartnerRepoForSync) FindByID(ctx context.Context, id uuid.UUID) (*entity.PartnerAccount, error) {
	return m.account, m.err
}

func (m *mockPartnerRepoForSync) FindByUserID(ctx context.Context, userID uuid.UUID) (*entity.PartnerAccount, error) {
	return m.account, m.err
}

func (m *mockPartnerRepoForSync) FindByOrgID(ctx context.Context, orgID uuid.UUID) (*entity.PartnerAccount, error) {
	return m.account, m.err
}

func (m *mockPartnerRepoForSync) FindByPartnerID(ctx context.Context, partnerID string) (*entity.PartnerAccount, error) {
	return nil, nil
}

func (m *mockPartnerRepoForSync) Update(ctx context.Context, account *entity.PartnerAccount) error {
	return nil
}

func (m *mockPartnerRepoForSync) Delete(ctx context.Context, userID uuid.UUID) error {
	return nil
}

func (m *mockPartnerRepoForSync) GetAllIDs(ctx context.Context) ([]uuid.UUID, error) {
	if m.account != nil {
		return []uuid.UUID{m.account.ID}, nil
	}
	return []uuid.UUID{}, nil
}

type mockDecryptorForSync struct {
	decrypted []byte
	err       error
}

func (m *mockDecryptorForSync) Decrypt(ciphertext []byte) ([]byte, error) {
	return m.decrypted, m.err
}

type mockLedgerRebuilder struct {
	result *domainservice.LedgerRebuildResult
	err    error
}

func (m *mockLedgerRebuilder) RebuildFromTransactions(ctx context.Context, appID uuid.UUID, now time.Time) (*domainservice.LedgerRebuildResult, error) {
	if m.result != nil {
		return m.result, m.err
	}
	// Return default result
	return &domainservice.LedgerRebuildResult{
		AppID:                appID,
		SubscriptionsUpdated: 0,
		TotalMRRCents:        0,
		TotalUsageCents:      0,
		RiskSummary:          domainservice.RiskSummary{},
		RebuildAt:            now,
	}, m.err
}

func (m *mockLedgerRebuilder) BackfillHistoricalSnapshots(ctx context.Context, appID uuid.UUID, transactions []*entity.Transaction) (int, error) {
	return 0, m.err
}

func (m *mockLedgerRebuilder) RefreshTodaySnapshot(ctx context.Context, appID uuid.UUID) error {
	return m.err
}

func TestSyncService_SyncApp_Success(t *testing.T) {
	appID := uuid.New()
	partnerAccountID := uuid.New()

	app := &entity.App{
		ID:               appID,
		PartnerAccountID: partnerAccountID,
		PartnerAppID:     "gid://partners/App/123",
		Name:             "Test App",
		// entity.NewApp sets TrackingEnabled true; a struct literal defaults it to
		// false, and every sync entry point now refuses an untracked app (F121).
		TrackingEnabled: true,
	}

	partnerAccount := &entity.PartnerAccount{
		ID:                   partnerAccountID,
		PartnerID:            "org123",
		EncryptedAccessToken: []byte("encrypted"),
	}

	transactions := []*entity.Transaction{
		{
			ID:              uuid.New(),
			AppID:           appID,
			PartnerAppGID:   "gid://partners/App/123",
			ShopifyGID:      "gid://shopify/Transaction/1",
			MyshopifyDomain: "store1.myshopify.com",
			ChargeType:      valueobject.ChargeTypeRecurring,
			NetAmountCents:  2999,
			Currency:        "USD",
			TransactionDate: time.Now(),
		},
		{
			ID:              uuid.New(),
			AppID:           appID,
			PartnerAppGID:   "gid://partners/App/123",
			ShopifyGID:      "gid://shopify/Transaction/2",
			MyshopifyDomain: "store2.myshopify.com",
			ChargeType:      valueobject.ChargeTypeUsage,
			NetAmountCents:  500,
			Currency:        "USD",
			TransactionDate: time.Now(),
		},
	}

	fetcher := &mockTransactionFetcher{transactions: transactions}
	txRepo := &mockTransactionRepo{}
	appRepo := &mockAppRepoForSync{app: app}
	partnerRepo := &mockPartnerRepoForSync{account: partnerAccount}
	decryptor := &mockDecryptorForSync{decrypted: []byte("decrypted-token")}
	ledger := &mockLedgerRebuilder{}

	service := NewSyncService(fetcher, txRepo, appRepo, partnerRepo, decryptor, ledger)

	result, err := service.SyncApp(context.Background(), appID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.TransactionCount != 2 {
		t.Errorf("expected 2 transactions, got %d", result.TransactionCount)
	}

	if len(txRepo.upsertBatchTxs) != 2 {
		t.Errorf("expected 2 upsert calls, got %d", len(txRepo.upsertBatchTxs))
	}
}

func TestSyncService_SyncApp_AppNotFound(t *testing.T) {
	appRepo := &mockAppRepoForSync{err: errors.New("not found")}
	service := NewSyncService(nil, nil, appRepo, nil, nil, nil)

	_, err := service.SyncApp(context.Background(), uuid.New())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestSyncService_SyncApp_FetchError(t *testing.T) {
	appID := uuid.New()
	partnerAccountID := uuid.New()

	app := &entity.App{
		ID:               appID,
		PartnerAccountID: partnerAccountID,
		// entity.NewApp sets TrackingEnabled true; a struct literal defaults it to
		// false, and every sync entry point now refuses an untracked app (F121).
		TrackingEnabled: true,
	}

	partnerAccount := &entity.PartnerAccount{
		ID:                   partnerAccountID,
		EncryptedAccessToken: []byte("encrypted"),
	}

	fetcher := &mockTransactionFetcher{err: errors.New("API error")}
	appRepo := &mockAppRepoForSync{app: app}
	partnerRepo := &mockPartnerRepoForSync{account: partnerAccount}
	decryptor := &mockDecryptorForSync{decrypted: []byte("token")}

	service := NewSyncService(fetcher, nil, appRepo, partnerRepo, decryptor, nil)

	_, err := service.SyncApp(context.Background(), appID)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestSyncService_SyncApp_NoTransactions(t *testing.T) {
	appID := uuid.New()
	partnerAccountID := uuid.New()

	app := &entity.App{
		ID:               appID,
		PartnerAccountID: partnerAccountID,
		// entity.NewApp sets TrackingEnabled true; a struct literal defaults it to
		// false, and every sync entry point now refuses an untracked app (F121).
		TrackingEnabled: true,
	}

	partnerAccount := &entity.PartnerAccount{
		ID:                   partnerAccountID,
		EncryptedAccessToken: []byte("encrypted"),
	}

	fetcher := &mockTransactionFetcher{transactions: []*entity.Transaction{}}
	txRepo := &mockTransactionRepo{}
	appRepo := &mockAppRepoForSync{app: app}
	partnerRepo := &mockPartnerRepoForSync{account: partnerAccount}
	decryptor := &mockDecryptorForSync{decrypted: []byte("token")}
	ledger := &mockLedgerRebuilder{}

	service := NewSyncService(fetcher, txRepo, appRepo, partnerRepo, decryptor, ledger)

	result, err := service.SyncApp(context.Background(), appID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.TransactionCount != 0 {
		t.Errorf("expected 0 transactions, got %d", result.TransactionCount)
	}
}

func TestSyncService_SyncAllApps(t *testing.T) {
	partnerAccountID := uuid.New()
	appID := uuid.New()

	app := &entity.App{
		ID:               appID,
		PartnerAccountID: partnerAccountID,
		TrackingEnabled:  true,
	}

	partnerAccount := &entity.PartnerAccount{
		ID:                   partnerAccountID,
		EncryptedAccessToken: []byte("encrypted"),
	}

	transactions := []*entity.Transaction{
		{
			ID:         uuid.New(),
			AppID:      appID,
			ShopifyGID: "gid://shopify/Transaction/1",
			ChargeType: valueobject.ChargeTypeRecurring,
		},
	}

	fetcher := &mockTransactionFetcher{transactions: transactions}
	txRepo := &mockTransactionRepo{}
	appRepo := &mockAppRepoForSync{app: app}
	partnerRepo := &mockPartnerRepoForSync{account: partnerAccount}
	decryptor := &mockDecryptorForSync{decrypted: []byte("token")}
	ledger := &mockLedgerRebuilder{}

	service := NewSyncService(fetcher, txRepo, appRepo, partnerRepo, decryptor, ledger)

	results, err := service.SyncAllApps(context.Background(), partnerAccountID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(results) != 1 {
		t.Errorf("expected 1 result, got %d", len(results))
	}
}

func (m *mockTransactionRepo) GetTransactionSummary(_ context.Context, _ uuid.UUID, _ repository.TransactionFilters) (*repository.TransactionSummary, error) {
	return &repository.TransactionSummary{}, nil
}

func (m *mockAppRepoForSync) UpdateInstallCount(ctx context.Context, appID uuid.UUID, count int) error {
	return nil
}

// ctxCapturingAppRepo records the context SyncApp reaches the repo layer with, then stops
// the sync early (the error short-circuits SyncApp — we only care about the context).
type ctxCapturingAppRepo struct {
	*mockAppRepoForSync
	gotCtx chan context.Context
}

func (m *ctxCapturingAppRepo) FindByID(ctx context.Context, id uuid.UUID) (*entity.App, error) {
	m.gotCtx <- ctx
	return nil, errors.New("stop here — context already captured")
}

// TestTriggerSync_BackgroundContextKeepsRequestIDAndSurvivesCancel pins both halves of the
// fire-and-forget contract: the background sync must (a) inherit the enqueuing request's
// correlation id so its logs tie back to the click that started it, and (b) NOT be
// cancelled when that request's context is cancelled, which happens as soon as the HTTP
// handler returns. context.Background() satisfied (b) and silently broke (a).
func TestTriggerSync_BackgroundContextKeepsRequestIDAndSurvivesCancel(t *testing.T) {
	repo := &ctxCapturingAppRepo{
		mockAppRepoForSync: &mockAppRepoForSync{},
		gotCtx:             make(chan context.Context, 1),
	}
	svc := NewSyncService(&mockTransactionFetcher{}, nil, repo, nil, nil, nil)

	parent := logging.ContextWithRequestID(context.Background(), "req-abc123")
	parent, cancel := context.WithCancel(parent)

	if err := svc.TriggerSync(parent, uuid.New(), uuid.New(), uuid.New()); err != nil {
		t.Fatalf("TriggerSync returned error: %v", err)
	}
	// The request ends immediately — the background sync must outlive it.
	cancel()

	select {
	case got := <-repo.gotCtx:
		if id := logging.RequestIDFromContext(got); id != "req-abc123" {
			t.Errorf("background context lost the request id: got %q, want %q", id, "req-abc123")
		}
		if err := got.Err(); err != nil {
			t.Errorf("background context was cancelled with the request: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SyncApp never reached the repo layer — background sync did not start")
	}
}

// Webhook identity (F74) is not exercised by these tests; a token never resolves
// and nothing mints one, which is the production default.
func (m *mockAppRepoForSync) FindByWebhookTokenHash(context.Context, string) (*entity.App, error) {
	return nil, persistence.ErrAppNotFound
}
func (m *mockAppRepoForSync) SetWebhookTokenHash(context.Context, uuid.UUID, string) error {
	return nil
}
