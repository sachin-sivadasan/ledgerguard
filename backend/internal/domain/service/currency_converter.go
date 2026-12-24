package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"
)

var (
	// ErrRateUnavailable means no rate exists for the pair on or before the
	// requested date.
	ErrRateUnavailable = errors.New("no exchange rate available")

	// ErrRateTooStale means a rate exists but is older than the staleness bound.
	//
	// This is the single most important error in this package. Frankfurter never
	// errors on an absent date: asking for a day it has no rate for returns the
	// nearest EARLIER one, with its real date in the response and no warning.
	// Without a bound, a sync job that died in March would keep serving March's
	// rate in December, and every converted figure would look current.
	ErrRateTooStale = errors.New("exchange rate is too stale to use")
)

// maxRateStaleness bounds how far back a conversion may reach.
//
// Generous enough for a four-day TARGET gap (Good Friday to Easter Monday) plus
// a weekend, tight enough that a sync broken for a fortnight is an error rather
// than a quiet lie.
const maxRateStaleness = 10 * 24 * time.Hour

// Rate is one stored rate.
type Rate struct {
	Base       string
	Quote      string
	RateDate   time.Time
	Rate       float64
	Source     string
	ObservedAt time.Time
}

// FXRateReader reads rates. Implemented by the persistence layer.
type FXRateReader interface {
	// LatestOnOrBefore returns the newest-observed rate for the pair whose
	// rate_date is on or before date, or ErrRateUnavailable.
	LatestOnOrBefore(ctx context.Context, base, quote string, date time.Time) (*Rate, error)
}

// Converted is an amount with the basis that produced it.
//
// Never a bare number: a converted figure that travels without its rate_date
// can be rendered as if it were native, and then nobody can answer "converted
// at what?" six months later. Every caller is forced to carry the basis because
// the type gives them no way not to.
type Converted struct {
	AmountCents int64
	Currency    string
	RateDate    time.Time
	Rate        float64
	Source      string
}

// CurrencyConverter converts stored cent amounts for display.
//
// Display only. Converted figures are indicative: ECB publishes its reference
// rates "for information purposes only" and discourages transactional use, and
// a USD->INR rate here is a cross-rate derived through EUR. Nothing reconciled
// against a bank statement may use these (ADR-067).
type CurrencyConverter struct {
	rates FXRateReader
}

func NewCurrencyConverter(rates FXRateReader) *CurrencyConverter {
	return &CurrencyConverter{rates: rates}
}

// ConvertFlow converts a realised amount — an earning, fee, charge or refund —
// using the rate of the last trading day on or before its own transaction date.
//
// This is the correct rule for flows: the amount was realised at a moment, and
// the rate at that moment is what it was worth (IAS 21 / Ind AS 21 §21).
func (c *CurrencyConverter) ConvertFlow(
	ctx context.Context,
	cents int64,
	from, to string,
	transactionDate time.Time,
) (*Converted, error) {
	return c.convert(ctx, cents, from, to, transactionDate)
}

// ConvertAtPeriodEnd converts a run-rate or point-in-time balance — MRR,
// revenue-at-risk — using ONE rate for the whole period.
//
// Deliberately a separate method from ConvertFlow, so a caller has to choose.
// MRR is each store's LAST recurring charge, so converting every store at its
// own charge date would price one figure in as many historical rates as there
// are stores, and move it when a store's billing day rolls over rather than when
// anything happened. Closing rate at the reporting date is the standard
// treatment for a balance (IAS 21 §23).
func (c *CurrencyConverter) ConvertAtPeriodEnd(
	ctx context.Context,
	cents int64,
	from, to string,
	periodEnd time.Time,
) (*Converted, error) {
	return c.convert(ctx, cents, from, to, periodEnd)
}

func (c *CurrencyConverter) convert(
	ctx context.Context,
	cents int64,
	from, to string,
	asOf time.Time,
) (*Converted, error) {
	// An unknown source currency converts to nothing. "" is what the rest of
	// this system now says when it does not know the unit, and guessing one
	// here would reintroduce the sentinel defect at the last possible moment.
	if from == "" {
		return nil, fmt.Errorf("%w: source currency is unknown", ErrRateUnavailable)
	}
	if to == "" {
		return nil, fmt.Errorf("%w: target currency is unknown", ErrRateUnavailable)
	}

	// Same currency is not a conversion, and must not consult the rate table —
	// otherwise a missing USD→USD row would fail a request that needed no rate.
	if from == to {
		return &Converted{
			AmountCents: cents,
			Currency:    to,
			RateDate:    asOf,
			Rate:        1,
			Source:      "identity",
		}, nil
	}

	rate, err := c.rates.LatestOnOrBefore(ctx, from, to, asOf)
	if err != nil {
		return nil, err
	}

	if gap := asOf.Sub(rate.RateDate); gap > maxRateStaleness {
		return nil, fmt.Errorf("%w: newest rate for %s/%s on or before %s is from %s (%d days)",
			ErrRateTooStale, from, to,
			asOf.Format("2006-01-02"), rate.RateDate.Format("2006-01-02"),
			int(gap.Hours()/24))
	}

	return &Converted{
		// Rounded, not truncated: truncation biases every figure downward, and
		// across a report of hundreds of rows that is a visible shortfall.
		//
		// float64, deliberately. These figures are display-only (ADR-067) and a
		// rate times a cent count carries a relative error around 1e-16 — far
		// below one paisa on any amount this product will ever show. What it
		// does mean is that an amount landing EXACTLY on a half-cent may round
		// either way, because the rate itself is not exactly representable:
		// 1.005 is stored as 1.00499...  Anything reconciled against a bank
		// statement would need decimal arithmetic, and nothing here is.
		AmountCents: int64(math.Round(float64(cents) * rate.Rate)),
		Currency:    to,
		RateDate:    rate.RateDate,
		Rate:        rate.Rate,
		Source:      rate.Source,
	}, nil
}
