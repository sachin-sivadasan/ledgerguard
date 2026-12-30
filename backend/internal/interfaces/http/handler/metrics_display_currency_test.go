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

// metricsDisplayFixture wires a MetricsHandler with a real summary (every
// money field non-zero, so a forgotten field shows up as 0 rather than
// silently passing) and a subscription whose currency is USD.
func metricsDisplayFixture(t *testing.T) (*MetricsHandler, *entity.App, *entity.PartnerAccount) {
	t.Helper()
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/1", Name: "Real App"}

	summary := &entity.MetricsSummary{
		ActiveMRRCents:     100000,
		RevenueAtRiskCents: 5000,
		UsageRevenueCents:  2000,
		TotalRevenueCents:  107000,
	}
	aggregator := &mockMetricsAggregator{metrics: &entity.PeriodMetrics{Current: summary}}

	h := NewMetricsHandler(aggregator, &mockAppRepo{app: app}, &mockPartnerRepoForApp{account: account})
	h.SetSubscriptionRepo(&mockSubscriptionRepo{subscriptions: []*entity.Subscription{
		{ID: uuid.New(), AppID: app.ID, Currency: "USD"},
	}})
	return h, app, account
}

// No display_currency: the response must be byte-identical to today's --
// no new keys appear, even with a converter configured.
func TestGetLatestMetrics_NoDisplayCurrencyIsUnchanged(t *testing.T) {
	h, app, account := metricsDisplayFixture(t)
	h.SetCurrencyConverter(&fakeCurrencyConverter{rate: 83.0, rateDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), source: "frankfurter/ecb"})

	rec := httptest.NewRecorder()
	h.GetLatestMetrics(rec, metricsRequest(t, "/api/v1/apps/x/metrics/latest", app, account))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Exact key set, not just the absence of rate_date/source: a mutation
	// adding an unconditional, unrelated new key to the response would pass
	// a presence-only check (fix round 1, I3). This is the only check in
	// this test that would catch it.
	//
	// "as_of" was added deliberately 2026-12-30 (F35, Task 4 step 4): it is
	// not a conversion-basis key (those still only appear when converting,
	// checked below) and it is not conditional on display_currency — it is
	// the snapshot's own date, the dashboard's only signal that a sync has
	// stalled, and must be present on every response, native or converted.
	assertExactKeySet(t, rec.Body.String(), []string{
		"app_id", "currency", "as_of",
		"active_mrr_cents", "revenue_at_risk_cents", "usage_revenue_cents", "total_revenue_cents",
		"renewal_success_rate",
		"safe_count", "one_cycle_missed_count", "two_cycles_missed_count", "churned_count",
	})

	var resp map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp["currency"] != "USD" {
		t.Errorf("currency = %v, want USD (native, unconverted)", resp["currency"])
	}
	if n, _ := resp["active_mrr_cents"].(float64); n != 100000 {
		t.Errorf("active_mrr_cents = %v, want native 100000", resp["active_mrr_cents"])
	}
}

// display_currency=INR with a rate present: every money field converts, and
// rate_date + source are present.
func TestGetLatestMetrics_DisplayCurrencyConverts(t *testing.T) {
	h, app, account := metricsDisplayFixture(t)
	rateDate := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	h.SetCurrencyConverter(&fakeCurrencyConverter{rate: 83.0, rateDate: rateDate, source: "frankfurter/ecb"})

	rec := httptest.NewRecorder()
	h.GetLatestMetrics(rec, metricsRequest(t, "/api/v1/apps/x/metrics/latest?display_currency=INR", app, account))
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
	if n, _ := resp["active_mrr_cents"].(float64); n != 100000*83.0 {
		t.Errorf("active_mrr_cents = %v, want %v (converted)", resp["active_mrr_cents"], 100000*83.0)
	}
	if n, _ := resp["revenue_at_risk_cents"].(float64); n != 5000*83.0 {
		t.Errorf("revenue_at_risk_cents = %v, want %v (converted)", resp["revenue_at_risk_cents"], 5000*83.0)
	}
	if n, _ := resp["usage_revenue_cents"].(float64); n != 2000*83.0 {
		t.Errorf("usage_revenue_cents = %v, want %v (converted)", resp["usage_revenue_cents"], 2000*83.0)
	}
	if n, _ := resp["total_revenue_cents"].(float64); n != 107000*83.0 {
		t.Errorf("total_revenue_cents = %v, want %v (converted)", resp["total_revenue_cents"], 107000*83.0)
	}
	if resp["rate_date"] != rateDate.Format("2006-01-02") {
		t.Errorf("rate_date = %v, want %s", resp["rate_date"], rateDate.Format("2006-01-02"))
	}
	if resp["source"] != "frankfurter/ecb" {
		t.Errorf("source = %v, want frankfurter/ecb", resp["source"])
	}
}

// The dashboard reports point-in-time balances, not realised flows: it must
// call ConvertAtPeriodEnd and never ConvertFlow. Invisible in the response
// shape, so assert directly on the fake (Task 4e brief policy requirement).
func TestGetLatestMetrics_UsesConvertAtPeriodEndNotConvertFlow(t *testing.T) {
	h, app, account := metricsDisplayFixture(t)
	fake := &fakeCurrencyConverter{rate: 83.0, rateDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), source: "frankfurter/ecb"}
	h.SetCurrencyConverter(fake)

	rec := httptest.NewRecorder()
	h.GetLatestMetrics(rec, metricsRequest(t, "/api/v1/apps/x/metrics/latest?display_currency=INR", app, account))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	if len(fake.flowCalls) != 0 {
		t.Errorf("dashboard metrics called ConvertFlow %d times; it must only call ConvertAtPeriodEnd", len(fake.flowCalls))
	}
	if len(fake.periodEndCalls) == 0 {
		t.Error("dashboard metrics never called ConvertAtPeriodEnd")
	}
}

// ErrRateTooStale must 503 with no money figures in the body at all -- the
// failure mode this guards is a stale-rate conversion rendered as current.
func TestGetLatestMetrics_StaleRateIs503WithNoMoneyFigures(t *testing.T) {
	h, app, account := metricsDisplayFixture(t)
	h.SetCurrencyConverter(&fakeCurrencyConverter{err: currency.ErrRateTooStale})

	rec := httptest.NewRecorder()
	h.GetLatestMetrics(rec, metricsRequest(t, "/api/v1/apps/x/metrics/latest?display_currency=INR", app, account))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
	for _, field := range []string{"active_mrr_cents", "revenue_at_risk_cents", "usage_revenue_cents", "total_revenue_cents", "rate_date", "source"} {
		if containsField(rec.Body.String(), field) {
			t.Errorf("response body contains %q after a stale-rate failure: %s", field, rec.Body.String())
		}
	}
}

// ErrRateUnavailable behaves the same way -- 503, no money figures.
func TestGetLatestMetrics_RateUnavailableIs503(t *testing.T) {
	h, app, account := metricsDisplayFixture(t)
	h.SetCurrencyConverter(&fakeCurrencyConverter{err: currency.ErrRateUnavailable})

	rec := httptest.NewRecorder()
	h.GetLatestMetrics(rec, metricsRequest(t, "/api/v1/apps/x/metrics/latest?display_currency=INR", app, account))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
}

// An unknown source currency ("") must 503, never guess USD and never
// silently return native-labelled-as-requested figures.
func TestGetLatestMetrics_UnknownSourceCurrencyIs503(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/1", Name: "Real App"}
	summary := &entity.MetricsSummary{ActiveMRRCents: 100000}
	aggregator := &mockMetricsAggregator{metrics: &entity.PeriodMetrics{Current: summary}}

	h := NewMetricsHandler(aggregator, &mockAppRepo{app: app}, &mockPartnerRepoForApp{account: account})
	// No subscriptions -> reportCurrencyFromSubs returns "" -> unknown source.
	h.SetSubscriptionRepo(&mockSubscriptionRepo{})
	h.SetCurrencyConverter(&fakeCurrencyConverter{rate: 83.0})

	rec := httptest.NewRecorder()
	h.GetLatestMetrics(rec, metricsRequest(t, "/api/v1/apps/x/metrics/latest?display_currency=INR", app, account))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
	if n, _ := extractFieldAsFloat(rec.Body.String(), "active_mrr_cents"); n != 0 {
		t.Errorf("a money figure leaked into an unknown-source-currency error body")
	}
}

// With no converter configured at all, a display_currency request must 503,
// never fall back to native figures mislabelled with the requested currency.
func TestGetLatestMetrics_NoConverterIs503(t *testing.T) {
	h, app, account := metricsDisplayFixture(t)
	// h.converter stays nil -- never call SetCurrencyConverter.

	rec := httptest.NewRecorder()
	h.GetLatestMetrics(rec, metricsRequest(t, "/api/v1/apps/x/metrics/latest?display_currency=INR", app, account))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 with no converter, got %d: %s", rec.Code, rec.Body.String())
	}
}

// metricsMixedCurrencyFixture wires a MetricsHandler whose subscriptions
// disagree on currency (USD, EUR) -- a partner billing stores in more than
// one currency (fix round 2, C1 applied to the dashboard).
func metricsMixedCurrencyFixture(t *testing.T) (*MetricsHandler, *entity.App, *entity.PartnerAccount) {
	t.Helper()
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/1", Name: "Real App"}

	summary := &entity.MetricsSummary{
		ActiveMRRCents:     100000,
		RevenueAtRiskCents: 5000,
		UsageRevenueCents:  2000,
		TotalRevenueCents:  107000,
	}
	aggregator := &mockMetricsAggregator{metrics: &entity.PeriodMetrics{Current: summary}}

	h := NewMetricsHandler(aggregator, &mockAppRepo{app: app}, &mockPartnerRepoForApp{account: account})
	h.SetSubscriptionRepo(&mockSubscriptionRepo{subscriptions: []*entity.Subscription{
		{ID: uuid.New(), AppID: app.ID, Currency: "USD"},
		{ID: uuid.New(), AppID: app.ID, Currency: "EUR"},
	}})
	return h, app, account
}

// C1 applied to the dashboard: subscriptions that disagree on currency must
// 503 the WHOLE response when display_currency is requested, rather than
// convert the snapshot's cents at the first subscription's rate. Proven by
// probe: the converter must never be called at all -- the guard runs BEFORE
// any conversion.
func TestGetLatestMetrics_MixedCurrencySubscriptionsIs503WhenConverting(t *testing.T) {
	h, app, account := metricsMixedCurrencyFixture(t)
	fake := &fakeCurrencyConverter{rate: 83.0}
	h.SetCurrencyConverter(fake)

	rec := httptest.NewRecorder()
	h.GetLatestMetrics(rec, metricsRequest(t, "/api/v1/apps/x/metrics/latest?display_currency=INR", app, account))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for mixed-currency subscriptions, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(fake.flowCalls)+len(fake.periodEndCalls) != 0 {
		t.Errorf("converter was called despite a mixed-currency subscription set; it must refuse before converting anything: flow=%d periodEnd=%d",
			len(fake.flowCalls), len(fake.periodEndCalls))
	}
}

// The refusal applies ONLY to the converted path: the same mixed-currency
// subscriptions, requested natively, still render 200 -- this fix is scoped
// to conversion, not to making native rendering currency-aware (pre-existing
// F27 behaviour, deliberately unchanged).
func TestGetLatestMetrics_MixedCurrencySubscriptionsNativeStill200(t *testing.T) {
	h, app, account := metricsMixedCurrencyFixture(t)
	h.SetCurrencyConverter(&fakeCurrencyConverter{rate: 83.0})

	rec := httptest.NewRecorder()
	h.GetLatestMetrics(rec, metricsRequest(t, "/api/v1/apps/x/metrics/latest", app, account))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for the native (unconverted) path, got %d: %s", rec.Code, rec.Body.String())
	}
}

// containsField is a crude substring check sufficient to prove a JSON key is
// absent from an error body (which is a different shape entirely, so a false
// positive would require the error message itself to contain the field name).
func containsField(body, field string) bool {
	return len(body) > 0 && (jsonHasKey(body, field))
}

func jsonHasKey(body, key string) bool {
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		return false
	}
	_, ok := m[key]
	return ok
}

func extractFieldAsFloat(body, field string) (float64, bool) {
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		return 0, false
	}
	v, ok := m[field]
	if !ok {
		return 0, false
	}
	f, ok := v.(float64)
	return f, ok
}

// GetLatestMetrics reads the unit from the SNAPSHOT's own currency column
// (migration 000057), not from the subscriptions. Proven by making them
// disagree.
//
// Added 2026-12-25 because the mutation "revert to reportCurrencyFromSubs"
// PASSED the whole handler suite: every existing fixture left
// MetricsSummary.Currency empty, so the fallback answered and nothing could
// tell the two sources apart.
func TestGetLatestMetrics_CurrencyComesFromTheSnapshotNotTheSubscriptions(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/1", Name: "Real App"}
	aggregator := &mockMetricsAggregator{metrics: &entity.PeriodMetrics{
		Current: &entity.MetricsSummary{Currency: "USD", ActiveMRRCents: 100000},
	}}

	h := NewMetricsHandler(aggregator, &mockAppRepo{app: app}, &mockPartnerRepoForApp{account: account})
	h.SetSubscriptionRepo(&mockSubscriptionRepo{subscriptions: []*entity.Subscription{
		{ID: uuid.New(), AppID: app.ID, Currency: "EUR"},
	}})

	rec := httptest.NewRecorder()
	h.GetLatestMetrics(rec, metricsRequest(t, "/api/v1/apps/x/metrics/latest", app, account))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp["currency"] != "USD" {
		t.Errorf("currency = %v, want USD from the snapshot (the subscriptions say EUR)", resp["currency"])
	}
}

// ...and converts FROM that snapshot currency too.
func TestGetLatestMetrics_ConvertsFromTheSnapshotCurrency(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/1", Name: "Real App"}
	aggregator := &mockMetricsAggregator{metrics: &entity.PeriodMetrics{
		Current: &entity.MetricsSummary{Currency: "USD", ActiveMRRCents: 100000},
	}}

	h := NewMetricsHandler(aggregator, &mockAppRepo{app: app}, &mockPartnerRepoForApp{account: account})
	h.SetSubscriptionRepo(&mockSubscriptionRepo{subscriptions: []*entity.Subscription{
		{ID: uuid.New(), AppID: app.ID, Currency: "EUR"},
	}})
	fake := &fakeCurrencyConverter{rate: 83.0, rateDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), source: "frankfurter/ecb"}
	h.SetCurrencyConverter(fake)

	rec := httptest.NewRecorder()
	h.GetLatestMetrics(rec, metricsRequest(t, "/api/v1/apps/x/metrics/latest?display_currency=INR", app, account))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(fake.periodEndCalls) == 0 {
		t.Fatal("converter never called")
	}
	for _, call := range fake.periodEndCalls {
		if call.from != "USD" {
			t.Errorf("converted from %q, want USD (the snapshot's currency, not the subscription's EUR)", call.from)
		}
	}
}

// A pre-000057 snapshot has no currency of its own; the subscriptions answer,
// which is the same rule the engine used when it wrote the row.
func TestGetLatestMetrics_LegacySnapshotFallsBackToSubscriptions(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/1", Name: "Real App"}
	aggregator := &mockMetricsAggregator{metrics: &entity.PeriodMetrics{
		Current: &entity.MetricsSummary{ActiveMRRCents: 100000}, // Currency "" -- pre-000057
	}}

	h := NewMetricsHandler(aggregator, &mockAppRepo{app: app}, &mockPartnerRepoForApp{account: account})
	h.SetSubscriptionRepo(&mockSubscriptionRepo{subscriptions: []*entity.Subscription{
		{ID: uuid.New(), AppID: app.ID, Currency: "EUR"},
	}})

	rec := httptest.NewRecorder()
	h.GetLatestMetrics(rec, metricsRequest(t, "/api/v1/apps/x/metrics/latest", app, account))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp["currency"] != "EUR" {
		t.Errorf("currency = %v, want the EUR fallback for a pre-000057 snapshot", resp["currency"])
	}
}
