package service

import "time"

// Shopify's partner payout calendar (F150).
//
// Observed in four real payout exports from the owner's own Partner account,
// 2027-01-02 — not a secondhand summary, and not the Shopify Help Center either. This
// calculator previously implemented the calendar described on
// https://help.shopify.com/en/partners/partner-program/getting-paid (1st-10th /
// 11th-to-5th-last-day windows, each paid 5 business days after a reference date). That
// description is wrong. The four exports (`october-1-2026` … `november-16-2026`, 4,183
// rows, 1,155 shops — see
// docs/superpowers/specs/2027-01-02-payout-reconciliation-design.md, Finding 1) show:
//
//   - Exactly two payout periods per month: the 1st to the 15th, and the 16th to the
//     last day of the month.
//   - `Payout Date` is exactly the period's end boundary, at 00:00:00 UTC, with NO lag:
//     observed values are 2026-10-16, 2026-11-01, 2026-11-16, 2026-12-01, each matching
//     its period's end with zero business days added.
//   - Charge creation times form clean half-open ranges, `[16th 00:00 UTC, 1st 00:00
//     UTC)` and `[1st 00:00 UTC, 16th 00:00 UTC)` — non-overlapping and exhaustive.
//
// So there is no business-day math here, no bank-holiday calendar to not-have, and no
// "5th last day of the month" boundary that shifts with month length. The pay date IS
// the window's end boundary, one calendar day later.
//
// One thing the exports do NOT resolve, decided here without a source:
//
//   - Timezone of the day boundaries: the exports are consistent with UTC, matching
//     every other date boundary already in this codebase (valueobject.DateRange /
//     truncateToDay, report date-range parsing), so this calculator keeps truncating to
//     UTC calendar days.
//
// PayoutWindow is the Shopify payout period a charge date falls into, and that period's
// pay date.
type PayoutWindow struct {
	// Start and End bound the window (UTC, inclusive, truncated to the day).
	Start time.Time
	End   time.Time

	// PayDate is the date Shopify pays out this window's earnings: the window's end
	// boundary plus one day (observed in four real payout exports, 2027-01-02 — see
	// package doc). It is not named "Estimated" anymore — there is no lag or
	// bank-holiday uncertainty left to hedge against, and this is Shopify's actual
	// payout date for the window, not a guess at it.
	//
	// It is still not an unconditional guarantee: Shopify's $25-per-activity-type
	// minimum can defer a payout into a later window if that window's earnings for an
	// activity type don't clear the threshold (see PayoutCalculator doc). This
	// calculator does not model that carry-forward — it is a pure function of a single
	// charge date, with no running-balance state — so PayDate can be later than this
	// for a store whose balance hasn't cleared $25, but it is never earlier, and for
	// any store that has cleared $25 in a window, this is the exact date.
	PayDate time.Time
}

// Label renders the window as "YYYY-MM-DD to YYYY-MM-DD" — deliberately not a bare
// "YYYY-MM" month, because a payout window does not align with a calendar month: every
// month splits into two separate windows with two different pay dates (F150).
func (w PayoutWindow) Label() string {
	return w.Start.Format("2006-01-02") + " to " + w.End.Format("2006-01-02")
}

// PayoutCalculator maps a charge date to the Shopify payout window it falls into (see
// package doc for the confirmed calendar) and that window's pay date.
//
// It does NOT model the $25-per-activity-type minimum. Modeling it correctly needs a
// running per-app, per-activity-type balance carried across periods — a different kind
// of input than "one charge date" — and this calculator is deliberately a pure function
// of a date, with no repository or running-state dependency. Report handlers calling
// this get an OPTIMISTIC pay date: real if the window clears $25 for that activity
// type, deferred to a later window if it doesn't. See PayoutWindow.PayDate.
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

	firstOfMonth := dateInMonth(year, month, 1)
	lastOfMonth := firstOfMonth.AddDate(0, 1, -1)

	if day < 16 {
		// [1st, 16th) — pays on the 16th.
		return PayoutWindow{
			Start:   firstOfMonth,
			End:     dateInMonth(year, month, 15),
			PayDate: dateInMonth(year, month, 16),
		}
	}

	// [16th, next 1st) — pays on the 1st of the following month.
	return PayoutWindow{
		Start:   dateInMonth(year, month, 16),
		End:     lastOfMonth,
		PayDate: firstOfMonth.AddDate(0, 1, 0),
	}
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
