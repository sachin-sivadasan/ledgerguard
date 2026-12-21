package service

import (
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// RiskEngine handles risk classification for subscriptions.
//
// It is NOT the authoritative implementation any more — ClassifyRisk delegates to
// entity.Subscription.RiskFromStatusAndTiming, which is. This type survives for
// its days-past-due helpers and because CLAUDE.md §13 and several design docs
// refer to it by name. Its doc comment claimed authority it never had: the
// ledger rebuild called the entity method, so the engine's answer never reached
// a persisted value (F118, F127).
type RiskEngine struct{}

func NewRiskEngine() *RiskEngine {
	return &RiskEngine{}
}

// ClassifyRisk determines the risk state from status and payment history.
//
// Delegates to entity.Subscription.RiskFromStatusAndTiming, which is the single
// implementation. This used to hold a second copy of the mapping, and the two
// disagreed on every status short-circuit while the rebuild called one and the
// event pass called the other (F118, F127, F130). The engine survives as the
// name CLAUDE.md §13 refers to and as the home for ClassifyAll and the
// summary/days-past-due helpers below.
//
// Risk States:
//   - SAFE: not yet due, within the 30-day grace period, or PENDING (installed,
//     no charge yet)
//   - ONE_CYCLE_MISSED: 31-60 days past due, or FROZEN (a failed payment)
//   - TWO_CYCLES_MISSED: 61-90 days past due
//   - CHURNED: >90 days past due, or CANCELLED/EXPIRED/UNINSTALLED
//
// FROZEN is "at least ONE_CYCLE_MISSED": a store frozen long enough to be past
// the churn threshold is churned, not merely at risk.
func (r *RiskEngine) ClassifyRisk(subscription *entity.Subscription, now time.Time) valueobject.RiskState {
	return subscription.RiskFromStatusAndTiming(now)
}

// DaysPastDue returns whole days since the expected next charge date, or 0 when
// that date is unknown or still in the future.
func (r *RiskEngine) DaysPastDue(subscription *entity.Subscription, now time.Time) int {
	if subscription.ExpectedNextChargeDate == nil {
		return 0
	}

	hours := now.Sub(*subscription.ExpectedNextChargeDate).Hours()
	if hours < 0 {
		return 0
	}
	return int(hours / 24)
}

// RiskStateFromDaysPastDue maps days past due to a risk state, ignoring status.
//
// DEPRECATED, and it has no production caller. It is a third copy of the mapping
// in entity.Subscription.riskFromTiming and it carries PRE-F130 semantics by
// omission — a caller reaching for it gets FROZEN and UNINSTALLED treated as
// whatever their timing says, i.e. SAFE for a store charged last week. Given this
// change exists because two copies diverged unnoticed for months, prefer
// RiskFromStatusAndTiming and let this one go.
func (r *RiskEngine) RiskStateFromDaysPastDue(daysPastDue int) valueobject.RiskState {
	switch {
	case daysPastDue <= 0:
		return valueobject.RiskStateSafe
	case daysPastDue <= 30:
		return valueobject.RiskStateSafe // Grace period
	case daysPastDue <= 60:
		return valueobject.RiskStateOneCycleMissed
	case daysPastDue <= 90:
		return valueobject.RiskStateTwoCyclesMissed
	default:
		return valueobject.RiskStateChurned
	}
}

// ClassifyAll classifies risk for multiple subscriptions
func (r *RiskEngine) ClassifyAll(subscriptions []*entity.Subscription, now time.Time) {
	for _, sub := range subscriptions {
		sub.RiskState = r.ClassifyRisk(sub, now)
	}
}

// CalculateRiskSummary calculates risk distribution across subscriptions
func (r *RiskEngine) CalculateRiskSummary(subscriptions []*entity.Subscription) RiskSummary {
	summary := RiskSummary{}

	for _, sub := range subscriptions {
		switch sub.RiskState {
		case valueobject.RiskStateSafe:
			summary.SafeCount++
		case valueobject.RiskStateOneCycleMissed:
			summary.OneCycleMissedCount++
		case valueobject.RiskStateTwoCyclesMissed:
			summary.TwoCyclesMissedCount++
		case valueobject.RiskStateChurned:
			summary.ChurnedCount++
		}
	}

	return summary
}

// CalculateRevenueAtRisk calculates the MRR at risk (ONE_CYCLE_MISSED + TWO_CYCLES_MISSED)
func (r *RiskEngine) CalculateRevenueAtRisk(subscriptions []*entity.Subscription) int64 {
	var atRisk int64

	for _, sub := range subscriptions {
		if sub.RiskState.IsAtRisk() {
			atRisk += sub.MRRCents()
		}
	}

	return atRisk
}

// IsAtRisk returns true if the subscription is at risk (ONE_CYCLE_MISSED or TWO_CYCLES_MISSED)
func (r *RiskEngine) IsAtRisk(subscription *entity.Subscription) bool {
	return subscription.RiskState.IsAtRisk()
}

// IsChurned returns true if the subscription has churned
func (r *RiskEngine) IsChurned(subscription *entity.Subscription) bool {
	return subscription.RiskState.IsChurned()
}
