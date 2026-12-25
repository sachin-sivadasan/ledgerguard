package scheduler

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/currency"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// observedContext returns a context carrying a logger whose output is
// captured, so a test can assert on what was actually logged rather than on
// an incidental side effect of a fake. Needed for the "not reported as
// success" claim: the only place that claim is actually decided is the log
// line chosen in syncPair, which a fake cannot observe on its own.
func observedContext() (context.Context, *observer.ObservedLogs) {
	core, logs := observer.New(zapcore.DebugLevel)
	return logging.ContextWithLogger(context.Background(), zap.New(core)), logs
}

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
	// watermarkErrFor scripts a LatestRateDate failure for one pair, keyed
	// "base/quote", so a test can prove that pair is skipped while the rest
	// of the run still proceeds.
	watermarkErrFor map[string]error
	upserted        map[string][]currency.Rate
	// upsertErrFor scripts an UpsertBatch failure for one pair. Keyed off the
	// Base/Quote carried on the rows themselves, since UpsertBatch is called
	// once per pair with that pair's own rows.
	upsertErrFor map[string]error
	// upsertCallCount counts every UpsertBatch invocation, success or
	// failure, REGARDLESS of how many rows it carried — including a call with
	// zero rows. "upserted is empty" cannot by itself distinguish "never
	// called" from "called with nothing to write", and that distinction is
	// exactly what the empty-fetch-is-silent test needs to observe.
	upsertCallCount int
}

func (f *fakeFXRepo) LatestRateDate(_ context.Context, base, quote string) (time.Time, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := base + "/" + quote
	if f.watermarkErrFor != nil {
		if err, ok := f.watermarkErrFor[key]; ok {
			return time.Time{}, false, err
		}
	}
	d, ok := f.watermarks[key]
	return d, ok, nil
}

func (f *fakeFXRepo) UpsertBatch(_ context.Context, rates []currency.Rate) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.upsertCallCount++

	if len(rates) == 0 {
		return nil
	}

	key := rates[0].Base + "/" + rates[0].Quote
	if f.upsertErrFor != nil {
		if err, ok := f.upsertErrFor[key]; ok {
			return err
		}
	}

	if f.upserted == nil {
		f.upserted = make(map[string][]currency.Rate)
	}
	for _, r := range rates {
		f.upserted[r.Base+"/"+r.Quote] = append(f.upserted[r.Base+"/"+r.Quote], r)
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
		"EUR/USD": day(2026, 12, 20),
		"INR/USD": day(2026, 12, 20),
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

	for _, pair := range []struct{ base, quote string }{{"USD", "INR"}, {"EUR", "INR"}, {"EUR", "USD"}, {"INR", "USD"}} {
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
		"EUR/USD": today,
		"INR/USD": today,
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
		"EUR/USD": day(2026, 12, 20),
		"INR/USD": day(2026, 12, 20),
	}}

	s := NewFXRateScheduler(client, repo)
	s.now = func() time.Time { return today }
	s.RunOnce(context.Background())

	for _, pair := range []struct{ base, quote string }{{"EUR", "INR"}, {"EUR", "USD"}, {"INR", "USD"}} {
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
		"EUR/USD": day(2026, 12, 25),
		"INR/USD": day(2026, 12, 25),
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
		"EUR/USD": day(2026, 12, 20),
		"INR/USD": day(2026, 12, 20),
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

// A FetchRange that comes back with zero rows (the common weekend/holiday
// case, or any range Frankfurter simply has nothing for) must stay silent in
// the one way that is actually observable through these fakes: it must never
// call UpsertBatch at all. "upserted map has no rows" is not enough — a
// regression that fell through to UpsertBatch(ctx, nil) would leave that map
// empty too, while still reporting success. upsertCallCount is the only
// observable that tells the two apart.
func TestFXRateScheduler_EmptyFetchNeverCallsUpsert(t *testing.T) {
	today := day(2026, 12, 25)
	client := &fakeFXClient{
		rowsFor: map[string][]currency.Rate{
			"USD/INR": {},
			"EUR/INR": {},
			"EUR/USD": {},
			"INR/USD": {},
		},
	}
	repo := &fakeFXRepo{watermarks: map[string]time.Time{
		"USD/INR": day(2026, 12, 20),
		"EUR/INR": day(2026, 12, 20),
		"EUR/USD": day(2026, 12, 20),
		"INR/USD": day(2026, 12, 20),
	}}

	s := NewFXRateScheduler(client, repo)
	s.now = func() time.Time { return today }
	s.RunOnce(context.Background())

	if repo.upsertCallCount != 0 {
		t.Errorf("UpsertBatch was called %d time(s) for an empty fetch, want 0", repo.upsertCallCount)
	}
}

// An UpsertBatch failure for one pair must not be reported as success, and —
// the same property the fetch-error test already proves for FetchRange — the
// remaining pairs must still be attempted.
//
// "Not reported as success" is a claim about which LOG LINE syncPair emits,
// not about the fake's bookkeeping: a fake that only records a pair into
// `upserted` when UpsertBatch returns nil would make that assertion pass
// even if the production code ignored the error and logged success anyway —
// the fake's own early-return-on-error would be doing the job, not the
// scheduler. So this test reads the actual log output via an observed
// logger, which is the only place "treated as failed" is really decided.
func TestFXRateScheduler_UpsertFailureIsNotReportedAsSuccessAndOthersStillRun(t *testing.T) {
	today := day(2026, 12, 25)
	client := &fakeFXClient{
		rowsFor: map[string][]currency.Rate{
			"USD/INR": {{Base: "USD", Quote: "INR", RateDate: day(2026, 12, 21), Rate: 83.2, Source: "x"}},
			"EUR/INR": {{Base: "EUR", Quote: "INR", RateDate: day(2026, 12, 21), Rate: 90.1, Source: "x"}},
			"EUR/USD": {{Base: "EUR", Quote: "USD", RateDate: day(2026, 12, 21), Rate: 1.09, Source: "x"}},
			"INR/USD": {{Base: "INR", Quote: "USD", RateDate: day(2026, 12, 21), Rate: 0.012, Source: "x"}},
		},
	}
	repo := &fakeFXRepo{
		watermarks: map[string]time.Time{
			"USD/INR": day(2026, 12, 20),
			"EUR/INR": day(2026, 12, 20),
			"EUR/USD": day(2026, 12, 20),
			"INR/USD": day(2026, 12, 20),
		},
		upsertErrFor: map[string]error{"USD/INR": errors.New("upsert boom")},
	}

	ctx, logs := observedContext()
	s := NewFXRateScheduler(client, repo)
	s.now = func() time.Time { return today }
	s.RunOnce(ctx)

	// Not reported as success: no "synced pair" (success) log line names
	// EXACTLY base=USD, quote=INR — checking base alone would also match the
	// EUR/USD pair's own, legitimate success line — and at least one
	// Error-level "upsert failed" entry does name USD/INR.
	for _, entry := range logs.All() {
		if entry.Message != "fx rate scheduler: synced pair" {
			continue
		}
		var base, quote string
		for _, f := range entry.Context {
			switch f.Key {
			case "base":
				base = f.String
			case "quote":
				quote = f.String
			}
		}
		if base == "USD" && quote == "INR" {
			t.Errorf("a success log line was emitted for USD/INR despite its upsert failing: %+v", entry)
		}
	}
	if logs.FilterMessage("fx rate scheduler: upsert failed").
		FilterField(zap.String("base", "USD")).
		FilterField(zap.String("quote", "INR")).Len() == 0 {
		t.Error("no upsert-failed error log was emitted for USD/INR")
	}

	// The remaining pairs were still attempted (fetched) ...
	for _, pair := range []struct{ base, quote string }{{"EUR", "INR"}, {"EUR", "USD"}, {"INR", "USD"}} {
		if _, ok := callFor(client.calls, pair.base, pair.quote); !ok {
			t.Errorf("no FetchRange call recorded for %s/%s after USD/INR's upsert failed", pair.base, pair.quote)
		}
	}
	// ... and actually succeeded.
	if len(repo.upserted["EUR/INR"]) == 0 {
		t.Error("EUR/INR was not upserted after USD/INR's upsert failed")
	}
	if len(repo.upserted["EUR/USD"]) == 0 {
		t.Error("EUR/USD was not upserted after USD/INR's upsert failed")
	}
}

// A LatestRateDate (watermark read) failure for one pair must skip that pair
// — it must not fall through to fetching from a zero-value date — and must
// not stop the remaining pairs from being synced.
func TestFXRateScheduler_WatermarkReadErrorSkipsPairButOthersStillRun(t *testing.T) {
	today := day(2026, 12, 25)
	client := &fakeFXClient{}
	repo := &fakeFXRepo{
		watermarks: map[string]time.Time{
			"EUR/INR": day(2026, 12, 20),
			"EUR/USD": day(2026, 12, 20),
			"INR/USD": day(2026, 12, 20),
		},
		watermarkErrFor: map[string]error{"USD/INR": errors.New("watermark boom")},
	}

	s := NewFXRateScheduler(client, repo)
	s.now = func() time.Time { return today }
	s.RunOnce(context.Background())

	if _, ok := callFor(client.calls, "USD", "INR"); ok {
		t.Error("FetchRange was called for USD/INR despite a watermark read error — the pair should have been skipped")
	}
	for _, pair := range []struct{ base, quote string }{{"EUR", "INR"}, {"EUR", "USD"}, {"INR", "USD"}} {
		if _, ok := callFor(client.calls, pair.base, pair.quote); !ok {
			t.Errorf("no FetchRange call recorded for %s/%s after USD/INR's watermark read failed", pair.base, pair.quote)
		}
	}
}

// The scheduler syncs EXACTLY the derived set -- no more, no less.
//
// The pairs used to be a second hand-written list in this file, and it had
// drifted from the display currencies the product offers: USD/EUR was fetched
// on every tick and read by nothing, while EUR/USD was never fetched, so a
// EUR-settled partner choosing USD hit a permanent 503. This asserts the loop
// really walks currency.SyncPairs() rather than a constant that happens to
// match it today.
func TestFXRateScheduler_SyncsExactlyTheDerivedPairSet(t *testing.T) {
	today := day(2026, 12, 25)
	client := &fakeFXClient{}
	repo := &fakeFXRepo{}
	s := NewFXRateScheduler(client, repo)
	s.now = func() time.Time { return today }

	s.RunOnce(context.Background())

	want := currency.SyncPairs()
	if len(client.calls) != len(want) {
		t.Fatalf("fetched %d pairs, want %d (%v); calls=%v", len(client.calls), len(want), want, client.calls)
	}
	for _, p := range want {
		found := false
		for _, c := range client.calls {
			if c.base == p.Base && c.quote == p.Quote {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("derived pair %s/%s was never fetched", p.Base, p.Quote)
		}
	}
	for _, c := range client.calls {
		if !currency.IsDisplayCurrency(c.quote) {
			t.Errorf("fetched %s/%s, but %q is not an offered display currency -- nothing will read it",
				c.base, c.quote, c.quote)
		}
	}
}

// The DEFAULT floor must predate any Shopify partner's history.
//
// TestFXRateScheduler_FirstRunStartsFromConfiguredFloor injects its own floor,
// so it passes whatever the constant says — nothing pinned the shipped value.
// That mattered: the floor was 2024-01-01, and because the earnings report
// converts each charge at its own transaction date and stops on the first row
// that fails, ONE pre-2024 charge returned ErrRateUnavailable and 503'd the
// whole report. A partner whose history predates the floor saw no converted
// earnings at all.
//
// Shopify was founded in 2006, so a floor at or before then cannot be too late
// for anyone. Widening costs almost nothing — one time-series request per pair
// regardless of range, ~250 rows per pair per year, appended once.
func TestFXRateScheduler_DefaultFloorPredatesShopify(t *testing.T) {
	shopifyFounded := day(2006, 1, 1)

	if fxRateFloorDate.After(shopifyFounded) {
		t.Errorf("default floor is %s, which is after Shopify's 2006 founding.\n"+
			"Any partner with earlier history gets ErrRateUnavailable on their oldest "+
			"charge, and the earnings report 503s entirely rather than degrading.",
			fxRateFloorDate.Format("2006-01-02"))
	}
	if fxRateFloorDate.Year() < 1999 {
		t.Errorf("default floor is %s, before the euro existed (1999) — ECB has no "+
			"reference rates to serve, so the backfill would fetch nothing for those years",
			fxRateFloorDate.Format("2006-01-02"))
	}
}
