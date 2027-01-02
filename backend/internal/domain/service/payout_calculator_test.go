package service

import (
	"testing"
	"time"
)

func d(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// TestPayoutCalculator_WindowFor pins the Shopify payout calendar (F150, corrected
// 2027-01-02) at its boundaries: the 1st, the 15th/16th split (both sides), the last day
// of 28/29/30/31-day months, and leap-year February at both ends.
//
// Mutation check: shifting the "day < 16" boundary by one day in WindowFor must make one
// of these named cases fail. Do not relax this to a property-only test — the exact
// Start/End/PayDate values are the point.
func TestPayoutCalculator_WindowFor(t *testing.T) {
	calc := NewPayoutCalculator()

	tests := []struct {
		name      string
		date      time.Time
		wantStart time.Time
		wantEnd   time.Time
		wantPay   time.Time
	}{
		{
			// 1st of the month: window A (1st-15th).
			name:      "first_of_month_window_A",
			date:      d(2026, time.June, 1),
			wantStart: d(2026, time.June, 1),
			wantEnd:   d(2026, time.June, 15),
			wantPay:   d(2026, time.June, 16),
		},
		{
			// 15th: last day still in window A. Shifting the "day < 16" boundary down
			// would put this in window B instead, with a different (later) pay date.
			name:      "fifteenth_boundary_still_window_A",
			date:      d(2026, time.June, 15),
			wantStart: d(2026, time.June, 1),
			wantEnd:   d(2026, time.June, 15),
			wantPay:   d(2026, time.June, 16),
		},
		{
			// 16th: first day of window B. Shifting the "day < 16" boundary up would put
			// this back in window A instead, with a different (earlier) pay date.
			name:      "sixteenth_boundary_window_B",
			date:      d(2026, time.June, 16),
			wantStart: d(2026, time.June, 16),
			wantEnd:   d(2026, time.June, 30),
			wantPay:   d(2026, time.July, 1),
		},
		{
			// Last day of a 28-day (non-leap) February: window B, pays March 1.
			name:      "last_day_28_day_month_window_B",
			date:      d(2026, time.February, 28),
			wantStart: d(2026, time.February, 16),
			wantEnd:   d(2026, time.February, 28),
			wantPay:   d(2026, time.March, 1),
		},
		{
			// 16th of a 28-day (non-leap) February: first day of window B.
			name:      "sixteenth_nonleap_february_window_B",
			date:      d(2026, time.February, 16),
			wantStart: d(2026, time.February, 16),
			wantEnd:   d(2026, time.February, 28),
			wantPay:   d(2026, time.March, 1),
		},
		{
			// Leap-year February's last day (the 29th, which only exists in a leap
			// year): window B, pays March 1 — proves End tracks the real last day of
			// the month, not a fixed day number.
			name:      "leap_year_february_last_day_window_B",
			date:      d(2024, time.February, 29),
			wantStart: d(2024, time.February, 16),
			wantEnd:   d(2024, time.February, 29),
			wantPay:   d(2024, time.March, 1),
		},
		{
			// Window A anchored in the same leap-year February, to prove the 1st-15th
			// arm is unaffected by the month's length.
			name:      "leap_year_february_window_A",
			date:      d(2024, time.February, 1),
			wantStart: d(2024, time.February, 1),
			wantEnd:   d(2024, time.February, 15),
			wantPay:   d(2024, time.February, 16),
		},
		{
			// Last day of a 30-day month (April): window B, pays May 1.
			name:      "last_day_30_day_month_window_B",
			date:      d(2026, time.April, 30),
			wantStart: d(2026, time.April, 16),
			wantEnd:   d(2026, time.April, 30),
			wantPay:   d(2026, time.May, 1),
		},
		{
			// Last day of a 31-day month (January): window B, pays February 1.
			name:      "last_day_31_day_month_window_B",
			date:      d(2026, time.January, 31),
			wantStart: d(2026, time.January, 16),
			wantEnd:   d(2026, time.January, 31),
			wantPay:   d(2026, time.February, 1),
		},
		{
			// December window B rolls the pay date into January of the NEXT year.
			name:      "december_window_B_rolls_into_next_year",
			date:      d(2026, time.December, 20),
			wantStart: d(2026, time.December, 16),
			wantEnd:   d(2026, time.December, 31),
			wantPay:   d(2027, time.January, 1),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := calc.WindowFor(tc.date)
			if !got.Start.Equal(tc.wantStart) {
				t.Errorf("Start = %v, want %v", got.Start, tc.wantStart)
			}
			if !got.End.Equal(tc.wantEnd) {
				t.Errorf("End = %v, want %v", got.End, tc.wantEnd)
			}
			if !got.PayDate.Equal(tc.wantPay) {
				t.Errorf("PayDate = %v, want %v", got.PayDate, tc.wantPay)
			}
		})
	}
}

// TestPayoutCalculator_WindowFor_IgnoresTimeOfDayAndZone proves a caller does not need
// to pre-truncate: a non-UTC, non-midnight timestamp on a given calendar day lands in
// the same window as the truncated UTC version of that day.
func TestPayoutCalculator_WindowFor_IgnoresTimeOfDayAndZone(t *testing.T) {
	calc := NewPayoutCalculator()

	loc := time.FixedZone("UTC-5", -5*60*60)
	messy := time.Date(2026, time.June, 15, 23, 30, 0, 0, loc) // 2026-06-16 04:30 UTC
	clean := d(2026, time.June, 16)

	got := calc.WindowFor(messy)
	want := calc.WindowFor(clean)
	if !got.Start.Equal(want.Start) || !got.End.Equal(want.End) || !got.PayDate.Equal(want.PayDate) {
		t.Errorf("WindowFor(%v) = %+v, want %+v (same as truncated UTC day %v)", messy, got, want, clean)
	}
}

// TestPayoutWindow_Label proves the label is not a bare "YYYY-MM" month string — that
// was the F150 defect in Payout History's grouping key.
func TestPayoutWindow_Label(t *testing.T) {
	w := PayoutWindow{Start: d(2026, time.June, 16), End: d(2026, time.June, 30)}
	want := "2026-06-16 to 2026-06-30"
	if got := w.Label(); got != want {
		t.Errorf("Label() = %q, want %q", got, want)
	}
}

// TestPayoutCalculator_WindowFor_PartitionsEveryMonth walks every day of several months
// (including leap-year February) and checks the two windows are contiguous, cover the
// whole month with no gaps or overlaps, and that every day's window contains that day.
func TestPayoutCalculator_WindowFor_PartitionsEveryMonth(t *testing.T) {
	calc := NewPayoutCalculator()
	months := []struct {
		year  int
		month time.Month
	}{
		{2026, time.January},  // 31 days
		{2026, time.April},    // 30 days
		{2026, time.February}, // 28 days (non-leap)
		{2024, time.February}, // 29 days (leap)
	}

	for _, m := range months {
		first := d(m.year, m.month, 1)
		last := first.AddDate(0, 1, -1)

		seen := map[string]bool{}
		for day := first; !day.After(last); day = day.AddDate(0, 0, 1) {
			w := calc.WindowFor(day)
			if day.Before(w.Start) || day.After(w.End) {
				t.Errorf("%v: window [%v, %v] does not contain the day itself", day, w.Start, w.End)
			}
			if w.Start.Before(first) || w.End.After(last) {
				t.Errorf("%v: window [%v, %v] escapes the month [%v, %v]", day, w.Start, w.End, first, last)
			}
			seen[w.Label()] = true
		}

		// Exactly two windows per month (F150, corrected 2027-01-02), and together
		// they must cover the whole month: every day above mapped into one of them
		// without escaping [first, last], so two distinct, in-month windows covering
		// every day means no gap and no overlap.
		if len(seen) != 2 {
			t.Errorf("%s %d: got %d distinct windows, want exactly 2: %v", m.month, m.year, len(seen), seen)
		}
	}
}
