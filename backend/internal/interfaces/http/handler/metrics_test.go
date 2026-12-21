package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// mockMetricsAggregator returns whatever the test configures. A nil periodMetrics
// with a nil error is the real shape for "this app has no snapshots yet" — the
// aggregator SUCCEEDS and reports nothing, which is exactly the case the deleted
// fabrication treated as permission to invent numbers.
type mockMetricsAggregator struct {
	metrics *entity.PeriodMetrics
	err     error
}

func (m *mockMetricsAggregator) GetPeriodMetrics(ctx context.Context, appID uuid.UUID, dr valueobject.DateRange) (*entity.PeriodMetrics, error) {
	if m.metrics != nil {
		return m.metrics, m.err
	}
	return &entity.PeriodMetrics{Period: dr}, m.err
}

// metricsRequest wires up a request for an app the caller owns.
func metricsRequest(t *testing.T, path string, app *entity.App, account *entity.PartnerAccount) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	user := &entity.User{ID: account.UserID, Role: valueobject.RoleOwner}
	ctx := contextWithUser(req.Context(), user)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("appID", app.ID.String())
	ctx = context.WithValue(ctx, chi.RouteCtxKey, rctx)
	return req.WithContext(ctx)
}

// An app with no snapshots has no metrics, and the only honest answer is zeros.
//
// This endpoint used to answer with
// 100000 * (1 + (month-1)*0.05 + (year-2025)*0.60) and a matching "previous
// period" 5% below it, so every app showed ~5% month-over-month growth, a
// renewal rate creeping toward 98%, and deltas computed from one invented number
// against another. It fired whenever the aggregator was absent OR returned no
// data, with no demo-mode gate and no marker in the response — a developer could
// not tell it from their real revenue, and could not reconcile it against
// anything because there was nothing behind it (F14).
func TestGetMetricsByPeriod_NoSnapshotsReturnsZeros(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/1", Name: "Real App"}

	h := NewMetricsHandler(&mockMetricsAggregator{}, &mockAppRepo{app: app}, &mockPartnerRepoForApp{account: account})

	rec := httptest.NewRecorder()
	h.GetMetricsByPeriod(rec, metricsRequest(t, "/api/v1/apps/x/metrics", app, account))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body %s)", rec.Code, rec.Body.String())
	}

	var resp struct {
		Current *struct {
			ActiveMRRCents     int64   `json:"active_mrr_cents"`
			RevenueAtRiskCents int64   `json:"revenue_at_risk_cents"`
			UsageRevenueCents  int64   `json:"usage_revenue_cents"`
			RenewalSuccessRate float64 `json:"renewal_success_rate"`
			SafeCount          int     `json:"safe_count"`
		} `json:"current"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Current == nil {
		t.Fatal("expected a current block")
	}
	if resp.Current.ActiveMRRCents != 0 || resp.Current.RevenueAtRiskCents != 0 ||
		resp.Current.UsageRevenueCents != 0 || resp.Current.SafeCount != 0 ||
		resp.Current.RenewalSuccessRate != 0 {
		t.Errorf("an app with no snapshots reported %+v — these are fabricated", *resp.Current)
	}
}

// The second fabrication site, and a subtler one: it fired on
// summary.SubscriptionCount == 0, which is true even when the aggregator
// SUCCEEDED and legitimately returned zero. So a developer whose app genuinely
// has no subscriptions was shown 50000 + hash(app.Name)%100000 cents of MRR,
// 20 + hash%50 subscriptions and a renewal rate of 0.85 + (hash%15)/100 —
// stable per app name, which made it look like data (F15).
//
// The fix is therefore removing a branch that OVERWRITES real zeros, not just
// deleting the hash function.
func TestGetAggregateMetrics_ZeroSubscriptionsReportsZero(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/4599915", Name: "Quiet App"}

	h := NewMetricsHandler(&mockMetricsAggregator{}, &mockAppRepo{apps: []*entity.App{app}}, &mockPartnerRepoForApp{account: account})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/aggregate", nil)
	user := &entity.User{ID: account.UserID, Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))

	rec := httptest.NewRecorder()
	h.GetAggregateMetrics(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body %s)", rec.Code, rec.Body.String())
	}

	var resp AggregateMetricsResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.TotalMRRCents != 0 || resp.TotalSubscriptions != 0 || resp.TotalAtRiskCents != 0 || resp.AverageRenewalRate != 0 {
		t.Errorf("an account whose only app has no subscriptions reported MRR %d, subs %d, at-risk %d, renewal %.2f — fabricated",
			resp.TotalMRRCents, resp.TotalSubscriptions, resp.TotalAtRiskCents, resp.AverageRenewalRate)
	}
	if len(resp.Apps) != 1 {
		t.Fatalf("expected the app listed, got %d", len(resp.Apps))
	}
	if resp.Apps[0].MRRCents != 0 || resp.Apps[0].SubscriptionCount != 0 {
		t.Errorf("per-app summary reported MRR %d over %d subscriptions — fabricated",
			resp.Apps[0].MRRCents, resp.Apps[0].SubscriptionCount)
	}
}

// The third site, in the same file and the same class: /metrics/latest was a
// live authenticated route returning nine hardcoded constants — active_mrr_cents
// 125000, 45 safe subscriptions, a 92% renewal rate — under a
// "TODO: Calculate real metrics", while firing a real dashboard_viewed analytics
// event. It is the dashboard's own endpoint, so leaving it would mean demo mode
// stops fabricating while the dashboard behind it keeps doing so.
func TestGetLatestMetrics_NoSnapshotsReturnsZeros(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/1", Name: "Real App"}

	h := NewMetricsHandler(&mockMetricsAggregator{}, &mockAppRepo{app: app}, &mockPartnerRepoForApp{account: account})

	rec := httptest.NewRecorder()
	h.GetLatestMetrics(rec, metricsRequest(t, "/api/v1/apps/x/metrics/latest", app, account))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body %s)", rec.Code, rec.Body.String())
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, field := range []string{
		"active_mrr_cents", "revenue_at_risk_cents", "usage_revenue_cents",
		"total_revenue_cents", "renewal_success_rate",
		"safe_count", "one_cycle_missed_count", "two_cycles_missed_count", "churned_count",
	} {
		v, ok := resp[field]
		if !ok {
			t.Errorf("%s missing from the response", field)
			continue
		}
		if n, _ := v.(float64); n != 0 {
			t.Errorf("%s = %v for an app with no snapshots — hardcoded", field, v)
		}
	}
}

// A metrics handler with no aggregator is a server misconfiguration, and zeros
// would be a different false statement: "you have no revenue" rather than
// "we cannot tell you". main.go really can build one -- the else branch at
// cmd/server/main.go passes nil when snapshotRepo, txRepo, appRepo or
// partnerRepo is absent -- so this is reachable, and it must be loud.
func TestGetMetricsByPeriod_NoAggregatorIsAnError(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/1", Name: "Real App"}

	h := NewMetricsHandler(nil, &mockAppRepo{app: app}, &mockPartnerRepoForApp{account: account})

	rec := httptest.NewRecorder()
	h.GetMetricsByPeriod(rec, metricsRequest(t, "/api/v1/apps/x/metrics", app, account))

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503 when no aggregator is configured, got %d (body %s)", rec.Code, rec.Body.String())
	}
}
