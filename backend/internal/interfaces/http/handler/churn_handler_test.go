package handler

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// churnedSub is a small builder for churned subscription test data.
func churnedSub(appID uuid.UUID, domain, plan string, cents int64) *entity.Subscription {
	now := time.Now().UTC()
	churnedDate := now.AddDate(0, 0, -100)
	return &entity.Subscription{
		ID:                     uuid.New(),
		AppID:                  appID,
		MyshopifyDomain:        domain,
		ShopName:               strings.Split(domain, ".")[0],
		PlanName:               plan,
		BasePriceCents:         cents,
		Currency:               "USD",
		RiskState:              valueobject.RiskStateChurned,
		ExpectedNextChargeDate: &churnedDate,
		CreatedAt:              now.AddDate(0, 0, -200),
	}
}

func newChurnRequest(t *testing.T, appID uuid.UUID, partnerAccount *entity.PartnerAccount, query string) *http.Request {
	t.Helper()
	url := "/api/v1/apps/" + appID.String() + "/reports/churn"
	if query != "" {
		url += "?" + query
	}
	req := httptest.NewRequest(http.MethodGet, url, nil)
	req = withURLParam(req, "appID", appID.String())
	user := &entity.User{ID: partnerAccount.UserID, Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))
	return req
}

// TestChurn_MrrLostAndCount verifies the sum of churned MRR (incl. an annual sub
// normalized ÷12) and the churned count.
func TestChurn_MrrLostAndCount(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	annual := churnedSub(appID, "annual.myshopify.com", "Pro", 1200)
	annual.BillingInterval = valueobject.BillingIntervalAnnual
	subs := []*entity.Subscription{
		churnedSub(appID, "a.myshopify.com", "Pro", 5000),
		churnedSub(appID, "b.myshopify.com", "Basic", 3000),
		annual, // 1200 / 12 = 100
		// Non-churned subs are filtered out by FindByRiskState.
		atRiskSub(appID, "safe.myshopify.com", "Pro", 9999, valueobject.RiskStateSafe),
	}
	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: subs},
		&mockSnapshotRepoForForecast{},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{},
	)

	req := newChurnRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp churnReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if resp.ChurnedCount != 3 {
		t.Errorf("churnedCount: expected 3, got %d", resp.ChurnedCount)
	}
	// 5000 + 3000 + 100 (annual/12) = 8100
	if resp.ChurnedMrrLostCents != 8100 {
		t.Errorf("churnedMrrLostCents: expected 8100, got %d", resp.ChurnedMrrLostCents)
	}
	if resp.Currency != "USD" {
		t.Errorf("currency: expected USD, got %q", resp.Currency)
	}
	// Sum of store MRR-lost == churnedMrrLostCents.
	var storeSum int64
	for _, s := range resp.Stores {
		storeSum += s.MRRLostCents
	}
	if storeSum != resp.ChurnedMrrLostCents {
		t.Errorf("store MRR-lost sum %d != churnedMrrLostCents %d", storeSum, resp.ChurnedMrrLostCents)
	}
}

// TestChurn_ChurnRateFromSnapshot verifies churnRate = churnedCount ÷ latest
// snapshot TotalSubscriptions.
func TestChurn_ChurnRateFromSnapshot(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	subs := []*entity.Subscription{
		churnedSub(appID, "a.myshopify.com", "Pro", 5000),
		churnedSub(appID, "b.myshopify.com", "Basic", 3000),
	}
	d := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	snapshots := []*entity.DailyMetricsSnapshot{
		{ID: uuid.New(), AppID: appID, Date: d, ChurnedCount: 1, TotalSubscriptions: 5},
		// Latest snapshot: 2 churned of 8 total → 0.25.
		{ID: uuid.New(), AppID: appID, Date: d.AddDate(0, 0, 1), ChurnedCount: 2, TotalSubscriptions: 8},
	}
	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: subs},
		&mockSnapshotRepoForForecast{snapshots: snapshots},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{},
	)

	// ≤31-day window → daily granularity, so each snapshot is its own trend point.
	req := newChurnRequest(t, appID, partnerAccount, "from=2026-07-01&to=2026-07-15")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	var resp churnReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}

	// churnedCount=2, latest snapshot total=8 → 2/8 = 0.25.
	if resp.ChurnRate != 0.25 {
		t.Errorf("churnRate: expected 0.25, got %v", resp.ChurnRate)
	}
	// Trend uses each snapshot's own churnedCount/total.
	if len(resp.Trend) != 2 {
		t.Fatalf("expected 2 trend points, got %d", len(resp.Trend))
	}
	if resp.Trend[0].Date != "2026-07-01" || resp.Trend[0].ChurnRate != 0.2 {
		t.Errorf("trend[0]: expected {2026-07-01,0.2}, got {%s,%v}", resp.Trend[0].Date, resp.Trend[0].ChurnRate)
	}
	if resp.Trend[1].ChurnRate != 0.25 {
		t.Errorf("trend[1].churnRate: expected 0.25, got %v", resp.Trend[1].ChurnRate)
	}
}

// TestChurn_AdaptiveGranularityDownsamples verifies a wide (>92-day) window downsamples
// the trend to monthly (last snapshot per month) while the HEADLINE churn rate still reads
// the full-slice latest snapshot.
func TestChurn_AdaptiveGranularityDownsamples(t *testing.T) {
	appID := uuid.New()
	pa := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: pa.ID, Name: "Test App"}
	subs := []*entity.Subscription{
		churnedSub(appID, "a.myshopify.com", "Pro", 5000),
		churnedSub(appID, "b.myshopify.com", "Basic", 3000),
	}
	snapshots := []*entity.DailyMetricsSnapshot{
		{ID: uuid.New(), AppID: appID, Date: time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC), ChurnedCount: 1, TotalSubscriptions: 10},
		{ID: uuid.New(), AppID: appID, Date: time.Date(2026, 5, 28, 0, 0, 0, 0, time.UTC), ChurnedCount: 3, TotalSubscriptions: 10}, // last May → wins the May bucket (0.3)
		{ID: uuid.New(), AppID: appID, Date: time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC), ChurnedCount: 2, TotalSubscriptions: 8},  // latest overall (0.25)
	}
	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: subs},
		&mockSnapshotRepoForForecast{snapshots: snapshots},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: pa},
		&mockTxRepo{},
	)
	req := newChurnRequest(t, appID, pa, "from=2026-03-01&to=2026-06-30")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)
	var resp churnReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Interval != "month" {
		t.Errorf("interval: expected month, got %q", resp.Interval)
	}
	if len(resp.Trend) != 2 {
		t.Fatalf("expected 2 monthly trend points (downsampled), got %d: %+v", len(resp.Trend), resp.Trend)
	}
	// May bucket keeps the LAST May snapshot (May 28, 3/10 = 0.3).
	if resp.Trend[0].Date != "2026-05-28" || resp.Trend[0].ChurnRate != 0.3 {
		t.Errorf("trend[0]: expected {2026-05-28, 0.3} (last May snapshot), got {%s,%v}", resp.Trend[0].Date, resp.Trend[0].ChurnRate)
	}
	// Headline reads the FULL slice's latest snapshot (2 live churned / total 8 = 0.25),
	// independent of trend downsampling.
	if resp.ChurnRate != 0.25 {
		t.Errorf("headline churnRate: expected 0.25 (full-slice latest), got %v", resp.ChurnRate)
	}
}

// TestChurn_ChurnRateZeroWhenNoSnapshot verifies churnRate is 0 (not a divide-by-
// zero panic) when there is no snapshot to source TotalSubscriptions from.
func TestChurn_ChurnRateZeroWhenNoSnapshot(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	subs := []*entity.Subscription{
		churnedSub(appID, "a.myshopify.com", "Pro", 5000),
	}
	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: subs},
		&mockSnapshotRepoForForecast{}, // no snapshots
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{},
	)

	req := newChurnRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	var resp churnReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.ChurnRate != 0 {
		t.Errorf("churnRate: expected 0 (no snapshot), got %v", resp.ChurnRate)
	}
	if resp.ChurnedCount != 1 {
		t.Errorf("churnedCount: expected 1, got %d", resp.ChurnedCount)
	}
}

// TestChurn_ChurnRateGuardsZeroTotal verifies a snapshot with TotalSubscriptions=0
// yields churnRate 0 rather than a divide-by-zero.
func TestChurn_ChurnRateGuardsZeroTotal(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	subs := []*entity.Subscription{
		churnedSub(appID, "a.myshopify.com", "Pro", 5000),
	}
	d := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	snapshots := []*entity.DailyMetricsSnapshot{
		{ID: uuid.New(), AppID: appID, Date: d, ChurnedCount: 0, TotalSubscriptions: 0},
	}
	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: subs},
		&mockSnapshotRepoForForecast{snapshots: snapshots},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{},
	)

	req := newChurnRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	var resp churnReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.ChurnRate != 0 {
		t.Errorf("churnRate: expected 0 (zero total), got %v", resp.ChurnRate)
	}
	if len(resp.Trend) != 1 || resp.Trend[0].ChurnRate != 0 {
		t.Errorf("trend churnRate: expected 0, got %+v", resp.Trend)
	}
}

// TestChurn_StoresSortedByMrrLostDesc verifies the ranked store list is sorted by
// MRR lost descending.
func TestChurn_StoresSortedByMrrLostDesc(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	subs := []*entity.Subscription{
		churnedSub(appID, "low.myshopify.com", "Pro", 1000),
		churnedSub(appID, "high.myshopify.com", "Pro", 9000),
		churnedSub(appID, "mid.myshopify.com", "Pro", 5000),
	}
	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: subs},
		&mockSnapshotRepoForForecast{},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{},
	)

	req := newChurnRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	var resp churnReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Stores) != 3 {
		t.Fatalf("expected 3 stores, got %d", len(resp.Stores))
	}
	wantOrder := []int64{9000, 5000, 1000}
	for i, want := range wantOrder {
		if resp.Stores[i].MRRLostCents != want {
			t.Errorf("stores[%d].mrrLostCents: expected %d, got %d", i, want, resp.Stores[i].MRRLostCents)
		}
	}
	// Tenure: created 200d ago, churned 100d ago → 100 days.
	if resp.Stores[0].TenureDays != 100 {
		t.Errorf("tenureDays: expected 100, got %d", resp.Stores[0].TenureDays)
	}
}

// TestChurn_Empty verifies the empty case: no churned subs → zero metrics and
// stores/trend serialize as [] (non-nil).
func TestChurn_Empty(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	// Only a safe sub → nothing churned.
	subs := []*entity.Subscription{
		atRiskSub(appID, "safe.myshopify.com", "Pro", 5000, valueobject.RiskStateSafe),
	}
	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: subs},
		&mockSnapshotRepoForForecast{},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{},
	)

	req := newChurnRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var resp churnReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.ChurnedCount != 0 || resp.ChurnedMrrLostCents != 0 || resp.ChurnRate != 0 {
		t.Errorf("expected zero metrics, got count=%d mrr=%d rate=%v",
			resp.ChurnedCount, resp.ChurnedMrrLostCents, resp.ChurnRate)
	}
	if len(resp.Stores) != 0 {
		t.Errorf("expected empty stores, got %d", len(resp.Stores))
	}
	// stores/trend must serialize as [] (non-nil).
	body := rec.Body.String()
	if !strings.Contains(body, `"stores":[]`) {
		t.Errorf("expected stores serialized as [], body: %s", body)
	}
	if !strings.Contains(body, `"trend":[]`) {
		t.Errorf("expected trend serialized as [], body: %s", body)
	}
}

// TestChurn_RepoErrorReturns503 verifies infra repo failures surface as 503.
func TestChurn_RepoErrorReturns503(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	h := NewChurnHandler(
		&mockSubscriptionRepo{findAllErr: errors.New("db down")},
		&mockSnapshotRepoForForecast{},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{},
	)

	req := newChurnRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestChurn_ChurnedDateFallback verifies churnedDateOf falls back to
// LastRecurringChargeDate when ExpectedNextChargeDate is nil, and emits an empty
// churnedDate (with tenure measured to now) when both are nil.
func TestChurn_ChurnedDateFallback(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	now := time.Now().UTC()
	lastCharge := now.AddDate(0, 0, -50)

	fallback := churnedSub(appID, "fallback.myshopify.com", "Pro", 9000)
	fallback.ExpectedNextChargeDate = nil
	fallback.LastRecurringChargeDate = &lastCharge

	bothNil := churnedSub(appID, "bothnil.myshopify.com", "Pro", 1000)
	bothNil.ExpectedNextChargeDate = nil
	bothNil.LastRecurringChargeDate = nil

	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: []*entity.Subscription{fallback, bothNil}},
		&mockSnapshotRepoForForecast{},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{},
	)

	req := newChurnRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	var resp churnReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}

	byDomain := map[string]churnStore{}
	for _, s := range resp.Stores {
		byDomain[s.Domain] = s
	}

	// Fallback uses LastRecurringChargeDate for the churned date.
	fb := byDomain["fallback.myshopify.com"]
	if fb.ChurnedDate != lastCharge.Format(dateLayout) {
		t.Errorf("fallback churnedDate: expected %q, got %q", lastCharge.Format(dateLayout), fb.ChurnedDate)
	}

	// Both nil → empty churnedDate; tenure measured to now (created 200d ago).
	bn := byDomain["bothnil.myshopify.com"]
	if bn.ChurnedDate != "" {
		t.Errorf("both-nil churnedDate: expected empty, got %q", bn.ChurnedDate)
	}
	if bn.TenureDays < 199 || bn.TenureDays > 201 {
		t.Errorf("both-nil tenureDays: expected ~200 (to now), got %d", bn.TenureDays)
	}
}

// TestChurn_SnapshotRepoErrorReturns503 verifies the snapshot-repo error branch
// (distinct from the subscription-repo branch) also surfaces as 503.
func TestChurn_SnapshotRepoErrorReturns503(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: []*entity.Subscription{
			churnedSub(appID, "a.myshopify.com", "Pro", 5000),
		}},
		&mockSnapshotRepoForForecast{rangeErr: errors.New("snapshot db down")},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{},
	)

	req := newChurnRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestChurn_TransactionRepoErrorReturns503 verifies the transaction-repo error branch
// (added for F16b's per-store last-charge recomputation) also surfaces as 503.
func TestChurn_TransactionRepoErrorReturns503(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: []*entity.Subscription{
			churnedSub(appID, "a.myshopify.com", "Pro", 5000),
		}},
		&mockSnapshotRepoForForecast{},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{findErr: errors.New("tx db down")},
	)

	req := newChurnRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestChurn_ChurnRateClampedToOne verifies a stale/behind snapshot (live churned
// count exceeds the snapshot's total) never yields a churnRate above 1.0.
func TestChurn_ChurnRateClampedToOne(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	// 3 live churned subs, but the latest snapshot only knows of 2 total.
	subs := []*entity.Subscription{
		churnedSub(appID, "a.myshopify.com", "Pro", 5000),
		churnedSub(appID, "b.myshopify.com", "Pro", 3000),
		churnedSub(appID, "c.myshopify.com", "Pro", 1000),
	}
	d := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	snapshots := []*entity.DailyMetricsSnapshot{
		{ID: uuid.New(), AppID: appID, Date: d, ChurnedCount: 1, TotalSubscriptions: 2},
	}
	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: subs},
		&mockSnapshotRepoForForecast{snapshots: snapshots},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{},
	)

	req := newChurnRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	var resp churnReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	// 3 churned / 2 total = 1.5 → clamped to 1.0.
	if resp.ChurnRate != 1 {
		t.Errorf("churnRate: expected 1 (clamped), got %v", resp.ChurnRate)
	}
}

// TestChurn_CSVEscaping verifies free-text fields containing commas/quotes are
// properly quoted (encoding/csv), so a shopName like "Acme, Inc." stays one column.
func TestChurn_CSVEscaping(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	tricky := churnedSub(appID, "acme.myshopify.com", `Pro, "Annual"`, 5000)
	tricky.ShopName = "Acme, Inc."
	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: []*entity.Subscription{tricky}},
		&mockSnapshotRepoForForecast{},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{},
	)

	req := newChurnRequest(t, appID, partnerAccount, "format=csv")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	records, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("expected header + 1 row, got %d records: %v", len(records), records)
	}
	// Row must keep column integrity despite the embedded comma/quote.
	if len(records[1]) != 7 {
		t.Fatalf("expected 7 columns, got %d: %v", len(records[1]), records[1])
	}
	if records[1][1] != "Acme, Inc." {
		t.Errorf("shopName column: expected %q, got %q", "Acme, Inc.", records[1][1])
	}
	if records[1][6] != `Pro, "Annual"` {
		t.Errorf("planName column: expected %q, got %q", `Pro, "Annual"`, records[1][6])
	}
}

// TestChurn_CSVFormat verifies CSV output: header + one row per store, sorted by
// MRR lost desc.
func TestChurn_CSVFormat(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	subs := []*entity.Subscription{
		churnedSub(appID, "high.myshopify.com", "Pro", 9000),
		churnedSub(appID, "low.myshopify.com", "Basic", 1000),
	}
	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: subs},
		&mockSnapshotRepoForForecast{},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{},
	)

	req := newChurnRequest(t, appID, partnerAccount, "format=csv")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/csv" {
		t.Errorf("expected Content-Type text/csv, got %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "churn.csv") {
		t.Errorf("expected filename in Content-Disposition, got %q", cd)
	}

	records, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("expected header + 2 rows, got %d records: %v", len(records), records)
	}
	wantHeader := []string{"domain", "shopName", "mrrLostCents", "mrrLostUnknown", "churnedDate", "tenureDays", "planName"}
	if len(records[0]) != len(wantHeader) {
		t.Fatalf("header column count: expected %d, got %d", len(wantHeader), len(records[0]))
	}
	for i, want := range wantHeader {
		if records[0][i] != want {
			t.Errorf("header[%d]: expected %q, got %q", i, want, records[0][i])
		}
	}
	// Sorted by MRR lost desc: high first.
	if records[1][0] != "high.myshopify.com" {
		t.Errorf("expected first row to be high MRR store, got %s", records[1][0])
	}
}

// TestChurn_Paging verifies the churned-stores table is paged server-side: no paging
// returns every store with storesTotal = full count; a limit/offset window returns just
// that slice (MRR-lost-desc order preserved); KPIs (count, MRR lost) ignore paging; and an
// offset past the end yields an empty window with total unchanged.
func TestChurn_Paging(t *testing.T) {
	appID := uuid.New()
	pa := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: pa.ID, Name: "Test App"}

	// 6 churned stores, MRR increasing with index → sorted desc, shop 'f' leads.
	const n = 6
	subs := make([]*entity.Subscription, 0, n)
	for i := 0; i < n; i++ {
		domain := string(rune('a'+i)) + ".myshopify.com"
		subs = append(subs, churnedSub(appID, domain, "Pro", int64(1000*(i+1))))
	}
	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: subs},
		&mockSnapshotRepoForForecast{},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: pa},
		&mockTxRepo{},
	)

	decode := func(query string) churnReport {
		t.Helper()
		req := newChurnRequest(t, appID, pa, query)
		rec := httptest.NewRecorder()
		h.GetChurn(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}
		var resp churnReport
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return resp
	}

	// No paging → all rows, storesTotal = full count.
	all := decode("")
	if len(all.Stores) != n || all.StoresTotal != n {
		t.Fatalf("no-paging: got %d rows / total %d, want %d / %d", len(all.Stores), all.StoresTotal, n, n)
	}
	wantCount, wantLost := all.ChurnedCount, all.ChurnedMrrLostCents

	// limit=2&offset=1 → the [1,3) window (MRR lost desc: f,e,d,c,b,a → offset 1 = e).
	page := decode("limit=2&offset=1")
	if page.StoresTotal != n {
		t.Errorf("paged storesTotal = %d, want %d (full count)", page.StoresTotal, n)
	}
	if len(page.Stores) != 2 {
		t.Fatalf("paged rows = %d, want 2", len(page.Stores))
	}
	if page.Stores[0].Domain != "e.myshopify.com" {
		t.Errorf("paged stores[0].domain = %q, want e.myshopify.com", page.Stores[0].Domain)
	}
	// KPIs must reflect the FULL set regardless of paging.
	if page.ChurnedCount != wantCount || page.ChurnedMrrLostCents != wantLost {
		t.Errorf("paged KPIs = {count %d, lost %d}, want {%d, %d} (KPIs must ignore paging)",
			page.ChurnedCount, page.ChurnedMrrLostCents, wantCount, wantLost)
	}

	// offset past the end → empty (non-nil) window, total unchanged.
	beyond := decode("limit=2&offset=99")
	if len(beyond.Stores) != 0 || beyond.StoresTotal != n {
		t.Errorf("beyond-end: got %d rows / total %d, want 0 / %d", len(beyond.Stores), beyond.StoresTotal, n)
	}
}

// churnRecurringTx builds a RECURRING transaction for a domain, gross amount and date
// (F16b test helper).
func churnRecurringTx(domain string, grossCents int64, date time.Time) *entity.Transaction {
	return &entity.Transaction{
		ID:               uuid.New(),
		MyshopifyDomain:  domain,
		ChargeType:       valueobject.ChargeTypeRecurring,
		GrossAmountCents: grossCents,
		Currency:         "USD",
		TransactionDate:  date,
	}
}

// TestChurn_MRRLostUsesLastChargeInForce_NotModalPrice is the canonical F16b case:
// a store billed 2900 once, downgrades, billed 980 once, then CHURNS. The modal/
// tiebreak rule (correctly, for a LIVE store) would report 2900 — see
// TestModalRecurringPriceCents_OneVsOne_Prorated and
// TestModalRecurringPriceCents_OneVsOne_Downgrade_StaleForOneCycle in
// internal/domain/service, which pin that the modal rule itself is UNCHANGED. But this
// store is CHURNED: there is no next charge to ever resolve the tie, so the Churn
// report must derive "MRR lost" from the last price actually in force (980), not from
// BasePriceCents/MRRCents() (which still reports the stale 2900 — by design, see
// MRRCents()'s ~10 other consumers).
func TestChurn_MRRLostUsesLastChargeInForce_NotModalPrice(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}

	now := time.Now().UTC()
	sub := churnedSub(appID, "downgraded.myshopify.com", "Pro", 2900) // BasePriceCents stuck at 2900 (modal tie)

	txs := []*entity.Transaction{
		churnRecurringTx("downgraded.myshopify.com", 2900, now.AddDate(0, -2, 0)), // old plan, older, higher
		churnRecurringTx("downgraded.myshopify.com", 980, now.AddDate(0, -1, 0)),  // downgrade, more recent — last price in force
	}

	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: []*entity.Subscription{sub}},
		&mockSnapshotRepoForForecast{},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{transactions: txs},
	)

	req := newChurnRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp churnReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Stores) != 1 {
		t.Fatalf("expected 1 store, got %d", len(resp.Stores))
	}
	if resp.Stores[0].MRRLostCents != 980 {
		t.Errorf("MRRLostCents: expected 980 (last price in force), got %d — reverted to the stale modal/base price?", resp.Stores[0].MRRLostCents)
	}
	if resp.ChurnedMrrLostCents != 980 {
		t.Errorf("ChurnedMrrLostCents: expected 980, got %d", resp.ChurnedMrrLostCents)
	}
}

// TestChurn_MRRLostOrderingUsesRecomputedFigure verifies the stores list is sorted by
// the SAME recomputed "last price in force" value it displays, not by the stale
// BasePriceCents. Store A has a high stale BasePriceCents (2900) but its last actual
// charge was low (980, a downgrade then churn). Store B has a low stale BasePriceCents
// (500) but its last actual charge was high (1500). If sorting used BasePriceCents, A
// would lead; the correct order (by the displayed 980/1500 figures) puts B first.
func TestChurn_MRRLostOrderingUsesRecomputedFigure(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	now := time.Now().UTC()

	storeA := churnedSub(appID, "a.myshopify.com", "Pro", 2900)
	storeB := churnedSub(appID, "b.myshopify.com", "Pro", 500)

	txs := []*entity.Transaction{
		churnRecurringTx("a.myshopify.com", 2900, now.AddDate(0, -2, 0)),
		churnRecurringTx("a.myshopify.com", 980, now.AddDate(0, -1, 0)), // A's last charge: 980
		churnRecurringTx("b.myshopify.com", 500, now.AddDate(0, -2, 0)),
		churnRecurringTx("b.myshopify.com", 1500, now.AddDate(0, -1, 0)), // B's last charge: 1500
	}

	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: []*entity.Subscription{storeA, storeB}},
		&mockSnapshotRepoForForecast{},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{transactions: txs},
	)

	req := newChurnRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	var resp churnReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Stores) != 2 {
		t.Fatalf("expected 2 stores, got %d", len(resp.Stores))
	}
	if resp.Stores[0].Domain != "b.myshopify.com" || resp.Stores[0].MRRLostCents != 1500 {
		t.Errorf("stores[0]: expected b.myshopify.com/1500, got %s/%d", resp.Stores[0].Domain, resp.Stores[0].MRRLostCents)
	}
	if resp.Stores[1].Domain != "a.myshopify.com" || resp.Stores[1].MRRLostCents != 980 {
		t.Errorf("stores[1]: expected a.myshopify.com/980, got %s/%d", resp.Stores[1].Domain, resp.Stores[1].MRRLostCents)
	}
}

// TestChurn_MRRLostLiveStoreStillUsesModalPrice is the LIVE-store control for F16b: an
// identical 1-vs-1 tie (2900 old/higher, 980 new/lower/more-recent), but the
// subscription is SAFE, not CHURNED, so it never reaches the Churn report's
// recomputation at all — it is exactly what FindByRiskState(CHURNED) excludes. This
// guards against widening the F16b fix to live stores (which must keep reporting the
// modal price unchanged, per CLAUDE.md and the task brief) by proving a live store
// with the same transaction shape is simply absent from the Churn report.
func TestChurn_MRRLostLiveStoreStillUsesModalPrice(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	now := time.Now().UTC()

	live := atRiskSub(appID, "live.myshopify.com", "Pro", 2900, valueobject.RiskStateSafe)
	txs := []*entity.Transaction{
		churnRecurringTx("live.myshopify.com", 2900, now.AddDate(0, -2, 0)),
		churnRecurringTx("live.myshopify.com", 980, now.AddDate(0, -1, 0)),
	}

	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: []*entity.Subscription{live}},
		&mockSnapshotRepoForForecast{},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{transactions: txs},
	)

	req := newChurnRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	var resp churnReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Stores) != 0 || resp.ChurnedCount != 0 {
		t.Errorf("expected the live store to be absent from the Churn report entirely, got %d stores / churnedCount %d", len(resp.Stores), resp.ChurnedCount)
	}
}

// TestChurn_MRRLostFallsBackWhenNoPositiveRecurringCharge verifies a churned store
// whose only RECURRING transactions are non-positive (refunds/adjustments) never
// reports a negative "MRR lost": it flags the row MRRLostUnknown and reports 0,
// excluded from the headline sum, rather than surfacing the fallback MRRCents() value
// as a fact.
//
// BasePriceCents here is -500, NOT an arbitrary positive number: for a store whose
// ENTIRE recurring history is non-positive, modalRecurringPriceCents' own fallback
// (ledger_service.go) writes the LAST recurring row's raw amount into BasePriceCents —
// so -500 is what the rebuild would actually produce from these exact two
// transactions (sorted ascending by TransactionDate: the 0-adjustment is older, the
// -500 refund is the more recent "last" row). A fixture pairing this transaction set
// with an unrelated positive BasePriceCents (as an earlier version of this test did)
// cannot occur from a real rebuild and hides the defect this test exists to catch —
// MRRCents() falling through as a believable "MRR lost" when it is actually negative.
func TestChurn_MRRLostFallsBackWhenNoPositiveRecurringCharge(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	now := time.Now().UTC()

	sub := churnedSub(appID, "refundonly.myshopify.com", "Pro", -500) // what the rebuild actually writes for this tx set
	txs := []*entity.Transaction{
		churnRecurringTx("refundonly.myshopify.com", -500, now.AddDate(0, -1, 0)), // refund, non-positive, MOST RECENT
		churnRecurringTx("refundonly.myshopify.com", 0, now.AddDate(0, -2, 0)),    // adjustment, non-positive, older
	}

	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: []*entity.Subscription{sub}},
		&mockSnapshotRepoForForecast{},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{transactions: txs},
	)

	req := newChurnRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	var resp churnReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Stores) != 1 {
		t.Fatalf("expected 1 store, got %d", len(resp.Stores))
	}
	if resp.Stores[0].MRRLostCents < 0 {
		t.Fatalf("MRRLostCents: got %d — a churned store's MRR lost must never be negative", resp.Stores[0].MRRLostCents)
	}
	if resp.Stores[0].MRRLostCents != 0 {
		t.Errorf("MRRLostCents: expected 0 (unknown, not a guess), got %d", resp.Stores[0].MRRLostCents)
	}
	if !resp.Stores[0].MRRLostUnknown {
		t.Errorf("MRRLostUnknown: expected true — no positive RECURRING transaction on record and the fallback (%d) is non-positive", sub.BasePriceCents)
	}
	// The unknown row must not drag the headline total negative either.
	if resp.ChurnedMrrLostCents != 0 {
		t.Errorf("ChurnedMrrLostCents: expected 0 (unknown row excluded from the sum), got %d", resp.ChurnedMrrLostCents)
	}
}

// TestChurn_MRRLostUnknownExcludedFromSumAmongKnownStores verifies an unknown-figure
// churned store does not subtract from (or otherwise distort) the headline sum when
// other churned stores DO have a believable figure.
func TestChurn_MRRLostUnknownExcludedFromSumAmongKnownStores(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	now := time.Now().UTC()

	known := churnedSub(appID, "known.myshopify.com", "Pro", 2900)
	unknown := churnedSub(appID, "refundonly.myshopify.com", "Pro", -500)

	txs := []*entity.Transaction{
		churnRecurringTx("known.myshopify.com", 2900, now.AddDate(0, -1, 0)),
		churnRecurringTx("refundonly.myshopify.com", -500, now.AddDate(0, -1, 0)),
	}

	h := NewChurnHandler(
		&mockSubscriptionRepo{subscriptions: []*entity.Subscription{known, unknown}},
		&mockSnapshotRepoForForecast{},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: partnerAccount},
		&mockTxRepo{transactions: txs},
	)

	req := newChurnRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.GetChurn(rec, req)

	var resp churnReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.ChurnedMrrLostCents != 2900 {
		t.Errorf("ChurnedMrrLostCents: expected 2900 (known store only, unknown excluded), got %d", resp.ChurnedMrrLostCents)
	}
}

// TestLastRecurringChargeMRRCents_SameInstantIsDeterministic is the Important-2 unit
// test: two RECURRING transactions sharing the exact same TransactionDate (this
// happens in practice — see buildSubscriptionFromTransactions's identical
// ShopifyGID/ID tiebreak in ledger_service.go) must resolve to the SAME winner
// regardless of which order the slice is in, since `FindByAppID` only orders by
// `transaction_date DESC` (transaction_repository.go) and ties are returned in
// whatever order Postgres happens to produce them.
func TestLastRecurringChargeMRRCents_SameInstantIsDeterministic(t *testing.T) {
	now := time.Now().UTC()
	sub := &entity.Subscription{MyshopifyDomain: "tie.myshopify.com", BillingInterval: valueobject.BillingIntervalMonthly}

	txA := churnRecurringTx("tie.myshopify.com", 2900, now)
	txA.ShopifyGID = "gid://shopify/AppSubscriptionSale/1"
	txB := churnRecurringTx("tie.myshopify.com", 980, now) // exact same TransactionDate as txA
	txB.ShopifyGID = "gid://shopify/AppSubscriptionSale/2"

	forward, okForward := lastRecurringChargeMRRCents(sub, []*entity.Transaction{txA, txB})
	reversed, okReversed := lastRecurringChargeMRRCents(sub, []*entity.Transaction{txB, txA})

	if !okForward || !okReversed {
		t.Fatalf("expected ok=true in both orders, got forward=%v reversed=%v", okForward, okReversed)
	}
	if forward != reversed {
		t.Errorf("non-deterministic on a same-instant tie: forward=%d, reversed=%d — input order must not change the result", forward, reversed)
	}
	// Pin the actual winner too (not just equality), so a future change can't flip
	// both orders together to a new, still-equal-to-each-other, but wrong answer.
	if forward != 980 {
		t.Errorf("expected the higher-ShopifyGID transaction (980, gid .../2) to win the tie, got %d", forward)
	}
}

// TestChurn_MRRLostStableAcrossSameInstantTransactionOrder is the report-level version
// of the same check: the displayed MRRLostCents for a store with a same-instant tie
// must not change across requests when the repository happens to return the tied
// transactions in a different order (simulating two different reads of the same
// underlying rows).
func TestChurn_MRRLostStableAcrossSameInstantTransactionOrder(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	now := time.Now().UTC()

	sub := churnedSub(appID, "tie.myshopify.com", "Pro", 2900)
	txHigh := churnRecurringTx("tie.myshopify.com", 2900, now)
	txHigh.ShopifyGID = "gid://shopify/AppSubscriptionSale/aaa"
	txLow := churnRecurringTx("tie.myshopify.com", 980, now) // SAME instant as txHigh
	txLow.ShopifyGID = "gid://shopify/AppSubscriptionSale/bbb"

	run := func(txs []*entity.Transaction) int64 {
		t.Helper()
		h := NewChurnHandler(
			&mockSubscriptionRepo{subscriptions: []*entity.Subscription{sub}},
			&mockSnapshotRepoForForecast{},
			&mockAppRepoForSub{app: app},
			&mockPartnerRepoForSub{account: partnerAccount},
			&mockTxRepo{transactions: txs},
		)
		req := newChurnRequest(t, appID, partnerAccount, "")
		rec := httptest.NewRecorder()
		h.GetChurn(rec, req)
		var resp churnReport
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(resp.Stores) != 1 {
			t.Fatalf("expected 1 store, got %d", len(resp.Stores))
		}
		return resp.Stores[0].MRRLostCents
	}

	forward := run([]*entity.Transaction{txHigh, txLow})
	reversed := run([]*entity.Transaction{txLow, txHigh})

	if forward != reversed {
		t.Errorf("MRRLostCents flipped when the repository's return order was reversed (forward=%d, reversed=%d) — a same-instant tie must not depend on repository return order", forward, reversed)
	}
}
