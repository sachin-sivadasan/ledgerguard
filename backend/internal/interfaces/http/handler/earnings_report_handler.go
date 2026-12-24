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
)

// EarningsReportHandler serves the "Earnings" report (REPORTS.md — net earnings
// split by payout status: pending / available / paid, plus a per-charge table).
// Mirrors the RetentionHandler structure and reuses the stateless
// service.EarningsCalculator over the stored, pipeline-computed EarningsStatus.
type EarningsReportHandler struct {
	txRepo      repository.TransactionRepository
	appRepo     repository.AppRepository
	partnerRepo repository.PartnerAccountRepository

	// converter is optional: nil when the database is absent. With no
	// converter, a ?display_currency= request answers 503, never native
	// figures mislabelled with the requested currency (Task 4e brief).
	converter CurrencyConverter
}

// NewEarningsReportHandler constructs an EarningsReportHandler.
func NewEarningsReportHandler(
	txRepo repository.TransactionRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
) *EarningsReportHandler {
	return &EarningsReportHandler{
		txRepo:      txRepo,
		appRepo:     appRepo,
		partnerRepo: partnerRepo,
	}
}

// SetCurrencyConverter supplies the converter used to honour
// ?display_currency= on GetEarningsReport.
func (h *EarningsReportHandler) SetCurrencyConverter(c CurrencyConverter) {
	h.converter = c
}

// earningsCharge is a single per-transaction row in the earnings report.
type earningsCharge struct {
	Date          string `json:"date"`
	Domain        string `json:"domain"`
	ShopName      string `json:"shopName"`
	GrossCents    int64  `json:"grossCents"`
	NetCents      int64  `json:"netCents"`
	Status        string `json:"status"`
	AvailableDate string `json:"availableDate"`
}

// earningsReport is the full JSON contract for the Earnings report.
type earningsReport struct {
	Currency         string           `json:"currency"`
	NetEarningsCents int64            `json:"netEarningsCents"`
	PendingCents     int64            `json:"pendingCents"`
	AvailableCents   int64            `json:"availableCents"`
	PaidOutCents     int64            `json:"paidOutCents"`
	Charges          []earningsCharge `json:"charges"`
	// ChargesTotal is the full row count before ?limit/?offset paging, so the
	// report preview and the dedicated charges page can show "N of M" / page.
	ChargesTotal int64 `json:"chargesTotal"`
	// RateDate and Source are the basis of a ?display_currency= conversion,
	// present only when one happened. Every charge was converted at ITS OWN
	// transaction date (ConvertFlow), so rows can carry different rates;
	// RateDate/Source here report the FIRST row's rate as a representative
	// basis, not a single rate for the whole report (Task 4e brief --
	// earnings are realised flows, unlike the MRR report's single
	// period-end rate).
	RateDate string `json:"rate_date,omitempty"`
	Source   string `json:"source,omitempty"`
}

// GetEarningsReport returns the Earnings report for an app.
// GET /api/v1/apps/{appID}/reports/earnings?from=YYYY-MM-DD&to=YYYY-MM-DD&format=csv
func (h *EarningsReportHandler) GetEarningsReport(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		writeJSONError(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	now := time.Now().UTC()
	from, to := parseDateRange(r.URL.Query().Get("from"), r.URL.Query().Get("to"), now)

	txs, err := h.txRepo.FindByAppID(r.Context(), app.ID, from, to)
	if err != nil {
		writeEarningsRepoError(r.Context(), w, "FindByAppID", err)
		return
	}

	// Exclude transactions without a recognized earnings status from BOTH the KPI
	// summary and the charge table, so the headline Net always reconciles with the
	// sum of the visible rows. SummarizeEarnings ignores unknown statuses anyway;
	// filtering here keeps the table consistent with it and logs any drops.
	txs, skipped := filterKnownEarningsStatus(txs)
	if skipped > 0 {
		logging.FromContext(r.Context()).Warn("excluded transactions with unrecognized EarningsStatus (would not reconcile with KPIs)", zap.Int("count", skipped))
	}

	reportCurrencyValue := earningsCurrency(txs)

	// ?display_currency= converts every charge's gross/net cents at ITS OWN
	// transaction date (ConvertFlow, never ConvertAtPeriodEnd) -- these are
	// realised earnings, not a point-in-time balance. The summary totals are
	// then re-derived from the converted charges, so NetEarningsCents and the
	// per-status buckets reconcile with the (converted) table exactly as they
	// do natively (Task 4e brief).
	displayCurrency := requestedDisplayCurrency(r)
	var rateDate, source string
	if displayCurrency != "" {
		if h.converter == nil {
			writeCurrencyUnavailable(w, msgCurrencyConverterUnavailable)
			return
		}
		if reportCurrencyValue == "" {
			writeCurrencyUnavailable(w, msgSourceCurrencyUnknown)
			return
		}
		converted, basis, convErr := convertTransactionsFlow(r.Context(), h.converter, txs, reportCurrencyValue, displayCurrency)
		if convErr != nil {
			writeCurrencyUnavailable(w, msgExchangeRateUnavailable)
			return
		}
		txs = converted
		reportCurrencyValue = displayCurrency
		if basis != nil {
			rateDate = basis.rateDate
			source = basis.source
		}
	}

	calc := service.NewEarningsCalculator()
	summary := calc.SummarizeEarnings(txs)

	allCharges := buildEarningsCharges(txs)
	report := earningsReport{
		Currency:         reportCurrencyValue,
		NetEarningsCents: summary.TotalCents(),
		PendingCents:     summary.PendingCents,
		AvailableCents:   summary.AvailableCents,
		PaidOutCents:     summary.PaidOutCents,
		Charges:          allCharges,
		ChargesTotal:     int64(len(allCharges)),
		RateDate:         rateDate,
		Source:           source,
	}

	// CSV exports the full table (all rows), regardless of paging.
	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		writeEarningsChargesCSV(r.Context(), w, allCharges)
		return
	}

	// Page only the JSON charge rows; KPIs above already reflect the full set.
	limit, offset := parsePaging(r)
	report.Charges = pageSlice(allCharges, offset, limit)

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(report); err != nil {
		logging.FromContext(r.Context()).Error("encode report failed", zap.Error(err))
	}
}

// writeEarningsRepoError logs a repository failure and responds 503. The transaction
// repo has no not-found sentinel — every error is an infrastructure failure (ADR-042).
func writeEarningsRepoError(ctx context.Context, w http.ResponseWriter, op string, err error) {
	logging.FromContext(ctx).Error("repo error", zap.String("op", op), zap.Error(err))
	writeJSONError(w, http.StatusServiceUnavailable, "service temporarily unavailable")
}

// earningsCurrency returns the first transaction's non-empty currency, defaulting
// to "USD" when no transaction carries one.
func earningsCurrency(txs []*entity.Transaction) string {
	// Delegates: this was one of three near-identical copies, each ending
	// `return "USD"` — a fallback indistinguishable from real dollars.
	return reportCurrency(txs)
}

// earningsConversionBasis is the rate_date/source pair reported for a
// ?display_currency= conversion -- the first charge's rate, used as a
// representative basis since ConvertFlow prices each row at its OWN
// transaction date and rows can genuinely differ.
type earningsConversionBasis struct {
	rateDate string
	source   string
}

// convertTransactionsFlow converts GrossAmountCents and NetAmountCents on
// every transaction via ConvertFlow, each at ITS OWN CreatedAt (the realised
// transaction date) -- never a single period-end rate. Returns NEW
// transaction copies; it never mutates the caller's slice, since the
// un-converted transactions may still be needed (e.g. a future caller) and a
// shared backing array would make that unsafe.
//
// Stops and returns the first error: a conversion failure must 503 the whole
// report, not silently skip one row while converting the rest (brief req. 3).
func convertTransactionsFlow(
	ctx context.Context,
	conv CurrencyConverter,
	txs []*entity.Transaction,
	from, to string,
) ([]*entity.Transaction, *earningsConversionBasis, error) {
	out := make([]*entity.Transaction, len(txs))
	var basis *earningsConversionBasis

	for i, tx := range txs {
		grossConverted, err := conv.ConvertFlow(ctx, tx.GrossAmountCents, from, to, tx.CreatedAt)
		if err != nil {
			return nil, nil, err
		}
		netConverted, err := conv.ConvertFlow(ctx, tx.NetAmountCents, from, to, tx.CreatedAt)
		if err != nil {
			return nil, nil, err
		}

		converted := *tx
		converted.GrossAmountCents = grossConverted.AmountCents
		converted.NetAmountCents = netConverted.AmountCents
		converted.Currency = to
		out[i] = &converted

		if basis == nil {
			basis = &earningsConversionBasis{
				rateDate: netConverted.RateDate.Format(dateLayout),
				source:   netConverted.Source,
			}
		}
	}

	return out, basis, nil
}

// isKnownEarningsStatus reports whether a status is one of the three recognized
// payout states the summary buckets by.
func isKnownEarningsStatus(s entity.EarningsStatus) bool {
	switch s {
	case entity.EarningsStatusPending, entity.EarningsStatusAvailable, entity.EarningsStatusPaidOut:
		return true
	}
	return false
}

// filterKnownEarningsStatus splits transactions into those with a recognized earnings
// status (kept) and a count of the rest (dropped), so KPIs and charges reconcile.
func filterKnownEarningsStatus(txs []*entity.Transaction) (known []*entity.Transaction, skipped int) {
	known = make([]*entity.Transaction, 0, len(txs))
	for _, tx := range txs {
		if isKnownEarningsStatus(tx.EarningsStatus) {
			known = append(known, tx)
		} else {
			skipped++
		}
	}
	return known, skipped
}

// formatReportDate formats a date as YYYY-MM-DD, or "" for a zero value so the
// frontend renders its "—" fallback instead of a nonsensical "0001-01-01".
func formatReportDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(dateLayout)
}

// buildEarningsCharges converts each transaction to a report row, sorted by charge
// date (CreatedAt) descending. Initialized with make so an empty set serializes []
// rather than null.
func buildEarningsCharges(txs []*entity.Transaction) []earningsCharge {
	charges := make([]earningsCharge, 0, len(txs))
	for _, tx := range txs {
		charges = append(charges, earningsCharge{
			Date:          formatReportDate(tx.CreatedAt),
			Domain:        tx.MyshopifyDomain,
			ShopName:      tx.ShopName,
			GrossCents:    tx.GrossAmountCents,
			NetCents:      tx.NetAmountCents,
			Status:        earningsStatusLabel(tx.EarningsStatus),
			AvailableDate: formatReportDate(tx.AvailableDate),
		})
	}
	sort.SliceStable(charges, func(i, j int) bool {
		return charges[i].Date > charges[j].Date
	})
	return charges
}

// earningsStatusLabel maps a stored EarningsStatus to a UI-friendly label. The
// handler filters unknown statuses out upstream (filterKnownEarningsStatus), so the
// default title-case branch is defensive only — it never runs on the report path.
func earningsStatusLabel(status entity.EarningsStatus) string {
	switch status {
	case entity.EarningsStatusPending:
		return "Pending"
	case entity.EarningsStatusAvailable:
		return "Available"
	case entity.EarningsStatusPaidOut:
		return "Paid"
	default:
		s := string(status)
		if s == "" {
			return ""
		}
		return strings.ToUpper(s[:1]) + strings.ToLower(s[1:])
	}
}

// writeEarningsChargesCSV writes the per-charge table as a CSV attachment. Uses
// encoding/csv so free-text shop names/domains with commas/quotes stay one column.
func writeEarningsChargesCSV(ctx context.Context, w http.ResponseWriter, charges []earningsCharge) {
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="earnings.csv"`)

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"date", "store", "domain", "gross", "net", "status", "availableDate"})
	for _, c := range charges {
		_ = cw.Write([]string{
			c.Date,
			c.ShopName,
			c.Domain,
			strconv.FormatInt(c.GrossCents, 10),
			strconv.FormatInt(c.NetCents, 10),
			c.Status,
			c.AvailableDate,
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		logging.FromContext(ctx).Error("write CSV failed", zap.Error(err))
	}
}
