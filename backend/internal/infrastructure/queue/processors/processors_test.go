package processors

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	domainservice "github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/external"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"
)

// ==================== Mocks ====================

// --- SyncJobRepo ---

type mockSyncJobRepo struct {
	// mu guards all fields below. FullSyncProcessor drives Create/FindByParentJobID from
	// its wave goroutines while tests concurrently complete children, so every accessor
	// locks and the Find* readers return copies (callers read a snapshot, never a pointer
	// another goroutine is mutating). Run under -race.
	mu       sync.Mutex
	jobs     map[uuid.UUID]*entity.SyncJob
	created  []*entity.SyncJob
	failedID uuid.UUID
	failMsg  string
}

func newMockSyncJobRepo() *mockSyncJobRepo {
	return &mockSyncJobRepo{jobs: make(map[uuid.UUID]*entity.SyncJob)}
}

// copyJob returns a shallow copy so callers read a stable snapshot of the value fields
// (Status, timestamps) without racing a concurrent writer holding the original.
func copyJob(j *entity.SyncJob) *entity.SyncJob { cp := *j; return &cp }

func (m *mockSyncJobRepo) Create(_ context.Context, job *entity.SyncJob) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.jobs[job.ID] = job
	m.created = append(m.created, job)
	return nil
}
func (m *mockSyncJobRepo) FindByID(_ context.Context, id uuid.UUID) (*entity.SyncJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		return copyJob(j), nil
	}
	return nil, fmt.Errorf("not found")
}
func (m *mockSyncJobRepo) FindByStatus(_ context.Context, status entity.SyncJobStatus) ([]*entity.SyncJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []*entity.SyncJob
	for _, j := range m.jobs {
		if j.Status == status {
			result = append(result, copyJob(j))
		}
	}
	return result, nil
}
func (m *mockSyncJobRepo) FindActiveByAppIDAndType(_ context.Context, _ uuid.UUID, _ string) (*entity.SyncJob, error) {
	return nil, nil
}
func (m *mockSyncJobRepo) FindByParentJobID(_ context.Context, parentID uuid.UUID) ([]*entity.SyncJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []*entity.SyncJob
	for _, j := range m.jobs {
		if j.ParentJobID != nil && *j.ParentJobID == parentID {
			result = append(result, copyJob(j))
		}
	}
	return result, nil
}
func (m *mockSyncJobRepo) ListByAppID(_ context.Context, _ uuid.UUID, _ string, _ string, _, _ int) ([]*entity.SyncJob, int, error) {
	return nil, 0, nil
}
func (m *mockSyncJobRepo) UpdateStatus(_ context.Context, id uuid.UUID, status entity.SyncJobStatus) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		j.Status = status
	}
	return nil
}

// progressFor returns the job's persisted (total, completed) — what every
// progress surface reports as work done (F98).
func (m *mockSyncJobRepo) progressFor(id uuid.UUID) (total, completed int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		return j.TotalItems, j.CompletedItems
	}
	return 0, 0
}

func (m *mockSyncJobRepo) UpdateProgress(_ context.Context, id uuid.UUID, total, completed int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		j.TotalItems = total
		j.CompletedItems = completed
	}
	return nil
}
func (m *mockSyncJobRepo) MarkStarted(_ context.Context, id uuid.UUID, workerID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		j.Status = entity.SyncJobStatusProcessing
		j.WorkerID = workerID
	}
	return nil
}
func (m *mockSyncJobRepo) MarkCompleted(_ context.Context, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		j.Status = entity.SyncJobStatusCompleted
		now := time.Now().UTC()
		j.CompletedAt = &now
	}
	return nil
}
func (m *mockSyncJobRepo) MarkFailed(_ context.Context, id uuid.UUID, errMsg string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failedID = id
	m.failMsg = errMsg
	if j, ok := m.jobs[id]; ok {
		j.Status = entity.SyncJobStatusFailed
		j.ErrorMessage = errMsg
	}
	return nil
}
func (m *mockSyncJobRepo) MarkPendingIfProcessing(_ context.Context, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		if j.Status == entity.SyncJobStatusProcessing {
			j.Status = entity.SyncJobStatusPending
		}
	}
	return nil
}

// completeChildren marks every child job (those with a parent) completed, under the lock —
// the thread-safe way for a test to simulate children finishing while Process runs.
func (m *mockSyncJobRepo) completeChildren() {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	for _, j := range m.jobs {
		if j.ParentJobID != nil {
			j.Status = entity.SyncJobStatusCompleted
			j.CompletedAt = &now
		}
	}
}

// --- AppRepo ---

type mockAppRepo struct {
	apps           map[uuid.UUID]*entity.App
	fullRowUpdated bool  // set when the full-row Update is called (a sync must NOT use it)
	installWrites  []int // every UpdateInstallCount value, in order (F100c)
}

func (m *mockAppRepo) Create(_ context.Context, _ *entity.App) error { return nil }
func (m *mockAppRepo) Update(_ context.Context, _ *entity.App) error {
	m.fullRowUpdated = true
	return nil
}
func (m *mockAppRepo) Delete(_ context.Context, _ uuid.UUID) error { return nil }
func (m *mockAppRepo) FindByPartnerAccountID(_ context.Context, _ uuid.UUID) ([]*entity.App, error) {
	return nil, nil
}
func (m *mockAppRepo) FindByPartnerAppID(_ context.Context, _ uuid.UUID, _ string) (*entity.App, error) {
	return nil, fmt.Errorf("not found")
}
func (m *mockAppRepo) FindAllByPartnerAppID(_ context.Context, _ string) ([]*entity.App, error) {
	return nil, nil
}
func (m *mockAppRepo) FindByID(_ context.Context, id uuid.UUID) (*entity.App, error) {
	if a, ok := m.apps[id]; ok {
		return a, nil
	}
	return nil, fmt.Errorf("not found")
}

// --- PartnerRepo ---

type mockPartnerRepo struct {
	accounts map[uuid.UUID]*entity.PartnerAccount // keyed by ID
}

func (m *mockPartnerRepo) Create(_ context.Context, _ *entity.PartnerAccount) error { return nil }
func (m *mockPartnerRepo) Update(_ context.Context, _ *entity.PartnerAccount) error { return nil }
func (m *mockPartnerRepo) Delete(_ context.Context, _ uuid.UUID) error              { return nil }
func (m *mockPartnerRepo) GetAllIDs(_ context.Context) ([]uuid.UUID, error)         { return nil, nil }
func (m *mockPartnerRepo) FindByUserID(_ context.Context, _ uuid.UUID) (*entity.PartnerAccount, error) {
	return nil, fmt.Errorf("not found")
}
func (m *mockPartnerRepo) FindByOrgID(_ context.Context, _ uuid.UUID) (*entity.PartnerAccount, error) {
	return nil, fmt.Errorf("not found")
}
func (m *mockPartnerRepo) FindByPartnerID(_ context.Context, _ string) (*entity.PartnerAccount, error) {
	return nil, fmt.Errorf("not found")
}
func (m *mockPartnerRepo) FindByID(_ context.Context, id uuid.UUID) (*entity.PartnerAccount, error) {
	if a, ok := m.accounts[id]; ok {
		return a, nil
	}
	return nil, fmt.Errorf("not found")
}

// --- Decryptor ---

type mockDecryptor struct{}

func (d *mockDecryptor) Decrypt(_ []byte) ([]byte, error) {
	return []byte("fake-token"), nil
}

// --- TransactionFetcher ---

type mockTransactionFetcher struct {
	transactions []*entity.Transaction
	err          error
	capturedFrom time.Time // records the `from` passed to FetchTransactions
}

func (m *mockTransactionFetcher) FetchTransactions(_ context.Context, _ string, _ uuid.UUID, from, _ time.Time) ([]*entity.Transaction, error) {
	m.capturedFrom = from
	return m.transactions, m.err
}

// --- TransactionRepo ---

type mockTransactionRepo struct {
	upserted []*entity.Transaction
	// findFrom records the `from` bound of the last FindByAppID call, so a test
	// can assert the WINDOW and not merely that the call happened.
	findFrom time.Time
}

func (m *mockTransactionRepo) Upsert(_ context.Context, _ *entity.Transaction) error { return nil }
func (m *mockTransactionRepo) UpsertBatch(_ context.Context, txs []*entity.Transaction) error {
	m.upserted = append(m.upserted, txs...)
	return nil
}
func (m *mockTransactionRepo) FindByAppID(_ context.Context, _ uuid.UUID, from, _ time.Time) ([]*entity.Transaction, error) {
	m.findFrom = from
	return m.upserted, nil
}
func (m *mockTransactionRepo) FindByShopifyGID(_ context.Context, _ string) (*entity.Transaction, error) {
	return nil, nil
}
func (m *mockTransactionRepo) CountByAppID(_ context.Context, _ uuid.UUID) (int64, error) {
	return int64(len(m.upserted)), nil
}
func (m *mockTransactionRepo) GetEarningsSummary(_ context.Context, _ uuid.UUID) (*repository.EarningsSummary, error) {
	return nil, nil
}
func (m *mockTransactionRepo) GetPendingByAvailableDate(_ context.Context, _ uuid.UUID) ([]repository.EarningsByDate, error) {
	return nil, nil
}
func (m *mockTransactionRepo) GetUpcomingAvailability(_ context.Context, _ uuid.UUID, _ int) ([]repository.EarningsByDate, error) {
	return nil, nil
}
func (m *mockTransactionRepo) FindByDomain(_ context.Context, _ uuid.UUID, _ string, _, _ time.Time) ([]*entity.Transaction, error) {
	return nil, nil
}
func (m *mockTransactionRepo) GetEarningsSummaryByDomain(_ context.Context, _ uuid.UUID, _ string) (*repository.EarningsSummary, error) {
	return nil, nil
}
func (m *mockTransactionRepo) FindByAppIDPaginated(_ context.Context, _ uuid.UUID, _ repository.TransactionFilters) (*repository.TransactionPage, error) {
	return &repository.TransactionPage{}, nil
}

// --- LedgerRebuilder ---

type mockLedgerRebuilder struct {
	rebuildCalled      bool
	backfillCalled     bool
	backfillResult     int
	refreshTodayCalled bool
}

func (m *mockLedgerRebuilder) RebuildFromTransactions(_ context.Context, _ uuid.UUID, _ time.Time) (*domainservice.LedgerRebuildResult, error) {
	m.rebuildCalled = true
	return &domainservice.LedgerRebuildResult{}, nil
}
func (m *mockLedgerRebuilder) BackfillHistoricalSnapshots(_ context.Context, _ uuid.UUID, _ []*entity.Transaction) (int, error) {
	m.backfillCalled = true
	return m.backfillResult, nil
}

func (m *mockLedgerRebuilder) RefreshTodaySnapshot(_ context.Context, _ uuid.UUID) error {
	m.refreshTodayCalled = true
	return nil
}

// --- EventFetcher ---

type mockEventFetcher struct {
	events []external.AppEvent
	err    error
}

func (m *mockEventFetcher) FetchAppEvents(_ context.Context, _, _, _, _ string) ([]external.AppEvent, error) {
	return m.events, m.err
}

// --- AppEventRepo ---

type mockAppEventRepo struct {
	upserted []*entity.AppEvent
}

func (m *mockAppEventRepo) UpsertBatch(_ context.Context, events []*entity.AppEvent) error {
	m.upserted = append(m.upserted, events...)
	return nil
}
func (m *mockAppEventRepo) FindByAppAndShop(_ context.Context, _ uuid.UUID, _ string) ([]*entity.AppEvent, error) {
	return nil, nil
}
func (m *mockAppEventRepo) FindByAppID(_ context.Context, _ uuid.UUID) ([]*entity.AppEvent, error) {
	return nil, nil
}
func (m *mockAppEventRepo) FindByAppIDPaginated(_ context.Context, _ uuid.UUID, _ repository.EventFilters) (*repository.EventPage, error) {
	return &repository.EventPage{}, nil
}

// --- SubscriptionRepo ---

type mockSubRepo struct {
	subs     []*entity.Subscription
	upserted []*entity.Subscription
}

func (m *mockSubRepo) Upsert(_ context.Context, sub *entity.Subscription) error {
	m.upserted = append(m.upserted, sub)
	return nil
}
func (m *mockSubRepo) FindByID(_ context.Context, _ uuid.UUID) (*entity.Subscription, error) {
	return nil, nil
}
func (m *mockSubRepo) FindByAppID(_ context.Context, _ uuid.UUID) ([]*entity.Subscription, error) {
	return m.subs, nil
}
func (m *mockSubRepo) FindByShopifyGID(_ context.Context, _ string) (*entity.Subscription, error) {
	return nil, nil
}
func (m *mockSubRepo) FindByAppIDAndDomain(_ context.Context, _ uuid.UUID, _ string) (*entity.Subscription, error) {
	return nil, nil
}
func (m *mockSubRepo) FindByRiskState(_ context.Context, _ uuid.UUID, _ valueobject.RiskState) ([]*entity.Subscription, error) {
	return nil, nil
}
func (m *mockSubRepo) ReplaceForApp(ctx context.Context, appID uuid.UUID, subs []*entity.Subscription) error {
	return nil
}
func (m *mockSubRepo) DeleteByAppID(_ context.Context, _ uuid.UUID) error     { return nil }
func (m *mockSubRepo) SoftDeleteByAppID(_ context.Context, _ uuid.UUID) error { return nil }
func (m *mockSubRepo) FindDeletedByAppID(_ context.Context, _ uuid.UUID) ([]*entity.Subscription, error) {
	return nil, nil
}
func (m *mockSubRepo) RestoreByID(_ context.Context, _ uuid.UUID) error { return nil }
func (m *mockSubRepo) FindWithFilters(_ context.Context, _ uuid.UUID, _ repository.SubscriptionFilters) (*repository.SubscriptionPage, error) {
	return nil, nil
}
func (m *mockSubRepo) GetSummary(_ context.Context, _ uuid.UUID) (*repository.SubscriptionSummary, error) {
	return nil, nil
}
func (m *mockSubRepo) GetPriceStats(_ context.Context, _ uuid.UUID) (*repository.PriceStats, error) {
	return nil, nil
}

// --- ShopRepo ---

type mockShopRepo struct {
	shops    map[string]*entity.Shop
	upserted []*entity.Shop
}

func newMockShopRepo() *mockShopRepo {
	return &mockShopRepo{shops: make(map[string]*entity.Shop)}
}

func (m *mockShopRepo) Upsert(_ context.Context, shop *entity.Shop) error {
	m.upserted = append(m.upserted, shop)
	m.shops[shop.MyshopifyDomain] = shop
	return nil
}
func (m *mockShopRepo) FindByDomain(_ context.Context, domain string) (*entity.Shop, error) {
	if s, ok := m.shops[domain]; ok {
		return s, nil
	}
	return nil, nil
}
func (m *mockShopRepo) FindByDomains(_ context.Context, domains []string) (map[string]*entity.Shop, error) {
	result := make(map[string]*entity.Shop)
	for _, d := range domains {
		if s, ok := m.shops[d]; ok {
			result[d] = s
		}
	}
	return result, nil
}

// --- ShopBrandFetcher ---

type mockBrandFetcher struct {
	shop *entity.Shop
	err  error
}

func (m *mockBrandFetcher) FetchBrand(_ context.Context, domain string) (*entity.Shop, error) {
	if m.err != nil {
		return nil, m.err
	}
	if m.shop != nil {
		return m.shop, nil
	}
	return &entity.Shop{
		ID:              uuid.New(),
		MyshopifyDomain: domain,
		ShopName:        "Test Shop",
	}, nil
}

// --- ReviewScraper ---

type mockReviewScraper struct {
	reviews []external.ScrapedReview
	err     error
}

func (m *mockReviewScraper) ScrapeReviews(_ context.Context, _ string, _ int) ([]external.ScrapedReview, error) {
	return m.reviews, m.err
}

// --- AppReviewRepo ---

type mockReviewRepo struct {
	upserted []*entity.AppReview
}

func (m *mockReviewRepo) UpsertBatch(_ context.Context, reviews []*entity.AppReview) error {
	m.upserted = append(m.upserted, reviews...)
	return nil
}
func (m *mockReviewRepo) FindByAppID(_ context.Context, _ uuid.UUID, _, _ int) ([]*entity.AppReview, error) {
	return nil, nil
}
func (m *mockReviewRepo) FindAllByAppID(_ context.Context, _ uuid.UUID) ([]*entity.AppReview, error) {
	return nil, nil
}
func (m *mockReviewRepo) CountByAppID(_ context.Context, _ uuid.UUID) (int, error) {
	return 0, nil
}

// ==================== Helpers ====================

func setupRedis(t *testing.T) (*redis.Client, *queue.LockManager, *queue.ProgressTracker) {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)

	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { client.Close() })

	syncJobRepo := newMockSyncJobRepo()
	lm := queue.NewLockManager(client)
	pt := queue.NewProgressTracker(client, syncJobRepo, 0, 0)
	return client, lm, pt
}

func makePayload(appID, userID, partnerID uuid.UUID, jobType string) *queue.SyncJobPayload {
	return &queue.SyncJobPayload{
		JobID:            uuid.New(),
		AppID:            appID,
		UserID:           userID,
		PartnerAccountID: partnerID,
		JobType:          jobType,
		EnqueuedAt:       time.Now().UTC(),
	}
}

func setupProcessorContext(t *testing.T) (uuid.UUID, uuid.UUID, uuid.UUID, *mockAppRepo, *mockPartnerRepo, *mockDecryptor) {
	t.Helper()
	appID := uuid.New()
	userID := uuid.New()
	partnerID := uuid.New()

	appRepo := &mockAppRepo{apps: map[uuid.UUID]*entity.App{
		appID: {ID: appID, PartnerAccountID: partnerID, Name: "Test App", PartnerAppID: "gid://partners/App/123"},
	}}
	partnerRepo := &mockPartnerRepo{accounts: map[uuid.UUID]*entity.PartnerAccount{
		partnerID: {ID: partnerID, UserID: userID, PartnerID: "org-123", EncryptedAccessToken: []byte("enc")},
	}}

	return appID, userID, partnerID, appRepo, partnerRepo, &mockDecryptor{}
}

// ==================== TransactionProcessor Tests ====================

func TestTransactionProcessor_Type(t *testing.T) {
	p := &TransactionProcessor{}
	if p.Type() != entity.SyncJobTypeTransactionSync {
		t.Errorf("Expected %s, got %s", entity.SyncJobTypeTransactionSync, p.Type())
	}
}

func TestTransactionProcessor_Success(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, partnerRepo, decryptor := setupProcessorContext(t)

	syncJobRepo := newMockSyncJobRepo()
	txRepo := &mockTransactionRepo{}
	ledger := &mockLedgerRebuilder{}

	fetcher := &mockTransactionFetcher{
		transactions: []*entity.Transaction{
			{ID: uuid.New(), AppID: appID, PartnerAppGID: "gid://partners/App/123", ShopifyGID: "tx1"},
			{ID: uuid.New(), AppID: appID, PartnerAppGID: "gid://partners/App/123", ShopifyGID: "tx2"},
		},
	}

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeTransactionSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeTransactionSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewTransactionProcessor(fetcher, txRepo, appRepo, partnerRepo, decryptor, ledger, syncJobRepo, lm, pt)
	err := p.Process(context.Background(), payload)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	if len(txRepo.upserted) != 2 {
		t.Errorf("Expected 2 transactions upserted, got %d", len(txRepo.upserted))
	}
	if !ledger.rebuildCalled {
		t.Error("Expected ledger rebuild to be called")
	}
}

// TestTransactionProcessor_FullSyncFetchesFromHistoryStart: a full sync (LookbackDays==0)
// fetches from SyncHistoryStart — the entire history, not a trailing window.
func TestTransactionProcessor_FullSyncFetchesFromHistoryStart(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, partnerRepo, decryptor := setupProcessorContext(t)

	syncJobRepo := newMockSyncJobRepo()
	fetcher := &mockTransactionFetcher{}
	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeTransactionSync) // LookbackDays == 0
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeTransactionSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewTransactionProcessor(fetcher, &mockTransactionRepo{}, appRepo, partnerRepo, decryptor, &mockLedgerRebuilder{}, syncJobRepo, lm, pt)
	if err := p.Process(context.Background(), payload); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if !fetcher.capturedFrom.Equal(domainservice.SyncHistoryStart) {
		t.Errorf("full sync should fetch from SyncHistoryStart (%s), got %s", domainservice.SyncHistoryStart, fetcher.capturedFrom)
	}
}

// TestTransactionProcessor_IncrementalSyncUsesLookbackDelta: a catch-up sync
// (LookbackDays>0) fetches only the small delta — after SyncHistoryStart, guarding that
// the two branches aren't swapped.
func TestTransactionProcessor_IncrementalSyncUsesLookbackDelta(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, partnerRepo, decryptor := setupProcessorContext(t)

	syncJobRepo := newMockSyncJobRepo()
	fetcher := &mockTransactionFetcher{}
	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeTransactionSync)
	payload.LookbackDays = 7
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeTransactionSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewTransactionProcessor(fetcher, &mockTransactionRepo{}, appRepo, partnerRepo, decryptor, &mockLedgerRebuilder{}, syncJobRepo, lm, pt)
	if err := p.Process(context.Background(), payload); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if !fetcher.capturedFrom.After(domainservice.SyncHistoryStart) {
		t.Errorf("incremental sync should fetch a recent delta (after SyncHistoryStart), got %s", fetcher.capturedFrom)
	}
	// ~7 days back, not the full history.
	if time.Since(fetcher.capturedFrom) > 30*24*time.Hour {
		t.Errorf("incremental sync fetched too far back (%s) — expected ~7 days", fetcher.capturedFrom)
	}
}

func TestTransactionProcessor_FetchError(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, partnerRepo, decryptor := setupProcessorContext(t)

	syncJobRepo := newMockSyncJobRepo()
	txRepo := &mockTransactionRepo{}

	fetcher := &mockTransactionFetcher{err: fmt.Errorf("API error")}
	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeTransactionSync)

	p := NewTransactionProcessor(fetcher, txRepo, appRepo, partnerRepo, decryptor, nil, syncJobRepo, lm, pt)
	err := p.Process(context.Background(), payload)
	if err == nil {
		t.Fatal("Expected error from failed fetch")
	}
}

func TestTransactionProcessor_Cancellation(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, partnerRepo, decryptor := setupProcessorContext(t)

	syncJobRepo := newMockSyncJobRepo()
	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeTransactionSync)

	// Set cancellation flag before processing
	_ = lm.RequestCancellation(context.Background(), payload.JobID)

	p := NewTransactionProcessor(&mockTransactionFetcher{}, &mockTransactionRepo{}, appRepo, partnerRepo, decryptor, nil, syncJobRepo, lm, pt)
	err := p.Process(context.Background(), payload)
	if err == nil {
		t.Fatal("Expected cancellation error")
	}
}

// ==================== SnapshotProcessor Tests ====================

func TestSnapshotProcessor_Type(t *testing.T) {
	p := &SnapshotProcessor{}
	if p.Type() != entity.SyncJobTypeSnapshotSync {
		t.Errorf("Expected %s, got %s", entity.SyncJobTypeSnapshotSync, p.Type())
	}
}

func TestSnapshotProcessor_Success(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, partnerRepo, decryptor := setupProcessorContext(t)

	syncJobRepo := newMockSyncJobRepo()
	txRepo := &mockTransactionRepo{
		upserted: []*entity.Transaction{
			{ID: uuid.New(), AppID: appID},
		},
	}
	ledger := &mockLedgerRebuilder{backfillResult: 5}

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeSnapshotSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeSnapshotSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewSnapshotProcessor(txRepo, appRepo, partnerRepo, decryptor, ledger, syncJobRepo, lm, pt)
	err := p.Process(context.Background(), payload)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	if !ledger.backfillCalled {
		t.Error("Expected backfill to be called")
	}
	// RISK-1: today's snapshot must be refreshed from the reconciled subs after backfill.
	if !ledger.refreshTodayCalled {
		t.Error("Expected RefreshTodaySnapshot to be called after backfill")
	}
}

func TestSnapshotProcessor_NoTransactions(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, partnerRepo, decryptor := setupProcessorContext(t)

	syncJobRepo := newMockSyncJobRepo()
	txRepo := &mockTransactionRepo{} // empty

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeSnapshotSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeSnapshotSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewSnapshotProcessor(txRepo, appRepo, partnerRepo, decryptor, nil, syncJobRepo, lm, pt)
	err := p.Process(context.Background(), payload)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	// Processor returns nil on success — worker handles MarkCompleted
}

// ==================== EventProcessor Tests ====================

func TestEventProcessor_Type(t *testing.T) {
	p := &EventProcessor{}
	if p.Type() != entity.SyncJobTypeEventSync {
		t.Errorf("Expected %s, got %s", entity.SyncJobTypeEventSync, p.Type())
	}
}

func TestEventProcessor_Success(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, partnerRepo, decryptor := setupProcessorContext(t)

	syncJobRepo := newMockSyncJobRepo()
	appEventRepo := &mockAppEventRepo{}
	// One charged shop (maps GID->domain); the app-wide fetch also returns a
	// never-charged shop the subscriptions don't know about.
	subRepo := &mockSubRepo{
		subs: []*entity.Subscription{
			{ID: uuid.New(), AppID: appID, ShopifyShopGID: "gid://shopify/Shop/1", MyshopifyDomain: "a.myshopify.com"},
		},
	}

	now := time.Now().UTC()
	eventFetcher := &mockEventFetcher{
		events: []external.AppEvent{
			{Type: "RELATIONSHIP_INSTALLED", ShopID: "gid://shopify/Shop/1", OccurredAt: now},
			{Type: "RELATIONSHIP_INSTALLED", ShopID: "gid://shopify/Shop/2", OccurredAt: now},
		},
	}

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeEventSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeEventSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewEventProcessor(eventFetcher, appEventRepo, subRepo, appRepo, partnerRepo, decryptor, syncJobRepo, lm, pt)
	if err := p.Process(context.Background(), payload); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// App-wide fetch stores every event as-is (both shops, not just the charged one).
	if len(appEventRepo.upserted) != 2 {
		t.Errorf("Expected 2 app-wide events stored, got %d", len(appEventRepo.upserted))
	}
	// The charged shop's event keeps its domain; the unknown shop falls back to GID.
	domains := map[string]bool{}
	for _, e := range appEventRepo.upserted {
		domains[e.ShopifyShopGID] = true
	}
	if !domains["a.myshopify.com"] || !domains["gid://shopify/Shop/2"] {
		t.Errorf("expected domain + GID identifiers, got %v", domains)
	}
}

// TestEventProcessor_PersistsActiveInstallCount: the Apps card "installs" is
// currently-active installs, derived from the app-wide relationship events.
func TestEventProcessor_PersistsActiveInstallCount(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, partnerRepo, decryptor := setupProcessorContext(t)

	syncJobRepo := newMockSyncJobRepo()
	appEventRepo := &mockAppEventRepo{}
	subRepo := &mockSubRepo{subs: []*entity.Subscription{}}

	now := time.Now().UTC()
	// s1 active (installed); s2 inactive (installed→uninstalled); s3 active
	// (installed→uninstalled→reactivated). Active=2, total=3.
	eventFetcher := &mockEventFetcher{events: []external.AppEvent{
		{Type: "RELATIONSHIP_INSTALLED", ShopID: "s1", OccurredAt: now.Add(-3 * time.Hour)},
		{Type: "RELATIONSHIP_INSTALLED", ShopID: "s2", OccurredAt: now.Add(-3 * time.Hour)},
		{Type: "RELATIONSHIP_UNINSTALLED", ShopID: "s2", OccurredAt: now.Add(-1 * time.Hour)},
		{Type: "RELATIONSHIP_INSTALLED", ShopID: "s3", OccurredAt: now.Add(-3 * time.Hour)},
		{Type: "RELATIONSHIP_UNINSTALLED", ShopID: "s3", OccurredAt: now.Add(-2 * time.Hour)},
		{Type: "RELATIONSHIP_REACTIVATED", ShopID: "s3", OccurredAt: now.Add(-1 * time.Hour)},
	}}

	// A user-set field that the sync must NOT touch when it writes the install count.
	appRepo.apps[appID].AppStoreSlug = "zoko"

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeEventSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeEventSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewEventProcessor(eventFetcher, appEventRepo, subRepo, appRepo, partnerRepo, decryptor, syncJobRepo, lm, pt)
	if err := p.Process(context.Background(), payload); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if got := appRepo.apps[appID].InstallCount; got != 2 {
		t.Errorf("active install count: expected 2, got %d", got)
	}
	if got := appRepo.apps[appID].AppStoreSlug; got != "zoko" {
		t.Errorf("app_store_slug = %q, want zoko (sync must not clobber user-set fields)", got)
	}
	// The true regression guard: the sync must persist the count via the targeted
	// UpdateInstallCount, NEVER the full-row Update (which clobbers slug/tier from a
	// stale in-memory app). Reverting to Update flips this and fails the test.
	if appRepo.fullRowUpdated {
		t.Error("EventProcessor used the full-row Update — it must use UpdateInstallCount")
	}
}

// ==================== StatusProcessor Tests ====================

func TestStatusProcessor_Type(t *testing.T) {
	p := &StatusProcessor{}
	if p.Type() != entity.SyncJobTypeStatusSync {
		t.Errorf("Expected %s, got %s", entity.SyncJobTypeStatusSync, p.Type())
	}
}

func TestStatusProcessor_UpdatesStatus(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, partnerRepo, decryptor := setupProcessorContext(t)

	syncJobRepo := newMockSyncJobRepo()
	subRepo := &mockSubRepo{
		subs: []*entity.Subscription{
			{ID: uuid.New(), AppID: appID, ShopifyShopGID: "gid://shopify/Shop/1", Status: "ACTIVE"},
		},
	}
	eventFetcher := &mockEventFetcher{
		events: []external.AppEvent{
			{Type: "RELATIONSHIP_UNINSTALLED", OccurredAt: time.Now()},
		},
	}

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeStatusSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeStatusSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewStatusProcessor(eventFetcher, subRepo, appRepo, partnerRepo, decryptor, syncJobRepo, lm, pt)
	err := p.Process(context.Background(), payload)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	if len(subRepo.upserted) == 0 {
		t.Fatal("Expected subscription to be updated")
	}
	if subRepo.upserted[0].Status != "UNINSTALLED" {
		t.Errorf("Expected UNINSTALLED, got %s", subRepo.upserted[0].Status)
	}
	if subRepo.upserted[0].RiskState != valueobject.RiskStateChurned {
		t.Errorf("Expected churned risk state, got %s", subRepo.upserted[0].RiskState)
	}
}

// ==================== StoreProcessor Tests ====================

func TestStoreProcessor_Type(t *testing.T) {
	p := &StoreProcessor{}
	if p.Type() != entity.SyncJobTypeStoreSync {
		t.Errorf("Expected %s, got %s", entity.SyncJobTypeStoreSync, p.Type())
	}
}

func TestStoreProcessor_FetchesNewDomains(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, _, decryptor := setupProcessorContext(t)
	_ = decryptor // store processor doesn't use decryptor for fetching

	syncJobRepo := newMockSyncJobRepo()
	shopRepo := newMockShopRepo()
	subRepo := &mockSubRepo{
		subs: []*entity.Subscription{
			{ID: uuid.New(), AppID: appID, MyshopifyDomain: "shop1.myshopify.com"},
			{ID: uuid.New(), AppID: appID, MyshopifyDomain: "shop2.myshopify.com"},
		},
	}
	brandFetcher := &mockBrandFetcher{}

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeStoreSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeStoreSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewStoreProcessor(brandFetcher, shopRepo, subRepo, appRepo, nil, nil, syncJobRepo, lm, pt)
	err := p.Process(context.Background(), payload)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	if len(shopRepo.upserted) != 2 {
		t.Errorf("Expected 2 shops upserted, got %d", len(shopRepo.upserted))
	}
}

func TestStoreProcessor_SkipsExistingDomains(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, _, _ := setupProcessorContext(t)

	syncJobRepo := newMockSyncJobRepo()
	shopRepo := newMockShopRepo()
	// Pre-existing shop
	shopRepo.shops["existing.myshopify.com"] = &entity.Shop{ID: uuid.New(), MyshopifyDomain: "existing.myshopify.com"}

	subRepo := &mockSubRepo{
		subs: []*entity.Subscription{
			{ID: uuid.New(), AppID: appID, MyshopifyDomain: "existing.myshopify.com"},
			{ID: uuid.New(), AppID: appID, MyshopifyDomain: "new.myshopify.com"},
		},
	}
	brandFetcher := &mockBrandFetcher{}

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeStoreSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeStoreSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewStoreProcessor(brandFetcher, shopRepo, subRepo, appRepo, nil, nil, syncJobRepo, lm, pt)
	err := p.Process(context.Background(), payload)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// Only new domain should be fetched
	if len(shopRepo.upserted) != 1 {
		t.Errorf("Expected 1 new shop upserted, got %d", len(shopRepo.upserted))
	}
}

func TestStoreProcessor_NoDomains(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, _, _ := setupProcessorContext(t)

	syncJobRepo := newMockSyncJobRepo()
	shopRepo := newMockShopRepo()
	subRepo := &mockSubRepo{
		subs: []*entity.Subscription{
			{ID: uuid.New(), AppID: appID, MyshopifyDomain: ""}, // no domain
		},
	}

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeStoreSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeStoreSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewStoreProcessor(nil, shopRepo, subRepo, appRepo, nil, nil, syncJobRepo, lm, pt)
	err := p.Process(context.Background(), payload)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	// Processor returns nil — worker handles MarkCompleted
}

// ==================== ReviewProcessor Tests ====================

func TestReviewProcessor_Type(t *testing.T) {
	p := &ReviewProcessor{}
	if p.Type() != entity.SyncJobTypeReviewSync {
		t.Errorf("Expected %s, got %s", entity.SyncJobTypeReviewSync, p.Type())
	}
}

func TestReviewProcessor_Success(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, _, _ := setupProcessorContext(t)

	// Set app store slug
	appRepo.apps[appID].AppStoreSlug = "test-app"

	syncJobRepo := newMockSyncJobRepo()
	reviewRepo := &mockReviewRepo{}

	scraper := &mockReviewScraper{
		reviews: []external.ScrapedReview{
			{Author: "Alice", Rating: 5, Body: "Great app!", Date: time.Now(), Location: "US", TimeUsing: "1 year"},
			{Author: "Bob", Rating: 4, Body: "Good app", Date: time.Now(), Location: "UK", TimeUsing: "6 months"},
		},
	}

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeReviewSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeReviewSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewReviewProcessor(scraper, reviewRepo, appRepo, syncJobRepo, lm, pt)
	err := p.Process(context.Background(), payload)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	if len(reviewRepo.upserted) != 2 {
		t.Errorf("Expected 2 reviews, got %d", len(reviewRepo.upserted))
	}
}

func TestReviewProcessor_NoSlug(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, _, _ := setupProcessorContext(t)

	// No slug set
	appRepo.apps[appID].AppStoreSlug = ""

	syncJobRepo := newMockSyncJobRepo()

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeReviewSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeReviewSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewReviewProcessor(nil, nil, appRepo, syncJobRepo, lm, pt)
	err := p.Process(context.Background(), payload)
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	// Processor returns nil — worker handles MarkCompleted
}

func TestReviewProcessor_ScrapeError(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, _, _ := setupProcessorContext(t)

	appRepo.apps[appID].AppStoreSlug = "test-app"

	syncJobRepo := newMockSyncJobRepo()
	scraper := &mockReviewScraper{err: fmt.Errorf("scrape failed")}

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeReviewSync)

	p := NewReviewProcessor(scraper, nil, appRepo, syncJobRepo, lm, pt)
	err := p.Process(context.Background(), payload)
	if err == nil {
		t.Fatal("Expected error from failed scrape")
	}
}

// ==================== FullSyncProcessor Tests ====================

func TestFullSyncProcessor_Type(t *testing.T) {
	p := &FullSyncProcessor{}
	if p.Type() != entity.SyncJobTypeFullSync {
		t.Errorf("Expected %s, got %s", entity.SyncJobTypeFullSync, p.Type())
	}
}

func TestFullSyncProcessor_CreatesChildJobs(t *testing.T) {
	client, lm, pt := setupRedis(t)

	syncJobRepo := newMockSyncJobRepo()

	appID := uuid.New()
	userID := uuid.New()
	partnerID := uuid.New()

	parentJob := entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeFullSync, 0)
	syncJobRepo.jobs[parentJob.ID] = parentJob

	payload := &queue.SyncJobPayload{
		JobID:            parentJob.ID,
		AppID:            appID,
		UserID:           userID,
		PartnerAccountID: partnerID,
		JobType:          entity.SyncJobTypeFullSync,
		EnqueuedAt:       time.Now().UTC(),
	}

	p := NewFullSyncProcessor(syncJobRepo, client, lm, pt)

	// Run in goroutine since it will block on waitForChildren
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Simulate children completing immediately (we complete them as they're created)
	go func() {
		// Give it time to create children, then complete them under the repo lock
		// (direct map mutation here would race with Process's concurrent Create).
		time.Sleep(200 * time.Millisecond)
		syncJobRepo.completeChildren()
	}()

	err := p.Process(ctx, payload)
	if err != nil && ctx.Err() == nil {
		t.Fatalf("Process failed: %v", err)
	}

	// Should have created 6 child jobs (2 wave1 + 4 wave2)
	childCount := 0
	for _, j := range syncJobRepo.jobs {
		if j.ParentJobID != nil {
			childCount++
		}
	}

	// At minimum wave1 (2 children) should be created
	if childCount < 2 {
		t.Errorf("Expected at least 2 child jobs, got %d", childCount)
	}
}

func (m *mockTransactionRepo) GetTransactionSummary(_ context.Context, _ uuid.UUID, _ repository.TransactionFilters) (*repository.TransactionSummary, error) {
	return &repository.TransactionSummary{}, nil
}

func (m *mockAppRepo) UpdateInstallCount(ctx context.Context, appID uuid.UUID, count int) error {
	m.installWrites = append(m.installWrites, count)
	if a := m.apps[appID]; a != nil {
		a.InstallCount = count // targeted install-count write (mirrors the Postgres impl)
	}
	return nil
}

// A FROZEN event, driven through the real producer to the persisted risk state.
//
// This is the join the whole of ADR-058 rests on and the layer the previous
// attempt at this bug (ADR-056, withdrawn) got wrong by fixing a path real data
// never takes. StatusProcessor is one of only two production writers of
// risk_state from status, and before this test its single case fed
// RELATIONSHIP_UNINSTALLED — so the producer→entity join was proved for terminal
// statuses only, which were the ones that already worked.
//
// The subscription is charged recently and its next charge is in the future, so
// the timing path alone returns SAFE: only the status resolution can produce
// ONE_CYCLE_MISSED here. That is exactly the shape that was being stored as
// healthy revenue (F130).
func TestStatusProcessor_FrozenEventMakesASubscriptionAtRisk(t *testing.T) {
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
	// SUBSCRIPTION_CHARGE_FROZEN is what Shopify emits when it cannot take the
	// payment; GetLatestSubscriptionStatus maps it (and DECLINED) to "FROZEN".
	eventFetcher := &mockEventFetcher{
		events: []external.AppEvent{
			{Type: "SUBSCRIPTION_CHARGE_FROZEN", OccurredAt: now.Add(-1 * time.Hour)},
		},
	}

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeStatusSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeStatusSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewStatusProcessor(eventFetcher, subRepo, appRepo, partnerRepo, decryptor, syncJobRepo, lm, pt)
	if err := p.Process(context.Background(), payload); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	if len(subRepo.upserted) == 0 {
		t.Fatal("expected the subscription to be written back")
	}
	got := subRepo.upserted[0]
	if got.Status != "FROZEN" {
		t.Errorf("status = %q, want FROZEN", got.Status)
	}
	if got.RiskState != valueobject.RiskStateOneCycleMissed {
		t.Errorf("risk = %s, want ONE_CYCLE_MISSED — a failed payment reaching the persisted state is the entire point of ADR-058, and CalculateActiveMRR counts SAFE as healthy revenue",
			got.RiskState)
	}
}

// full_sync must pass its lookback window down to every child.
//
// This is what lets the nightly catch-up enqueue ONE full_sync instead of two
// flat jobs and get correct wave ordering for free. Without it, a catch-up
// full_sync would make every child re-fetch the app's entire history every
// night — transaction_processor reads LookbackDays from the payload and treats
// its absence as "from the beginning" (F134).
func TestFullSyncProcessor_PropagatesLookbackToChildren(t *testing.T) {
	client, lm, pt := setupRedis(t)
	syncJobRepo := newMockSyncJobRepo()

	appID, userID, partnerID := uuid.New(), uuid.New(), uuid.New()
	parentJob := entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeFullSync, 0)
	syncJobRepo.jobs[parentJob.ID] = parentJob

	const lookback = 2
	payload := &queue.SyncJobPayload{
		JobID:            parentJob.ID,
		AppID:            appID,
		UserID:           userID,
		PartnerAccountID: partnerID,
		JobType:          entity.SyncJobTypeFullSync,
		LookbackDays:     lookback,
		EnqueuedAt:       time.Now().UTC(),
	}

	p := NewFullSyncProcessor(syncJobRepo, client, lm, pt)
	// Without this the parent polls every 5s, the 2s context expires inside Wave 1,
	// and the test only ever sees Wave 1's two children — which is how it passed
	// with the Wave 2 and Wave 3 propagation deleted.
	p.SetPollInterval(10 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Keep completing children as each wave creates them, so the parent advances
	// through all three waves instead of blocking on the first.
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Millisecond):
				syncJobRepo.completeChildren()
			}
		}
	}()

	err := p.Process(ctx, payload)
	cancel()
	<-done
	if err != nil && ctx.Err() == nil {
		t.Fatalf("Process failed: %v", err)
	}

	// Read every child payload back off the queues and check the window survived.
	seen := 0
	for _, key := range []string{queue.RegularQueueKey, queue.FullSyncQueueKey} {
		raw, err := client.LRange(context.Background(), key, 0, -1).Result()
		if err != nil {
			t.Fatalf("read %s: %v", key, err)
		}
		for _, item := range raw {
			var child queue.SyncJobPayload
			if err := json.Unmarshal([]byte(item), &child); err != nil {
				t.Fatalf("unmarshal child payload: %v", err)
			}
			if child.ParentJobID == nil {
				continue
			}
			seen++
			if child.LookbackDays != lookback {
				t.Errorf("child %s has lookback_days %d, want %d — it would re-fetch the app's whole history",
					child.JobType, child.LookbackDays, lookback)
			}
		}
	}
	// All six children, not just Wave 1's two: full_sync creates
	// transaction+review (Wave 1), event+status+store (Wave 2) and snapshot
	// (Wave 3). Asserting the count is what stops this passing with the Wave 2
	// and Wave 3 propagation removed.
	const wantChildren = 6
	if seen != wantChildren {
		t.Errorf("observed %d child payloads, want %d — the parent did not reach every wave, so later waves' propagation is unasserted",
			seen, wantChildren)
	}
}

// createdTypes returns the job types created so far, under the lock.
func (m *mockSyncJobRepo) createdTypes() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.created))
	for _, j := range m.created {
		out = append(out, j.JobType)
	}
	return out
}

// full_sync must create status_sync, and transaction_sync must be the child it
// waits for before Wave 2.
//
// This is the load-bearing premise of ADR-059 — "the catch-up can enqueue one
// full_sync because full_sync already reaches status_sync" — and nothing tested
// it. Deleting `{SyncJobTypeStatusSync, "subscription"}` from wave2Types left the
// entire suite green while reinstating F134 in full: the nightly runs, the
// rebuild writes timing-only risk, and no status reconciliation ever happens.
//
// The guarantee used to live where it was at least partly asserted — the
// scheduler enqueued two named job types. Moving it into a struct-literal table
// inside this processor moved it somewhere with no assertion at all, which is
// the shape this series keeps hitting: the caller is tested, the callee is
// tested, and the join between them is not.
func TestFullSyncProcessor_CreatesTheChildTypesTheNightlyDependsOn(t *testing.T) {
	client, lm, pt := setupRedis(t)
	syncJobRepo := newMockSyncJobRepo()

	appID, userID, partnerID := uuid.New(), uuid.New(), uuid.New()
	parentJob := entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeFullSync, 0)
	syncJobRepo.jobs[parentJob.ID] = parentJob

	payload := &queue.SyncJobPayload{
		JobID:            parentJob.ID,
		AppID:            appID,
		UserID:           userID,
		PartnerAccountID: partnerID,
		JobType:          entity.SyncJobTypeFullSync,
		EnqueuedAt:       time.Now().UTC(),
	}

	p := NewFullSyncProcessor(syncJobRepo, client, lm, pt)
	p.SetPollInterval(10 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Millisecond):
				syncJobRepo.completeChildren()
			}
		}
	}()

	err := p.Process(ctx, payload)
	cancel()
	<-done
	if err != nil && ctx.Err() == nil {
		t.Fatalf("Process failed: %v", err)
	}

	types := syncJobRepo.createdTypes()

	// status_sync is the one the nightly catch-up exists to reach.
	var hasStatus bool
	for _, jt := range types {
		if jt == entity.SyncJobTypeStatusSync {
			hasStatus = true
		}
	}
	if !hasStatus {
		t.Errorf("full_sync created %v with no status_sync — the nightly then never reconciles subscription status, which is F134 reinstated", types)
	}

	// And transaction_sync must be created FIRST, because waitForChildren keys on
	// wave1JobIDs[0]: reordering that literal would start Wave 2 before the ledger
	// rebuild, which is the ordering ADR-059 is selling.
	if len(types) == 0 || types[0] != entity.SyncJobTypeTransactionSync {
		t.Errorf("first child created is %v, want transaction_sync — Wave 2 would start before the ledger rebuild", types)
	}

	// The whole set, so a child silently disappearing is caught.
	want := map[string]bool{
		entity.SyncJobTypeTransactionSync: false,
		entity.SyncJobTypeReviewSync:      false,
		entity.SyncJobTypeEventSync:       false,
		entity.SyncJobTypeStatusSync:      false,
		entity.SyncJobTypeStoreSync:       false,
		entity.SyncJobTypeSnapshotSync:    false,
	}
	for _, jt := range types {
		if _, known := want[jt]; !known {
			t.Errorf("full_sync created an unexpected child type %q", jt)
			continue
		}
		want[jt] = true
	}
	for jt, seen := range want {
		if !seen {
			t.Errorf("full_sync did not create a %s child", jt)
		}
	}
}

// The snapshot job must read the app's ENTIRE history regardless of the
// lookback on its payload.
//
// ADR-059 made the nightly catch-up arrive as a full_sync carrying a lookback,
// and full_sync propagates that to every child — including this one, which must
// ignore it. Wiring payload.LookbackDays into the transaction fetch would make
// BackfillHistoricalSnapshots see a two-day window and then
// ON CONFLICT DO UPDATE every correct historical snapshot with one computed from
// it: a silent, permanent corruption of the audit trail CLAUDE.md §9 says is
// never deleted, surfacing weeks later as a cliff in a trend chart.
//
// Asserts the `from` VALUE, not just that the call happened — this series has
// already shipped one guard that checked a call and missed its arguments.
func TestSnapshotProcessor_IgnoresTheLookbackWindow(t *testing.T) {
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, partnerRepo, decryptor := setupProcessorContext(t)

	syncJobRepo := newMockSyncJobRepo()
	txRepo := &mockTransactionRepo{upserted: []*entity.Transaction{{ID: uuid.New(), AppID: appID}}}
	ledger := &mockLedgerRebuilder{backfillResult: 5}

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeSnapshotSync)
	// A nightly catch-up window, the shape ADR-059 now puts on this payload.
	payload.LookbackDays = 2
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeSnapshotSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewSnapshotProcessor(txRepo, appRepo, partnerRepo, decryptor, ledger, syncJobRepo, lm, pt)
	if err := p.Process(context.Background(), payload); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	if !txRepo.findFrom.Equal(domainservice.SyncHistoryStart) {
		t.Errorf("snapshot fetched transactions from %s, want SyncHistoryStart (%s) — a lookback here silently overwrites correct historical snapshots",
			txRepo.findFrom.Format("2006-01-02"), domainservice.SyncHistoryStart.Format("2006-01-02"))
	}
}

// A child that never reaches a terminal state must not block the parent forever.
//
// waitForChildren's only exits were all-children-terminal, the cancellation
// flag, and the worker-pool context — which is cancelled at process shutdown.
// There was no wall-clock bound. Meanwhile the heartbeat loop keeps renewing the
// parent's lock, and recoverStuckJobs gates on a MISSING heartbeat, so a
// blocked-but-alive parent is never reclaimed either.
//
// Since ADR-059 the nightly arrives as one full_sync per app on a queue served
// by a single worker by default, so one wedged app held that worker for the
// process's lifetime and stopped every other app's nightly. A never-terminal
// child is reachable: if MarkStarted fails, the worker releases the lock and
// returns without MarkFailed and without re-enqueueing, leaving the row pending
// and absent from Redis (F140).
func TestFullSyncProcessor_WaitForChildrenGivesUp(t *testing.T) {
	client, lm, pt := setupRedis(t)
	syncJobRepo := newMockSyncJobRepo()

	appID, userID, partnerID := uuid.New(), uuid.New(), uuid.New()
	parentJob := entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeFullSync, 0)
	syncJobRepo.jobs[parentJob.ID] = parentJob

	payload := &queue.SyncJobPayload{
		JobID:            parentJob.ID,
		AppID:            appID,
		UserID:           userID,
		PartnerAccountID: partnerID,
		JobType:          entity.SyncJobTypeFullSync,
		EnqueuedAt:       time.Now().UTC(),
	}

	p := NewFullSyncProcessor(syncJobRepo, client, lm, pt)
	p.SetPollInterval(5 * time.Millisecond)
	p.SetChildTimeout(150 * time.Millisecond)

	// No goroutine completes the children, so they stay pending forever. The
	// context is generous: if the parent only stops because the context expired,
	// this test would pass without any deadline at all.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	start := time.Now()
	err := p.Process(ctx, payload)
	elapsed := time.Since(start)

	if ctx.Err() != nil {
		t.Fatal("the parent only stopped because the test context expired — there is no deadline")
	}
	if err == nil {
		t.Error("Process returned nil with children that never completed; a wedged app must report failure, not success")
	}
	if elapsed > 3*time.Second {
		t.Errorf("parent waited %v before giving up; the deadline is not being honoured", elapsed)
	}
	// And it must say which children it was still waiting for, or a 3am failure
	// leaves nothing to diagnose from.
	if err != nil && !strings.Contains(err.Error(), "timed out") {
		t.Errorf("error %q does not identify the wait as a timeout", err)
	}
}

// Webhook identity (F74) is not exercised here: no token ever resolves and
// nothing mints one, which is the production default.
func (m *mockAppRepo) FindByWebhookTokenHash(context.Context, string) (*entity.App, error) {
	return nil, persistence.ErrAppNotFound
}
func (m *mockAppRepo) SetWebhookTokenHash(context.Context, uuid.UUID, string) error { return nil }
