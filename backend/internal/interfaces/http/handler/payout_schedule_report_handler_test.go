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

// payoutScheduleFixture wires a PayoutScheduleReportHandler with the shared mock repos
// and returns a ready-to-serve authenticated GET request.
func payoutScheduleFixture(t *testing.T, txs []*entity.Transaction, findErr error, query string) (*PayoutScheduleReportHandler, *http.Request) {
	t.Helper()
	pa := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	appID := uuid.New()
	app := &entity.App{ID: appID, PartnerAccountID: pa.ID, Name: "Test App"}
	h := NewPayoutScheduleReportHandler(
		&mockTxRepo{transactions: txs, findErr: findErr},
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: pa},
	)
	url := "/api/v1/apps/" + appID.String() + "/reports/payout-schedule"
	if query != "" {
		url += "?" + query
	}
	req := httptest.NewRequest(http.MethodGet, url, nil)
	req = withURLParam(req, "appID", appID.String())
	user := &entity.User{ID: pa.UserID, Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))
	return h, req
}

func servePayoutSchedule(t *testing.T, txs []*entity.Transaction, query string) (*httptest.ResponseRecorder, payoutScheduleReport) {
	t.Helper()
	h, req := payoutScheduleFixture(t, txs, nil, query)
	rec := httptest.NewRecorder()
	h.GetPayoutSchedule(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var report payoutScheduleReport
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	return rec, report
}

// Three charge dates chosen to land in three distinct Shopify payout windows
// (service.PayoutCalculator, F150, corrected 2027-01-02), each with a distinct,
// hand-verified pay date — see internal/domain/service/payout_calculator_test.go for
// the underlying boundary proof. Ordered here so pay dates are strictly increasing:
//
//	psChargeApr30 (window B, April) -> pay 2026-05-01
//	psChargeJun1  (window A, June)  -> pay 2026-06-16
//	psChargeJun20 (window B, June)  -> pay 2026-07-01
var (
	psChargeApr30 = time.Date(2026, time.April, 30, 0, 0, 0, 0, time.UTC)
	psChargeJun1  = time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)
	psChargeJun20 = time.Date(2026, time.June, 20, 0, 0, 0, 0, time.UTC)

	psPayApr30 = "2026-05-01"
	psPayJun1  = "2026-06-16"
	psPayJun20 = "2026-07-01"
)

// psTx builds a transaction carrying the fields the payout schedule reads: net amount,
// EarningsStatus, and the Shopify charge date (CreatedDate) the payout window grouping
// keys off. The "available" field from EarningsCalculator is deliberately left zero —
// this report no longer reads it (F150); see buildPayoutScheduleReport.
func psTx(net int64, status entity.EarningsStatus, charge time.Time) *entity.Transaction {
	tx := earningsTx("shop.myshopify.com", "Shop", "USD", net+100, net, status, charge, time.Time{})
	tx.CreatedDate = charge
	return tx
}

// psTxNoChargeDate builds a transaction with no charge date at all (CreatedDate and
// TransactionDate both zero) — the "unscheduled" case.
func psTxNoChargeDate(net int64, status entity.EarningsStatus) *entity.Transaction {
	return earningsTx("shop.myshopify.com", "Shop", "USD", net+100, net, status, time.Time{}, time.Time{})
}

// TestPayoutSchedule_KPIsAndGrouping verifies the AVAILABLE/PENDING KPIs, per-(pay
// date, status) grouping with summed amounts + counts, PAID_OUT exclusion, and
// NextPayoutDate — grouped by the charge's Shopify payout window pay date, not a bare
// charge date or the old ~7-day earnings-delay guess.
func TestPayoutSchedule_KPIsAndGrouping(t *testing.T) {
	txs := []*entity.Transaction{
		psTx(2000, entity.EarningsStatusAvailable, psChargeApr30),
		psTx(980, entity.EarningsStatusAvailable, psChargeApr30), // same window+status → one row
		psTx(1240, entity.EarningsStatusPending, psChargeJun1),
		psTx(610, entity.EarningsStatusPending, psChargeJun20),
		psTx(5000, entity.EarningsStatusPaidOut, psChargeApr30), // excluded (Payout History)
	}
	_, report := servePayoutSchedule(t, txs, "")

	if report.UpcomingPayoutCents != 2980 { // 2000 + 980 available
		t.Errorf("upcomingPayoutCents = %d, want 2980", report.UpcomingPayoutCents)
	}
	if report.PendingCents != 1850 { // 1240 + 610 pending
		t.Errorf("pendingCents = %d, want 1850", report.PendingCents)
	}
	if report.NextPayoutDate != psPayApr30 {
		t.Errorf("nextPayoutDate = %q, want %q", report.NextPayoutDate, psPayApr30)
	}
	if len(report.Rows) != 3 { // paid-out excluded; two available collapse to one row
		t.Fatalf("expected 3 rows, got %d: %+v", len(report.Rows), report.Rows)
	}
	first := report.Rows[0]
	if first.AvailableDate != psPayApr30 || first.AmountCents != 2980 || first.ChargeCount != 2 || first.Status != "Available" {
		t.Errorf("row[0] = %+v, want {%s, 2980, 2, Available}", first, psPayApr30)
	}
	// Rows are ordered by pay date ascending across the whole timeline.
	wantDates := []string{psPayApr30, psPayJun1, psPayJun20}
	for i, want := range wantDates {
		if report.Rows[i].AvailableDate != want {
			t.Errorf("row[%d].availableDate = %q, want %q (ascending order)", i, report.Rows[i].AvailableDate, want)
		}
	}
}

// TestPayoutSchedule_SameCalendarMonthDifferentWindowsDoNotCollapse pins the F150 fix
// directly: two charges in the same calendar month (June) but different Shopify payout
// windows (A: 1st-15th pays 2026-06-16; B: 16th-end pays 2026-07-01) must produce two
// separate rows with two different pay dates, not a single June bucket.
func TestPayoutSchedule_SameCalendarMonthDifferentWindowsDoNotCollapse(t *testing.T) {
	txs := []*entity.Transaction{
		psTx(1000, entity.EarningsStatusAvailable, psChargeJun1),  // window A
		psTx(2000, entity.EarningsStatusAvailable, psChargeJun20), // window B
	}
	_, report := servePayoutSchedule(t, txs, "")
	if len(report.Rows) != 2 {
		t.Fatalf("expected 2 rows (different payout windows), got %d: %+v", len(report.Rows), report.Rows)
	}
	if report.Rows[0].AvailableDate == report.Rows[1].AvailableDate {
		t.Errorf("windows A and B collapsed onto the same pay date %q", report.Rows[0].AvailableDate)
	}
	if report.Rows[0].AvailableDate != psPayJun1 || report.Rows[1].AvailableDate != psPayJun20 {
		t.Errorf("dates = %q, %q; want %q, %q", report.Rows[0].AvailableDate, report.Rows[1].AvailableDate, psPayJun1, psPayJun20)
	}
}

// TestPayoutSchedule_UsesRealPayoutCalculator is the cross-package pin: it computes the
// expected pay date directly via service.PayoutCalculator and asserts the handler's
// output matches it exactly. Reverting buildPayoutScheduleReport to read
// tx.AvailableDate (EarningsCalculator's ~7-day guess) instead of the calculator would
// fail this, because that guess (charge date + 7 days) differs from Shopify's real
// payout-window pay date for this charge.
func TestPayoutSchedule_UsesRealPayoutCalculator(t *testing.T) {
	calc := service.NewPayoutCalculator()
	want := calc.WindowFor(psChargeJun20).PayDate.Format(dateLayout)

	tx := psTx(4000, entity.EarningsStatusAvailable, psChargeJun20)
	_, report := servePayoutSchedule(t, []*entity.Transaction{tx}, "")

	if len(report.Rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(report.Rows))
	}
	if report.Rows[0].AvailableDate != want {
		t.Errorf("availableDate = %q, want calculator's estimated pay date %q", report.Rows[0].AvailableDate, want)
	}
	// Sanity: the old ~7-day guess from EarningsCalculator would have been
	// 2026-06-27 (psChargeJun20 + 7 days), nowhere near the real window B pay date.
	naiveOldGuess := psChargeJun20.AddDate(0, 0, service.DefaultEarningsDelayDays).Format(dateLayout)
	if report.Rows[0].AvailableDate == naiveOldGuess {
		t.Errorf("availableDate matches the old ~7-day earnings-delay guess %q instead of the real payout calendar", naiveOldGuess)
	}
}

// TestPayoutSchedule_AllUnscheduledNextPayoutEmpty verifies that when no charge has a
// usable charge date, the rows still surface (reconciled) but NextPayoutDate is "".
func TestPayoutSchedule_AllUnscheduledNextPayoutEmpty(t *testing.T) {
	txs := []*entity.Transaction{
		psTxNoChargeDate(700, entity.EarningsStatusAvailable),
		psTxNoChargeDate(500, entity.EarningsStatusPending),
	}
	_, report := servePayoutSchedule(t, txs, "")
	if report.NextPayoutDate != "" {
		t.Errorf("nextPayoutDate = %q, want \"\" (all rows unscheduled)", report.NextPayoutDate)
	}
	if len(report.Rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(report.Rows))
	}
	if report.UpcomingPayoutCents != 700 || report.PendingCents != 500 {
		t.Errorf("KPIs = %d / %d, want 700 / 500 (unscheduled still counted)", report.UpcomingPayoutCents, report.PendingCents)
	}
}

// TestPayoutSchedule_Reconciles verifies upcoming + pending equals the sum of all row
// amounts (no phantom row outside a KPI, no KPI money missing from the rows).
func TestPayoutSchedule_Reconciles(t *testing.T) {
	txs := []*entity.Transaction{
		psTx(2000, entity.EarningsStatusAvailable, psChargeApr30),
		psTx(1240, entity.EarningsStatusPending, psChargeJun1),
		psTx(610, entity.EarningsStatusPending, psChargeJun20),
		psTx(5000, entity.EarningsStatusPaidOut, psChargeApr30),
	}
	_, report := servePayoutSchedule(t, txs, "")
	var rowSum int64
	for _, r := range report.Rows {
		rowSum += r.AmountCents
	}
	if rowSum != report.UpcomingPayoutCents+report.PendingCents {
		t.Errorf("row sum %d != upcoming(%d)+pending(%d)", rowSum, report.UpcomingPayoutCents, report.PendingCents)
	}
}

// TestPayoutSchedule_UnknownStatusExcludedAndReconciles verifies an unrecognized status
// is dropped from KPIs and rows, keeping reconciliation intact.
func TestPayoutSchedule_UnknownStatusExcludedAndReconciles(t *testing.T) {
	txs := []*entity.Transaction{
		psTx(2000, entity.EarningsStatusAvailable, psChargeApr30),
		psTx(1240, entity.EarningsStatusPending, psChargeJun1),
		psTx(9999, entity.EarningsStatus("DISPUTED"), psChargeJun20),
		psTx(8888, entity.EarningsStatus(""), psChargeJun20),
	}
	_, report := servePayoutSchedule(t, txs, "")
	if report.UpcomingPayoutCents != 2000 || report.PendingCents != 1240 {
		t.Errorf("KPIs = upcoming %d / pending %d, want 2000 / 1240 (unknown excluded)", report.UpcomingPayoutCents, report.PendingCents)
	}
	if len(report.Rows) != 2 {
		t.Fatalf("expected 2 rows (unknown excluded), got %d", len(report.Rows))
	}
	var rowSum int64
	for _, r := range report.Rows {
		rowSum += r.AmountCents
	}
	if rowSum != report.UpcomingPayoutCents+report.PendingCents {
		t.Errorf("reconciliation broken: row sum %d != %d", rowSum, report.UpcomingPayoutCents+report.PendingCents)
	}
}

// TestPayoutSchedule_SortAvailableBeforePendingSameDate verifies rows sharing a pay
// date are ordered Available (sooner-paying) before Pending.
func TestPayoutSchedule_SortAvailableBeforePendingSameDate(t *testing.T) {
	txs := []*entity.Transaction{
		psTx(500, entity.EarningsStatusPending, psChargeApr30),
		psTx(1000, entity.EarningsStatusAvailable, psChargeApr30),
	}
	_, report := servePayoutSchedule(t, txs, "")
	if len(report.Rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(report.Rows))
	}
	if report.Rows[0].Status != "Available" || report.Rows[1].Status != "Pending" {
		t.Errorf("same-date order = [%s, %s], want [Available, Pending]", report.Rows[0].Status, report.Rows[1].Status)
	}
	if report.Rows[0].AvailableDate != psPayApr30 || report.Rows[1].AvailableDate != psPayApr30 {
		t.Errorf("both rows should be %s, got %q / %q", psPayApr30, report.Rows[0].AvailableDate, report.Rows[1].AvailableDate)
	}
}

// TestPayoutSchedule_UnscheduledRowSinksLast verifies a row with no usable charge date
// serializes "" and sorts to the bottom, and that NextPayoutDate ignores it.
func TestPayoutSchedule_UnscheduledRowSinksLast(t *testing.T) {
	txs := []*entity.Transaction{
		psTxNoChargeDate(700, entity.EarningsStatusAvailable), // no charge date
		psTx(500, entity.EarningsStatusPending, psChargeApr30),
	}
	_, report := servePayoutSchedule(t, txs, "")
	if len(report.Rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(report.Rows))
	}
	last := report.Rows[len(report.Rows)-1]
	if last.AvailableDate != "" {
		t.Errorf("unscheduled row should sink last with empty date, got %q", last.AvailableDate)
	}
	if report.NextPayoutDate != psPayApr30 {
		t.Errorf("nextPayoutDate = %q, want %q (unscheduled row ignored)", report.NextPayoutDate, psPayApr30)
	}
}

// TestPayoutSchedule_CurrencyDefaultAndFirstNonEmpty covers the currency fallbacks.
func TestPayoutSchedule_CurrencyDefaultAndFirstNonEmpty(t *testing.T) {
	// Default "" when none carry a currency.
	noCur := earningsTx("a.myshopify.com", "Acme", "", 100, 90, entity.EarningsStatusPending, psChargeApr30, time.Time{})
	noCur.CreatedDate = psChargeApr30
	_, report := servePayoutSchedule(t, []*entity.Transaction{noCur}, "")
	// An unknown currency is now "" rather than USD — USD is a real currency, so using it as the "we do not know" marker made the two indistinguishable (same sentinel defect as parseAmounts, 2026-12-25).
	if report.Currency != "" {
		t.Errorf("currency = %q, want \"\" when the data does not say", report.Currency)
	}

	// First non-empty wins.
	eur := earningsTx("b.myshopify.com", "Beta", "EUR", 200, 180, entity.EarningsStatusAvailable, psChargeApr30, time.Time{})
	eur.CreatedDate = psChargeApr30
	_, report2 := servePayoutSchedule(t, []*entity.Transaction{noCur, eur}, "")
	if report2.Currency != "EUR" {
		t.Errorf("currency = %s, want EUR", report2.Currency)
	}
}

// TestPayoutSchedule_EmptyCase verifies zero KPIs, empty NextPayoutDate and a
// []-serialized rows slice.
func TestPayoutSchedule_EmptyCase(t *testing.T) {
	rec, report := servePayoutSchedule(t, []*entity.Transaction{}, "")
	if report.UpcomingPayoutCents != 0 || report.PendingCents != 0 || report.NextPayoutDate != "" {
		t.Errorf("expected zero KPIs and empty nextPayoutDate, got %+v", report)
	}
	if !strings.Contains(rec.Body.String(), `"rows":[]`) {
		t.Errorf("expected rows serialized as [], body: %s", rec.Body.String())
	}
}

// TestPayoutSchedule_OnlyPaidOutYieldsEmpty verifies that when every charge is already
// paid out, the schedule is empty (all belong to Payout History).
func TestPayoutSchedule_OnlyPaidOutYieldsEmpty(t *testing.T) {
	txs := []*entity.Transaction{
		psTx(2000, entity.EarningsStatusPaidOut, psChargeApr30),
		psTx(1000, entity.EarningsStatusPaidOut, psChargeJun1),
	}
	_, report := servePayoutSchedule(t, txs, "")
	if report.UpcomingPayoutCents != 0 || report.PendingCents != 0 || len(report.Rows) != 0 {
		t.Errorf("expected empty schedule for all-paid-out, got %+v", report)
	}
}

// TestPayoutSchedule_RepoErrorReturns503 verifies transaction-repo failures surface as 503.
func TestPayoutSchedule_RepoErrorReturns503(t *testing.T) {
	h, req := payoutScheduleFixture(t, nil, errors.New("db down"), "")
	rec := httptest.NewRecorder()
	h.GetPayoutSchedule(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503, got %d", rec.Code)
	}
}

// TestPayoutSchedule_Unauthenticated verifies a missing user yields 401.
func TestPayoutSchedule_Unauthenticated(t *testing.T) {
	h, req := payoutScheduleFixture(t, nil, nil, "")
	req = httptest.NewRequest(http.MethodGet, req.URL.String(), nil)
	req = withURLParam(req, "appID", uuid.New().String())
	rec := httptest.NewRecorder()
	h.GetPayoutSchedule(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}
}

// TestPayoutSchedule_CSVFormat verifies the CSV header, one row per group, and asc sort.
func TestPayoutSchedule_CSVFormat(t *testing.T) {
	txs := []*entity.Transaction{
		psTx(1240, entity.EarningsStatusPending, psChargeJun1),
		psTx(2000, entity.EarningsStatusAvailable, psChargeApr30),
	}
	h, req := payoutScheduleFixture(t, txs, nil, "format=csv")
	rec := httptest.NewRecorder()
	h.GetPayoutSchedule(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/csv" {
		t.Errorf("Content-Type = %q, want text/csv", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "payout-schedule.csv") {
		t.Errorf("Content-Disposition = %q, want payout-schedule.csv", cd)
	}
	records, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("expected header + 2 rows, got %d: %v", len(records), records)
	}
	wantHeader := []string{"availableDate", "amountCents", "chargeCount", "status"}
	for i, want := range wantHeader {
		if records[0][i] != want {
			t.Errorf("header[%d] = %q, want %q", i, records[0][i], want)
		}
	}
	// Sorted ascending by pay date: April window (Available) before June window (Pending).
	if records[1][0] != psPayApr30 || records[1][3] != "Available" {
		t.Errorf("row[1] = %v, want %s/Available first", records[1], psPayApr30)
	}
}

// TestPayoutSchedule_Paging verifies the timeline rows are paged server-side: no
// paging returns every row with rowsTotal = full count; a limit/offset window returns
// just that slice (ascending-date order preserved); KPIs ignore paging; and an offset
// past the end yields an empty window with total unchanged.
func TestPayoutSchedule_Paging(t *testing.T) {
	// 6 distinct charge days, each in its own window A (1st-15th) of a distinct month
	// → 6 distinct pay dates, sorted ascending.
	const n = 6
	txs := make([]*entity.Transaction, 0, n)
	for i := 0; i < n; i++ {
		charge := time.Date(2026, time.Month(1+i), 5, 0, 0, 0, 0, time.UTC)
		txs = append(txs, psTx(int64(1000+i), entity.EarningsStatusAvailable, charge))
	}

	// No paging → all rows, rowsTotal = full count.
	_, all := servePayoutSchedule(t, txs, "")
	if len(all.Rows) != n || all.RowsTotal != n {
		t.Fatalf("no-paging: got %d rows / total %d, want %d / %d", len(all.Rows), all.RowsTotal, n, n)
	}
	wantUpcoming := all.UpcomingPayoutCents
	wantSecondDate := all.Rows[1].AvailableDate

	// limit=2&offset=1 → the [1,3) window (ascending by pay date), total still n.
	_, page := servePayoutSchedule(t, txs, "limit=2&offset=1")
	if page.RowsTotal != n {
		t.Errorf("paged rowsTotal = %d, want %d (full count)", page.RowsTotal, n)
	}
	if len(page.Rows) != 2 {
		t.Fatalf("paged rows = %d, want 2", len(page.Rows))
	}
	if page.Rows[0].AvailableDate != wantSecondDate {
		t.Errorf("paged rows[0].availableDate = %q, want %q", page.Rows[0].AvailableDate, wantSecondDate)
	}
	// KPIs must reflect the FULL set regardless of paging.
	if page.UpcomingPayoutCents != wantUpcoming {
		t.Errorf("paged upcomingPayoutCents = %d, want %d (KPIs must ignore paging)", page.UpcomingPayoutCents, wantUpcoming)
	}

	// offset past the end → empty (non-nil) window, total unchanged.
	_, beyond := servePayoutSchedule(t, txs, "limit=2&offset=99")
	if len(beyond.Rows) != 0 || beyond.RowsTotal != n {
		t.Errorf("beyond-end: got %d rows / total %d, want 0 / %d", len(beyond.Rows), beyond.RowsTotal, n)
	}
}
