package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

type FeeHandler struct {
	appRepo         repository.AppRepository
	partnerRepo     repository.PartnerAccountRepository
	transactionRepo repository.TransactionRepository
	feeService      *service.FeeVerificationService
}

func NewFeeHandler(
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
	transactionRepo repository.TransactionRepository,
	feeService *service.FeeVerificationService,
) *FeeHandler {
	return &FeeHandler{
		appRepo:         appRepo,
		partnerRepo:     partnerRepo,
		transactionRepo: transactionRepo,
		feeService:      feeService,
	}
}

// GetFeeSummary returns aggregated fee information for an app
// GET /api/v1/apps/{appID}/fees/summary?start=YYYY-MM-DD&end=YYYY-MM-DD

// resolveTier decides which revenue-share tier to audit against, and says
// where the answer came from.
//
// The tier used to be read straight off the app — a value guessed when the app
// was connected, which three places disagreed about and which is wrong for any
// developer who later crosses $1M lifetime and moves from 0% to 15%. The Fee
// Audit then compared Shopify's real deductions against that guess, so the
// report shouted about a discrepancy the baseline had invented (F91).
//
// Order: an explicit override wins; otherwise infer from what Shopify actually
// deducted across the app's whole history; otherwise say we do not know. The
// third case is the point — "unknown" is a usable answer and a wrong baseline
// is not.
func (h *FeeHandler) resolveTier(ctx context.Context, app *entity.App) (valueobject.RevenueShareTier, string) {
	if app.RevenueShareTier != valueobject.RevenueShareTierUnset {
		return app.RevenueShareTier, "override"
	}

	txns, err := h.transactionRepo.FindByAppID(ctx, app.ID, service.SyncHistoryStart, time.Now())
	if err != nil {
		return valueobject.RevenueShareTierUnset, "unknown"
	}

	var gross, fees int64
	for _, t := range txns {
		// Refunds carry negative amounts; including them keeps the ratio
		// honest, since Shopify's cut is refunded with the charge.
		gross += t.GrossAmountCents
		fees += t.ShopifyFeeCents
	}

	tier := valueobject.InferTierFromObservedRate(gross, fees)
	if tier == valueobject.RevenueShareTierUnset {
		return tier, "unknown"
	}
	return tier, "observed"
}

// appID is numeric Shopify app ID (e.g., "4599915")
func (h *FeeHandler) GetFeeSummary(w http.ResponseWriter, r *http.Request) {
	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}
	tier, tierSource := h.resolveTier(r.Context(), app)

	// Parse date range (default to last 30 days)
	now := time.Now()
	start := now.AddDate(0, -1, 0) // 30 days ago
	end := now

	if startStr := r.URL.Query().Get("start"); startStr != "" {
		if parsed, err := time.Parse("2006-01-02", startStr); err == nil {
			start = parsed
		}
	}
	if endStr := r.URL.Query().Get("end"); endStr != "" {
		if parsed, err := time.Parse("2006-01-02", endStr); err == nil {
			end = parsed.Add(24*time.Hour - time.Second) // End of day
		}
	}

	// Get transactions
	transactions, err2 := h.transactionRepo.FindByAppID(r.Context(), app.ID, start, end)
	if err2 != nil {
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to fetch transactions")
		return
	}

	// Calculate fee summary
	summary := h.feeService.CalculateFeeSummary(transactions)

	// Calculate tier savings
	savings := h.feeService.CalculateTierSavings(summary.TotalGrossAmountCents, tier)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"period": map[string]string{
			"start": start.Format("2006-01-02"),
			"end":   end.Format("2006-01-02"),
		},
		"tier": map[string]interface{}{
			"code":               tier.String(),
			"source":             tierSource,
			"display_name":       tier.DisplayName(),
			"description":        tier.Description(),
			"revenue_share_pct":  tier.RevenueSharePercent(),
			"processing_fee_pct": valueobject.ProcessingFeePercent,
			"is_reduced_plan":    tier.IsReducedPlan(),
		},
		"summary": map[string]interface{}{
			"transaction_count":          summary.TransactionCount,
			"total_gross_cents":          summary.TotalGrossAmountCents,
			"total_revenue_share_cents":  summary.TotalRevenueShareCents,
			"total_processing_fee_cents": summary.TotalProcessingFeeCents,
			// F67 (audit 2026-12-30): no path ever writes Transaction.TaxOnFeesCents
			// on real data (NewTransactionWithFees, the only constructor that would
			// set it, has zero callers — sync builds transactions with NewTransaction
			// and sets ShopifyFeeCents/ProcessingFeeCents directly; Shopify's Partner
			// API exposes no tax-on-fees field to derive it from either). Summing it
			// here always produced a hardcoded zero presented as a measured total.
			// Decision: removed rather than displayed, since there is no path to ever
			// make it real on live data — a zero that silently means "unknown" is
			// worse than not showing the figure. GetTierBreakdown's "tax_on_fees_cents"
			// is unaffected: that is an explicit hypothetical (stated tax_rate) for a
			// what-if amount, never a measurement of real transactions.
			"total_fees_cents":       summary.TotalFeesCents,
			"total_net_cents":        summary.TotalNetAmountCents,
			"avg_revenue_share_pct":  summary.AverageRevenueSharePct,
			"avg_processing_fee_pct": summary.AverageProcessingFeePct,
			"effective_fee_pct":      summary.EffectiveFeePercent,
		},
		"savings": map[string]interface{}{
			"compared_to":        "DEFAULT_20",
			"default_fees_cents": savings.DefaultTierFeesCents,
			"current_fees_cents": savings.CurrentTierFeesCents,
			"savings_cents":      savings.SavingsCents,
			"savings_pct":        savings.SavingsPercent,
		},
	})
}

// GetTierBreakdown returns the fee breakdown for a hypothetical amount
// GET /api/v1/apps/{appID}/fees/breakdown?amount_cents=4900
// appID is numeric Shopify app ID (e.g., "4599915")
func (h *FeeHandler) GetTierBreakdown(w http.ResponseWriter, r *http.Request) {
	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}
	currentTier := &app.RevenueShareTier

	// Parse amount (default to $49.00)
	amountCents := int64(4900)
	if amountStr := r.URL.Query().Get("amount_cents"); amountStr != "" {
		if _, err := json.Number(amountStr).Int64(); err == nil {
			amountCents, _ = json.Number(amountStr).Int64()
		}
	}

	// Tax rate (default 8%)
	taxRate := 0.08

	// Calculate breakdowns for all tiers
	tiers := []valueobject.RevenueShareTier{
		valueobject.RevenueShareTierDefault,
		valueobject.RevenueShareTierSmallDev0,
		valueobject.RevenueShareTierSmallDev15,
		valueobject.RevenueShareTierLargeDev,
	}

	breakdowns := make([]map[string]interface{}, len(tiers))
	for i, tier := range tiers {
		breakdown := tier.CalculateFeeBreakdown(amountCents, taxRate)
		breakdowns[i] = map[string]interface{}{
			"tier":                 tier.String(),
			"tier_display_name":    tier.DisplayName(),
			"is_current":           tier == *currentTier,
			"gross_cents":          breakdown.GrossAmountCents,
			"revenue_share_cents":  breakdown.RevenueShareCents,
			"processing_fee_cents": breakdown.ProcessingFeeCents,
			"tax_on_fees_cents":    breakdown.TaxOnFeesCents,
			"total_fees_cents":     breakdown.TotalFeesCents,
			"net_cents":            breakdown.NetAmountCents,
			"revenue_share_pct":    breakdown.RevenueSharePercent,
			"processing_fee_pct":   breakdown.ProcessingFeePercent,
		}
	}

	currentBreakdown := currentTier.CalculateFeeBreakdown(amountCents, taxRate)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"amount_cents": amountCents,
		"tax_rate":     taxRate,
		"current_tier": map[string]interface{}{
			"code":                 currentTier.String(),
			"display_name":         currentTier.DisplayName(),
			"gross_cents":          currentBreakdown.GrossAmountCents,
			"revenue_share_cents":  currentBreakdown.RevenueShareCents,
			"processing_fee_cents": currentBreakdown.ProcessingFeeCents,
			"tax_on_fees_cents":    currentBreakdown.TaxOnFeesCents,
			"total_fees_cents":     currentBreakdown.TotalFeesCents,
			"net_cents":            currentBreakdown.NetAmountCents,
		},
		"all_tiers": breakdowns,
	})
}

// GetMonthlyProfitBreakdown returns monthly P&L breakdown for the app.
// GET /api/v1/apps/{appID}/fees/monthly?months=6
func (h *FeeHandler) GetMonthlyProfitBreakdown(w http.ResponseWriter, r *http.Request) {
	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	months := 6
	if m := r.URL.Query().Get("months"); m != "" {
		if parsed, err := json.Number(m).Int64(); err == nil && parsed >= 1 && parsed <= 24 {
			months = int(parsed)
		}
	}

	now := time.Now()
	tier, tierSource := h.resolveTier(r.Context(), app)
	type monthBreakdown struct {
		Month           string  `json:"month"`
		GrossCents      int64   `json:"gross_cents"`
		ShopifyCutCents int64   `json:"shopify_cut_cents"` // actual, from Shopify's shopifyFee
		NetCents        int64   `json:"net_cents"`
		ProfitMarginPct float64 `json:"profit_margin_pct"`
		EffectiveFeePct float64 `json:"effective_fee_pct"` // actual cut ÷ gross
		// Fee Guard: expected cut = gross × the app's revenue-share tier %; variance
		// = actual − expected. FeeGuardOk is false when |variance| exceeds 1% of gross
		// (Shopify may have charged the wrong rate — the "Guard" differentiator).
		ExpectedCutCents int64 `json:"expected_cut_cents"`
		FeeVarianceCents int64 `json:"fee_variance_cents"`
		FeeGuardOk       bool  `json:"fee_guard_ok"`
		// FeeGuardIndependent ⇒ expected_cut_cents came from a tier configured
		// independently of this month's deductions ("override" tier_source below),
		// so fee_guard_ok is a real check rather than a comparison against a rate
		// snapped from the very deductions being audited (F64).
		FeeGuardIndependent bool `json:"fee_guard_independent"`
		// Deprecated: Shopify's Partner API does not report processing fee / tax
		// separately (shopifyFee is the total retained). Kept at 0 for compatibility.
		ProcessingFeeCents int64 `json:"processing_fee_cents"`
		TaxCents           int64 `json:"tax_cents"`
	}

	// F64: only an "override" tier is configured independently of these deductions;
	// "observed"/"unknown" are themselves derived from them (see resolveTier), so
	// they cannot supply a non-circular expectation for the Fee Guard.
	tierIsIndependent := tierSource == "override"
	audit := buildFeeAudit(r.Context(), h.transactionRepo, h.feeService, app.ID, tier, tierIsIndependent, months, now)
	result := make([]monthBreakdown, 0, len(audit.Months))
	for _, m := range audit.Months {
		result = append(result, monthBreakdown{
			Month:               m.Month,
			GrossCents:          m.GrossCents,
			ShopifyCutCents:     m.ShopifyCutCents,
			NetCents:            m.NetCents,
			ProfitMarginPct:     m.ProfitMarginPct,
			EffectiveFeePct:     m.EffectiveFeePct,
			ExpectedCutCents:    m.ExpectedCutCents,
			FeeVarianceCents:    m.FeeVarianceCents,
			FeeGuardOk:          m.FeeGuardOk,
			FeeGuardIndependent: m.FeeGuardIndependent,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		// Where `configured_tier` came from: "override" (set explicitly),
		// "observed" (inferred from what Shopify actually deducted) or
		// "unknown". This handler already derives detected_fee_pct from the
		// real deductions; the source says whether the figure it is being
		// compared against is itself a guess (F91).
		"configured_tier":    tier.String(),
		"tier_source":        tierSource,
		"configured_fee_pct": tier.RevenueSharePercent(),
		"detected_fee_pct":   audit.DetectedFeePct, // derived from actual shopifyFee/gross
		"tier_matches":       audit.TierMatches,
		"expected_fee_pct":   audit.DetectedFeePct, // what the Fee Guard compares against
		"months":             result,
	})
}

// knownTierRates are the Shopify app revenue-share rates a paying app can be on.
var knownTierRates = []float64{0, 15, 20}

// snapToTierRate returns the known Shopify tier rate nearest the observed effective rate,
// so a small rounding/mix in the data resolves to a real tier.
func snapToTierRate(effectivePct float64) float64 {
	best := knownTierRates[0]
	for _, rate := range knownTierRates[1:] {
		if abs64Float(effectivePct-rate) < abs64Float(effectivePct-best) {
			best = rate
		}
	}
	return best
}

// abs64Float returns the absolute value of a float64.
func abs64Float(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// abs64 returns the absolute value of an int64.
func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// ListAvailableTiers returns all available revenue share tiers
// GET /api/v1/tiers
func (h *FeeHandler) ListAvailableTiers(w http.ResponseWriter, r *http.Request) {
	tiers := []map[string]interface{}{
		{
			"code":               valueobject.RevenueShareTierDefault.String(),
			"display_name":       valueobject.RevenueShareTierDefault.DisplayName(),
			"description":        valueobject.RevenueShareTierDefault.Description(),
			"revenue_share_pct":  valueobject.RevenueShareTierDefault.RevenueSharePercent(),
			"processing_fee_pct": valueobject.ProcessingFeePercent,
			"is_reduced_plan":    valueobject.RevenueShareTierDefault.IsReducedPlan(),
		},
		{
			"code":               valueobject.RevenueShareTierSmallDev0.String(),
			"display_name":       valueobject.RevenueShareTierSmallDev0.DisplayName(),
			"description":        valueobject.RevenueShareTierSmallDev0.Description(),
			"revenue_share_pct":  valueobject.RevenueShareTierSmallDev0.RevenueSharePercent(),
			"processing_fee_pct": valueobject.ProcessingFeePercent,
			"is_reduced_plan":    valueobject.RevenueShareTierSmallDev0.IsReducedPlan(),
		},
		{
			"code":               valueobject.RevenueShareTierSmallDev15.String(),
			"display_name":       valueobject.RevenueShareTierSmallDev15.DisplayName(),
			"description":        valueobject.RevenueShareTierSmallDev15.Description(),
			"revenue_share_pct":  valueobject.RevenueShareTierSmallDev15.RevenueSharePercent(),
			"processing_fee_pct": valueobject.ProcessingFeePercent,
			"is_reduced_plan":    valueobject.RevenueShareTierSmallDev15.IsReducedPlan(),
		},
		{
			"code":               valueobject.RevenueShareTierLargeDev.String(),
			"display_name":       valueobject.RevenueShareTierLargeDev.DisplayName(),
			"description":        valueobject.RevenueShareTierLargeDev.Description(),
			"revenue_share_pct":  valueobject.RevenueShareTierLargeDev.RevenueSharePercent(),
			"processing_fee_pct": valueobject.ProcessingFeePercent,
			"is_reduced_plan":    valueobject.RevenueShareTierLargeDev.IsReducedPlan(),
		},
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"tiers": tiers,
	})
}
