package handler

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
	"go.uber.org/zap"
)

// LedgerReconciliationReportHandler serves the "Ledger Reconciliation" report
// (REPORTS.md — Guard): does the money add up? For each month it decomposes the gross the
// merchant paid into where it went — your net payout, Shopify's revenue-share cut, and the
// derived payment-processing deduction — and checks the identity closes:
//
//	gross = net + revenue_share + processing
//
// A residual is what's LEFT after those three buckets. Because processing is recovered per
// sale at sync time (gross − shopifyFee − net), a normal sales month closes to ~0; a
// residual now isolates refund/credit rows whose fee reversal never synced — a real gap,
// not the processing fee the old version wrongly flagged on every month.
//
// F68 (audit 2026-12-30) — what this identity can and cannot prove: ProcessingFeeCents is
// DEFINED as the remainder gross − shopifyFee − net (shopify_partner_client.go), not an
// independently-reported figure. For every row that remainder derivation ran on, the
// identity checked here is an algebraic restatement of that definition, not a test of the
// data — "accounted == gross" holds BY CONSTRUCTION, so a zero residual is not evidence
// the fee data actually arrived. There is no independent source for any of the three
// buckets in this system to make the identity provable (Shopify's Partner API exposes no
// processing-fee field at all, and the app's revenue-share tier is a configuration value,
// not a per-transaction one). The one check in this report that CAN fail for a real
// reason is processingSuspect below: it asks whether the derived processing rate looks
// plausible, independent of whether the three buckets sum. A residual can still appear —
// only for rows the remainder derivation skipped (refund/credit rows, and rows where the
// remainder gate didn't fire) — which is real but narrower than "any dollar unexplained".
type LedgerReconciliationReportHandler struct {
	txRepo      repository.TransactionRepository
	appRepo     repository.AppRepository
	partnerRepo repository.PartnerAccountRepository
	feeService  *service.FeeVerificationService
}

// NewLedgerReconciliationReportHandler constructs a LedgerReconciliationReportHandler.
func NewLedgerReconciliationReportHandler(
	txRepo repository.TransactionRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
	feeService *service.FeeVerificationService,
) *LedgerReconciliationReportHandler {
	return &LedgerReconciliationReportHandler{txRepo: txRepo, appRepo: appRepo, partnerRepo: partnerRepo, feeService: feeService}
}

// processingSuspectPct is the ceiling for a plausible payment-processing rate. Shopify's
// processing runs ~3% of gross; a derived rate well above that means the revenue-share cut
// was folded into processing because shopifyFee didn't sync for the month — the buckets
// still sum to gross (so the residual is ~0) but the decomposition can't be trusted. Set a
// generous margin above real processing yet far below any revenue-share tier (15/20%), so a
// legitimately 0%-share, ~3%-processing month never trips while an absorbed tier always does.
const processingSuspectPct = 6.0

type reconMonthJSON struct {
	Month             string  `json:"month"`
	GrossCents        int64   `json:"gross_cents"`
	NetCents          int64   `json:"net_cents"`
	RevenueShareCents int64   `json:"revenue_share_cents"` // Shopify's cut (shopifyFee)
	ProcessingCents   int64   `json:"processing_cents"`    // derived payment-processing deduction
	AccountedCents    int64   `json:"accounted_cents"`     // net + revenue_share + processing
	ProcessingPct     float64 `json:"processing_pct"`      // processing ÷ gross
	// ProcessingSuspect ⇒ processing_pct exceeds a plausible rate, so revenue-share data
	// was likely absorbed (unsynced shopifyFee). The month is NOT reconciled even though
	// its buckets sum to gross — this is what stops a silently-missing fee reading as clean.
	ProcessingSuspect bool `json:"processing_suspect"`
	// ResidualCents = gross − accounted. Non-zero ⇒ money the three buckets don't
	// explain — most often a refund/credit whose fee reversal hasn't synced.
	ResidualCents int64 `json:"residual_cents"`
	TxCount       int   `json:"tx_count"`
	Reconciled    bool  `json:"reconciled"`
	// QueryFailed ⇒ the transaction query for this month errored, so every other
	// field on this row is zero/absent, NOT a measured "no activity this month".
	// F58: this used to be a bare `continue` that dropped the month from the
	// response entirely, so the report quietly shrank its own range and still
	// read "reconciled" over fewer rows — on the one report whose purpose is
	// proving the money ties out. A failed month must be visible as a failure.
	QueryFailed bool `json:"query_failed"`
}

type reconReport struct {
	Currency               string `json:"currency"`
	TotalGrossCents        int64  `json:"total_gross_cents"`
	TotalNetCents          int64  `json:"total_net_cents"`
	TotalRevenueShareCents int64  `json:"total_revenue_share_cents"`
	TotalProcessingCents   int64  `json:"total_processing_cents"`
	ResidualCents          int64  `json:"residual_cents"`
	Reconciled             bool   `json:"reconciled"` // every month reconciled AND no query failures
	MonthsReconciled       int    `json:"months_reconciled"`
	MonthsFlagged          int    `json:"months_flagged"`
	// MonthsFailed counts months whose transaction query errored (F58). These
	// months are included in Months (flagged as query_failed, not reconciled)
	// and counted in MonthsFlagged/MonthsAudited — they are never dropped.
	MonthsFailed  int              `json:"months_failed"`
	MonthsAudited int              `json:"months_audited"`
	Months        []reconMonthJSON `json:"months"`
}

// GetLedgerReconciliation returns the Ledger Reconciliation report for an app.
// GET /api/v1/apps/{appID}/reports/ledger-reconciliation?months=6&format=csv
func (h *LedgerReconciliationReportHandler) GetLedgerReconciliation(w http.ResponseWriter, r *http.Request) {
	if user := middleware.UserFromContext(r.Context()); user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	months := 6
	if m := r.URL.Query().Get("months"); m != "" {
		if parsed, err := strconv.Atoi(m); err == nil && parsed >= 1 && parsed <= 24 {
			months = parsed
		}
	}

	now := time.Now()
	// Currency is filled from the first month that actually has transactions
	// (below). It was hardcoded "USD" — a claim about the denomination of every
	// figure in this report, made without reading the data, in the report whose
	// entire purpose is reconciliation.
	report := reconReport{Months: make([]reconMonthJSON, 0, months)}
	for i := months - 1; i >= 0; i-- {
		monthStart := time.Date(now.Year(), now.Month()-time.Month(i), 1, 0, 0, 0, 0, time.UTC)
		monthEnd := time.Date(now.Year(), now.Month()-time.Month(i)+1, 0, 23, 59, 59, 0, time.UTC)

		txs, err := h.txRepo.FindByAppID(r.Context(), app.ID, monthStart, monthEnd)
		if err != nil {
			// F58: a failed month used to be a bare `continue` — dropped from
			// `report.Months` entirely, so the response silently shrank its own
			// range and could still read "reconciled" over fewer rows. Surface
			// it as a failed, unreconciled month instead of making it vanish.
			logging.FromContext(r.Context()).Error("ledger reconciliation: transaction query failed",
				zap.String("month", monthStart.Format("Jan")), zap.Error(err))
			report.MonthsFailed++
			report.MonthsFlagged++
			report.Months = append(report.Months, reconMonthJSON{
				Month:       monthStart.Format("Jan"),
				QueryFailed: true,
				Reconciled:  false,
			})
			continue
		}
		if report.Currency == "" {
			report.Currency = reportCurrency(txs)
		}

		summary := h.feeService.CalculateFeeSummary(txs)
		gross := summary.TotalGrossAmountCents
		net := summary.TotalNetAmountCents
		revShare := summary.TotalRevenueShareCents
		processing := summary.TotalProcessingFeeCents
		accounted := net + revShare + processing
		residual := gross - accounted

		var processingPct float64
		if gross > 0 {
			processingPct = float64(processing) / float64(gross) * 100
		}
		// An implausibly high processing rate means shopifyFee didn't sync and its cut got
		// absorbed into processing — the buckets still sum to gross, so guard on it explicitly
		// or a silently-missing fee would read as reconciled.
		processingSuspect := gross > 0 && processingPct > processingSuspectPct
		// A month reconciles when the three buckets account for gross within 1% of it
		// (absorbs cent-level rounding) AND the decomposition is trustworthy; an empty month
		// is trivially reconciled.
		bucketsClose := abs64(residual) <= gross/100
		reconciled := gross <= 0 || (bucketsClose && !processingSuspect)

		report.TotalGrossCents += gross
		report.TotalNetCents += net
		report.TotalRevenueShareCents += revShare
		report.TotalProcessingCents += processing
		if reconciled {
			report.MonthsReconciled++
		} else {
			report.MonthsFlagged++
		}
		report.Months = append(report.Months, reconMonthJSON{
			Month:             monthStart.Format("Jan"),
			GrossCents:        gross,
			NetCents:          net,
			RevenueShareCents: revShare,
			ProcessingCents:   processing,
			AccountedCents:    accounted,
			ProcessingPct:     processingPct,
			ProcessingSuspect: processingSuspect,
			ResidualCents:     residual,
			TxCount:           summary.TransactionCount,
			Reconciled:        reconciled,
		})
	}
	report.MonthsAudited = len(report.Months)
	report.ResidualCents = report.TotalGrossCents -
		(report.TotalNetCents + report.TotalRevenueShareCents + report.TotalProcessingCents)
	report.Reconciled = report.MonthsFlagged == 0

	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		writeReconCSV(r.Context(), w, report)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(report); err != nil {
		logging.FromContext(r.Context()).Error("encode report failed", zap.Error(err))
	}
}

func writeReconCSV(ctx context.Context, w http.ResponseWriter, report reconReport) {
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="ledger-reconciliation.csv"`)

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"month", "gross_cents", "net_cents", "revenue_share_cents", "processing_cents", "accounted_cents", "residual_cents", "processing_suspect", "tx_count", "reconciled", "query_failed"})
	for _, m := range report.Months {
		_ = cw.Write([]string{
			m.Month,
			strconv.FormatInt(m.GrossCents, 10),
			strconv.FormatInt(m.NetCents, 10),
			strconv.FormatInt(m.RevenueShareCents, 10),
			strconv.FormatInt(m.ProcessingCents, 10),
			strconv.FormatInt(m.AccountedCents, 10),
			strconv.FormatInt(m.ResidualCents, 10),
			strconv.FormatBool(m.ProcessingSuspect),
			strconv.Itoa(m.TxCount),
			strconv.FormatBool(m.Reconciled),
			strconv.FormatBool(m.QueryFailed),
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		logging.FromContext(ctx).Error("write CSV failed", zap.Error(err))
	}
}
