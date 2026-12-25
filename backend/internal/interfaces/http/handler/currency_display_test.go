package handler

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/currency"
)

// fakeCurrencyConverter is the CurrencyConverter test double shared by every
// handler test in this package. It never touches a database or the network,
// and it records which method was called with which arguments so a test can
// assert on the POLICY (ConvertFlow vs ConvertAtPeriodEnd) rather than only
// the output -- both methods return the same shape, so the policy is
// otherwise invisible in a response (Task 4e brief).
type fakeCurrencyConverter struct {
	// rate is applied to every amount that isn't a same-currency identity
	// conversion. 0 means "use 1.0" is NOT the behaviour -- callers must set
	// it explicitly, so a forgotten field reads as a broken test rather than
	// a silently-correct one.
	rate     float64
	rateDate time.Time
	source   string
	err      error

	flowCalls      []flowCall
	periodEndCalls []periodEndCall
}

type flowCall struct {
	cents           int64
	from, to        string
	transactionDate time.Time
}

type periodEndCall struct {
	cents     int64
	from, to  string
	periodEnd time.Time
}

func (f *fakeCurrencyConverter) ConvertFlow(_ context.Context, cents int64, from, to string, transactionDate time.Time) (*currency.Converted, error) {
	f.flowCalls = append(f.flowCalls, flowCall{cents, from, to, transactionDate})
	return f.convert(cents, from, to)
}

func (f *fakeCurrencyConverter) ConvertAtPeriodEnd(_ context.Context, cents int64, from, to string, periodEnd time.Time) (*currency.Converted, error) {
	f.periodEndCalls = append(f.periodEndCalls, periodEndCall{cents, from, to, periodEnd})
	return f.convert(cents, from, to)
}

func (f *fakeCurrencyConverter) convert(cents int64, from, to string) (*currency.Converted, error) {
	if f.err != nil {
		return nil, f.err
	}
	if from == to {
		return &currency.Converted{AmountCents: cents, Currency: to, RateDate: f.rateDate, Rate: 1, Source: f.source}, nil
	}
	return &currency.Converted{
		AmountCents: int64(float64(cents) * f.rate),
		Currency:    to,
		RateDate:    f.rateDate,
		Rate:        f.rate,
		Source:      f.source,
	}, nil
}

// assertExactKeySet decodes body as a top-level JSON object and fails unless
// its key set is EXACTLY want (order-independent). A substring/jsonHasKey
// check alone proves a named key's absence but says nothing about an
// unexpected one sneaking in next to it -- verified by mutation (fix round
// 1, I3): adding an unconditional new key to an unconverted response passed
// every one of this package's prior "no new keys" checks. Comparing the
// full sorted key set is what catches that.
func assertExactKeySet(t *testing.T, body string, want []string) {
	t.Helper()
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatalf("decode: %v", err)
	}
	got := make([]string, 0, len(m))
	for k := range m {
		got = append(got, k)
	}
	sort.Strings(got)
	wantSorted := append([]string(nil), want...)
	sort.Strings(wantSorted)
	if !reflect.DeepEqual(got, wantSorted) {
		t.Errorf("response key set = %v, want exactly %v", got, wantSorted)
	}
}

// C2: the currencies this API will accept in ?display_currency= and the
// currencies the FX scheduler actually holds rates for must be the same set.
//
// They were two hand-written lists until 2026-12-25 and had already diverged.
// Both now derive from currency.DisplayCurrencies, and this test is what
// keeps them derived -- it fails if anyone reintroduces a literal here, or
// offers a currency no synced pair can produce.
func TestEveryAcceptedDisplayCurrencyHasSyncedRates(t *testing.T) {
	for _, c := range currency.DisplayCurrencies {
		if normalizeDisplayCurrency(c) != c {
			t.Errorf("display currency %q is offered by the product but rejected by this API", c)
		}

		reachable := false
		for _, p := range currency.SyncPairs() {
			if p.Quote == c {
				reachable = true
				break
			}
		}
		if !reachable {
			t.Errorf("this API accepts display_currency=%s but no synced pair quotes it: "+
				"every request for it 503s", c)
		}
	}

	// And nothing outside that set is accepted -- the accept-list direction.
	for _, c := range []string{"EUR", "GBP", "CAD", "AUD", "usd", "XXX"} {
		if normalizeDisplayCurrency(c) != "" {
			t.Errorf("normalizeDisplayCurrency(%q) = %q, want \"\": it is not an offered option",
				c, normalizeDisplayCurrency(c))
		}
	}
}

// Every settlement currency the scheduler syncs FROM must be convertible into
// every offered display currency, in that direction. Converter does a direct
// pair lookup with no inversion, so "we sync USD/EUR" does not give us
// EUR->USD -- the exact gap that 503'd a EUR-settled partner who chose USD.
func TestEverySettlementCurrencyCanReachEveryOfferedDisplayCurrency(t *testing.T) {
	for _, from := range currency.SettlementCurrencies {
		for _, to := range currency.DisplayCurrencies {
			if from == to {
				continue // identity: Converter short-circuits, no rate needed
			}
			found := false
			for _, p := range currency.SyncPairs() {
				if p.Base == from && p.Quote == to {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("%s -> %s has no synced pair: a %s-settled partner choosing %s "+
					"gets a permanent 503", from, to, from, to)
			}
		}
	}
}
