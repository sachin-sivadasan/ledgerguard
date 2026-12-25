package service

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// daily_metrics_snapshot stored ten *_cents columns and no currency, so every
// figure on the dashboard was a number with no unit. The Flutter side papered
// over it with a hardcoded '$' and the MRR report re-attached a unit by
// scanning subscriptions in the handler — the number and its label came from
// different places, and only one of them was stored.
//
// A number with no unit cannot be converted, which is why this is the
// prerequisite for the whole currency-display feature.
func snapshotSub(currency string, mrrCents int64) *entity.Subscription {
	return &entity.Subscription{
		ID:              uuid.New(),
		Currency:        currency,
		BasePriceCents:  mrrCents,
		BillingInterval: valueobject.BillingIntervalMonthly,
		RiskState:       valueobject.RiskStateSafe,
	}
}

func TestComputeAllMetrics_LabelsTheSnapshotWithTheSubscriptionCurrency(t *testing.T) {
	e := NewMetricsEngine()
	snap := e.ComputeAllMetrics(uuid.New(),
		[]*entity.Subscription{snapshotSub("EUR", 2900)}, nil, time.Now().UTC())

	if snap.Currency != "EUR" {
		t.Errorf("snapshot currency = %q, want EUR.\n"+
			"The figures come from these subscriptions, so their currency is the unit. "+
			"Without it the amount is stored with no unit at all and the UI has to guess.",
			snap.Currency)
	}
}

// Subscriptions first, transactions second: ActiveMRR and RevenueAtRisk — the
// two headline figures — are derived from subscriptions, so their currency is
// the correct label. Transactions cover an app with revenue but no live
// subscription.
func TestComputeAllMetrics_FallsBackToTheTransactionCurrency(t *testing.T) {
	e := NewMetricsEngine()
	txs := []*entity.Transaction{{Currency: "INR", ChargeType: valueobject.ChargeTypeUsage}}
	snap := e.ComputeAllMetrics(uuid.New(), nil, txs, time.Now().UTC())

	if snap.Currency != "INR" {
		t.Errorf("snapshot currency = %q, want INR from the transactions", snap.Currency)
	}
}

// Precedence, with BOTH present — the case the other two tests cannot see.
//
// They pass subscriptions alone and transactions alone, so either ordering
// satisfies them: flipping the precedence left them green. The claim in
// firstCurrency's comment ("subscriptions first, transactions second") was
// therefore undocumented by any test until this one.
//
// It matters because ActiveMRR and RevenueAtRisk — the two headline figures —
// are computed from subscriptions. Labelling them with a transaction's currency
// would put the wrong unit on the number most people read.
func TestComputeAllMetrics_SubscriptionCurrencyWinsOverTransactions(t *testing.T) {
	e := NewMetricsEngine()
	snap := e.ComputeAllMetrics(uuid.New(),
		[]*entity.Subscription{snapshotSub("EUR", 2900)},
		[]*entity.Transaction{{Currency: "INR", ChargeType: valueobject.ChargeTypeUsage}},
		time.Now().UTC())

	if snap.Currency != "EUR" {
		t.Errorf("snapshot currency = %q, want EUR.\n"+
			"The headline figures come from the subscriptions, so their currency is "+
			"the unit; a transaction's currency would label them wrongly.", snap.Currency)
	}
}

// The honest answer when nothing says.
//
// NOT "USD". USD is a currency partners are genuinely paid in, so defaulting to
// it makes "we do not know" indistinguishable from "it is dollars" — the
// sentinel defect removed from parseAmounts and the report handlers on
// 2026-12-25. A missing unit reads as incomplete; a wrong one reads as a fact.
func TestComputeAllMetrics_UnknownCurrencyIsEmptyNotUSD(t *testing.T) {
	e := NewMetricsEngine()
	snap := e.ComputeAllMetrics(uuid.New(),
		[]*entity.Subscription{snapshotSub("", 2900)},
		[]*entity.Transaction{{Currency: ""}}, time.Now().UTC())

	if snap.Currency != "" {
		t.Errorf("snapshot currency = %q, want \"\" when neither subscriptions nor "+
			"transactions carry one", snap.Currency)
	}
}

// Documents the limit rather than hiding it. The figures above are summed
// across currencies regardless (F27); storing the unit does not fix that, it
// makes it visible in the data for the first time instead of being re-guessed
// in a handler.
func TestComputeAllMetrics_MixedCurrenciesStillLabelOne(t *testing.T) {
	e := NewMetricsEngine()
	snap := e.ComputeAllMetrics(uuid.New(), []*entity.Subscription{
		snapshotSub("USD", 1000), snapshotSub("EUR", 1000),
	}, nil, time.Now().UTC())

	if snap.Currency != "USD" {
		t.Fatalf("currency = %q", snap.Currency)
	}
	if snap.ActiveMRRCents != 2000 {
		t.Fatalf("MRR = %d", snap.ActiveMRRCents)
	}
	// 2000 "USD" cents from a USD+EUR set: the known F27 shape, now at least
	// recorded with a unit rather than guessed downstream. The fix is buckets,
	// which needs a child table whose parent carries no totals.
}
