package currency

import "testing"

func contains(pairs []Pair, base, quote string) bool {
	for _, p := range pairs {
		if p.Base == base && p.Quote == quote {
			return true
		}
	}
	return false
}

// THE test for C2. Until 2026-12-25 the synced pairs and the offered display
// currencies were two hand-written lists with nothing holding them together,
// and they had already diverged: USD/EUR was synced and read by nothing,
// while EUR->USD -- which a EUR-settled partner choosing USD needs on every
// request -- was never synced, so that user got a permanent 503.
//
// This test is the point of the fix, more than the pair list itself: it fails
// the moment the two sets stop agreeing, whichever one moves.
func TestEveryDisplayCurrencyIsReachableFromEverySettlementCurrency(t *testing.T) {
	pairs := SyncPairs()

	for _, base := range SettlementCurrencies {
		for _, quote := range DisplayCurrencies {
			if base == quote {
				// Identity needs no rate: Converter short-circuits it.
				if contains(pairs, base, quote) {
					t.Errorf("identity pair %s/%s is synced; it can never be read", base, quote)
				}
				continue
			}
			if !contains(pairs, base, quote) {
				t.Errorf("display currency %q is offered but %s/%s is not synced: a %s-settled "+
					"partner choosing %s gets a permanent 503, because Converter does a direct "+
					"pair lookup with no inversion", quote, base, quote, base, quote)
			}
		}
	}
}

// The other direction: nothing is fetched that no display currency can ever
// consume. This is the half that caught USD/EUR -- a pair synced on every
// tick since the scheduler shipped and never read once.
func TestNoPairIsSyncedThatNoDisplayCurrencyCanConsume(t *testing.T) {
	settlement := map[string]bool{}
	for _, c := range SettlementCurrencies {
		settlement[c] = true
	}

	for _, p := range SyncPairs() {
		if !IsDisplayCurrency(p.Quote) {
			t.Errorf("pair %s/%s is synced but %q is not an offered display currency: "+
				"nothing will ever read it", p.Base, p.Quote, p.Quote)
		}
		if !settlement[p.Base] {
			t.Errorf("pair %s/%s is synced but %q is not a settlement currency: "+
				"no stored money is denominated in it", p.Base, p.Quote, p.Base)
		}
	}
}

// Pins the concrete set, so a change to either list is visible in a diff
// rather than only in the derivation. EUR/USD is named explicitly because its
// absence was the user-visible half of C2.
func TestSyncPairsIsTheExpectedSet(t *testing.T) {
	want := []Pair{
		{Base: "EUR", Quote: "INR"},
		{Base: "EUR", Quote: "USD"},
		{Base: "INR", Quote: "USD"},
		{Base: "USD", Quote: "INR"},
	}
	got := SyncPairs()
	if len(got) != len(want) {
		t.Fatalf("SyncPairs() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("SyncPairs() = %v, want %v", got, want)
		}
	}
	if contains(got, "USD", "EUR") {
		t.Error("USD/EUR is synced again; no display currency is EUR, so nothing reads it")
	}
}

func TestIsDisplayCurrencyRejectsNative(t *testing.T) {
	if IsDisplayCurrency("") {
		t.Error(`"" is the absence of a conversion, not a display currency`)
	}
	if IsDisplayCurrency("GBP") {
		t.Error("GBP is not offered")
	}
	if !IsDisplayCurrency("INR") {
		t.Error("INR is offered")
	}
}
