package external

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"time"

	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/currency"
)

// frankfurterSource identifies every rate this client produces, so a row can
// always be traced back to the feed that published it.
const frankfurterSource = "frankfurter/ecb"

// frankfurterDateLayout is the date format Frankfurter uses both in requests
// (the /v1/<from>..<to> path) and as the keys of the "rates" object in its
// response. Parsed in UTC: a rate_date is a calendar day, not an instant, and
// treating it as local time would let it drift across a date line.
const frankfurterDateLayout = "2006-01-02"

// frankfurterRangeResponse is the shape of a GET /v1/<from>..<to> response.
//
// Deliberately NOT the single-date shape (`"date":"...","rates":{"INR":92.89}}`)
// — FetchRange always requests a range, even a one-day one, so there is only
// one response shape to parse.
type frankfurterRangeResponse struct {
	Base      string                        `json:"base"`
	StartDate string                        `json:"start_date"`
	EndDate   string                        `json:"end_date"`
	Rates     map[string]map[string]float64 `json:"rates"`
}

// FrankfurterClient fetches ECB daily reference rates from api.frankfurter.dev.
type FrankfurterClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewFrankfurterClient builds a client against baseURL using httpClient.
//
// baseURL is injectable so tests can point it at an httptest.NewServer instead
// of the real API — this package must never touch the network in a test.
func NewFrankfurterClient(baseURL string, httpClient *http.Client) *FrankfurterClient {
	return &FrankfurterClient{baseURL: baseURL, httpClient: httpClient}
}

// FetchRange returns every published rate for base->quote with rate_date in
// [from, to]. Weekends and holidays are absent from Frankfurter's response,
// not carried forward, so the result may have fewer rows than days in the
// range — that is a correct, successful result, not a partial failure.
func (c *FrankfurterClient) FetchRange(ctx context.Context, base, quote string, from, to time.Time) ([]currency.Rate, error) {
	url := fmt.Sprintf("%s/v1/%s..%s?base=%s&symbols=%s",
		c.baseURL,
		from.Format(frankfurterDateLayout),
		to.Format(frankfurterDateLayout),
		base,
		quote,
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("building frankfurter request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("calling frankfurter: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading frankfurter response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("frankfurter returned status %d: %s", resp.StatusCode, string(body))
	}

	var parsed frankfurterRangeResponse
	// A decode error here must surface as an error, not an empty slice: "the
	// API returned nothing" (legitimately, an all-holiday range) and "we could
	// not read what the API sent" are opposite answers, and a sync job needs
	// to tell them apart to know whether to retry.
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decoding frankfurter response: %w", err)
	}

	rows := make([]currency.Rate, 0, len(parsed.Rates))
	observedAt := time.Now().UTC()

	for dateStr, rateByQuote := range parsed.Rates {
		// THE CRITICAL REQUIREMENT: key every row off this date string — the
		// response's own date for this entry — never off the `from`/`to` the
		// caller asked for. Frankfurter does not error on a date it has no
		// rate for; it silently substitutes the nearest EARLIER published
		// date and reports that real date here. Labeling a row with the
		// requested date instead would record Friday's rate as Monday's, and
		// every downstream staleness check would then compare a date to
		// itself and always pass.
		rateDate, err := time.ParseInLocation(frankfurterDateLayout, dateStr, time.UTC)
		if err != nil {
			return nil, fmt.Errorf("parsing rate date %q: %w", dateStr, err)
		}

		rateValue, ok := rateByQuote[quote]
		if !ok {
			// Skip, don't zero. A missing quote entry recorded as 0 would
			// convert every amount that uses it to nothing — a defect the
			// rest of this sync pipeline has already removed once elsewhere
			// (see ADR-067 / CLAUDE.md).
			zap.L().Warn("frankfurter range entry missing requested quote currency",
				zap.String("date", dateStr),
				zap.String("base", base),
				zap.String("quote", quote),
			)
			continue
		}

		rows = append(rows, currency.Rate{
			Base:       base,
			Quote:      quote,
			RateDate:   rateDate,
			Rate:       rateValue,
			Source:     frankfurterSource,
			ObservedAt: observedAt,
		})
	}

	sort.Slice(rows, func(i, j int) bool {
		return rows[i].RateDate.Before(rows[j].RateDate)
	})

	return rows, nil
}
