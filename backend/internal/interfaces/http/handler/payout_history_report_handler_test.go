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
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// payoutHistoryFixture wires a PayoutHistoryReportHandler with the shared mock repos
// and returns a ready-to-serve authenticated GET request.
func payoutHistoryFixture(t *testing.T, txs []*entity.Transaction, findErr error, query string) (*PayoutHistoryReportHandler, *http.Request) {
	t.Helper()
	pa := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	appID := uuid.New()
	app := &entity.App{ID: appID, PartnerAccountID: pa.ID, Name: "Test App"}
	h := NewPayoutHistoryReportHandler(
		&mockTxRepo{transactions: txs, findErr: findErr},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: pa},
	)
	url := "/api/v1/apps/" + appID.String() + "/reports/payout-history"
	if query != "" {
		url += "?" + query
	}
	req := httptest.NewRequest(http.MethodGet, url, nil)
	req = withURLParam(req, "appID", appID.String())
	user := &entity.User{ID: pa.UserID, Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))
	return h, req
}

func servePayoutHistory(t *testing.T, txs []*entity.Transaction, query string) (*httptest.ResponseRecorder, payoutHistoryReport) {
	t.Helper()
	h, req := payoutHistoryFixture(t, txs, nil, query)
	rec := httptest.NewRecorder()
	h.GetPayoutHistory(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var report payoutHistoryReport
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	return rec, report
}

// Three charge dates chosen to land in three distinct Shopify payout windows
// (service.PayoutCalculator, F150), each with a distinct, hand-verified estimated pay
// date — see internal/domain/service/payout_calculator_test.go for the underlying
// boundary proof. Ordered here so pay dates are strictly increasing:
//
//	phChargeApr30 (window C, April) -> pay 2026-05-22
//	phChargeJun1  (window A, June)  -> pay 2026-06-22
//	phChargeJun11 (window B, June)  -> pay 2026-07-07
var (
	phChargeApr30 = time.Date(2026, time.April, 30, 0, 0, 0, 0, time.UTC)
	phChargeJun1  = time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)
	phChargeJun11 = time.Date(2026, time.June, 11, 0, 0, 0, 0, time.UTC)

	phPayApr30 = "2026-05-22"
	phPayJun1  = "2026-06-22"
	phPayJun11 = "2026-07-07"

	phLabelApr30 = "2026-04-27 to 2026-04-30"
	phLabelJun1  = "2026-06-01 to 2026-06-10"
	phLabelJun11 = "2026-06-11 to 2026-06-26"

	phIngestJul = time.Date(2026, 7, 20, 0, 0, 0, 0, time.UTC) // sync/ingestion time (CreatedAt)
)

// phTx builds a PAID_OUT-shaped transaction (reuses the earnings builder), with a
// caller-supplied charge date (set as CreatedDate — the field the report groups by,
// NOT CreatedAt).
func phTx(net int64, status entity.EarningsStatus, charge time.Time) *entity.Transaction {
	tx := earningsTx("shop.myshopify.com", "Shop", "USD", net+100, net, status, charge, time.Time{})
	tx.CreatedDate = charge // the Shopify charge date the payout window grouping keys off
	return tx
}

// TestPayoutHistory_KPIsAndWindowGrouping verifies Total/Count/Avg and per-payout-window
// grouping with summed amounts + counts, and that the row's pay date is the window's
// EstimatedPayDate from the real Shopify payout calendar (service.PayoutCalculator).
func TestPayoutHistory_KPIsAndWindowGrouping(t *testing.T) {
	txs := []*entity.Transaction{
		phTx(2000, entity.EarningsStatusPaidOut, phChargeJun1),
		phTx(1120, entity.EarningsStatusPaidOut, time.Date(2026, time.June, 5, 0, 0, 0, 0, time.UTC)), // same window A as phChargeJun1
		phTx(2780, entity.EarningsStatusPaidOut, phChargeApr30),
		phTx(9999, entity.EarningsStatusPending, phChargeJun1), // not paid → excluded
	}
	_, report := servePayoutHistory(t, txs, "")

	if report.TotalPaidCents != 5900 { // 3120 (window A, June) + 2780 (window C, April)
		t.Errorf("totalPaidCents = %d, want 5900", report.TotalPaidCents)
	}
	if report.PayoutCount != 2 {
		t.Errorf("payoutCount = %d, want 2", report.PayoutCount)
	}
	if report.AvgPayoutCents != 2950 { // 5900 / 2
		t.Errorf("avgPayoutCents = %d, want 2950", report.AvgPayoutCents)
	}
	if len(report.Rows) != 2 {
		t.Fatalf("expected 2 rows, got %d: %+v", len(report.Rows), report.Rows)
	}
	winA := report.Rows[0] // most recent window first
	if winA.Period != phLabelJun1 || winA.AmountCents != 3120 || winA.ChargeCount != 2 {
		t.Errorf("row[0] = %+v, want {%s, 3120, 2}", winA, phLabelJun1)
	}
	if winA.AvailableDate != phPayJun1 {
		t.Errorf("row[0].availableDate = %q, want %q (window A's estimated pay date)", winA.AvailableDate, phPayJun1)
	}
}

// TestPayoutHistory_PeriodIsWindowLabelNotCalendarMonth pins that the period string is
// the payout window's "YYYY-MM-DD to YYYY-MM-DD" label, NOT a bare "YYYY-MM" calendar
// month (the F150 defect). Two charges in the same calendar month (June) but different
// payout windows (A: 1st-10th, B: 11th-26th) must NOT collapse into one "2026-06" row.
func TestPayoutHistory_PeriodIsWindowLabelNotCalendarMonth(t *testing.T) {
	txs := []*entity.Transaction{
		phTx(1000, entity.EarningsStatusPaidOut, phChargeJun1),  // window A
		phTx(2000, entity.EarningsStatusPaidOut, phChargeJun11), // window B — same month, different window
	}
	_, report := servePayoutHistory(t, txs, "")
	if len(report.Rows) != 2 {
		t.Fatalf("expected 2 separate windows (same calendar month, different payout windows), got %d: %+v", len(report.Rows), report.Rows)
	}
	var periods []string
	for _, r := range report.Rows {
		periods = append(periods, r.Period)
		if strings.Contains(r.Period, " to ") == false {
			t.Errorf("period %q does not look like a window label (%q)", r.Period, r.Period)
		}
		if r.Period == "2026-06" {
			t.Errorf("period regressed to a bare calendar-month string %q", r.Period)
		}
	}
	if periods[0] == periods[1] {
		t.Errorf("windows A and B collapsed into one period %q", periods[0])
	}
}

// TestPayoutHistory_UsesRealPayoutCalculator is the cross-package pin: it computes the
// expected window directly via service.PayoutCalculator and asserts the handler's
// output matches it exactly. Reverting buildPayoutHistoryReport to calendar-month
// bucketing (the old `periodLayout = "2006-01"`) would produce "2026-04" instead of the
// window label, and a pay date of EarningsCalculator's 7-day guess instead of the real
// Shopify calendar's 2026-05-22 — both would fail this test.
func TestPayoutHistory_UsesRealPayoutCalculator(t *testing.T) {
	calc := service.NewPayoutCalculator()
	want := calc.WindowFor(phChargeApr30)

	tx := phTx(5000, entity.EarningsStatusPaidOut, phChargeApr30)
	_, report := servePayoutHistory(t, []*entity.Transaction{tx}, "")

	if len(report.Rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(report.Rows))
	}
	row := report.Rows[0]
	if row.Period != want.Label() {
		t.Errorf("period = %q, want calculator's label %q", row.Period, want.Label())
	}
	if row.AvailableDate != want.EstimatedPayDate.Format(dateLayout) {
		t.Errorf("availableDate = %q, want calculator's estimated pay date %q", row.AvailableDate, want.EstimatedPayDate.Format(dateLayout))
	}
}

// TestPayoutHistory_GroupsByChargeDateNotIngestion pins that windows key off the
// Shopify charge date (CreatedDate), NOT the row-ingestion time (CreatedAt). A charge
// billed in April but synced (CreatedAt) in July must land in April's window —
// reverting the grouping to CreatedAt would fail this.
func TestPayoutHistory_GroupsByChargeDateNotIngestion(t *testing.T) {
	tx := earningsTx("shop.myshopify.com", "Shop", "USD", 5100, 5000, entity.EarningsStatusPaidOut, phIngestJul, time.Time{})
	tx.CreatedDate = phChargeApr30 // real Shopify charge date (April); CreatedAt above is the July sync time
	_, report := servePayoutHistory(t, []*entity.Transaction{tx}, "")
	if len(report.Rows) != 1 || report.Rows[0].Period != phLabelApr30 {
		t.Fatalf("expected the charge in its CreatedDate window %s (not a window derived from the CreatedAt sync month), got %+v", phLabelApr30, report.Rows)
	}
}

// TestPayoutHistory_ChargeDateFallsBackToTransactionDate pins the TransactionDate
// fallback when CreatedDate is unset.
func TestPayoutHistory_ChargeDateFallsBackToTransactionDate(t *testing.T) {
	tx := earningsTx("shop.myshopify.com", "Shop", "USD", 5100, 5000, entity.EarningsStatusPaidOut, phIngestJul, time.Time{})
	// CreatedDate zero; TransactionDate set to the April charge date → window comes
	// from TransactionDate.
	tx.TransactionDate = phChargeApr30
	_, report := servePayoutHistory(t, []*entity.Transaction{tx}, "")
	if len(report.Rows) != 1 || report.Rows[0].Period != phLabelApr30 {
		t.Fatalf("expected fallback to TransactionDate window %s, got %+v", phLabelApr30, report.Rows)
	}
}

// TestPayoutHistory_SortWindowStartDescending verifies rows are ordered most-recent
// window-start first.
func TestPayoutHistory_SortWindowStartDescending(t *testing.T) {
	txs := []*entity.Transaction{
		phTx(100, entity.EarningsStatusPaidOut, phChargeApr30),
		phTx(200, entity.EarningsStatusPaidOut, phChargeJun11),
		phTx(300, entity.EarningsStatusPaidOut, phChargeJun1),
	}
	_, report := servePayoutHistory(t, txs, "")
	wantOrder := []string{phLabelJun11, phLabelJun1, phLabelApr30}
	if len(report.Rows) != len(wantOrder) {
		t.Fatalf("expected %d rows, got %d", len(wantOrder), len(report.Rows))
	}
	for i, want := range wantOrder {
		if report.Rows[i].Period != want {
			t.Errorf("row[%d].period = %q, want %q (desc by window start)", i, report.Rows[i].Period, want)
		}
	}
}

// TestPayoutHistory_OnlyPaidOutCounted verifies PENDING/AVAILABLE are excluded from
// KPIs and rows (they belong to Payout Schedule).
func TestPayoutHistory_OnlyPaidOutCounted(t *testing.T) {
	txs := []*entity.Transaction{
		phTx(2000, entity.EarningsStatusPaidOut, phChargeJun1),
		phTx(9999, entity.EarningsStatusPending, phChargeJun1),
		phTx(8888, entity.EarningsStatusAvailable, phChargeApr30),
	}
	_, report := servePayoutHistory(t, txs, "")
	if report.TotalPaidCents != 2000 || report.PayoutCount != 1 || len(report.Rows) != 1 {
		t.Errorf("expected only the paid-out tx counted (2000/1/1 row), got %+v", report)
	}
}

// TestPayoutHistory_NoChargeDateStillEstimatesAPayDate verifies a paid tx with no
// charge date at all (CreatedDate and TransactionDate both zero) still gets a concrete
// (if nonsensical) window rather than an empty pay date — the anomaly is surfaced via
// logging (buildPayoutHistoryReport's noChargeDate counter), not by dropping the money
// or leaving the date blank.
func TestPayoutHistory_NoChargeDateStillEstimatesAPayDate(t *testing.T) {
	tx := earningsTx("shop.myshopify.com", "Shop", "USD", 2100, 2000, entity.EarningsStatusPaidOut, phIngestJul, time.Time{})
	// CreatedDate and TransactionDate both left zero.
	_, report := servePayoutHistory(t, []*entity.Transaction{tx}, "")
	if len(report.Rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(report.Rows))
	}
	if report.Rows[0].AvailableDate == "" {
		t.Errorf("availableDate = \"\", want a concrete estimate even for the zero-value window")
	}
	if report.TotalPaidCents != 2000 { // money still counted
		t.Errorf("totalPaidCents = %d, want 2000 (money not dropped)", report.TotalPaidCents)
	}
}

// TestPayoutHistory_AvgPayoutFloored verifies Avg = Total ÷ count using integer floor.
func TestPayoutHistory_AvgPayoutFloored(t *testing.T) {
	txs := []*entity.Transaction{
		phTx(1000, entity.EarningsStatusPaidOut, phChargeJun1),
		phTx(1000, entity.EarningsStatusPaidOut, phChargeApr30),
		phTx(1001, entity.EarningsStatusPaidOut, phChargeJun11),
	}
	_, report := servePayoutHistory(t, txs, "")
	// Total 3001 / 3 windows = 1000.33 → floored to 1000.
	if report.AvgPayoutCents != 1000 {
		t.Errorf("avgPayoutCents = %d, want 1000 (floored)", report.AvgPayoutCents)
	}
}

// TestPayoutHistory_AvgPayoutFloorsNotRounds pins that Avg FLOORS rather than rounding:
// 2001 ÷ 2 = 1000.5 floors to 1000 but rounds to 1001 — catches a round mutation.
func TestPayoutHistory_AvgPayoutFloorsNotRounds(t *testing.T) {
	txs := []*entity.Transaction{
		phTx(1000, entity.EarningsStatusPaidOut, phChargeJun1),
		phTx(1001, entity.EarningsStatusPaidOut, phChargeApr30),
	}
	_, report := servePayoutHistory(t, txs, "")
	// Total 2001 / 2 windows = 1000.5 → floor 1000 (round would give 1001).
	if report.AvgPayoutCents != 1000 {
		t.Errorf("avgPayoutCents = %d, want 1000 (floored, not rounded to 1001)", report.AvgPayoutCents)
	}
}

// TestPayoutHistory_CurrencyDefaultAndFirstNonEmpty covers the currency fallbacks.
func TestPayoutHistory_CurrencyDefaultAndFirstNonEmpty(t *testing.T) {
	noCur := earningsTx("a.myshopify.com", "Acme", "", 100, 90, entity.EarningsStatusPaidOut, phChargeJun1, time.Time{})
	noCur.CreatedDate = phChargeJun1
	_, report := servePayoutHistory(t, []*entity.Transaction{noCur}, "")
	// An unknown currency is now "" rather than USD — USD is a real currency, so using it as the "we do not know" marker made the two indistinguishable (same sentinel defect as parseAmounts, 2026-12-25).
	if report.Currency != "" {
		t.Errorf("currency = %q, want \"\" when the data does not say", report.Currency)
	}

	eur := earningsTx("b.myshopify.com", "Beta", "EUR", 200, 180, entity.EarningsStatusPaidOut, phChargeApr30, time.Time{})
	eur.CreatedDate = phChargeApr30
	_, report2 := servePayoutHistory(t, []*entity.Transaction{noCur, eur}, "")
	if report2.Currency != "EUR" {
		t.Errorf("currency = %s, want EUR", report2.Currency)
	}
}

// TestPayoutHistory_EmptyCase verifies zero KPIs and a []-serialized rows slice.
func TestPayoutHistory_EmptyCase(t *testing.T) {
	rec, report := servePayoutHistory(t, []*entity.Transaction{}, "")
	if report.TotalPaidCents != 0 || report.PayoutCount != 0 || report.AvgPayoutCents != 0 {
		t.Errorf("expected zero KPIs, got %+v", report)
	}
	if !strings.Contains(rec.Body.String(), `"rows":[]`) {
		t.Errorf("expected rows serialized as [], body: %s", rec.Body.String())
	}
}

// TestPayoutHistory_NoPaidOutYieldsEmpty verifies an all-upcoming set produces an empty
// history with a zero (not divide-by-zero) average.
func TestPayoutHistory_NoPaidOutYieldsEmpty(t *testing.T) {
	txs := []*entity.Transaction{
		phTx(2000, entity.EarningsStatusPending, phChargeJun1),
		phTx(1000, entity.EarningsStatusAvailable, phChargeApr30),
	}
	_, report := servePayoutHistory(t, txs, "")
	if report.TotalPaidCents != 0 || report.PayoutCount != 0 || report.AvgPayoutCents != 0 || len(report.Rows) != 0 {
		t.Errorf("expected empty history for no-paid-out, got %+v", report)
	}
}

// TestPayoutHistory_RepoErrorReturns503 verifies transaction-repo failures surface as 503.
func TestPayoutHistory_RepoErrorReturns503(t *testing.T) {
	h, req := payoutHistoryFixture(t, nil, errors.New("db down"), "")
	rec := httptest.NewRecorder()
	h.GetPayoutHistory(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503, got %d", rec.Code)
	}
}

// TestPayoutHistory_Unauthenticated verifies a missing user yields 401.
func TestPayoutHistory_Unauthenticated(t *testing.T) {
	h, req := payoutHistoryFixture(t, nil, nil, "")
	req = httptest.NewRequest(http.MethodGet, req.URL.String(), nil)
	req = withURLParam(req, "appID", uuid.New().String())
	rec := httptest.NewRecorder()
	h.GetPayoutHistory(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}
}

// TestPayoutHistory_CSVFormat verifies the CSV header, one row per window, and desc sort.
func TestPayoutHistory_CSVFormat(t *testing.T) {
	txs := []*entity.Transaction{
		phTx(2780, entity.EarningsStatusPaidOut, phChargeApr30),
		phTx(3120, entity.EarningsStatusPaidOut, phChargeJun1),
	}
	h, req := payoutHistoryFixture(t, txs, nil, "format=csv")
	rec := httptest.NewRecorder()
	h.GetPayoutHistory(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/csv" {
		t.Errorf("Content-Type = %q, want text/csv", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "payout-history.csv") {
		t.Errorf("Content-Disposition = %q, want payout-history.csv", cd)
	}
	records, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("expected header + 2 rows, got %d: %v", len(records), records)
	}
	wantHeader := []string{"period", "amountCents", "chargeCount", "availableDate"}
	for i, want := range wantHeader {
		if records[0][i] != want {
			t.Errorf("header[%d] = %q, want %q", i, records[0][i], want)
		}
	}
	// Sorted window-start descending: June window before April window.
	if records[1][0] != phLabelJun1 || records[2][0] != phLabelApr30 {
		t.Errorf("rows = %q, %q; want %q then %q (desc)", records[1][0], records[2][0], phLabelJun1, phLabelApr30)
	}
}

// TestPayoutHistory_Paging verifies the per-window rows are paged server-side: no
// paging returns every window with rowsTotal = full count; a limit/offset window
// returns just that slice (descending window-start order preserved); KPIs ignore
// paging; and an offset past the end yields an empty window with total unchanged.
func TestPayoutHistory_Paging(t *testing.T) {
	// 6 distinct charge months (each its own window A, 1st-10th) → 6 distinct rows,
	// sorted window-start descending.
	const n = 6
	txs := make([]*entity.Transaction, 0, n)
	for i := 0; i < n; i++ {
		charge := time.Date(2026, time.Month(1+i), 5, 0, 0, 0, 0, time.UTC)
		txs = append(txs, phTx(int64(1000+i), entity.EarningsStatusPaidOut, charge))
	}

	// No paging → all rows, rowsTotal = full count.
	_, all := servePayoutHistory(t, txs, "")
	if len(all.Rows) != n || all.RowsTotal != n {
		t.Fatalf("no-paging: got %d rows / total %d, want %d / %d", len(all.Rows), all.RowsTotal, n, n)
	}
	wantTotalPaid := all.TotalPaidCents
	wantSecondPeriod := all.Rows[1].Period

	// limit=2&offset=1 → the [1,3) window (descending window-start), total still n.
	_, page := servePayoutHistory(t, txs, "limit=2&offset=1")
	if page.RowsTotal != n {
		t.Errorf("paged rowsTotal = %d, want %d (full count)", page.RowsTotal, n)
	}
	if len(page.Rows) != 2 {
		t.Fatalf("paged rows = %d, want 2", len(page.Rows))
	}
	if page.Rows[0].Period != wantSecondPeriod {
		t.Errorf("paged rows[0].period = %q, want %q", page.Rows[0].Period, wantSecondPeriod)
	}
	// KPIs must reflect the FULL set regardless of paging.
	if page.TotalPaidCents != wantTotalPaid {
		t.Errorf("paged totalPaidCents = %d, want %d (KPIs must ignore paging)", page.TotalPaidCents, wantTotalPaid)
	}

	// offset past the end → empty (non-nil) window, total unchanged.
	_, beyond := servePayoutHistory(t, txs, "limit=2&offset=99")
	if len(beyond.Rows) != 0 || beyond.RowsTotal != n {
		t.Errorf("beyond-end: got %d rows / total %d, want 0 / %d", len(beyond.Rows), beyond.RowsTotal, n)
	}
}
