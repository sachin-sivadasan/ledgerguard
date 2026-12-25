package currency

import "sort"

// DisplayCurrencies is the set of non-native currencies a user may ask a
// response to be rendered in. "" (native) is not listed here: it is the
// absence of a conversion, not a currency.
//
// This is the ONE definition. The HTTP layer's accept-list
// (handler.isValidDisplayCurrency) and the FX sync scheduler's pair list are
// both derived from it, because they were two hand-maintained lists that
// drifted apart: the scheduler synced USD/INR, EUR/INR and USD/EUR while the
// product offered native/USD/INR. The consequences were both directions of
// the same bug -- USD/EUR was fetched forever and never read by anything,
// and a EUR-settled partner who chose USD hit a permanent 503 (Converter
// does a direct pair lookup with no inversion, so EUR->USD simply did not
// exist).
//
// Adding a currency here is the whole change: the scheduler starts syncing
// every pair that reaches it and the API starts accepting it.
var DisplayCurrencies = []string{"INR", "USD"}

// SettlementCurrencies is the set of currencies the stored money may already
// be denominated in -- what Shopify actually pays a partner in.
//
// It is a list, not a discovery: nothing in the schema enumerates the
// currencies in use, and the scheduler has to know which pairs to fetch
// before any request arrives. A partner settled in a currency not listed here
// gets a 503 when they ask for a conversion, which is the correct refusal
// (we have no rate) rather than a wrong number -- but it is a refusal, so
// this list is the thing to extend when one shows up. See future.md.
var SettlementCurrencies = []string{"EUR", "INR", "USD"}

// Pair is one base/quote currency pair.
type Pair struct {
	Base  string // the currency money is held in
	Quote string // the currency it is displayed in
}

// SyncPairs returns every (settlement, display) pair that is not an identity
// conversion -- exactly the rates a conversion can ever need, and no others.
//
// Identity is excluded because Converter short-circuits it without a rate:
// USD->USD needs no row and fetching one would be a permanently unread pair,
// which is how USD/EUR came to exist.
//
// Deterministically ordered, so a diff of the synced set is readable and a
// test can compare it without sorting.
func SyncPairs() []Pair {
	pairs := make([]Pair, 0, len(SettlementCurrencies)*len(DisplayCurrencies))
	for _, base := range SettlementCurrencies {
		for _, quote := range DisplayCurrencies {
			if base == quote {
				continue
			}
			pairs = append(pairs, Pair{Base: base, Quote: quote})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].Base != pairs[j].Base {
			return pairs[i].Base < pairs[j].Base
		}
		return pairs[i].Quote < pairs[j].Quote
	})
	return pairs
}

// IsDisplayCurrency reports whether c is one of the offered display
// currencies. "" (native) is NOT one: callers that allow native handle it
// explicitly, so "no conversion" never reads as "a currency".
func IsDisplayCurrency(c string) bool {
	for _, d := range DisplayCurrencies {
		if d == c {
			return true
		}
	}
	return false
}
