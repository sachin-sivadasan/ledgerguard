package service

import "time"

// Shopify's partner payout calendar (F150).
//
// Confirmed 2027-01-02 against the official Shopify Help Center — not a secondhand
// summary — quoting both pages verbatim:
//
//   - "For earnings accrued between the 1st to and including the 10th of the month,
//     payment occurs 5 business days after the 15th day of the month."
//   - "For earnings accrued between the 11th to and including the 5th last day of the
//     month, payment occurs 5 business days after the last day of the month."
//   - "For earnings accrued during the last 5 days of the month, payment occurs 5
//     business days after the 15th day of the following month."
//     (https://help.shopify.com/en/partners/partner-program/getting-paid)
//   - "Your account balance must reach $25 USD before Shopify issues a payout. Balances
//     under $25 USD carry forward." / "Referral and sales earnings are calculated
//     separately. If you meet the threshold for referral earnings but not for sales
//     earnings, then you still receive your referral earnings, while sales earnings
//     continue to accumulate until they meet the threshold."
//     (https://help.shopify.com/en/partners/help-support/faq/earnings)
//
// That confirms all five specifics the research spike claimed, including the one that
// read like a guess: the "last 5 days" window does not get its own pay date — it is
// folded into the FOLLOWING month's 1st-10th window and paid on that window's date (5
// business days after the 15th of the following month). This calculator implements the
// boundary the docs actually state — "11th to the 5th-last-day" / "remaining days" — not
// a literal "last 5 days" count, because those two can disagree by a day depending on
// the month length, and the docs' own boundary wording is the one both halves agree on.
//
// Two things the docs do NOT say, decided here without a source:
//
//   - Timezone of the day boundaries: unstated by Shopify. This calculator truncates to
//     UTC calendar days, matching every other date boundary already in this codebase
//     (valueobject.DateRange / truncateToDay, report date-range parsing). This repo has
//     already been bitten once by a client-local-time vs. server-UTC mismatch on a date
//     range, so this choice is explicit rather than incidental — but it remains a
//     documented assumption, not a confirmed fact about Shopify's payout system.
//   - Which country's bank holidays make a day not a "business day": unstated. See
//     addBusinessDays below — this calculator only skips Saturday/Sunday.
//
// PayoutWindow is the Shopify payout period a charge date falls into, and this
// calculator's ESTIMATE of when that period's earnings are disbursed.
type PayoutWindow struct {
	// Start and End bound the window (UTC, inclusive, truncated to the day).
	Start time.Time
	End   time.Time

	// EstimatedPayDate is when the window's earnings are expected to be paid out.
	// Deliberately named "Estimated", not "PayDate": it is a lower bound, not a
	// guarantee, for two reasons documented on PayoutCalculator —
	//   1. no bank-holiday calendar (see package doc above): a holiday between the
	//      window's anchor date and the 5th business day pushes the true date later;
	//   2. no $25-per-activity-type minimum modeling: if the window's actual earnings
	//      for that activity type don't clear $25, Shopify holds the money into the
	//      NEXT window and the true pay date is later still.
	// The true pay date is therefore never earlier than EstimatedPayDate, but can be
	// later. Callers must present it as an estimate, not a fact.
	EstimatedPayDate time.Time
}

// Label renders the window as "YYYY-MM-DD to YYYY-MM-DD" — deliberately not a bare
// "YYYY-MM" month, because a payout window does not align with a calendar month: every
// month splits into up to three separate windows with three different pay dates (F150).
func (w PayoutWindow) Label() string {
	return w.Start.Format("2006-01-02") + " to " + w.End.Format("2006-01-02")
}

// PayoutCalculator maps a charge date to the Shopify payout window it falls into (see
// package doc for the confirmed calendar) and that window's estimated pay date.
//
// It does NOT model the $25-per-activity-type minimum. Modeling it correctly needs a
// running per-app, per-activity-type balance carried across periods — a different kind
// of input than "one charge date" — and this calculator is deliberately a pure function
// of a date, with no repository or running-state dependency. Report handlers calling
// this get an OPTIMISTIC pay date: real if the window clears $25 for that activity
// type, too early by one window if it doesn't. See PayoutWindow.EstimatedPayDate.
type PayoutCalculator struct{}

// NewPayoutCalculator constructs a PayoutCalculator.
func NewPayoutCalculator() *PayoutCalculator {
	return &PayoutCalculator{}
}

// WindowFor returns the Shopify payout window the given date falls into. date is
// treated as a calendar day in UTC; any time-of-day or other-zone component is
// discarded, so a caller does not need to pre-truncate.
func (c *PayoutCalculator) WindowFor(date time.Time) PayoutWindow {
	date = truncateToDayUTC(date)
	year, month, day := date.Date()

	firstOfMonth := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	lastOfMonth := firstOfMonth.AddDate(0, 1, -1)
	// "5th last day": e.g. a 30-day month's 5th-last-day is the 26th (30, 29, 28, 27, 26).
	fifthLastDay := lastOfMonth.Day() - 4

	switch {
	case day <= 10:
		start := firstOfMonth
		end := dateInMonth(year, month, 10)
		fifteenth := dateInMonth(year, month, 15)
		return PayoutWindow{Start: start, End: end, EstimatedPayDate: addBusinessDays(fifteenth, 5)}

	case day <= fifthLastDay:
		start := dateInMonth(year, month, 11)
		end := dateInMonth(year, month, fifthLastDay)
		return PayoutWindow{Start: start, End: end, EstimatedPayDate: addBusinessDays(lastOfMonth, 5)}

	default:
		// Rolls into next month's 1st-10th window and pays on that window's date.
		start := dateInMonth(year, month, fifthLastDay+1)
		end := lastOfMonth
		nextMonthFifteenth := dateInMonth(year, month, 15).AddDate(0, 1, 0)
		return PayoutWindow{Start: start, End: end, EstimatedPayDate: addBusinessDays(nextMonthFifteenth, 5)}
	}
}

// addBusinessDays steps forward n business days (Mon-Fri) from start, not counting
// start itself, skipping Saturday/Sunday. No bank-holiday calendar — see package doc.
func addBusinessDays(start time.Time, n int) time.Time {
	d := start
	for added := 0; added < n; {
		d = d.AddDate(0, 0, 1)
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			added++
		}
	}
	return d
}

// dateInMonth builds a UTC day-truncated date for the given year/month/day.
func dateInMonth(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// truncateToDayUTC normalizes a time to the start of its UTC calendar day.
func truncateToDayUTC(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
