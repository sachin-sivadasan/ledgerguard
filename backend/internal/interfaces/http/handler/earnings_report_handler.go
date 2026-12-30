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
	// RateDate is the basis of THIS row's own ?display_currency= conversion,
	// present only when one happened. Every charge is converted via
	// ConvertFlow at its OWN transaction date, so rows can genuinely carry
	// different rate dates (a holiday gap, a weekend) -- a single top-level
	// rate_date would be "one label over heterogeneous data" (fix round 1,
	// I1), so the basis travels on the row it actually describes.
	RateDate string `json:"rateDate,omitempty"`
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
	// Source is the data source behind a ?display_currency= conversion,
	// present only when one happened. Constant across the response -- one
	// provider answers every lookup -- unlike the rate_date, which lives on
	// each charge (see earningsCharge.RateDate, fix round 1, I1).
	Source string `json:"source,omitempty"`
}

// GetEarningsReport returns the Earnings report for an app.
// GET /api/v1/apps/{appID}/reports/earnings?from=YYYY-MM-DD&to=YYYY-MM-DD&format=csv
func (h *EarningsReportHandler) GetEarningsReport(w http.ResponseWriter, r *http.Request) {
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

	// A genuinely mixed transaction currency set must 503 on the NATIVE path
	// too (F27), mirroring the ?display_currency= guard below rather than
	// summing gross/net across currencies and labelling the total with
	// whichever one earningsCurrency saw first. An all-unknown set is NOT
	// refused here — that already renders honestly with no currency symbol.
	if known, _ := service.CurrencyBreakdown(txs); len(known) > 1 {
		apierror.WriteStatus(w, http.StatusServiceUnavailable, msgMixedCurrencyNative)
		return
	}

	// ?display_currency= converts every charge's gross/net cents at ITS OWN
	// transaction date (ConvertFlow, never ConvertAtPeriodEnd) -- these are
	// realised earnings, not a point-in-time balance. The summary totals are
	// then re-derived from the converted charges, so NetEarningsCents and the
	// per-status buckets reconcile with the (converted) table exactly as they
	// do natively (Task 4e brief).
	displayCurrency := requestedDisplayCurrency(r)
	var source string
	var rateDates []string // parallel to txs; nil when native (no conversion)
	if displayCurrency != "" {
		if h.converter == nil {
			writeCurrencyUnavailable(w, msgCurrencyConverterUnavailable)
			return
		}
		if reportCurrencyValue == "" {
			writeCurrencyUnavailable(w, msgSourceCurrencyUnknown)
			return
		}
		// A mixed or partially-unknown source currency must 503 the WHOLE
		// report rather than convert every row at the first row's rate
		// (fix round 1, C1) -- a re-priced or partial report is worse than
		// no report. service.CurrencyBreakdown is exactly this question,
		// exported for this reason.
		if known, unknown := service.CurrencyBreakdown(txs); unknown > 0 || len(known) > 1 {
			writeCurrencyUnavailable(w, msgMixedSourceCurrency)
			return
		}
		converted, convertedRateDates, convSource, convErr := convertTransactionsFlow(r.Context(), h.converter, txs, displayCurrency)
		if convErr != nil {
			writeCurrencyUnavailable(w, msgExchangeRateUnavailable)
			return
		}
		txs = converted
		rateDates = convertedRateDates
		source = convSource
		reportCurrencyValue = displayCurrency
	}

	calc := service.NewEarningsCalculator()
	summary := calc.SummarizeEarnings(txs)

	allCharges := buildEarningsCharges(txs, rateDates)
	report := earningsReport{
		Currency:         reportCurrencyValue,
		NetEarningsCents: summary.TotalCents(),
		PendingCents:     summary.PendingCents,
		AvailableCents:   summary.AvailableCents,
		PaidOutCents:     summary.PaidOutCents,
		Charges:          allCharges,
		ChargesTotal:     int64(len(allCharges)),
		Source:           source,
	}

	// CSV exports the full table (all rows), regardless of paging. The
	// currency/rateDate columns appear only when display_currency was
	// requested -- the native CSV stays byte-identical to before (fix
	// round 1, I2).
	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		writeEarningsChargesCSV(r.Context(), w, allCharges, displayCurrency)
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
	apierror.WriteStatus(w, http.StatusServiceUnavailable, "service temporarily unavailable")
}

// earningsCurrency returns the first transaction's non-empty currency, or ""
// when no transaction carries one. It does NOT default to "USD" -- that
// fallback was removed on 2026-12-25 because it was indistinguishable from
// real dollars.
func earningsCurrency(txs []*entity.Transaction) string {
	// Delegates: this was one of three near-identical copies, each ending
	// `return "USD"` — a fallback indistinguishable from real dollars.
	return reportCurrency(txs)
}

// convertTransactionsFlow converts GrossAmountCents and NetAmountCents on
// every transaction via ConvertFlow, each at ITS OWN TransactionDate -- the
// business/realised date Shopify reports, NOT CreatedAt (the record-insert
// timestamp set to time.Now() by both Transaction constructors, and reset to
// roughly "now" for every row on every ledger rebuild). Using CreatedAt here
// collapsed ConvertFlow into ConvertAtPeriodEnd in all but name and violated
// the project's own "CreatedAt is not a business date" rule (fix round 1,
// C2).
//
// Each row converts using ITS OWN tx.Currency, not a single currency shared
// across the call (fix round 1, C1) -- the caller is responsible for
// rejecting a mixed/partially-unknown currency set (service.CurrencyBreakdown)
// BEFORE calling this, so by the time we get here every row is known to
// share one currency and `tx.Currency == to`'s identity path never actually
// diverges from passing a single `from`; the per-row read is what makes that
// an invariant this function enforces rather than one the caller merely
// hopes holds.
//
// Returns NEW transaction copies (never mutates the caller's slice) plus a
// PARALLEL rateDate slice -- one rate_date per row, since ConvertFlow can
// legitimately land on a different trading day per transaction date (a
// weekend, a holiday gap) -- and the single data SOURCE string, which IS
// safe to treat as one value: one provider (frankfurter/ecb) answers every
// lookup in a call.
//
// Stops and returns the first error: a conversion failure must 503 the whole
// report, not silently skip one row while converting the rest (brief req. 3).
func convertTransactionsFlow(
	ctx context.Context,
	conv CurrencyConverter,
	txs []*entity.Transaction,
	to string,
) (converted []*entity.Transaction, rateDates []string, source string, _ error) {
	converted = make([]*entity.Transaction, len(txs))
	rateDates = make([]string, len(txs))

	for i, tx := range txs {
		grossConverted, convErr := conv.ConvertFlow(ctx, tx.GrossAmountCents, tx.Currency, to, tx.TransactionDate)
		if convErr != nil {
			return nil, nil, "", convErr
		}
		netConverted, convErr := conv.ConvertFlow(ctx, tx.NetAmountCents, tx.Currency, to, tx.TransactionDate)
		if convErr != nil {
			return nil, nil, "", convErr
		}

		c := *tx
		c.GrossAmountCents = grossConverted.AmountCents
		c.NetAmountCents = netConverted.AmountCents
		c.Currency = to
		converted[i] = &c
		rateDates[i] = netConverted.RateDate.Format(dateLayout)
		if source == "" {
			source = netConverted.Source
		}
	}

	return converted, rateDates, source, nil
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
// date descending. Initialized with make so an empty set serializes []
// rather than null.
//
// rateDates, when non-nil, is a PARALLEL slice (same length/order as txs)
// carrying the ConvertFlow rate_date used for that row's own conversion --
// nil for a native (unconverted) report. It is read by index BEFORE the
// sort below, so each date travels with its own row's struct value through
// the reordering rather than needing to be re-matched afterwards.
//
// Date reads tx.TransactionDate -- the business date Shopify reports -- with
// tx.CreatedAt only as a fallback for a row that genuinely carries no
// transaction date.
//
// It read CreatedAt outright until 2026-12-25 (finding I3). CreatedAt is the
// record-insert timestamp, set to time.Now() by both Transaction
// constructors, and the ledger is REBUILT from scratch on every sync -- so
// every DATE in this table clustered at sync time while the RATE DATE column
// added beside it spans years. Two adjacent columns on the same row, visibly
// contradicting each other, is what finally made the long-standing bug
// unignorable.
//
// The sort below keys on the same field, so the table is ordered by business
// date too. Under the old code it was ordered by sync time, which for a
// rebuilt ledger is very nearly no order at all.
func buildEarningsCharges(txs []*entity.Transaction, rateDates []string) []earningsCharge {
	charges := make([]earningsCharge, 0, len(txs))
	for i, tx := range txs {
		c := earningsCharge{
			Date:          formatReportDate(earningsChargeDate(tx)),
			Domain:        tx.MyshopifyDomain,
			ShopName:      tx.ShopName,
			GrossCents:    tx.GrossAmountCents,
			NetCents:      tx.NetAmountCents,
			Status:        earningsStatusLabel(tx.EarningsStatus),
			AvailableDate: formatReportDate(tx.AvailableDate),
		}
		// Guarded by length, not just nil: safe at today's single call site
		// (convertTransactionsFlow always returns len(rateDates) ==
		// len(txs)), but a future second caller passing a mismatched slice
		// should degrade to no rate_date on the extra rows rather than
		// panic (fix round 2).
		if i < len(rateDates) {
			c.RateDate = rateDates[i]
		}
		charges = append(charges, c)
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
//
// displayCurrency is "" for a native (unconverted) report -- the header and
// every row stay EXACTLY as before this feature, so an existing CSV consumer
// is unaffected. When non-empty, a "currency" and "rateDate" column are
// appended, so two downloads of the same report minutes apart (one native,
// one converted) are distinguishable instead of silently differing by the
// day's FX rate with nothing in the file saying so (fix round 1, I2).
func writeEarningsChargesCSV(ctx context.Context, w http.ResponseWriter, charges []earningsCharge, displayCurrency string) {
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="earnings.csv"`)

	cw := csv.NewWriter(w)
	header := []string{"date", "store", "domain", "gross", "net", "status", "availableDate"}
	if displayCurrency != "" {
		header = append(header, "currency", "rateDate")
	}
	_ = cw.Write(header)
	for _, c := range charges {
		row := []string{
			c.Date,
			c.ShopName,
			c.Domain,
			strconv.FormatInt(c.GrossCents, 10),
			strconv.FormatInt(c.NetCents, 10),
			c.Status,
			c.AvailableDate,
		}
		if displayCurrency != "" {
			row = append(row, displayCurrency, c.RateDate)
		}
		_ = cw.Write(row)
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		logging.FromContext(ctx).Error("write CSV failed", zap.Error(err))
	}
}

// earningsChargeDate is the date a charge happened, for display and ordering.
//
// TransactionDate is the business date Shopify reports. CreatedAt is when
// this process last inserted the row, which the ledger rebuild resets on
// every sync -- so it is a fallback only, for a row that genuinely carries
// no transaction date, and never the preference. Same rule as
// convertTransactionsFlow, which prices each row at its own
// TransactionDate: the DATE column and the RATE DATE column must come from
// the same field or they contradict each other on screen.
func earningsChargeDate(tx *entity.Transaction) time.Time {
	if !tx.TransactionDate.IsZero() {
		return tx.TransactionDate
	}
	return tx.CreatedAt
}
