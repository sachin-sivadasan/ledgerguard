package handler

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/currency"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

// Distinct from dayC1/dayC2 (CreatedAt in earningsTx) on purpose: a fixture
// where the business date equals the record-created date cannot tell them
// apart, and an earlier version of this file's fixture did exactly that --
// which is how TestEarnings_DisplayCurrencyConvertsEachRowAtItsOwnDate
// originally passed while the handler converted every row at ITS OWN
// CreatedAt (the record-insert timestamp) rather than TransactionDate (the
// business date) -- fix round 1, C2.
var (
	txDate1 = time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	txDate2 = time.Date(2026, 6, 12, 0, 0, 0, 0, time.UTC)
)

// earningsTxWithTransactionDate builds on the shared earningsTx fixture (used
// by many other tests in this package, some of which rely on its
// TransactionDate staying zero by default -- see
// TestPayoutHistory_ChargeDateFallsBackToTransactionDate) and overrides
// TransactionDate to a real business date distinct from CreatedAt.
func earningsTxWithTransactionDate(domain, shopName, cur string, gross, net int64, status entity.EarningsStatus, created, transactionDate, available time.Time) *entity.Transaction {
	tx := earningsTx(domain, shopName, cur, gross, net, status, created, available)
	tx.TransactionDate = transactionDate
	return tx
}

// earningsDisplayTxs builds two charges whose CreatedAt (record-insert date)
// and TransactionDate (business date) are BOTH distinct from each other AND
// from the other row's TransactionDate, so a test can prove ConvertFlow is
// called with EACH row's OWN TransactionDate rather than CreatedAt or a
// single shared date.
func earningsDisplayTxs() []*entity.Transaction {
	return []*entity.Transaction{
		earningsTxWithTransactionDate("a.myshopify.com", "Acme", "USD", 10000, 8000, entity.EarningsStatusAvailable, dayC1, txDate1, dayA),
		earningsTxWithTransactionDate("b.myshopify.com", "Beta", "USD", 5000, 4000, entity.EarningsStatusPending, dayC2, txDate2, dayA),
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

	// Exact key set at the top level: a mutation adding an unconditional,
	// unrelated new key would pass a presence-only check (fix round 1, I3).
	assertExactKeySet(t, rec.Body.String(), []string{
		"currency", "netEarningsCents", "pendingCents", "availableCents", "paidOutCents",
		"charges", "chargesTotal",
	})
	if strings.Contains(rec.Body.String(), `"rateDate"`) {
		t.Error(`rateDate must not appear on any charge when display_currency was not requested`)
	}
	if report.Currency != "USD" {
		t.Errorf("currency = %q, want native USD", report.Currency)
	}
	if report.NetEarningsCents != 8000+4000 {
		t.Errorf("netEarningsCents = %d, want native %d", report.NetEarningsCents, 8000+4000)
	}
}

// display_currency=INR with a rate present: every charge converts at ITS OWN
// TransactionDate (ConvertFlow, never ConvertAtPeriodEnd, and never
// CreatedAt), and the summary totals reconcile with the converted charges.
func TestEarnings_DisplayCurrencyConvertsEachRowAtItsOwnDate(t *testing.T) {
	txs := earningsDisplayTxs()
	handler, req := earningsTestFixture(t, txs, nil, "display_currency=INR")
	fake := &fakeCurrencyConverter{rate: 83.0, rateDate: txDate1, source: "frankfurter/ecb"}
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
		// I1: the basis now travels on the ROW, not a single top-level value.
		if c.RateDate == "" {
			t.Errorf("charge %+v has no rateDate", c)
		}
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

	// C2: each row's OWN TransactionDate was used -- NOT CreatedAt (dayC1/
	// dayC2) and NOT one shared date for the whole report.
	seenTxDate1, seenTxDate2 := false, false
	for _, c := range fake.flowCalls {
		if c.transactionDate.Equal(txDate1) {
			seenTxDate1 = true
		}
		if c.transactionDate.Equal(txDate2) {
			seenTxDate2 = true
		}
		if c.transactionDate.Equal(dayC1) || c.transactionDate.Equal(dayC2) {
			t.Errorf("ConvertFlow was called with a CreatedAt value (%s) instead of TransactionDate -- "+
				"CreatedAt is the record-insert timestamp, not a business date", c.transactionDate)
		}
	}
	if !seenTxDate1 || !seenTxDate2 {
		t.Errorf("ConvertFlow was not called with each row's own TransactionDate: calls=%+v", fake.flowCalls)
	}

	// C1: each row converts using ITS OWN currency, not a single value
	// shared across the call.
	for _, c := range fake.flowCalls {
		if c.from != "USD" {
			t.Errorf("ConvertFlow called with from=%q, want each row's own currency USD", c.from)
		}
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
	for _, field := range []string{"netEarningsCents", "pendingCents", "availableCents", "paidOutCents", "charges", "rateDate", "source"} {
		if jsonHasKey(rec.Body.String(), field) {
			t.Errorf("response body contains %q after a stale-rate failure: %s", field, rec.Body.String())
		}
	}
}

// An unknown source currency ("", for EVERY row) must 503, never guess USD.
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

// C1: one row's currency differing from the rest must 503 the WHOLE report,
// not convert every row at the first row's rate (the worst outcome this
// feature exists to avoid). Proven by probe: the converter must never be
// called at all -- the guard runs BEFORE any conversion.
func TestEarnings_MixedCurrencyRowsIs503(t *testing.T) {
	txs := []*entity.Transaction{
		earningsTx("a.myshopify.com", "Acme", "USD", 10000, 8000, entity.EarningsStatusAvailable, dayC1, dayA),
		earningsTx("b.myshopify.com", "Beta", "EUR", 5000, 4000, entity.EarningsStatusAvailable, dayC2, dayA),
	}
	handler, req := earningsTestFixture(t, txs, nil, "display_currency=INR")
	fake := &fakeCurrencyConverter{rate: 83.0}
	handler.SetCurrencyConverter(fake)

	rec := httptest.NewRecorder()
	handler.GetEarningsReport(rec, req)

	if rec.Code != 503 {
		t.Fatalf("expected 503 for mixed source currencies, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(fake.flowCalls) != 0 {
		t.Errorf("converter was called %d times despite a mixed-currency set; it must refuse before converting any row", len(fake.flowCalls))
	}
	for _, field := range []string{"netEarningsCents", "charges"} {
		if jsonHasKey(rec.Body.String(), field) {
			t.Errorf("response body contains %q after a mixed-currency refusal: %s", field, rec.Body.String())
		}
	}
}

// C1, partial case: one row with an unknown ("") currency among otherwise
// known rows must ALSO 503 the whole report -- reportCurrencyValue alone
// (first non-empty currency) does not catch this, since it is non-empty here.
func TestEarnings_PartiallyUnknownCurrencyRowsIs503(t *testing.T) {
	txs := []*entity.Transaction{
		earningsTx("a.myshopify.com", "Acme", "USD", 10000, 8000, entity.EarningsStatusAvailable, dayC1, dayA),
		earningsTx("b.myshopify.com", "Beta", "", 5000, 4000, entity.EarningsStatusAvailable, dayC2, dayA),
	}
	handler, req := earningsTestFixture(t, txs, nil, "display_currency=INR")
	fake := &fakeCurrencyConverter{rate: 83.0}
	handler.SetCurrencyConverter(fake)

	rec := httptest.NewRecorder()
	handler.GetEarningsReport(rec, req)

	if rec.Code != 503 {
		t.Fatalf("expected 503 when one row's currency is unknown, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(fake.flowCalls) != 0 {
		t.Errorf("converter was called %d times despite a row with an unknown currency; it must refuse before converting any row", len(fake.flowCalls))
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

// CSV export: native stays byte-identical (no currency/rateDate columns);
// display_currency=INR adds both, with each row's OWN rateDate (fix round 1,
// I2) -- otherwise two downloads minutes apart differ by the day's FX rate
// with nothing in the file saying so.
func TestEarnings_CSVColumnsReflectConversion(t *testing.T) {
	txs := earningsDisplayTxs()

	nativeHandler, nativeReq := earningsTestFixture(t, txs, nil, "format=csv")
	nativeRec := httptest.NewRecorder()
	nativeHandler.GetEarningsReport(nativeRec, nativeReq)
	nativeRecords, err := csv.NewReader(strings.NewReader(nativeRec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse native CSV: %v", err)
	}
	wantNativeHeader := []string{"date", "store", "domain", "gross", "net", "status", "availableDate"}
	if !reflect.DeepEqual(nativeRecords[0], wantNativeHeader) {
		t.Errorf("native CSV header = %v, want %v (unchanged)", nativeRecords[0], wantNativeHeader)
	}

	convertedHandler, convertedReq := earningsTestFixture(t, txs, nil, "format=csv&display_currency=INR")
	convertedHandler.SetCurrencyConverter(&fakeCurrencyConverter{rate: 83.0, rateDate: txDate1, source: "frankfurter/ecb"})
	convertedRec := httptest.NewRecorder()
	convertedHandler.GetEarningsReport(convertedRec, convertedReq)
	convertedRecords, err := csv.NewReader(strings.NewReader(convertedRec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse converted CSV: %v", err)
	}
	wantConvertedHeader := []string{"date", "store", "domain", "gross", "net", "status", "availableDate", "currency", "rateDate"}
	if !reflect.DeepEqual(convertedRecords[0], wantConvertedHeader) {
		t.Fatalf("converted CSV header = %v, want %v", convertedRecords[0], wantConvertedHeader)
	}
	if len(convertedRecords) < 3 {
		t.Fatalf("expected header + 2 rows, got %d records", len(convertedRecords))
	}
	for _, row := range convertedRecords[1:] {
		if row[7] != "INR" {
			t.Errorf("currency column = %q, want INR: row=%v", row[7], row)
		}
		if row[8] == "" {
			t.Errorf("rateDate column is empty: row=%v", row)
		}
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

// mixedCurrencyEarningsTxs builds two charges that disagree on currency (USD,
// EUR) -- a partner billing stores in more than one currency, same shape as
// the MRR report's mixedCurrencySubsFixture.
func mixedCurrencyEarningsTxs() []*entity.Transaction {
	return []*entity.Transaction{
		earningsTx("usd.myshopify.com", "Acme", "USD", 10000, 8000, entity.EarningsStatusAvailable, dayC1, dayA),
		earningsTx("eur.myshopify.com", "Beta", "EUR", 5000, 4000, entity.EarningsStatusAvailable, dayC1, dayA),
	}
}

// TestEarnings_MixedCurrencyNativeIs503 is F27 applied to the Earnings
// report's native path (Task 4 step 3, 2026-12-30). Before this fix, the
// same mixed-currency data requested without ?display_currency= rendered 200
// with netEarningsCents summing USD and EUR cents together and `currency`
// set to whichever row earningsCurrency saw first -- a confidently wrong
// total. Decision recorded in docs/derivations/money-and-currency.md ⑤
// Detail: refuse rather than convert (would invent a rate) or split into
// per-currency buckets (schema change, logged in future.md).
func TestEarnings_MixedCurrencyNativeIs503(t *testing.T) {
	handler, req := earningsTestFixture(t, mixedCurrencyEarningsTxs(), nil, "")
	handler.SetCurrencyConverter(&fakeCurrencyConverter{rate: 83.0})

	rec := httptest.NewRecorder()
	handler.GetEarningsReport(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for the native path on genuinely mixed currencies, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestEarnings_UnknownOnlyCurrencyNativeStill200 proves the native guard is
// keyed on len(known) > 1, not unknown > 0: one known currency plus
// unknown-currency rows must still render natively (the honest "" case),
// distinguishing it from the mixed-currency refusal above.
func TestEarnings_UnknownOnlyCurrencyNativeStill200(t *testing.T) {
	txs := []*entity.Transaction{
		earningsTx("known.myshopify.com", "Acme", "USD", 10000, 8000, entity.EarningsStatusAvailable, dayC1, dayA),
		earningsTx("unknown.myshopify.com", "Beta", "", 5000, 4000, entity.EarningsStatusAvailable, dayC1, dayA),
	}
	handler, req := earningsTestFixture(t, txs, nil, "")

	rec, _ := serveEarnings2(t, handler, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for one known currency plus unknowns, got %d: %s", rec.Code, rec.Body.String())
	}
}
