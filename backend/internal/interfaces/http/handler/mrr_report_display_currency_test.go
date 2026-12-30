package handler

import (
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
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
	// Exact key set, not just the absence of rateDate/source: a mutation
	// adding an unconditional, unrelated new key would pass a
	// presence-only check (fix round 1, I3).
	assertExactKeySet(t, rec.Body.String(), []string{
		"currency", "mrrCents", "momChangePct", "newMrrCents", "churnedMrrCents",
		"trend", "interval", "plans",
	})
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
		t.Errorf("rateDate = %q, want %s", resp.RateDate, d.Format("2006-01-02"))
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
	for _, field := range []string{"mrrCents", "newMrrCents", "churnedMrrCents", "trend", "plans", "rateDate", "source"} {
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

// CSV export: native stays byte-identical (no currency/rateDate columns);
// display_currency=INR adds both, with the SAME value on every row (fix
// round 1, I2) -- otherwise two downloads minutes apart differ by the day's
// FX rate with nothing in the file saying so.
func TestMRR_CSVColumnsReflectConversion(t *testing.T) {
	appID, pa, h, d := mrrDisplayFixture(t)

	nativeRec := doMRR(t, h, appID, pa, "from=2026-07-01&to=2026-07-01&format=csv")
	nativeRecords, err := csv.NewReader(strings.NewReader(nativeRec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse native CSV: %v", err)
	}
	wantNativeHeader := []string{"plan", "activeSubs", "mrrCents", "pctOfTotal"}
	if !reflect.DeepEqual(nativeRecords[0], wantNativeHeader) {
		t.Errorf("native CSV header = %v, want %v (unchanged)", nativeRecords[0], wantNativeHeader)
	}

	h.SetCurrencyConverter(&fakeCurrencyConverter{rate: 83.0, rateDate: d, source: "frankfurter/ecb"})
	convertedRec := doMRR(t, h, appID, pa, "from=2026-07-01&to=2026-07-01&format=csv&display_currency=INR")
	convertedRecords, err := csv.NewReader(strings.NewReader(convertedRec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse converted CSV: %v", err)
	}
	wantConvertedHeader := []string{"plan", "activeSubs", "mrrCents", "pctOfTotal", "currency", "rateDate"}
	if !reflect.DeepEqual(convertedRecords[0], wantConvertedHeader) {
		t.Fatalf("converted CSV header = %v, want %v", convertedRecords[0], wantConvertedHeader)
	}
	if len(convertedRecords) < 2 {
		t.Fatalf("expected at least one data row, got %d records", len(convertedRecords))
	}
	row := convertedRecords[1]
	if row[4] != "INR" {
		t.Errorf("currency column = %q, want INR", row[4])
	}
	if row[5] != d.Format("2006-01-02") {
		t.Errorf("rateDate column = %q, want %s", row[5], d.Format("2006-01-02"))
	}
}

// mrrMixedCurrencySubsFixture wires an MRRReportHandler with two SAFE
// subscriptions that disagree on currency (USD, EUR) -- a partner billing
// stores in more than one currency on the same report (fix round 2, C1
// applied to MRR).
func mrrMixedCurrencySubsFixture(t *testing.T) (uuid.UUID, *entity.PartnerAccount, *MRRReportHandler) {
	t.Helper()
	appID := uuid.New()
	pa := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: pa.ID, Name: "Test App"}

	usdSub := safeSub(appID, "usd.myshopify.com", "Pro", 120000)
	eurSub := safeSub(appID, "eur.myshopify.com", "Pro", 90000)
	eurSub.Currency = "EUR"
	d := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	snaps := []*entity.DailyMetricsSnapshot{mrrSnap(appID, d, 1000000)}

	h := NewMRRReportHandler(
		&mockSubscriptionRepo{subscriptions: []*entity.Subscription{usdSub, eurSub}},
		&mockSnapshotRepoForForecast{snapshots: snaps},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: pa},
	)
	return appID, pa, h
}

// C1 applied to MRR: subscriptions that disagree on currency must 503 the
// WHOLE report when display_currency is requested, rather than convert every
// plan/trend point at the first subscription's rate. Proven by probe: the
// converter must never be called at all -- the guard runs BEFORE any
// conversion.
func TestMRR_MixedCurrencySubscriptionsIs503WhenConverting(t *testing.T) {
	appID, pa, h := mrrMixedCurrencySubsFixture(t)
	fake := &fakeCurrencyConverter{rate: 83.0}
	h.SetCurrencyConverter(fake)

	rec := doMRR(t, h, appID, pa, "from=2026-07-01&to=2026-07-01&display_currency=INR")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for mixed-currency subscriptions, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(fake.flowCalls)+len(fake.periodEndCalls) != 0 {
		t.Errorf("converter was called despite a mixed-currency subscription set; it must refuse before converting anything: flow=%d periodEnd=%d",
			len(fake.flowCalls), len(fake.periodEndCalls))
	}
}

// The refusal now applies to the NATIVE path too (F27, Task 4 step 3,
// 2026-12-30). Until this fix, the same mixed-currency data requested
// natively rendered 200 — buildMRRReport summed MRR across USD and EUR and
// labelled the total with whichever currency reportCurrencyFromSubs saw
// first, a confidently wrong number dressed as a real one. Refusing (503) is
// the decision recorded in docs/derivations/money-and-currency.md ⑤ Detail:
// converting would invent a rate nobody asked for, and splitting into
// per-currency buckets needs a schema change (future.md) out of scope here.
//
// Before this fix: GET /mrr natively for an app whose subscriptions are
// (USD, EUR) returned 200 with `"currency":"USD"` (or "EUR", by map/slice
// order) and an `mrrCents` that silently added dollars and euros together.
// After: the same request returns 503
// ("this report mixes more than one currency and cannot be summed into one
// native total") rather than a number with no real unit. A developer who
// was reading that wrong total before this fix now sees an outage-shaped
// error instead — a worse immediate experience for a real, if rare, case,
// traded for never showing a confidently wrong figure. This is unaffected by
// the next sync: the mixed-currency condition is read fresh from the
// subscriptions on every request, so it clears itself the moment the data
// stops being mixed (e.g. all stores converge on one currency) with no
// manual intervention.
func TestMRR_MixedCurrencySubscriptionsNativeIs503(t *testing.T) {
	appID, pa, h := mrrMixedCurrencySubsFixture(t)
	h.SetCurrencyConverter(&fakeCurrencyConverter{rate: 83.0})

	rec := doMRR(t, h, appID, pa, "from=2026-07-01&to=2026-07-01")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for the native path on genuinely mixed currencies, got %d: %s", rec.Code, rec.Body.String())
	}
}

// A single-currency set with some UNKNOWN-currency rows mixed in must still
// render 200 natively: that is the honest "" case (reportCurrency), not the
// mixed-currency refusal above. Only len(known) > 1 refuses; unknown alone
// does not, so this stays distinct from the mixed-currency guard and proves
// the guard isn't accidentally keyed on `unknown > 0` instead.
func TestMRR_UnknownOnlyCurrencyNativeStill200(t *testing.T) {
	appID := uuid.New()
	pa := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: pa.ID, Name: "Test App"}

	known := safeSub(appID, "known.myshopify.com", "Pro", 120000)
	known.Currency = "USD"
	unknown := safeSub(appID, "unknown.myshopify.com", "Pro", 90000)
	unknown.Currency = ""

	h := NewMRRReportHandler(
		&mockSubscriptionRepo{subscriptions: []*entity.Subscription{known, unknown}},
		&mockSnapshotRepoForForecast{},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: pa},
	)

	rec := doMRR(t, h, appID, pa, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for one known currency plus unknowns, got %d: %s", rec.Code, rec.Body.String())
	}
}
