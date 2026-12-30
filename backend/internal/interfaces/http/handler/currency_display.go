package handler

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/currency"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

// displayCurrencyParam is the query parameter a client uses to ask for a
// response in a currency other than the one it is stored in. Absent or empty
// means no conversion -- the default that keeps every existing client working
// unchanged (Task 4e brief).
const displayCurrencyParam = "display_currency"

// CurrencyConverter is the conversion capability a handler consumes at
// response assembly -- the only place conversion is allowed to happen. The
// ledger rebuild and every domain service are guarded against importing
// internal/domain/currency at all
// (internal/domain/service.TestConversionNeverEntersTheReplay); handlers
// depend on this narrow interface rather than *currency.Converter directly so
// a test can fake it with no database and no network.
type CurrencyConverter interface {
	// ConvertFlow converts a realised amount (earnings, fees) at the rate of
	// its own transaction date.
	ConvertFlow(ctx context.Context, cents int64, from, to string, transactionDate time.Time) (*currency.Converted, error)
	// ConvertAtPeriodEnd converts a run-rate or point-in-time balance (MRR,
	// revenue-at-risk) at one rate for the whole period/response.
	ConvertAtPeriodEnd(ctx context.Context, cents int64, from, to string, periodEnd time.Time) (*currency.Converted, error)
}

// Error messages used verbatim by every handler that honours
// ?display_currency=, so the failure mode reads the same everywhere a
// conversion is requested and refused. Always 503: a conversion failure is an
// error, never a silent fallback to native figures mislabelled with the
// requested currency (brief req. 3-4).
const (
	msgCurrencyConverterUnavailable = "currency conversion is not available right now"
	msgSourceCurrencyUnknown        = "cannot convert: the source currency for this report is unknown"
	msgExchangeRateUnavailable      = "exchange rate unavailable for the requested display currency"
	// msgMixedSourceCurrency is 503'd when the underlying rows do not all
	// share one currency (some unknown, or genuinely different currencies).
	// Converting every row at one row's rate would silently re-price the
	// others under a currency they were never denominated in -- the worst
	// outcome this feature exists to avoid (fix round 1, C1) -- so a mixed
	// or partially-unknown set refuses the whole report rather than convert
	// it partially or incorrectly.
	msgMixedSourceCurrency = "cannot convert: this report mixes more than one source currency"

	// msgMixedCurrencyNative is 503'd on the NATIVE (no ?display_currency=)
	// path when the underlying rows genuinely contain more than one known
	// currency (F27). Without this guard, buildMRRReport/buildEarningsReport
	// sum cents across all of them and label the total with whichever
	// currency the first row happened to carry — a confidently wrong number,
	// not an honestly unlabelled one. This mirrors the ?display_currency=
	// guard above (msgMixedSourceCurrency) rather than converting (which
	// would invent a rate for currencies no one asked to convert) or
	// splitting into per-currency buckets (a child-table redesign, logged in
	// future.md, out of scope here — see docs/derivations/money-and-currency.md
	// ⑤ Detail). Deliberately narrower than the conversion guard: a set that
	// is ENTIRELY unknown (no known currencies at all) is not refused here —
	// reportCurrency already renders that honestly as "" (no symbol), which
	// is correct for a single real-but-unlabelled currency and does not sum
	// two different currencies into one total.
	msgMixedCurrencyNative = "this report mixes more than one currency and cannot be summed into one native total"
)

// isValidDisplayCurrency accepts native ("") plus every currency in
// currency.DisplayCurrencies -- the SAME list the FX sync scheduler derives
// its pairs from, so the set this API accepts and the set we hold rates for
// cannot drift apart. It was a hardcoded {"", "USD", "INR"} map until
// 2026-12-25, beside a hardcoded and already-divergent pair list in the
// scheduler.
//
// Anything else is either a historical artifact (the old USD/EUR/GBP/CAD/AUD
// dropdown, removed 2026-12-25 because nothing read it -- see
// user_preferences.go) or an unsupported value a caller should never be
// able to request a conversion into just by asking (fix round 2, C2).
func isValidDisplayCurrency(c string) bool {
	return c == "" || currency.IsDisplayCurrency(c)
}

// normalizeDisplayCurrency maps anything isValidDisplayCurrency rejects to
// "" (native) -- never guessed into a conversion, never passed to the rate
// lookup. Shared by every place a currency preference is READ, whether that
// preference came from a stored row (user_preferences.go) or a request
// parameter (requestedDisplayCurrency below).
func normalizeDisplayCurrency(c string) string {
	if isValidDisplayCurrency(c) {
		return c
	}
	return ""
}

// requestedDisplayCurrency reads ?display_currency=, trimmed and normalised.
// "" means the caller wants native figures -- today's behaviour, unchanged.
// An unsupported currency (anything isValidDisplayCurrency rejects) is
// treated the same as an absent one, rather than being passed to the rate
// lookup: this product offers exactly native/USD/INR, and a request for
// anything else is not a conversion failure, it is a request this feature
// was never asked to serve.
func requestedDisplayCurrency(r *http.Request) string {
	return normalizeDisplayCurrency(strings.TrimSpace(r.URL.Query().Get(displayCurrencyParam)))
}

// writeCurrencyUnavailable responds 503 for any of the ways a requested
// conversion cannot be honoured. It is the ONLY response a handler may send
// once display_currency is non-empty and conversion cannot proceed -- never a
// 200 with native numbers under the requested label.
func writeCurrencyUnavailable(w http.ResponseWriter, message string) {
	apierror.WriteStatus(w, http.StatusServiceUnavailable, message)
}
