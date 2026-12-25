package handler

import (
	"testing"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

// Eight inline loops and three helpers all ended `return "USD"`. USD is a
// currency partners are genuinely paid in, so that fallback made "we do not
// know" indistinguishable from "it is dollars" — a report built from
// currency-less transactions was labelled USD with full confidence.
//
// "" is the honest answer, and the client renders no symbol rather than the
// wrong one. An unlabelled number is a smaller lie than a mislabelled one.
func TestReportCurrency_UnknownIsEmptyNotUSD(t *testing.T) {
	txs := []*entity.Transaction{{Currency: ""}, {Currency: ""}}

	if got := reportCurrency(txs); got != "" {
		t.Errorf("transactions carrying no currency produced %q.\n"+
			"Returning USD here claims a denomination nothing in the data supports, "+
			"and is the exact sentinel defect fixed in parseAmounts.", got)
	}
}

func TestReportCurrency_NoTransactionsIsEmpty(t *testing.T) {
	if got := reportCurrency(nil); got != "" {
		t.Errorf("an empty report produced currency %q, want \"\"", got)
	}
}

func TestReportCurrency_UsesTheFirstRealCurrency(t *testing.T) {
	txs := []*entity.Transaction{{Currency: ""}, {Currency: "INR"}, {Currency: "USD"}}

	if got := reportCurrency(txs); got != "INR" {
		t.Errorf("got %q, want INR — an empty leading value must be skipped, not "+
			"treated as the answer", got)
	}
}

// Documents the limit rather than hiding it: this function CANNOT fix the mixed
// case. The caller sums cents across currencies and labels the total with
// whichever came first (F27); fixing that needs per-currency BUCKETS.
// daily_metrics_snapshot gained a currency column in migration 000057, but it
// is a single column on a row keyed (app_id, date) -- it labels the figures,
// it does not split them.
//
// Pinned so nobody reads reportCurrency as having solved F27.
func TestReportCurrency_DoesNotDetectMixedCurrencies(t *testing.T) {
	txs := []*entity.Transaction{{Currency: "USD"}, {Currency: "EUR"}}

	if got := reportCurrency(txs); got != "USD" {
		t.Fatalf("got %q", got)
	}
	// It returned one currency for a two-currency set and said nothing. That is
	// the known F27 shape; service.CurrencyBreakdown is what reports it.
}

func TestReportCurrencyFromSubs_UnknownIsEmptyNotUSD(t *testing.T) {
	subs := []*entity.Subscription{{Currency: ""}}

	if got := reportCurrencyFromSubs(subs); got != "" {
		t.Errorf("subscriptions carrying no currency produced %q, want \"\"", got)
	}
}
