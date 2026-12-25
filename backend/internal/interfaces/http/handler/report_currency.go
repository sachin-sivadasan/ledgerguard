package handler

import "github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"

// reportCurrency returns the currency a report's figures are denominated in,
// or "" when the data does not say.
//
// It replaced eight inline copies of the same loop, and is now WRAPPED by the
// three near-identical helpers (earningsCurrency, usageCurrency,
// revenueMixCurrency), each kept as a one-line delegation so their call sites
// read the same as before. Every one of them used to end `return "USD"`. The
// wording here said "replaces three near-identical helpers" until 2026-12-25;
// the helpers are still there, which matters if you go looking for them.
//
// # Why it returns "" and not "USD"
//
// That fallback is the same defect this repo fixed in parseAmounts on
// 2026-12-25: USD is a currency partners are genuinely paid in, so using it as
// the marker for "we do not know" makes the two indistinguishable. A report
// built from transactions that carry no currency was labelled USD with the same
// confidence as one built from real dollars, and nothing downstream could tell.
//
// "" is honest, and the client renders an amount with no symbol rather than the
// wrong one. An unlabelled number is a smaller lie than a mislabelled one.
//
// # What it does NOT fix
//
// Taking the first non-empty currency is still wrong when a set contains more
// than one: the caller then sums cents across currencies and labels the total
// with whichever came first (F27). This function cannot fix that — the caller
// has to bucket by currency. daily_metrics_snapshot DOES carry a currency
// column now (migration 000057), but it is one column on a row keyed
// (app_id, date) -- it records which currency the figures were labelled with,
// not a per-currency breakdown, so it cannot represent a mixed set either.
// The detector in CurrencyBreakdown is measuring whether that case is real.
//
// So: this makes the UNKNOWN case honest. The MIXED case is still broken, and
// deliberately left visible rather than papered over.
func reportCurrency(txs []*entity.Transaction) string {
	for _, tx := range txs {
		if tx.Currency != "" {
			return tx.Currency
		}
	}
	return ""
}

// reportCurrencyFromSubs is reportCurrency over subscriptions.
//
// Subscription.Currency is itself the LAST recurring charge's currency
// (ledger_service.go), so a store billed in two currencies already reduced to
// one before this is called. Another reason the mixed case needs fixing at the
// source rather than here.
func reportCurrencyFromSubs(subs []*entity.Subscription) string {
	for _, s := range subs {
		if s.Currency != "" {
			return s.Currency
		}
	}
	return ""
}

// snapshotCurrencyOrSubsFallback resolves the unit of snapshot-derived money.
//
// The snapshot's own currency column (migration 000057) is authoritative: the
// figures and their unit then come from the same row. Rows written BEFORE that
// migration carry ” because nothing recorded one, and they stay that way until
// the next sync replays them (ADR-062). For those, the subscriptions give the
// same answer the engine itself would have written -- firstCurrency() in
// metrics_engine.go reads exactly this collection -- so this is a fallback to
// the same rule, not a second source of truth that can disagree.
//
// Returns "" when neither says. Never "USD".
func snapshotCurrencyOrSubsFallback(snapshotCurrency string, subs []*entity.Subscription) string {
	if snapshotCurrency != "" {
		return snapshotCurrency
	}
	return reportCurrencyFromSubs(subs)
}
