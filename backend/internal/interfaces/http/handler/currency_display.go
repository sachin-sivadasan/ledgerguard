package handler

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/currency"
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
)

// requestedDisplayCurrency reads ?display_currency=, trimmed. "" means the
// caller wants native figures -- today's behaviour, unchanged.
func requestedDisplayCurrency(r *http.Request) string {
	return strings.TrimSpace(r.URL.Query().Get(displayCurrencyParam))
}

// writeCurrencyUnavailable responds 503 for any of the ways a requested
// conversion cannot be honoured. It is the ONLY response a handler may send
// once display_currency is non-empty and conversion cannot proceed -- never a
// 200 with native numbers under the requested label.
func writeCurrencyUnavailable(w http.ResponseWriter, message string) {
	writeJSONError(w, http.StatusServiceUnavailable, message)
}
