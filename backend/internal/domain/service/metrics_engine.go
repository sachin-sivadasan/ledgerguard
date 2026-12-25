package service

import (
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// MetricsEngine computes KPIs and creates daily snapshots
type MetricsEngine struct{}

func NewMetricsEngine() *MetricsEngine {
	return &MetricsEngine{}
}

// CalculateActiveMRR computes the MRR from SAFE subscriptions only
// This represents the healthy, renewing revenue
func (m *MetricsEngine) CalculateActiveMRR(subscriptions []*entity.Subscription) int64 {
	var total int64
	for _, sub := range subscriptions {
		if sub.RiskState == valueobject.RiskStateSafe {
			total += sub.MRRCents()
		}
	}
	return total
}

// CalculateRevenueAtRisk computes MRR from ONE_CYCLE_MISSED + TWO_CYCLES_MISSED
// This is revenue that may be lost if intervention doesn't occur
func (m *MetricsEngine) CalculateRevenueAtRisk(subscriptions []*entity.Subscription) int64 {
	var total int64
	for _, sub := range subscriptions {
		if sub.RiskState.IsAtRisk() {
			total += sub.MRRCents()
		}
	}
	return total
}

// CalculateUsageRevenue computes total revenue from USAGE transactions
func (m *MetricsEngine) CalculateUsageRevenue(transactions []*entity.Transaction) int64 {
	var total int64
	for _, tx := range transactions {
		if tx.ChargeType == valueobject.ChargeTypeUsage {
			total += tx.AmountCents()
		}
	}
	return total
}

// CalculateTotalRevenue computes RECURRING + USAGE + ONE_TIME - REFUNDS
func (m *MetricsEngine) CalculateTotalRevenue(transactions []*entity.Transaction) int64 {
	var total int64
	for _, tx := range transactions {
		switch tx.ChargeType {
		case valueobject.ChargeTypeRecurring, valueobject.ChargeTypeUsage, valueobject.ChargeTypeOneTime:
			total += tx.AmountCents()
		case valueobject.ChargeTypeRefund:
			// Refund net is stored negative (Shopify's signed payout effect), so ADD it —
			// it naturally reduces total revenue.
			total += tx.AmountCents()
		}
	}
	return total
}

// CalculateRenewalSuccessRate computes SAFE / Total subscriptions as a decimal
// Returns 0 if no subscriptions
func (m *MetricsEngine) CalculateRenewalSuccessRate(subscriptions []*entity.Subscription) float64 {
	if len(subscriptions) == 0 {
		return 0
	}

	safeCount := 0
	for _, sub := range subscriptions {
		if sub.RiskState == valueobject.RiskStateSafe {
			safeCount++
		}
	}

	return float64(safeCount) / float64(len(subscriptions))
}

// ComputeAllMetrics computes all KPIs and returns a DailyMetricsSnapshot
func (m *MetricsEngine) ComputeAllMetrics(
	appID uuid.UUID,
	subscriptions []*entity.Subscription,
	transactions []*entity.Transaction,
	now time.Time,
) *entity.DailyMetricsSnapshot {
	snapshot := entity.NewDailyMetricsSnapshot(appID, now)

	// Compute metrics
	activeMRR := m.CalculateActiveMRR(subscriptions)
	revenueAtRisk := m.CalculateRevenueAtRisk(subscriptions)
	usageRevenue := m.CalculateUsageRevenue(transactions)
	totalRevenue := m.CalculateTotalRevenue(transactions)
	renewalRate := m.CalculateRenewalSuccessRate(subscriptions)

	// The unit these figures are in.
	//
	// Subscriptions first, transactions second: ActiveMRR and RevenueAtRisk —
	// the two headline numbers — are derived from subscriptions, so their own
	// currency is the right label. Transactions are the fallback for an app
	// with revenue but no live subscription.
	//
	// "" when neither says, and that is the honest answer. It is never
	// defaulted to USD: a wrong unit reads as a fact, a missing one reads as
	// incomplete, and only one of those misleads.
	//
	// This takes the FIRST currency it finds, which is wrong for a genuinely
	// mixed set — the figures above are summed across currencies regardless
	// (F27). Storing the unit here does not fix that; it makes it visible in
	// the data for the first time, instead of being re-guessed in a handler.
	currency := firstCurrency(subscriptions, transactions)

	// Count by risk state
	var safeCount, oneCycleMissedCount, twoCyclesMissedCount, churnedCount int
	for _, sub := range subscriptions {
		switch sub.RiskState {
		case valueobject.RiskStateSafe:
			safeCount++
		case valueobject.RiskStateOneCycleMissed:
			oneCycleMissedCount++
		case valueobject.RiskStateTwoCyclesMissed:
			twoCyclesMissedCount++
		case valueobject.RiskStateChurned:
			churnedCount++
		}
	}

	snapshot.SetMetrics(
		activeMRR,
		revenueAtRisk,
		usageRevenue,
		totalRevenue,
		renewalRate,
		safeCount,
		oneCycleMissedCount,
		twoCyclesMissedCount,
		churnedCount,
		currency,
	)

	return snapshot
}

// firstCurrency returns the currency to label a snapshot with: the first
// non-empty one on a subscription, else on a transaction, else "".
func firstCurrency(subs []*entity.Subscription, txs []*entity.Transaction) string {
	for _, s := range subs {
		if s.Currency != "" {
			return s.Currency
		}
	}
	for _, t := range txs {
		if t.Currency != "" {
			return t.Currency
		}
	}
	return ""
}
