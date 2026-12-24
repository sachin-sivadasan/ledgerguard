package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/currency"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

// metricsByPeriodDisplayFixture mirrors metricsDisplayFixture (used for
// GetLatestMetrics) for GetMetricsByPeriod — same shape, different handler
// (Task 4f fix round 1: GetMetricsByPeriod is the route the live Dashboard
// actually calls; GetLatestMetrics was wired for conversion but sits behind
// a route nothing in Flutter uses).
func metricsByPeriodDisplayFixture(t *testing.T) (*MetricsHandler, *entity.App, *entity.PartnerAccount) {
	t.Helper()
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/1", Name: "Real App"}

	current := &entity.MetricsSummary{
		ActiveMRRCents:     100000,
		RevenueAtRiskCents: 5000,
		UsageRevenueCents:  2000,
		TotalRevenueCents:  107000,
	}
	previous := &entity.MetricsSummary{
		ActiveMRRCents:     90000,
		RevenueAtRiskCents: 4000,
		UsageRevenueCents:  1000,
		TotalRevenueCents:  95000,
	}
	aggregator := &mockMetricsAggregator{metrics: &entity.PeriodMetrics{Current: current, Previous: previous}}

	h := NewMetricsHandler(aggregator, &mockAppRepo{app: app}, &mockPartnerRepoForApp{account: account})
	h.SetSubscriptionRepo(&mockSubscriptionRepo{subscriptions: []*entity.Subscription{
		{ID: uuid.New(), AppID: app.ID, Currency: "USD"},
	}})
	return h, app, account
}

// No display_currency: the response must be byte-identical to today's -- no
// new keys appear, even with a converter configured. This is the exact
// mutation the coordinator required: before this fix, GetMetricsByPeriod
// never reported a currency key at all, so the native key set stays as-is
// rather than gaining an unconditional "currency" (unlike GetLatestMetrics,
// which always reports native currency -- that would be a new key here).
func TestGetMetricsByPeriod_NoDisplayCurrencyIsUnchanged(t *testing.T) {
	h, app, account := metricsByPeriodDisplayFixture(t)
	h.SetCurrencyConverter(&fakeCurrencyConverter{rate: 83.0, rateDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), source: "frankfurter/ecb"})

	rec := httptest.NewRecorder()
	h.GetMetricsByPeriod(rec, metricsRequest(t, "/api/v1/apps/x/metrics?start=2026-12-01&end=2026-12-25", app, account))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// The fixture's mockMetricsAggregator never populates Delta, so it's
	// absent here regardless of conversion -- matching today's behaviour.
	assertExactKeySet(t, rec.Body.String(), []string{"period", "current", "previous"})

	var resp map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	current := resp["current"].(map[string]interface{})
	if n, _ := current["active_mrr_cents"].(float64); n != 100000 {
		t.Errorf("active_mrr_cents = %v, want native 100000", current["active_mrr_cents"])
	}
}

// display_currency=INR with a rate present: every money field on BOTH
// Current and Previous converts, at the REQUESTED period's own end (not
// "now") -- the whole point of fixing this handler rather than routing to
// GetLatestMetrics, which ignores the date range entirely.
func TestGetMetricsByPeriod_DisplayCurrencyConverts(t *testing.T) {
	h, app, account := metricsByPeriodDisplayFixture(t)
	rateDate := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	h.SetCurrencyConverter(&fakeCurrencyConverter{rate: 83.0, rateDate: rateDate, source: "frankfurter/ecb"})

	rec := httptest.NewRecorder()
	h.GetMetricsByPeriod(rec, metricsRequest(t, "/api/v1/apps/x/metrics?start=2026-11-01&end=2026-11-30&display_currency=INR", app, account))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp["currency"] != "INR" {
		t.Errorf("currency = %v, want INR", resp["currency"])
	}
	if resp["rate_date"] != rateDate.Format("2006-01-02") {
		t.Errorf("rate_date = %v, want %s", resp["rate_date"], rateDate.Format("2006-01-02"))
	}
	if resp["source"] != "frankfurter/ecb" {
		t.Errorf("source = %v, want frankfurter/ecb", resp["source"])
	}

	current := resp["current"].(map[string]interface{})
	if n, _ := current["active_mrr_cents"].(float64); n != 100000*83.0 {
		t.Errorf("current.active_mrr_cents = %v, want %v (converted)", current["active_mrr_cents"], 100000*83.0)
	}
	if n, _ := current["revenue_at_risk_cents"].(float64); n != 5000*83.0 {
		t.Errorf("current.revenue_at_risk_cents = %v, want %v", current["revenue_at_risk_cents"], 5000*83.0)
	}
	if n, _ := current["usage_revenue_cents"].(float64); n != 2000*83.0 {
		t.Errorf("current.usage_revenue_cents = %v, want %v", current["usage_revenue_cents"], 2000*83.0)
	}
	if n, _ := current["total_revenue_cents"].(float64); n != 107000*83.0 {
		t.Errorf("current.total_revenue_cents = %v, want %v", current["total_revenue_cents"], 107000*83.0)
	}

	previous := resp["previous"].(map[string]interface{})
	if n, _ := previous["active_mrr_cents"].(float64); n != 90000*83.0 {
		t.Errorf("previous.active_mrr_cents = %v, want %v (converted too)", previous["active_mrr_cents"], 90000*83.0)
	}
}

// The period passed to the converter must be the REQUESTED range's end, not
// time.Now() -- proven by probe on the fake, since the output alone can't
// distinguish "converted at the right date" from "converted at today" when
// the rate is constant in the fixture.
func TestGetMetricsByPeriod_ConvertsAtTheRequestedPeriodEnd(t *testing.T) {
	h, app, account := metricsByPeriodDisplayFixture(t)
	fake := &fakeCurrencyConverter{rate: 83.0, rateDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), source: "frankfurter/ecb"}
	h.SetCurrencyConverter(fake)

	rec := httptest.NewRecorder()
	h.GetMetricsByPeriod(rec, metricsRequest(t, "/api/v1/apps/x/metrics?start=2026-06-01&end=2026-06-30&display_currency=INR", app, account))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	wantPeriodEnd := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	if len(fake.periodEndCalls) == 0 {
		t.Fatal("converter was never called with ConvertAtPeriodEnd")
	}
	for _, call := range fake.periodEndCalls {
		if !call.periodEnd.Equal(wantPeriodEnd) {
			t.Errorf("periodEnd = %v, want the REQUESTED range's end %v (not today)", call.periodEnd, wantPeriodEnd)
		}
	}
}

// Point-in-time balances: ConvertAtPeriodEnd, never ConvertFlow -- same
// policy as GetLatestMetrics and the MRR report.
func TestGetMetricsByPeriod_UsesConvertAtPeriodEndNotConvertFlow(t *testing.T) {
	h, app, account := metricsByPeriodDisplayFixture(t)
	fake := &fakeCurrencyConverter{rate: 83.0, rateDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), source: "frankfurter/ecb"}
	h.SetCurrencyConverter(fake)

	rec := httptest.NewRecorder()
	h.GetMetricsByPeriod(rec, metricsRequest(t, "/api/v1/apps/x/metrics?start=2026-12-01&end=2026-12-25&display_currency=INR", app, account))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(fake.flowCalls) != 0 {
		t.Errorf("GetMetricsByPeriod called ConvertFlow %d times; it must only call ConvertAtPeriodEnd", len(fake.flowCalls))
	}
}

// ErrRateTooStale must 503 with no money figures in the body at all.
func TestGetMetricsByPeriod_StaleRateIs503WithNoMoneyFigures(t *testing.T) {
	h, app, account := metricsByPeriodDisplayFixture(t)
	h.SetCurrencyConverter(&fakeCurrencyConverter{err: currency.ErrRateTooStale})

	rec := httptest.NewRecorder()
	h.GetMetricsByPeriod(rec, metricsRequest(t, "/api/v1/apps/x/metrics?start=2026-12-01&end=2026-12-25&display_currency=INR", app, account))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
	for _, field := range []string{"current", "previous", "active_mrr_cents", "revenue_at_risk_cents", "usage_revenue_cents", "total_revenue_cents", "rate_date", "source", "currency"} {
		if containsField(rec.Body.String(), field) {
			t.Errorf("response body contains %q after a stale-rate failure: %s", field, rec.Body.String())
		}
	}
}

// With no converter configured at all, a display_currency request must 503.
func TestGetMetricsByPeriod_NoConverterIs503(t *testing.T) {
	h, app, account := metricsByPeriodDisplayFixture(t)
	// h.converter stays nil -- never call SetCurrencyConverter.

	rec := httptest.NewRecorder()
	h.GetMetricsByPeriod(rec, metricsRequest(t, "/api/v1/apps/x/metrics?start=2026-12-01&end=2026-12-25&display_currency=INR", app, account))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 with no converter, got %d: %s", rec.Code, rec.Body.String())
	}
}

// An unknown source currency ("") must 503, never guess USD.
func TestGetMetricsByPeriod_UnknownSourceCurrencyIs503(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/1", Name: "Real App"}
	current := &entity.MetricsSummary{ActiveMRRCents: 100000}
	aggregator := &mockMetricsAggregator{metrics: &entity.PeriodMetrics{Current: current}}

	h := NewMetricsHandler(aggregator, &mockAppRepo{app: app}, &mockPartnerRepoForApp{account: account})
	// No subscriptions -> reportCurrencyFromSubs returns "" -> unknown source.
	h.SetSubscriptionRepo(&mockSubscriptionRepo{})
	h.SetCurrencyConverter(&fakeCurrencyConverter{rate: 83.0})

	rec := httptest.NewRecorder()
	h.GetMetricsByPeriod(rec, metricsRequest(t, "/api/v1/apps/x/metrics?start=2026-12-01&end=2026-12-25&display_currency=INR", app, account))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
	if n, _ := extractFieldAsFloat(rec.Body.String(), "active_mrr_cents"); n != 0 {
		t.Errorf("a money figure leaked into an unknown-source-currency error body")
	}
}

// metricsByPeriodMixedCurrencyFixture mirrors metricsMixedCurrencyFixture.
func metricsByPeriodMixedCurrencyFixture(t *testing.T) (*MetricsHandler, *entity.App, *entity.PartnerAccount) {
	t.Helper()
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/1", Name: "Real App"}

	current := &entity.MetricsSummary{
		ActiveMRRCents:     100000,
		RevenueAtRiskCents: 5000,
		UsageRevenueCents:  2000,
		TotalRevenueCents:  107000,
	}
	aggregator := &mockMetricsAggregator{metrics: &entity.PeriodMetrics{Current: current}}

	h := NewMetricsHandler(aggregator, &mockAppRepo{app: app}, &mockPartnerRepoForApp{account: account})
	h.SetSubscriptionRepo(&mockSubscriptionRepo{subscriptions: []*entity.Subscription{
		{ID: uuid.New(), AppID: app.ID, Currency: "USD"},
		{ID: uuid.New(), AppID: app.ID, Currency: "EUR"},
	}})
	return h, app, account
}

// Subscriptions that disagree on currency must 503 the WHOLE response when
// converting -- proven by probe: the converter must never be called at all,
// the guard runs BEFORE any conversion.
func TestGetMetricsByPeriod_MixedCurrencySubscriptionsIs503WhenConverting(t *testing.T) {
	h, app, account := metricsByPeriodMixedCurrencyFixture(t)
	fake := &fakeCurrencyConverter{rate: 83.0}
	h.SetCurrencyConverter(fake)

	rec := httptest.NewRecorder()
	h.GetMetricsByPeriod(rec, metricsRequest(t, "/api/v1/apps/x/metrics?start=2026-12-01&end=2026-12-25&display_currency=INR", app, account))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for mixed-currency subscriptions, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(fake.flowCalls)+len(fake.periodEndCalls) != 0 {
		t.Errorf("converter was called despite a mixed-currency subscription set; it must refuse before converting anything: flow=%d periodEnd=%d",
			len(fake.flowCalls), len(fake.periodEndCalls))
	}
}

// The refusal applies ONLY to the converted path: the same mixed-currency
// subscriptions, requested natively, still render 200.
func TestGetMetricsByPeriod_MixedCurrencySubscriptionsNativeStill200(t *testing.T) {
	h, app, account := metricsByPeriodMixedCurrencyFixture(t)
	h.SetCurrencyConverter(&fakeCurrencyConverter{rate: 83.0})

	rec := httptest.NewRecorder()
	h.GetMetricsByPeriod(rec, metricsRequest(t, "/api/v1/apps/x/metrics?start=2026-12-01&end=2026-12-25", app, account))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for the native (unconverted) path, got %d: %s", rec.Code, rec.Body.String())
	}
}
