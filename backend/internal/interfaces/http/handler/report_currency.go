package handler

import "github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"

// reportCurrency returns the currency a report's figures are denominated in,
// or "" when the data does not say.
//
// It replaces eight inline copies of the same loop plus three near-identical
// helpers (earningsCurrency, usageCurrency, revenueMixCurrency), every one of
// which ended `return "USD"`.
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
// has to bucket by currency, which needs a currency column on
// daily_metrics_snapshot that does not exist yet. The detector in
// CurrencyBreakdown is measuring whether that case is real.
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
