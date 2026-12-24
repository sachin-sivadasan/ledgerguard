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

// mrrDisplayFixture wires an MRRReportHandler with one SAFE subscription (plan
// "Pro", MRR 120000) and a single snapshot so the headline, the plan table and
// the trend all carry a predictable, non-zero amount.
func mrrDisplayFixture(t *testing.T) (uuid.UUID, *entity.PartnerAccount, *MRRReportHandler, time.Time) {
	t.Helper()
	appID := uuid.New()
	pa := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: pa.ID, Name: "Test App"}

	sub := safeSub(appID, "pro.myshopify.com", "Pro", 120000)
	d := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	snaps := []*entity.DailyMetricsSnapshot{mrrSnap(appID, d, 1000000)}

	h := NewMRRReportHandler(
		&mockSubscriptionRepo{subscriptions: []*entity.Subscription{sub}},
		&mockSnapshotRepoForForecast{snapshots: snaps},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: pa},
	)
	return appID, pa, h, d
}

// No display_currency: the response must be byte-identical to today's -- no
// new keys appear, even with a converter configured.
func TestMRR_NoDisplayCurrencyIsUnchanged(t *testing.T) {
	appID, pa, h, _ := mrrDisplayFixture(t)
	h.SetCurrencyConverter(&fakeCurrencyConverter{rate: 83.0, rateDate: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), source: "frankfurter/ecb"})

	rec := doMRR(t, h, appID, pa, "from=2026-07-01&to=2026-07-01")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var raw map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, ok := raw["rate_date"]; ok {
		t.Error("rate_date must not appear when display_currency was not requested")
	}
	if _, ok := raw["source"]; ok {
		t.Error("source must not appear when display_currency was not requested")
	}
	resp := decodeMRR(t, rec)
	if resp.Currency != "USD" {
		t.Errorf("currency = %q, want native USD", resp.Currency)
	}
	if resp.MrrCents != 1000000 {
		t.Errorf("mrrCents = %d, want native 1000000", resp.MrrCents)
	}
}

// display_currency=INR with a rate present: headline, trend and per-plan MRR
// all convert, and rate_date + source are present. Uses ConvertAtPeriodEnd,
// never ConvertFlow -- MRR is a point-in-time balance.
func TestMRR_DisplayCurrencyConverts(t *testing.T) {
	appID, pa, h, d := mrrDisplayFixture(t)
	rateDate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	fake := &fakeCurrencyConverter{rate: 83.0, rateDate: rateDate, source: "frankfurter/ecb"}
	h.SetCurrencyConverter(fake)

	rec := doMRR(t, h, appID, pa, "from=2026-07-01&to=2026-07-01&display_currency=INR")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	resp := decodeMRR(t, rec)

	if resp.Currency != "INR" {
		t.Errorf("currency = %q, want INR", resp.Currency)
	}
	if resp.MrrCents != 1000000*83 {
		t.Errorf("mrrCents = %d, want %d (converted)", resp.MrrCents, int64(1000000*83))
	}
	if len(resp.Trend) != 1 || resp.Trend[0].MrrCents != 1000000*83 {
		t.Errorf("trend not converted: %+v", resp.Trend)
	}
	if len(resp.Plans) != 1 || resp.Plans[0].MrrCents != 120000*83 {
		t.Errorf("plan MRR not converted: %+v", resp.Plans)
	}
	if resp.RateDate != d.Format("2006-01-02") {
		t.Errorf("rate_date = %q, want %s", resp.RateDate, d.Format("2006-01-02"))
	}
	if resp.Source != "frankfurter/ecb" {
		t.Errorf("source = %q, want frankfurter/ecb", resp.Source)
	}

	// Policy requirement: ConvertAtPeriodEnd only, never ConvertFlow -- this
	// is invisible in the output shape, so assert directly on the fake.
	if len(fake.flowCalls) != 0 {
		t.Errorf("MRR report called ConvertFlow %d times; it must only call ConvertAtPeriodEnd", len(fake.flowCalls))
	}
	if len(fake.periodEndCalls) == 0 {
		t.Error("MRR report never called ConvertAtPeriodEnd")
	}
	for _, c := range fake.periodEndCalls {
		if !c.periodEnd.Equal(time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)) {
			t.Errorf("ConvertAtPeriodEnd called with periodEnd %s, want the report's `to` date", c.periodEnd)
		}
	}
}

// ErrRateTooStale must 503 with no money figures in the body at all.
func TestMRR_StaleRateIs503WithNoMoneyFigures(t *testing.T) {
	appID, pa, h, _ := mrrDisplayFixture(t)
	h.SetCurrencyConverter(&fakeCurrencyConverter{err: currency.ErrRateTooStale})

	req := newMRRRequest(t, appID, pa, "from=2026-07-01&to=2026-07-01&display_currency=INR")
	rec := httptest.NewRecorder()
	h.GetMRRReport(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
	for _, field := range []string{"mrrCents", "newMrrCents", "churnedMrrCents", "trend", "plans", "rate_date", "source"} {
		if jsonHasKey(rec.Body.String(), field) {
			t.Errorf("response body contains %q after a stale-rate failure: %s", field, rec.Body.String())
		}
	}
}

// An unknown source currency ("" -- no subscriptions to read one from) must
// 503, never guess USD.
func TestMRR_UnknownSourceCurrencyIs503(t *testing.T) {
	appID := uuid.New()
	pa := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: pa.ID, Name: "Test App"}
	d := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	snaps := []*entity.DailyMetricsSnapshot{mrrSnap(appID, d, 1000000)}

	h := NewMRRReportHandler(
		&mockSubscriptionRepo{}, // no subs -> reportCurrencyFromSubs returns ""
		&mockSnapshotRepoForForecast{snapshots: snaps},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: pa},
	)
	h.SetCurrencyConverter(&fakeCurrencyConverter{rate: 83.0})

	req := newMRRRequest(t, appID, pa, "from=2026-07-01&to=2026-07-01&display_currency=INR")
	rec := httptest.NewRecorder()
	h.GetMRRReport(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
}

// With no converter configured, a display_currency request must 503, never
// native figures mislabelled with the requested currency.
func TestMRR_NoConverterIs503(t *testing.T) {
	appID, pa, h, _ := mrrDisplayFixture(t)
	// h.converter stays nil.

	req := newMRRRequest(t, appID, pa, "from=2026-07-01&to=2026-07-01&display_currency=INR")
	rec := httptest.NewRecorder()
	h.GetMRRReport(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 with no converter, got %d: %s", rec.Code, rec.Body.String())
	}
}
