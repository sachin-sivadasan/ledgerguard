package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeRates struct {
	rate *Rate
	err  error
	// asked records the date the converter looked up, so a test can prove WHICH
	// date was used rather than only what came back.
	asked []time.Time
}

func (f *fakeRates) LatestOnOrBefore(_ context.Context, base, quote string, date time.Time) (*Rate, error) {
	f.asked = append(f.asked, date)
	if f.err != nil {
		return nil, f.err
	}
	return f.rate, nil
}

func day(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// The rate a Sunday charge uses is Friday's, and the row must say so.
//
// FX markets close at weekends and on holidays, so there is no Sunday rate to
// find — not a gap to interpolate, an absence. Carrying the real rate_date is
// what lets a reader tell a carried-forward conversion from a same-day one.
func TestConvertFlow_UsesTheLastTradingDayAndReportsIt(t *testing.T) {
	friday := day(2026, 12, 18)
	sunday := day(2026, 12, 20)
	rates := &fakeRates{rate: &Rate{
		Base: "USD", Quote: "INR", RateDate: friday, Rate: 83.2, Source: "frankfurter/ecb",
	}}

	got, err := NewCurrencyConverter(rates).ConvertFlow(
		context.Background(), 10000, "USD", "INR", sunday)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}

	if !got.RateDate.Equal(friday) {
		t.Errorf("rate_date = %s, want Friday %s. A converted figure that does not "+
			"carry the date of the rate behind it can be rendered as if it were native.",
			got.RateDate.Format("2006-01-02"), friday.Format("2006-01-02"))
	}
	if got.AmountCents != 832000 {
		t.Errorf("amount = %d, want 832000", got.AmountCents)
	}
	if got.Source == "" {
		t.Error("the conversion reports no source")
	}
}

// The single most important behaviour here.
//
// Frankfurter never errors on an absent date — it returns the nearest EARLIER
// rate with no warning. So a sync job that died in March keeps answering, and
// every converted figure looks current. A bound turns that into an error.
func TestConvert_RefusesWhenTheRateIsTooStale(t *testing.T) {
	rates := &fakeRates{rate: &Rate{
		Base: "USD", Quote: "INR", RateDate: day(2026, 3, 1), Rate: 83.2, Source: "frankfurter/ecb",
	}}

	_, err := NewCurrencyConverter(rates).ConvertFlow(
		context.Background(), 10000, "USD", "INR", day(2026, 12, 25))

	if !errors.Is(err, ErrRateTooStale) {
		t.Fatalf("err = %v, want ErrRateTooStale.\n"+
			"A rate nine months old must not silently become today's figure — that is "+
			"the failure mode a dead sync job produces, and it is invisible without "+
			"this check.", err)
	}
}

// A four-day holiday gap is normal and must still convert.
func TestConvert_AcceptsAHolidayGap(t *testing.T) {
	rates := &fakeRates{rate: &Rate{
		Base: "USD", Quote: "INR", RateDate: day(2026, 4, 2), Rate: 83.2, Source: "frankfurter/ecb",
	}}

	if _, err := NewCurrencyConverter(rates).ConvertFlow(
		context.Background(), 10000, "USD", "INR", day(2026, 4, 6)); err != nil {
		t.Errorf("a 4-day gap (Good Friday to Easter Monday) must convert: %v", err)
	}
}

// "" is what this system now says when it does not know the unit. Guessing one
// here would reintroduce the sentinel defect at the last possible moment.
func TestConvert_RefusesAnUnknownCurrency(t *testing.T) {
	rates := &fakeRates{rate: &Rate{RateDate: day(2026, 12, 25), Rate: 1}}
	c := NewCurrencyConverter(rates)

	if _, err := c.ConvertFlow(context.Background(), 100, "", "INR", day(2026, 12, 25)); err == nil {
		t.Error("an unknown SOURCE currency converted without error")
	}
	if _, err := c.ConvertFlow(context.Background(), 100, "USD", "", day(2026, 12, 25)); err == nil {
		t.Error("an unknown TARGET currency converted without error")
	}
	if len(rates.asked) != 0 {
		t.Error("it consulted the rate table for an unknown currency")
	}
}

// Same currency needs no rate, and must not require one: a missing USD/USD row
// would otherwise fail a request that needed no conversion at all.
func TestConvert_SameCurrencyDoesNotTouchTheRateTable(t *testing.T) {
	rates := &fakeRates{err: ErrRateUnavailable}

	got, err := NewCurrencyConverter(rates).ConvertFlow(
		context.Background(), 12345, "USD", "USD", day(2026, 12, 25))
	if err != nil {
		t.Fatalf("same-currency conversion failed: %v", err)
	}
	if got.AmountCents != 12345 {
		t.Errorf("amount = %d, want it unchanged", got.AmountCents)
	}
	if len(rates.asked) != 0 {
		t.Error("it consulted the rate table to convert a currency into itself")
	}
}

// Run-rates take ONE rate for the period, not each row's own date.
//
// MRR is each store's LAST recurring charge. Converting each at its own charge
// date would price one figure in as many historical rates as there are stores,
// and move it when a store's billing day rolls over rather than when anything
// happened.
func TestConvertAtPeriodEnd_LooksUpThePeriodEndNotTheRowDate(t *testing.T) {
	periodEnd := day(2026, 12, 31)
	rates := &fakeRates{rate: &Rate{
		Base: "USD", Quote: "INR", RateDate: day(2026, 12, 31), Rate: 83.2, Source: "frankfurter/ecb",
	}}

	if _, err := NewCurrencyConverter(rates).ConvertAtPeriodEnd(
		context.Background(), 10000, "USD", "INR", periodEnd); err != nil {
		t.Fatalf("convert: %v", err)
	}

	if len(rates.asked) != 1 || !rates.asked[0].Equal(periodEnd) {
		t.Errorf("looked up %v, want exactly the period end %s",
			rates.asked, periodEnd.Format("2006-01-02"))
	}
}

// Rounding, not truncation: truncation biases every figure downward, and across
// a report of hundreds of rows that is a visible shortfall.
//
// The rate here is 1.006, not 1.005. 1.005 is not exactly representable in
// float64 — it is stored as 1.00499… — so 100 × 1.005 is 100.4999… and rounds
// DOWN, correctly. The first version of this test asserted 101 for that case
// and failed, which looked like a truncation bug and was a test sitting exactly
// on a representation boundary. Documented in the converter: an amount landing
// precisely on a half-cent may round either way, and anything reconciled against
// a statement would need decimal arithmetic.
func TestConvert_RoundsRatherThanTruncating(t *testing.T) {
	rates := &fakeRates{rate: &Rate{
		Base: "USD", Quote: "INR", RateDate: day(2026, 12, 25), Rate: 1.006, Source: "x",
	}}
	c := NewCurrencyConverter(rates)

	got, _ := c.ConvertFlow(context.Background(), 100, "USD", "INR", day(2026, 12, 25))
	if got.AmountCents != 101 { // 100 * 1.006 = 100.6 -> 101
		t.Errorf("amount = %d, want 101 (rounded, not truncated to 100)", got.AmountCents)
	}

	neg, _ := c.ConvertFlow(context.Background(), -100, "USD", "INR", day(2026, 12, 25))
	if neg.AmountCents != -101 {
		t.Errorf("negative amount = %d, want -101 — a refund must round the same "+
			"magnitude as the charge it reverses, or they stop netting out", neg.AmountCents)
	}
}
