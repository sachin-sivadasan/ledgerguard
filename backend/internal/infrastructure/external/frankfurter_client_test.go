package external

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/currency"
)

func mustParseDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatalf("bad test date %q: %v", s, err)
	}
	return d
}

// A range response parses into one row per date in the rates map, with the
// right currency pair, date and value.
func TestFetchRange_ParsesAllRows(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"amount":1.0,"base":"USD","start_date":"2026-12-01","end_date":"2026-12-03",
			"rates":{"2026-12-01":{"INR":92.1},"2026-12-02":{"INR":92.3}}}`))
	}))
	defer srv.Close()

	c := NewFrankfurterClient(srv.URL, srv.Client())
	rows, err := c.FetchRange(context.Background(), "USD", "INR",
		mustParseDate(t, "2026-12-01"), mustParseDate(t, "2026-12-03"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(rows))
	}

	want := []currency.Rate{
		{Base: "USD", Quote: "INR", RateDate: mustParseDate(t, "2026-12-01"), Rate: 92.1},
		{Base: "USD", Quote: "INR", RateDate: mustParseDate(t, "2026-12-02"), Rate: 92.3},
	}
	for i, w := range want {
		if rows[i].Base != w.Base || rows[i].Quote != w.Quote || !rows[i].RateDate.Equal(w.RateDate) || rows[i].Rate != w.Rate {
			t.Errorf("row %d = %+v, want base/quote/date/rate %+v", i, rows[i], w)
		}
		if rows[i].Source != "frankfurter/ecb" {
			t.Errorf("row %d Source = %q, want frankfurter/ecb", i, rows[i].Source)
		}
		if rows[i].ObservedAt.IsZero() {
			t.Errorf("row %d ObservedAt is zero", i)
		}
	}
}

// THE CRITICAL REQUIREMENT: Frankfurter silently substitutes the nearest
// earlier published date when the exact date requested has no rate (weekend,
// holiday). The response's own date string must win, or every row would be
// mislabeled with the date that was asked for instead of the date that was
// actually published.
func TestFetchRange_ResponseDateWinsOverRequestedDate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Requested range is 2026-12-05..2026-12-06 (a Sat/Sun with no
		// published rate), but Frankfurter returns the nearest earlier date,
		// 2026-12-04, as the KEY in the rates map.
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"amount":1.0,"base":"USD","start_date":"2026-12-05","end_date":"2026-12-06",
			"rates":{"2026-12-04":{"INR":92.5}}}`))
	}))
	defer srv.Close()

	c := NewFrankfurterClient(srv.URL, srv.Client())
	rows, err := c.FetchRange(context.Background(), "USD", "INR",
		mustParseDate(t, "2026-12-05"), mustParseDate(t, "2026-12-06"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(rows))
	}
	wantDate := mustParseDate(t, "2026-12-04")
	if !rows[0].RateDate.Equal(wantDate) {
		t.Errorf("RateDate = %s, want %s (the response's own date, not the requested one)",
			rows[0].RateDate.Format("2006-01-02"), wantDate.Format("2006-01-02"))
	}
}

func TestFetchRange_NonTwoXXStatusIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	}))
	defer srv.Close()

	c := NewFrankfurterClient(srv.URL, srv.Client())
	_, err := c.FetchRange(context.Background(), "USD", "INR",
		mustParseDate(t, "2026-12-01"), mustParseDate(t, "2026-12-03"))
	if err == nil {
		t.Fatal("expected error for non-2xx status, got nil")
	}
}

func TestFetchRange_MalformedJSONIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{not valid json`))
	}))
	defer srv.Close()

	c := NewFrankfurterClient(srv.URL, srv.Client())
	rows, err := c.FetchRange(context.Background(), "USD", "INR",
		mustParseDate(t, "2026-12-01"), mustParseDate(t, "2026-12-03"))
	if err == nil {
		t.Fatalf("expected error for malformed JSON, got rows=%v", rows)
	}
}

// An entry whose per-date map is missing the requested quote currency must be
// skipped, never recorded as a zero rate — a zero rate converts every amount
// to nothing.
func TestFetchRange_EntryMissingQuoteIsSkippedNotZero(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"amount":1.0,"base":"USD","start_date":"2026-12-01","end_date":"2026-12-02",
			"rates":{"2026-12-01":{"INR":92.1},"2026-12-02":{"EUR":0.95}}}`))
	}))
	defer srv.Close()

	c := NewFrankfurterClient(srv.URL, srv.Client())
	rows, err := c.FetchRange(context.Background(), "USD", "INR",
		mustParseDate(t, "2026-12-01"), mustParseDate(t, "2026-12-02"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1 (the entry missing INR must be skipped)", len(rows))
	}
	if rows[0].Rate == 0 {
		t.Fatalf("got a zero rate row, want the missing-quote entry skipped entirely")
	}
}

// An all-holiday range (empty rates map) is a legitimate, successful result:
// no rows, no error.
func TestFetchRange_EmptyRatesMapIsEmptySliceNoError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"amount":1.0,"base":"USD","start_date":"2026-12-05","end_date":"2026-12-06","rates":{}}`))
	}))
	defer srv.Close()

	c := NewFrankfurterClient(srv.URL, srv.Client())
	rows, err := c.FetchRange(context.Background(), "USD", "INR",
		mustParseDate(t, "2026-12-05"), mustParseDate(t, "2026-12-06"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("got %d rows, want 0", len(rows))
	}
}

func TestFetchRange_RowsSortedByRateDateAscending(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"amount":1.0,"base":"USD","start_date":"2026-12-01","end_date":"2026-12-03",
			"rates":{"2026-12-03":{"INR":92.9},"2026-12-01":{"INR":92.1},"2026-12-02":{"INR":92.3}}}`))
	}))
	defer srv.Close()

	c := NewFrankfurterClient(srv.URL, srv.Client())
	rows, err := c.FetchRange(context.Background(), "USD", "INR",
		mustParseDate(t, "2026-12-01"), mustParseDate(t, "2026-12-03"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want 3", len(rows))
	}
	for i := 1; i < len(rows); i++ {
		if !rows[i].RateDate.After(rows[i-1].RateDate) {
			t.Fatalf("rows not sorted ascending: row %d (%s) not after row %d (%s)",
				i, rows[i].RateDate, i-1, rows[i-1].RateDate)
		}
	}
}

func TestFetchRange_RequestURLUsesRangeAndQuery(t *testing.T) {
	var gotPath, gotBase, gotSymbols string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotBase = r.URL.Query().Get("base")
		gotSymbols = r.URL.Query().Get("symbols")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"amount":1.0,"base":"USD","start_date":"2026-12-01","end_date":"2026-12-02","rates":{}}`))
	}))
	defer srv.Close()

	c := NewFrankfurterClient(srv.URL, srv.Client())
	_, err := c.FetchRange(context.Background(), "USD", "INR",
		mustParseDate(t, "2026-12-01"), mustParseDate(t, "2026-12-02"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantPath := "/v1/2026-12-01..2026-12-02"
	if gotPath != wantPath {
		t.Errorf("path = %q, want %q", gotPath, wantPath)
	}
	if gotBase != "USD" {
		t.Errorf("base query param = %q, want USD", gotBase)
	}
	if gotSymbols != "INR" {
		t.Errorf("symbols query param = %q, want INR", gotSymbols)
	}
}
