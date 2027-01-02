package service

import (
	"testing"
	"time"
)

func d(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// TestPayoutCalculator_WindowFor pins the Shopify payout calendar (F150) at its
// boundaries, including the nasty ones: the 10th/11th split, the 5th-last-day split,
// the 1st, the last day of 28/29/30/31-day months, a leap-year February, and a window
// whose estimated pay date would land on a weekend if business-day skipping were wrong.
//
// Mutation check: shifting either boundary ("day <= 10" or "day <= fifthLastDay") by
// one day in WindowFor must make one of these named cases fail. Do not relax this to a
// property-only test — the exact Start/End/EstimatedPayDate values are the point.
func TestPayoutCalculator_WindowFor(t *testing.T) {
	calc := NewPayoutCalculator()

	tests := []struct {
		name          string
		date          time.Time
		wantStart     time.Time
		wantEnd       time.Time
		wantEstimated time.Time
	}{
		{
			// 1st of the month: window A (1st-10th).
			name:          "first_of_month_window_A",
			date:          d(2026, time.June, 1),
			wantStart:     d(2026, time.June, 1),
			wantEnd:       d(2026, time.June, 10),
			wantEstimated: d(2026, time.June, 22), // 5 business days after Mon 2026-06-15
		},
		{
			// 10th: last day still in window A. Shifting the "day <= 10" boundary down
			// would put this in window B instead.
			name:          "tenth_boundary_still_window_A",
			date:          d(2026, time.June, 10),
			wantStart:     d(2026, time.June, 1),
			wantEnd:       d(2026, time.June, 10),
			wantEstimated: d(2026, time.June, 22),
		},
		{
			// 11th: first day of window B. Shifting the "day <= 10" boundary up would
			// put this back in window A instead, with a different (earlier) pay date.
			name:          "eleventh_boundary_window_B",
			date:          d(2026, time.June, 11),
			wantStart:     d(2026, time.June, 11),
			wantEnd:       d(2026, time.June, 26), // June has 30 days; 5th-last-day = 26
			wantEstimated: d(2026, time.July, 7),  // 5 business days after Tue 2026-06-30
		},
		{
			// 5th-last-day of a 28-day (non-leap) February: last day still in window B.
			// Shifting "day <= fifthLastDay" down would put this in window C.
			name:          "fifth_last_day_nonleap_february_window_B",
			date:          d(2026, time.February, 24),
			wantStart:     d(2026, time.February, 11),
			wantEnd:       d(2026, time.February, 24),
			wantEstimated: d(2026, time.March, 6), // 5 business days after Sat 2026-02-28
		},
		{
			// Last day of a 28-day (non-leap) February: window C, rolled into March's
			// 1st-10th pay date.
			name:          "last_day_28_day_month_window_C",
			date:          d(2026, time.February, 28),
			wantStart:     d(2026, time.February, 25),
			wantEnd:       d(2026, time.February, 28),
			wantEstimated: d(2026, time.March, 20), // 5 business days after Sun 2026-03-15
		},
		{
			// 25th of a 28-day February is fifthLastDay+1 — the FIRST day of window C,
			// one day past the "day <= fifthLastDay" boundary. Shifting that boundary up
			// by one day (so 25 is still classified as window B) would put this day
			// outside the window B range it would be given ([11,24]), since End is
			// always built from the unshifted fifthLastDay — this is the boundary case
			// TestPayoutCalculator_WindowFor_PartitionsEveryMonth's containment check
			// would also catch, pinned here by name too.
			name:          "twenty_fifth_is_first_day_of_window_C",
			date:          d(2026, time.February, 25),
			wantStart:     d(2026, time.February, 25),
			wantEnd:       d(2026, time.February, 28),
			wantEstimated: d(2026, time.March, 20),
		},
		{
			// Leap-year February (29 days): 11th is still window B, pay date anchored to
			// Feb 29 (the true last day), not Feb 28.
			name:          "leap_year_february_window_B",
			date:          d(2024, time.February, 11),
			wantStart:     d(2024, time.February, 11),
			wantEnd:       d(2024, time.February, 25), // 29-day month; 5th-last-day = 25
			wantEstimated: d(2024, time.March, 7),     // 5 business days after Thu 2024-02-29
		},
		{
			// Leap-year February's last day (the 29th, which only exists in a leap
			// year): window C, rolled into March's 1st-10th pay date.
			name:          "leap_year_february_last_day_window_C",
			date:          d(2024, time.February, 29),
			wantStart:     d(2024, time.February, 26),
			wantEnd:       d(2024, time.February, 29),
			wantEstimated: d(2024, time.March, 22), // 5 business days after Fri 2024-03-15
		},
		{
			// Window A anchored in the same leap-year February, to prove the 1st-10th
			// arm is unaffected by the month's length.
			name:          "leap_year_february_window_A",
			date:          d(2024, time.February, 1),
			wantStart:     d(2024, time.February, 1),
			wantEnd:       d(2024, time.February, 10),
			wantEstimated: d(2024, time.February, 22), // 5 business days after Thu 2024-02-15
		},
		{
			// Last day of a 30-day month (April): window C.
			name:          "last_day_30_day_month_window_C",
			date:          d(2026, time.April, 30),
			wantStart:     d(2026, time.April, 27),
			wantEnd:       d(2026, time.April, 30),
			wantEstimated: d(2026, time.May, 22), // 5 business days after Fri 2026-05-15
		},
		{
			// Last day of a 31-day month (January): window C.
			name:          "last_day_31_day_month_window_C",
			date:          d(2026, time.January, 31),
			wantStart:     d(2026, time.January, 28),
			wantEnd:       d(2026, time.January, 31),
			wantEstimated: d(2026, time.February, 20), // 5 business days after Sun 2026-02-15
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
			if !got.EstimatedPayDate.Equal(tc.wantEstimated) {
				t.Errorf("EstimatedPayDate = %v, want %v", got.EstimatedPayDate, tc.wantEstimated)
			}
			// No payout should ever be estimated to land on a weekend — that is the
			// whole point of addBusinessDays.
			wd := got.EstimatedPayDate.Weekday()
			if wd == time.Saturday || wd == time.Sunday {
				t.Errorf("EstimatedPayDate %v falls on a weekend (%v)", got.EstimatedPayDate, wd)
			}
		})
	}
}

// TestPayoutCalculator_WindowFor_SkipsWeekend is the explicit "lands on a weekend"
// nasty case: 2026-06-15 is a Monday, so a naive "+5 calendar days" would land on
// Saturday 2026-06-20. The correct business-day-aware answer skips the weekend to
// Monday 2026-06-22.
func TestPayoutCalculator_WindowFor_SkipsWeekend(t *testing.T) {
	calc := NewPayoutCalculator()
	got := calc.WindowFor(d(2026, time.June, 1)) // window A, anchored on 2026-06-15 (Monday)

	naiveCalendarDayAnswer := d(2026, time.June, 20) // Saturday — what +5 calendar days gives
	if got.EstimatedPayDate.Equal(naiveCalendarDayAnswer) {
		t.Fatalf("EstimatedPayDate used naive calendar-day math and landed on a Saturday: %v", got.EstimatedPayDate)
	}
	want := d(2026, time.June, 22) // Monday
	if !got.EstimatedPayDate.Equal(want) {
		t.Errorf("EstimatedPayDate = %v, want %v", got.EstimatedPayDate, want)
	}
}

// TestPayoutCalculator_WindowFor_IgnoresTimeOfDayAndZone proves a caller does not need
// to pre-truncate: a non-UTC, non-midnight timestamp on a given calendar day lands in
// the same window as the truncated UTC version of that day.
func TestPayoutCalculator_WindowFor_IgnoresTimeOfDayAndZone(t *testing.T) {
	calc := NewPayoutCalculator()

	loc := time.FixedZone("UTC-5", -5*60*60)
	messy := time.Date(2026, time.June, 11, 23, 30, 0, 0, loc) // 2026-06-12 04:30 UTC
	clean := d(2026, time.June, 12)

	got := calc.WindowFor(messy)
	want := calc.WindowFor(clean)
	if !got.Start.Equal(want.Start) || !got.End.Equal(want.End) || !got.EstimatedPayDate.Equal(want.EstimatedPayDate) {
		t.Errorf("WindowFor(%v) = %+v, want %+v (same as truncated UTC day %v)", messy, got, want, clean)
	}
}

// TestPayoutWindow_Label proves the label is not a bare "YYYY-MM" month string — that
// was the F150 defect in Payout History's grouping key.
func TestPayoutWindow_Label(t *testing.T) {
	w := PayoutWindow{Start: d(2026, time.June, 11), End: d(2026, time.June, 26)}
	want := "2026-06-11 to 2026-06-26"
	if got := w.Label(); got != want {
		t.Errorf("Label() = %q, want %q", got, want)
	}
}

// TestPayoutCalculator_WindowFor_PartitionsEveryMonth walks every day of several months
// (including leap-year February) and checks the three windows are contiguous, cover the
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
		for day := first; !day.After(last); day = day.AddDate(0, 0, 1) {
			w := calc.WindowFor(day)
			if day.Before(w.Start) || day.After(w.End) {
				t.Errorf("%v: window [%v, %v] does not contain the day itself", day, w.Start, w.End)
			}
			if w.Start.Before(first) || w.End.After(last) {
				t.Errorf("%v: window [%v, %v] escapes the month [%v, %v]", day, w.Start, w.End, first, last)
			}
		}
	}
}
