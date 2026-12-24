package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/currency"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

// earningsDisplayTxs builds two charges on different transaction dates, so a
// test can prove ConvertFlow is called with EACH row's OWN date rather than
// one shared date.
func earningsDisplayTxs() []*entity.Transaction {
	return []*entity.Transaction{
		earningsTx("a.myshopify.com", "Acme", "USD", 10000, 8000, entity.EarningsStatusAvailable, dayC1, dayA),
		earningsTx("b.myshopify.com", "Beta", "USD", 5000, 4000, entity.EarningsStatusPending, dayC2, dayA),
	}
}

// No display_currency: the response must be byte-identical to today's -- no
// new keys appear, even with a converter configured.
func TestEarnings_NoDisplayCurrencyIsUnchanged(t *testing.T) {
	handler, req := earningsTestFixture(t, earningsDisplayTxs(), nil, "")
	handler.SetCurrencyConverter(&fakeCurrencyConverter{rate: 83.0, rateDate: dayC1, source: "frankfurter/ecb"})

	rec, report := serveEarnings2(t, handler, req)
	if rec.Code != 200 {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if jsonHasKey(rec.Body.String(), "rate_date") {
		t.Error("rate_date must not appear when display_currency was not requested")
	}
	if jsonHasKey(rec.Body.String(), "source") {
		t.Error("source must not appear when display_currency was not requested")
	}
	if report.Currency != "USD" {
		t.Errorf("currency = %q, want native USD", report.Currency)
	}
	if report.NetEarningsCents != 8000+4000 {
		t.Errorf("netEarningsCents = %d, want native %d", report.NetEarningsCents, 8000+4000)
	}
}

// display_currency=INR with a rate present: every charge converts at its OWN
// transaction date (ConvertFlow, never ConvertAtPeriodEnd), and the summary
// totals reconcile with the converted charges.
func TestEarnings_DisplayCurrencyConvertsEachRowAtItsOwnDate(t *testing.T) {
	txs := earningsDisplayTxs()
	handler, req := earningsTestFixture(t, txs, nil, "display_currency=INR")
	fake := &fakeCurrencyConverter{rate: 83.0, rateDate: dayC1, source: "frankfurter/ecb"}
	handler.SetCurrencyConverter(fake)

	rec, report := serveEarnings2(t, handler, req)
	if rec.Code != 200 {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	if report.Currency != "INR" {
		t.Errorf("currency = %q, want INR", report.Currency)
	}
	wantNet := int64(float64(8000)*83.0) + int64(float64(4000)*83.0)
	if report.NetEarningsCents != wantNet {
		t.Errorf("netEarningsCents = %d, want %d (sum of converted rows)", report.NetEarningsCents, wantNet)
	}
	if report.AvailableCents != int64(float64(8000)*83.0) {
		t.Errorf("availableCents = %d, want %d", report.AvailableCents, int64(float64(8000)*83.0))
	}
	if report.PendingCents != int64(float64(4000)*83.0) {
		t.Errorf("pendingCents = %d, want %d", report.PendingCents, int64(float64(4000)*83.0))
	}
	if len(report.Charges) != 2 {
		t.Fatalf("expected 2 charges, got %d", len(report.Charges))
	}
	for _, c := range report.Charges {
		if c.NetCents == 8000 || c.NetCents == 5000 || c.GrossCents == 10000 || c.GrossCents == 5000 {
			t.Errorf("charge %+v still carries a native (unconverted) amount", c)
		}
	}
	if report.RateDate != dayC1.Format("2006-01-02") {
		t.Errorf("rateDate = %q, want %s", report.RateDate, dayC1.Format("2006-01-02"))
	}
	if report.Source != "frankfurter/ecb" {
		t.Errorf("source = %q, want frankfurter/ecb", report.Source)
	}

	// Policy requirement: ConvertFlow only, never ConvertAtPeriodEnd.
	if len(fake.periodEndCalls) != 0 {
		t.Errorf("earnings report called ConvertAtPeriodEnd %d times; it must only call ConvertFlow", len(fake.periodEndCalls))
	}
	if len(fake.flowCalls) == 0 {
		t.Fatal("earnings report never called ConvertFlow")
	}
	// Each row's OWN transaction date was used -- NOT one shared date for the
	// whole report. dayC1 and dayC2 are the two distinct CreatedAt values.
	seenC1, seenC2 := false, false
	for _, c := range fake.flowCalls {
		if c.transactionDate.Equal(dayC1) {
			seenC1 = true
		}
		if c.transactionDate.Equal(dayC2) {
			seenC2 = true
		}
	}
	if !seenC1 || !seenC2 {
		t.Errorf("ConvertFlow was not called with each row's own transaction date: calls=%+v", fake.flowCalls)
	}
}

// ErrRateTooStale must 503, and the response body contains no money figures
// at all -- the failure mode this guards is a stale-rate conversion rendered
// as current.
func TestEarnings_StaleRateIs503WithNoMoneyFigures(t *testing.T) {
	handler, req := earningsTestFixture(t, earningsDisplayTxs(), nil, "display_currency=INR")
	handler.SetCurrencyConverter(&fakeCurrencyConverter{err: currency.ErrRateTooStale})

	rec := httptest.NewRecorder()
	handler.GetEarningsReport(rec, req)

	if rec.Code != 503 {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
	for _, field := range []string{"netEarningsCents", "pendingCents", "availableCents", "paidOutCents", "charges", "rate_date", "source"} {
		if jsonHasKey(rec.Body.String(), field) {
			t.Errorf("response body contains %q after a stale-rate failure: %s", field, rec.Body.String())
		}
	}
}

// An unknown source currency ("") must 503, never guess USD.
func TestEarnings_UnknownSourceCurrencyIs503(t *testing.T) {
	txs := []*entity.Transaction{
		earningsTx("a.myshopify.com", "Acme", "", 10000, 8000, entity.EarningsStatusAvailable, dayC1, dayA),
	}
	handler, req := earningsTestFixture(t, txs, nil, "display_currency=INR")
	handler.SetCurrencyConverter(&fakeCurrencyConverter{rate: 83.0})

	rec := httptest.NewRecorder()
	handler.GetEarningsReport(rec, req)

	if rec.Code != 503 {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
}

// With no converter configured, a display_currency request must 503, never
// native figures mislabelled with the requested currency.
func TestEarnings_NoConverterIs503(t *testing.T) {
	handler, req := earningsTestFixture(t, earningsDisplayTxs(), nil, "display_currency=INR")
	// handler.converter stays nil.

	rec := httptest.NewRecorder()
	handler.GetEarningsReport(rec, req)

	if rec.Code != 503 {
		t.Fatalf("expected 503 with no converter, got %d: %s", rec.Code, rec.Body.String())
	}
}

// serveEarnings2 is serveEarnings without its 200-only assertion, so a
// success path can decode the report while still letting the caller check
// the status code itself.
func serveEarnings2(t *testing.T, handler *EarningsReportHandler, req *http.Request) (*httptest.ResponseRecorder, earningsReport) {
	t.Helper()
	rec := httptest.NewRecorder()
	handler.GetEarningsReport(rec, req)
	var report earningsReport
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
			t.Fatalf("decode report: %v", err)
		}
	}
	return rec, report
}
