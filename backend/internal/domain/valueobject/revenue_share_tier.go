package valueobject

// RevenueShareTier represents the Shopify revenue share tier for an app
// Based on Shopify's Reduced Revenue Share Plan:
// - DEFAULT: 20% revenue share (not registered for reduced plan)
// - SMALL_DEV_0: 0% on first $1M lifetime (registered, <$20M app / <$100M company)
// - SMALL_DEV_15: 15% after $1M lifetime (registered, <$20M app / <$100M company)
// - LARGE_DEV: 15% on all revenue (registered, ≥$20M app OR ≥$100M company)
type RevenueShareTier string

const (
	// RevenueShareTierUnset means no OVERRIDE has been set for the app, so the
	// tier should be inferred from what Shopify actually deducted.
	//
	// A stored tier was a guess made the day the app was connected, and three
	// places disagreed about that guess: entity.NewApp wrote SMALL_DEV_0 (0%),
	// migration 000017's column default said DEFAULT_20 (dead code — the INSERT
	// always binds the column), and every SELECT coalesced NULL to DEFAULT_20.
	// Worse, the tier MOVES: a developer crossing $1M lifetime goes from 0% to
	// 15%, so any stored guess is wrong for them from that day on (F91).
	RevenueShareTierUnset RevenueShareTier = ""

	// RevenueShareTierDefault is 20% revenue share (not registered for reduced plan)
	RevenueShareTierDefault RevenueShareTier = "DEFAULT_20"

	// RevenueShareTierSmallDev0 is 0% revenue share on first $1M lifetime
	// Eligible: <$20M prior-year app revenue AND <$100M company revenue
	RevenueShareTierSmallDev0 RevenueShareTier = "SMALL_DEV_0"

	// RevenueShareTierSmallDev15 is 15% revenue share after $1M lifetime
	// Eligible: <$20M prior-year app revenue AND <$100M company revenue
	RevenueShareTierSmallDev15 RevenueShareTier = "SMALL_DEV_15"

	// RevenueShareTierLargeDev is 15% revenue share on all revenue
	// Eligible: ≥$20M prior-year app revenue OR ≥$100M company revenue
	RevenueShareTierLargeDev RevenueShareTier = "LARGE_DEV_15"
)

// Processing fee is always 2.9% regardless of tier
const ProcessingFeePercent = 2.9

func (t RevenueShareTier) String() string {
	return string(t)
}

func (t RevenueShareTier) IsValid() bool {
	switch t {
	case RevenueShareTierDefault, RevenueShareTierSmallDev0, RevenueShareTierSmallDev15, RevenueShareTierLargeDev:
		return true
	}
	return false
}

// RevenueSharePercent returns the revenue share percentage for this tier
func (t RevenueShareTier) RevenueSharePercent() float64 {
	switch t {
	case RevenueShareTierDefault:
		return 20.0
	case RevenueShareTierSmallDev0:
		return 0.0
	case RevenueShareTierSmallDev15, RevenueShareTierLargeDev:
		return 15.0
	default:
		// 0, not 20. An UNSET tier has no rate, and returning 20% made
		// "we do not know" indistinguishable from "they are on the 20% tier" —
		// the same silent default this type's UNSET value exists to end (F91).
		// A rate alone cannot express "unknown": check IsValid() first.
		return 0.0
	}
}

// DisplayName returns a human-readable name for the tier
func (t RevenueShareTier) DisplayName() string {
	switch t {
	case RevenueShareTierDefault:
		return "Default (20%)"
	case RevenueShareTierSmallDev0:
		return "Small Developer (0%)"
	case RevenueShareTierSmallDev15:
		return "Small Developer (15%)"
	case RevenueShareTierLargeDev:
		return "Large Developer (15%)"
	case RevenueShareTierUnset:
		return "Unknown (not set, and not inferable from deductions)"
	default:
		return "Unknown"
	}
}

// Description returns a description of the tier eligibility
func (t RevenueShareTier) Description() string {
	switch t {
	case RevenueShareTierDefault:
		return "Not registered for reduced revenue share plan"
	case RevenueShareTierSmallDev0:
		return "0% on first $1M lifetime (under $1M earned)"
	case RevenueShareTierSmallDev15:
		return "15% after $1M lifetime earnings"
	case RevenueShareTierLargeDev:
		return "15% on all revenue (large developer)"
	default:
		return "Unknown tier"
	}
}

// IsReducedPlan returns true if registered for reduced revenue share plan
func (t RevenueShareTier) IsReducedPlan() bool {
	return t != RevenueShareTierDefault
}

// CalculateRevenueShareCents calculates the revenue share fee in cents
func (t RevenueShareTier) CalculateRevenueShareCents(grossAmountCents int64) int64 {
	percent := t.RevenueSharePercent()
	return int64(float64(grossAmountCents) * percent / 100.0)
}

// CalculateProcessingFeeCents calculates the 2.9% processing fee in cents
func CalculateProcessingFeeCents(grossAmountCents int64) int64 {
	return int64(float64(grossAmountCents) * ProcessingFeePercent / 100.0)
}

// FeeBreakdown contains the calculated fee breakdown for a transaction
type FeeBreakdown struct {
	GrossAmountCents     int64
	RevenueShareCents    int64
	ProcessingFeeCents   int64
	TaxOnFeesCents       int64 // Estimated, actual from Shopify
	TotalFeesCents       int64
	NetAmountCents       int64
	RevenueSharePercent  float64
	ProcessingFeePercent float64
}

// CalculateFeeBreakdown calculates the complete fee breakdown for a gross amount
// taxRate is the estimated tax rate on fees (e.g., 0.08 for 8%)
func (t RevenueShareTier) CalculateFeeBreakdown(grossAmountCents int64, taxRate float64) FeeBreakdown {
	revenueShare := t.CalculateRevenueShareCents(grossAmountCents)
	processingFee := CalculateProcessingFeeCents(grossAmountCents)
	taxOnFees := int64(float64(revenueShare+processingFee) * taxRate)
	totalFees := revenueShare + processingFee + taxOnFees
	netAmount := grossAmountCents - totalFees

	return FeeBreakdown{
		GrossAmountCents:     grossAmountCents,
		RevenueShareCents:    revenueShare,
		ProcessingFeeCents:   processingFee,
		TaxOnFeesCents:       taxOnFees,
		TotalFeesCents:       totalFees,
		NetAmountCents:       netAmount,
		RevenueSharePercent:  t.RevenueSharePercent(),
		ProcessingFeePercent: ProcessingFeePercent,
	}
}

// ParseRevenueShareTier parses a string into a RevenueShareTier.
//
// An empty or unrecognised value is UNSET, not a guess. It used to return
// SMALL_DEV_0 "for most indie devs", which silently became the Fee Audit's
// baseline for every app whose tier nobody had set (F91).
func ParseRevenueShareTier(s string) RevenueShareTier {
	tier := RevenueShareTier(s)
	if tier.IsValid() {
		return tier
	}
	return RevenueShareTierUnset
}

// InferTierFromObservedRate derives the tier from what Shopify ACTUALLY
// deducted over the app's history.
//
// Lifetime gross alone cannot decide it: 0% vs 20% depends on whether the
// developer registered for the Reduced Revenue Share Plan, and 15% vs 20%
// likewise — none of which the Partner API tells us. The deductions do.
//
// Returns UNSET when there is nothing to infer from, so a caller can say "we
// do not know" instead of presenting a guess as a baseline. SMALL_DEV_15 and
// LARGE_DEV_15 are indistinguishable by rate (both 15%); SMALL_DEV_15 is
// returned, and the distinction only matters for eligibility, not for money.
func InferTierFromObservedRate(grossCents, shopifyFeeCents int64) RevenueShareTier {
	if grossCents <= 0 {
		return RevenueShareTierUnset
	}
	pct := float64(shopifyFeeCents) / float64(grossCents) * 100

	// Wide bands: refunds, adjustments and rounding move the effective rate by
	// a point or two, and the real rates are 0 / 15 / 20 — far enough apart
	// that a 5-point band cannot straddle two of them.
	switch {
	case pct < 5:
		return RevenueShareTierSmallDev0
	case pct < 17.5:
		return RevenueShareTierSmallDev15
	case pct < 25:
		return RevenueShareTierDefault
	default:
		// Above 25% is not a Shopify rate. Refuse rather than round down to
		// one, so the caller reports "unknown" instead of a wrong baseline.
		return RevenueShareTierUnset
	}
}
