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

// PayoutScheduleReportHandler serves the "Payout Schedule" report (REPORTS.md —
// Archetype D, Schedule/Timeline): the UPCOMING (not-yet-paid) earnings grouped by their
// Shopify payout window's pay date (service.PayoutCalculator, F150) into a
// forward-looking payout timeline. That date comes from Shopify's real payout calendar —
// two windows a month, 1st-15th and 16th-end, paid on the window's end boundary plus one
// day, observed in four real payout exports (F150, corrected 2027-01-02; no business-day
// math, no bank-holiday calendar). It is still a lower bound, not Shopify's unconditional
// guaranteed date — the $25-per-activity-type minimum isn't modeled (see
// service.PayoutWindow.PayDate) — but it is derived from Shopify's actual calendar rather
// than LedgerGuard's old ~7-day earnings-delay guess
// (EarningsCalculator.DefaultEarningsDelayDays), which this report used to display here
// and which agreed with neither Shopify nor Payout History. Only PENDING and AVAILABLE
// earnings are shown — PAID_OUT belongs to the Payout History report. Amounts are net
// (what the developer receives). Mirrors the EarningsReportHandler structure
// (transactions + stored EarningsStatus, no snapshot repo).
type PayoutScheduleReportHandler struct {
	txRepo      repository.TransactionRepository
	appRepo     repository.AppRepository
	partnerRepo repository.PartnerAccountRepository
}

// NewPayoutScheduleReportHandler constructs a PayoutScheduleReportHandler.
func NewPayoutScheduleReportHandler(
	txRepo repository.TransactionRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
) *PayoutScheduleReportHandler {
	return &PayoutScheduleReportHandler{
		txRepo:      txRepo,
		appRepo:     appRepo,
		partnerRepo: partnerRepo,
	}
}

// payoutScheduleRow is a single upcoming-payout group in the timeline: all not-yet-paid
// earnings sharing a payout window's pay date and status.
type payoutScheduleRow struct {
	// AvailableDate is the charge's payout window's PayDate ("YYYY-MM-DD", or "" when
	// the charge date is unset). The JSON key is unchanged from before F150 for
	// backward compatibility with existing clients; what it represents changed from
	// LedgerGuard's ~7-day earnings-delay guess to Shopify's real payout-window pay
	// date (still a lower bound on the $25 minimum — see service.PayoutWindow.PayDate).
	AvailableDate string `json:"availableDate"`
	AmountCents   int64  `json:"amountCents"` // Σ net earnings in the group
	ChargeCount   int    `json:"chargeCount"`
	Status        string `json:"status"` // "Available" or "Pending"
}

// payoutScheduleReport is the full JSON contract for the Payout Schedule report.
type payoutScheduleReport struct {
	Currency            string              `json:"currency"`
	UpcomingPayoutCents int64               `json:"upcomingPayoutCents"` // Σ AVAILABLE net (scheduled to pay next)
	PendingCents        int64               `json:"pendingCents"`        // Σ PENDING net (still clearing)
	NextPayoutDate      string              `json:"nextPayoutDate"`      // earliest scheduled date, or ""
	Rows                []payoutScheduleRow `json:"rows"`
	// RowsTotal is the full row count before ?limit/?offset paging, so the report
	// preview and the dedicated page can show "N of M" / page correctly.
	RowsTotal int64 `json:"rowsTotal"`
}

// GetPayoutSchedule returns the Payout Schedule report for an app.
// GET /api/v1/apps/{appID}/reports/payout-schedule?from=YYYY-MM-DD&to=YYYY-MM-DD&format=csv
func (h *PayoutScheduleReportHandler) GetPayoutSchedule(w http.ResponseWriter, r *http.Request) {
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
		writePayoutScheduleRepoError(r.Context(), w, "FindByAppID", err)
		return
	}

	report := buildPayoutScheduleReport(r.Context(), txs)
	allRows := report.Rows
	report.RowsTotal = int64(len(allRows))

	// CSV exports the full table (all rows), regardless of paging.
	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		writePayoutScheduleCSV(r.Context(), w, allRows)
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

// writePayoutScheduleRepoError logs a repository failure and responds 503. The
// transaction repo has no not-found sentinel — every error is an infrastructure
// failure (ADR-042).
func writePayoutScheduleRepoError(ctx context.Context, w http.ResponseWriter, op string, err error) {
	logging.FromContext(ctx).Error("repo error", zap.String("op", op), zap.Error(err))
	apierror.WriteStatus(w, http.StatusServiceUnavailable, "service temporarily unavailable")
}

// buildPayoutScheduleReport groups the upcoming (PENDING + AVAILABLE) earnings by
// (estimated payout-window pay date, status) into timeline rows and computes the KPIs.
// The grouping date comes from service.PayoutCalculator applied to the charge date (see
// chargeDate), NOT tx.AvailableDate (EarningsCalculator's ~7-day earnings-delay guess,
// which is what this report showed before F150 and which agreed with neither Shopify
// nor Payout History's bucketing). PAID_OUT is excluded by design (it belongs to Payout
// History) and is NOT logged; any other, unrecognized status IS logged and dropped so
// the rows always reconcile with the KPIs (upcomingPayoutCents + pendingCents == Σ row
// amounts). Amounts are net (AmountCents = NetAmountCents). NextPayoutDate is the
// earliest scheduled date across the rows (rows are sorted so scheduled dates come
// first, ascending).
func buildPayoutScheduleReport(ctx context.Context, txs []*entity.Transaction) payoutScheduleReport {
	calc := service.NewPayoutCalculator()

	type agg struct {
		amount int64
		count  int
	}
	byKey := map[string]*agg{}

	var upcomingPayoutCents, pendingCents int64
	var unknown int

	for _, tx := range txs {
		var status string
		switch tx.EarningsStatus {
		case entity.EarningsStatusAvailable:
			status = "Available"
			upcomingPayoutCents += tx.AmountCents()
		case entity.EarningsStatusPending:
			status = "Pending"
			pendingCents += tx.AmountCents()
		case entity.EarningsStatusPaidOut:
			continue // already disbursed — Payout History, not the schedule
		default:
			unknown++
			continue
		}

		var date string
		if cd := chargeDate(tx); !cd.IsZero() {
			date = calc.WindowFor(cd).PayDate.Format(dateLayout)
		}
		key := date + "|" + status
		a, ok := byKey[key]
		if !ok {
			a = &agg{}
			byKey[key] = a
		}
		a.amount += tx.AmountCents()
		a.count++
	}

	if unknown > 0 {
		logging.FromContext(ctx).Warn("excluded transactions with unrecognized EarningsStatus (would not reconcile with KPIs)", zap.Int("count", unknown))
	}

	rows := make([]payoutScheduleRow, 0, len(byKey))
	for key, a := range byKey {
		date, status, _ := strings.Cut(key, "|")
		rows = append(rows, payoutScheduleRow{
			AvailableDate: date,
			AmountCents:   a.amount,
			ChargeCount:   a.count,
			Status:        status,
		})
	}
	sortPayoutScheduleRows(rows)

	// The sort puts the earliest scheduled date first and sinks unscheduled ("") rows
	// last, so rows[0] is the next payout date — or "" only when every row is
	// unscheduled (then rows[0].AvailableDate is itself "", so the != "" check is
	// belt-and-suspenders, kept for intent).
	nextPayoutDate := ""
	if len(rows) > 0 && rows[0].AvailableDate != "" {
		nextPayoutDate = rows[0].AvailableDate
	}

	return payoutScheduleReport{
		Currency:            earningsCurrency(txs), // first non-empty, else "" -- never USD (shared helper)
		UpcomingPayoutCents: upcomingPayoutCents,
		PendingCents:        pendingCents,
		NextPayoutDate:      nextPayoutDate,
		Rows:                rows,
	}
}

// sortPayoutScheduleRows orders the timeline: scheduled (non-empty) dates first,
// ascending by date, then by status ("Available" before "Pending" so the sooner-paying
// bucket leads a shared date); unscheduled ("") rows sink to the bottom.
func sortPayoutScheduleRows(rows []payoutScheduleRow) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if (a.AvailableDate == "") != (b.AvailableDate == "") {
			return a.AvailableDate != "" // non-empty dates first
		}
		if a.AvailableDate != b.AvailableDate {
			return a.AvailableDate < b.AvailableDate
		}
		return a.Status < b.Status
	})
}

// writePayoutScheduleCSV writes the timeline as a CSV attachment.
func writePayoutScheduleCSV(ctx context.Context, w http.ResponseWriter, rows []payoutScheduleRow) {
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="payout-schedule.csv"`)

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"availableDate", "amountCents", "chargeCount", "status"})
	for _, row := range rows {
		_ = cw.Write([]string{
			row.AvailableDate,
			strconv.FormatInt(row.AmountCents, 10),
			strconv.Itoa(row.ChargeCount),
			row.Status,
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		logging.FromContext(ctx).Error("write CSV failed", zap.Error(err))
	}
}
