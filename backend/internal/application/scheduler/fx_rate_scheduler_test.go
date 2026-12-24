package scheduler

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/currency"
)

// fetchCall records exactly what one FetchRange invocation was asked for, so a
// test can assert on base/quote ORDER and not just on the values present — the
// base/quote-swap finding carried forward from Task 4a.
type fetchCall struct {
	base, quote string
	from, to    time.Time
}

// fakeFXClient is the narrow FetchRange port, faked with no network.
type fakeFXClient struct {
	mu    sync.Mutex
	calls []fetchCall
	// rowsFor lets a test script a different response (or error) per pair,
	// keyed "base/quote".
	rowsFor map[string][]currency.Rate
	errFor  map[string]error
}

func (f *fakeFXClient) FetchRange(_ context.Context, base, quote string, from, to time.Time) ([]currency.Rate, error) {
	f.mu.Lock()
	f.calls = append(f.calls, fetchCall{base: base, quote: quote, from: from, to: to})
	f.mu.Unlock()

	key := base + "/" + quote
	if f.errFor != nil {
		if err, ok := f.errFor[key]; ok {
			return nil, err
		}
	}
	if f.rowsFor != nil {
		return f.rowsFor[key], nil
	}
	return nil, nil
}

// fakeFXRepo is the narrow LatestRateDate/UpsertBatch port, faked with no database.
type fakeFXRepo struct {
	mu sync.Mutex
	// watermarks keys "base/quote" -> (date, ok). An absent key means ok=false,
	// i.e. "never synced".
	watermarks map[string]time.Time
	upserted   map[string][]currency.Rate
	upsertErr  error
}

func (f *fakeFXRepo) LatestRateDate(_ context.Context, base, quote string) (time.Time, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := base + "/" + quote
	d, ok := f.watermarks[key]
	return d, ok, nil
}

func (f *fakeFXRepo) UpsertBatch(_ context.Context, rates []currency.Rate) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.upsertErr != nil {
		return f.upsertErr
	}
	if f.upserted == nil {
		f.upserted = make(map[string][]currency.Rate)
	}
	for _, r := range rates {
		key := r.Base + "/" + r.Quote
		f.upserted[key] = append(f.upserted[key], r)
	}
	return nil
}

func day(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func callFor(calls []fetchCall, base, quote string) (fetchCall, bool) {
	for _, c := range calls {
		if c.base == base && c.quote == quote {
			return c, true
		}
	}
	return fetchCall{}, false
}

// A watermark one day short of today must fetch starting the NEXT day, not the
// watermark day itself: re-fetching the watermark day forever (or worse,
// skipping the day after it) is the off-by-one this test exists to catch.
func TestFXRateScheduler_FetchesFromWatermarkPlusOneDay(t *testing.T) {
	today := day(2026, 12, 25)
	client := &fakeFXClient{}
	repo := &fakeFXRepo{watermarks: map[string]time.Time{
		"USD/INR": day(2026, 12, 20),
		"EUR/INR": day(2026, 12, 20),
		"USD/EUR": day(2026, 12, 20),
	}}

	s := NewFXRateScheduler(client, repo)
	s.now = func() time.Time { return today }
	s.RunOnce(context.Background())

	call, ok := callFor(client.calls, "USD", "INR")
	if !ok {
		t.Fatalf("no FetchRange call recorded for USD/INR")
	}
	wantFrom := day(2026, 12, 21)
	if !call.from.Equal(wantFrom) {
		t.Errorf("from = %s, want %s (watermark + 1 day)", call.from.Format("2006-01-02"), wantFrom.Format("2006-01-02"))
	}
	if !call.to.Equal(today) {
		t.Errorf("to = %s, want today %s", call.to.Format("2006-01-02"), today.Format("2006-01-02"))
	}
}

// First run ever for a pair (ok == false) starts from the configured floor,
// not "today minus N" — a fixed floor is what makes the first run deterministic
// and re-runnable.
func TestFXRateScheduler_FirstRunStartsFromConfiguredFloor(t *testing.T) {
	today := day(2026, 12, 25)
	client := &fakeFXClient{}
	repo := &fakeFXRepo{} // no watermarks at all: every pair is a first run

	s := NewFXRateScheduler(client, repo)
	s.now = func() time.Time { return today }
	floor := day(2024, 6, 1)
	s.floorDate = floor

	s.RunOnce(context.Background())

	for _, pair := range []struct{ base, quote string }{{"USD", "INR"}, {"EUR", "INR"}, {"USD", "EUR"}} {
		call, ok := callFor(client.calls, pair.base, pair.quote)
		if !ok {
			t.Fatalf("no FetchRange call recorded for %s/%s", pair.base, pair.quote)
		}
		if !call.from.Equal(floor) {
			t.Errorf("%s/%s: from = %s, want configured floor %s", pair.base, pair.quote,
				call.from.Format("2006-01-02"), floor.Format("2006-01-02"))
		}
	}
}

// Already current (watermark == today) must perform NO fetch at all — silence
// is the common case, or the log becomes noise nobody reads.
func TestFXRateScheduler_AlreadyCurrentFetchesNothing(t *testing.T) {
	today := day(2026, 12, 25)
	client := &fakeFXClient{}
	repo := &fakeFXRepo{watermarks: map[string]time.Time{
		"USD/INR": today,
		"EUR/INR": today,
		"USD/EUR": today,
	}}

	s := NewFXRateScheduler(client, repo)
	s.now = func() time.Time { return today }
	s.RunOnce(context.Background())

	if len(client.calls) != 0 {
		t.Errorf("calls = %v, want none — already current must fetch nothing", client.calls)
	}
}

// A fetch error for one pair must not abort the others — each pair is
// independent and a Frankfurter hiccup on one must not take down the rest.
func TestFXRateScheduler_OneErrorDoesNotAbortTheOthers(t *testing.T) {
	today := day(2026, 12, 25)
	client := &fakeFXClient{
		errFor: map[string]error{"USD/INR": errors.New("boom")},
	}
	repo := &fakeFXRepo{watermarks: map[string]time.Time{
		"USD/INR": day(2026, 12, 20),
		"EUR/INR": day(2026, 12, 20),
		"USD/EUR": day(2026, 12, 20),
	}}

	s := NewFXRateScheduler(client, repo)
	s.now = func() time.Time { return today }
	s.RunOnce(context.Background())

	for _, pair := range []struct{ base, quote string }{{"EUR", "INR"}, {"USD", "EUR"}} {
		if _, ok := callFor(client.calls, pair.base, pair.quote); !ok {
			t.Errorf("no FetchRange call recorded for %s/%s after USD/INR failed", pair.base, pair.quote)
		}
	}
}

// Stop() must terminate the ticker goroutine promptly, and a second Stop()
// must not panic.
func TestFXRateScheduler_StopIsIdempotent(t *testing.T) {
	client := &fakeFXClient{}
	repo := &fakeFXRepo{watermarks: map[string]time.Time{
		"USD/INR": day(2026, 12, 25),
		"EUR/INR": day(2026, 12, 25),
		"USD/EUR": day(2026, 12, 25),
	}}

	s := NewFXRateScheduler(client, repo)
	s.now = func() time.Time { return day(2026, 12, 25) }
	s.Start(context.Background())

	done := make(chan struct{})
	go func() {
		s.Stop()
		s.Stop() // must not panic
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop() did not return promptly (or second Stop() hung/panicked)")
	}
}

// Base/quote must be passed through in the exact order requested. A parked
// finding from Task 4a: the client's own fixtures answer the same shape
// whatever is asked for, so a swap is invisible there and must be caught here.
func TestFXRateScheduler_PassesBaseAndQuoteInRequestedOrder(t *testing.T) {
	today := day(2026, 12, 25)
	client := &fakeFXClient{}
	repo := &fakeFXRepo{watermarks: map[string]time.Time{
		"USD/INR": day(2026, 12, 20),
		"EUR/INR": day(2026, 12, 20),
		"USD/EUR": day(2026, 12, 20),
	}}

	s := NewFXRateScheduler(client, repo)
	s.now = func() time.Time { return today }
	s.RunOnce(context.Background())

	call, ok := callFor(client.calls, "USD", "INR")
	if !ok {
		t.Fatalf("no call recorded with base=USD")
	}
	if call.base != "USD" || call.quote != "INR" {
		t.Fatalf("got base=%q quote=%q, want base=%q quote=%q (not swapped)", call.base, call.quote, "USD", "INR")
	}
}
