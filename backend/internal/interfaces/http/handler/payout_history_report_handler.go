package handler

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

// PayoutHistoryReportHandler serves the "Payout History" report (REPORTS.md —
// Archetype D, Schedule/Timeline): the historical record of PAID_OUT earnings,
// aggregated by the Shopify payout WINDOW the charge falls into (service.PayoutCalculator
// — see F150), keyed by the charge date (NOT the row-ingestion time). It is the
// completed-payout counterpart to Payout Schedule (which shows only the not-yet-paid
// PENDING/AVAILABLE earnings). Amounts are net (what the developer received). Mirrors
// the EarningsReportHandler structure (transactions + stored EarningsStatus, no
// snapshot).
//
// NOTE (F150 scope): this fixes the report's BUCKETING — which payout period a charge
// lands in, and when that period's money is estimated to move — not its population.
// This report still filters on entity.EarningsStatusPaidOut, which nothing in this
// codebase ever writes (F31, untouched here): EarningsCalculator only ever produces
// Pending or Available. So this report is correctly bucketed and still empty in
// practice until F31 is fixed.
type PayoutHistoryReportHandler struct {
	txRepo      repository.TransactionRepository
	appRepo     repository.AppRepository
	partnerRepo repository.PartnerAccountRepository
}

// NewPayoutHistoryReportHandler constructs a PayoutHistoryReportHandler.
func NewPayoutHistoryReportHandler(
	txRepo repository.TransactionRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
) *PayoutHistoryReportHandler {
	return &PayoutHistoryReportHandler{
		txRepo:      txRepo,
		appRepo:     appRepo,
		partnerRepo: partnerRepo,
	}
}

// payoutHistoryRow is one historical Shopify payout window (service.PayoutWindow).
type payoutHistoryRow struct {
	// Period is the payout window's Label(), "YYYY-MM-DD to YYYY-MM-DD" — NOT a bare
	// "YYYY-MM" month, because a payout window does not align with a calendar month
	// (F150). The frontend falls back to displaying this raw string when it can't be
	// parsed as a month, so this remains backward compatible with existing clients.
	Period      string `json:"period"`
	AmountCents int64  `json:"amountCents"` // Σ net paid in the window
	ChargeCount int    `json:"chargeCount"`
	// AvailableDate is the window's service.PayoutWindow.PayDate ("YYYY-MM-DD") —
	// Shopify's real payout calendar, observed in four real payout exports (F150,
	// corrected 2027-01-02): two windows a month, 1st-15th and 16th-end, each paid on
	// its end boundary plus one day, no business-day lag. It is still a LOWER BOUND,
	// not a guarantee: the $25-per-activity-type minimum isn't modeled here (see
	// service.PayoutCalculator doc), so the true pay date can be later than this if the
	// window's activity-type balance didn't clear $25, never earlier. Always populated
	// for a real row — a row only exists when at least one charge mapped to this
	// window, and WindowFor always returns a concrete date, even (nonsensically) for a
	// missing charge date; see the noChargeDate anomaly log in buildPayoutHistoryReport.
	AvailableDate string `json:"availableDate"`
}

// payoutHistoryReport is the full JSON contract for the Payout History report.
type payoutHistoryReport struct {
	Currency       string             `json:"currency"`
	TotalPaidCents int64              `json:"totalPaidCents"`
	PayoutCount    int                `json:"payoutCount"`
	AvgPayoutCents int64              `json:"avgPayoutCents"`
	Rows           []payoutHistoryRow `json:"rows"`
	// RowsTotal is the full row count before ?limit/?offset paging, so the report
	// preview and the dedicated page can show "N of M" / page correctly.
	RowsTotal int64 `json:"rowsTotal"`
}

// GetPayoutHistory returns the Payout History report for an app.
// GET /api/v1/apps/{appID}/reports/payout-history?from=YYYY-MM-DD&to=YYYY-MM-DD&format=csv
func (h *PayoutHistoryReportHandler) GetPayoutHistory(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	now := time.Now().UTC()
	from, to := parseDateRange(r.URL.Query().Get("from"), r.URL.Query().Get("to"), now)

	txs, err := h.txRepo.FindByAppID(r.Context(), app.ID, from, to)
	if err != nil {
		writePayoutHistoryRepoError(r.Context(), w, "FindByAppID", err)
		return
	}

	report := buildPayoutHistoryReport(r.Context(), txs)
	allRows := report.Rows
	report.RowsTotal = int64(len(allRows))

	// CSV exports the full table (all rows), regardless of paging.
	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		writePayoutHistoryCSV(r.Context(), w, allRows)
		return
	}

	// Page only the JSON rows; KPIs above already reflect the full set.
	limit, offset := parsePaging(r)
	report.Rows = pageSlice(allRows, offset, limit)

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(report); err != nil {
		logging.FromContext(r.Context()).Error("encode report failed", zap.Error(err))
	}
}

// writePayoutHistoryRepoError logs a repository failure and responds 503. The
// transaction repo has no not-found sentinel — every error is an infrastructure
// failure (ADR-042).
func writePayoutHistoryRepoError(ctx context.Context, w http.ResponseWriter, op string, err error) {
	logging.FromContext(ctx).Error("repo error", zap.String("op", op), zap.Error(err))
	apierror.WriteStatus(w, http.StatusServiceUnavailable, "service temporarily unavailable")
}

// chargeDate returns the Shopify charge date to group by — CreatedDate, falling back to
// TransactionDate when unset — matching EarningsCalculator. NOT CreatedAt, which is the
// row-ingestion time (time.Now() at sync) and would collapse all historical charges into
// the sync month.
func chargeDate(tx *entity.Transaction) time.Time {
	if !tx.CreatedDate.IsZero() {
		return tx.CreatedDate
	}
	return tx.TransactionDate
}

// buildPayoutHistoryReport aggregates PAID_OUT earnings into Shopify payout windows
// (service.PayoutCalculator, F150), keyed by the Shopify charge date (see chargeDate).
// Only PAID_OUT transactions count — PENDING/AVAILABLE (still upcoming) belong to
// Payout Schedule and are skipped silently by design. Amounts are net (AmountCents =
// NetAmountCents). PayoutCalculator.WindowFor is a pure function of the charge date, so
// every charge date that maps to the same period key (window.Label()) necessarily
// produces the exact same window — there is no "latest among them" to reconcile; the
// window is stored once per period and its PayDate read straight off it. Rows
// are sorted by window start descending (most recent first). TotalPaid is the sum of
// all windows; PayoutCount is the number of windows; AvgPayout = TotalPaid ÷ PayoutCount
// (0 when none).
func buildPayoutHistoryReport(ctx context.Context, txs []*entity.Transaction) payoutHistoryReport {
	calc := service.NewPayoutCalculator()

	type agg struct {
		amount int64
		count  int
		window service.PayoutWindow
	}
	byPeriod := map[string]*agg{}

	var totalPaidCents int64
	var noChargeDate int
	for _, tx := range txs {
		if tx.EarningsStatus != entity.EarningsStatusPaidOut {
			continue // not yet paid → Payout Schedule, not history
		}

		cd := chargeDate(tx)
		if cd.IsZero() {
			// A PAID_OUT charge with no charge date is a data anomaly; it would bucket
			// under the payout window containing time.Time{}'s zero value (year 1).
			// Count it so the situation is diagnosable rather than a silent garbage
			// row, but keep the money in (still added below).
			noChargeDate++
		}
		window := calc.WindowFor(cd)
		period := window.Label()
		a, ok := byPeriod[period]
		if !ok {
			a = &agg{window: window}
			byPeriod[period] = a
		}
		a.amount += tx.AmountCents()
		a.count++
		totalPaidCents += tx.AmountCents()
	}

	if noChargeDate > 0 {
		logging.FromContext(ctx).Warn("PAID_OUT transactions had no charge date (CreatedDate/TransactionDate) — bucketed under the zero-value payout window", zap.Int("count", noChargeDate))
	}

	rows := make([]payoutHistoryRow, 0, len(byPeriod))
	for period, a := range byPeriod {
		rows = append(rows, payoutHistoryRow{
			Period:        period,
			AmountCents:   a.amount,
			ChargeCount:   a.count,
			AvailableDate: a.window.PayDate.Format(dateLayout),
		})
	}
	// Most recent window first, by window start date (captured per-row in byPeriod so we
	// don't have to re-parse the Label() string back into a time.Time).
	starts := make(map[string]time.Time, len(byPeriod))
	for period, a := range byPeriod {
		starts[period] = a.window.Start
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return starts[rows[i].Period].After(starts[rows[j].Period])
	})

	payoutCount := len(rows)
	var avgPayoutCents int64
	if payoutCount > 0 {
		avgPayoutCents = totalPaidCents / int64(payoutCount)
	}

	return payoutHistoryReport{
		Currency:       earningsCurrency(txs), // first non-empty, else "" -- never USD (shared helper)
		TotalPaidCents: totalPaidCents,
		PayoutCount:    payoutCount,
		AvgPayoutCents: avgPayoutCents,
		Rows:           rows,
	}
}

// writePayoutHistoryCSV writes the payout log as a CSV attachment.
func writePayoutHistoryCSV(ctx context.Context, w http.ResponseWriter, rows []payoutHistoryRow) {
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="payout-history.csv"`)

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"period", "amountCents", "chargeCount", "availableDate"})
	for _, row := range rows {
		_ = cw.Write([]string{
			row.Period,
			strconv.FormatInt(row.AmountCents, 10),
			strconv.Itoa(row.ChargeCount),
			row.AvailableDate,
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		logging.FromContext(ctx).Error("write CSV failed", zap.Error(err))
	}
}
