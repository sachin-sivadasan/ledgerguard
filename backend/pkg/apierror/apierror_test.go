package apierror

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func decodeEnvelope(t *testing.T, rec *httptest.ResponseRecorder) body {
	t.Helper()
	var env envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("response body is not the documented envelope: %v\nbody: %s", err, rec.Body.String())
	}
	return env.Error
}

func TestWrite_ExplicitCodeSurvives(t *testing.T) {
	// An explicit code must never be overwritten by a derived one, even
	// when the status has its own entry in statusCodes with a different
	// code. This is the capability Review Focus calls out: two different
	// 404s that a client must act on differently cannot both be NOT_FOUND
	// forever.
	rec := httptest.NewRecorder()
	Write(rec, http.StatusNotFound, "SUBSCRIPTION_NOT_SYNCED", "data hasn't been synced yet")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
	got := decodeEnvelope(t, rec)
	if got.Code != "SUBSCRIPTION_NOT_SYNCED" {
		t.Fatalf("code = %q, want explicit code to survive, got overwritten", got.Code)
	}
	if got.Message != "data hasn't been synced yet" {
		t.Fatalf("message = %q", got.Message)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
}

func TestWriteStatus_DerivesDocumentedCode(t *testing.T) {
	// One subtest per documented code in docs/api/errors.mdx, proving the
	// response body apierror actually writes for that status, not the
	// plan's summary of it. This is the "response body for each documented
	// code" test demanded by Task 2 Step 2, using this package's own table
	// as the thing under test — the drift_test.go guard separately checks
	// that table against the docs.
	cases := []struct {
		status int
		code   string
	}{
		{http.StatusBadRequest, "BAD_REQUEST"},
		{http.StatusUnauthorized, "UNAUTHORIZED"},
		{http.StatusPaymentRequired, "PAYMENT_REQUIRED"},
		{http.StatusForbidden, "FORBIDDEN"},
		{http.StatusNotFound, "NOT_FOUND"},
		{http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED"},
		{http.StatusConflict, "CONFLICT"},
		{http.StatusGone, "GONE"},
		{http.StatusTooManyRequests, "RATE_LIMITED"},
		{http.StatusInternalServerError, "INTERNAL_ERROR"},
		{http.StatusNotImplemented, "NOT_IMPLEMENTED"},
		{http.StatusBadGateway, "BAD_GATEWAY"},
		{http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE"},
	}

	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			rec := httptest.NewRecorder()
			WriteStatus(rec, tc.status, "some message")

			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
			got := decodeEnvelope(t, rec)
			if got.Code != tc.code {
				t.Fatalf("code = %q, want %q", got.Code, tc.code)
			}
			if got.Message != "some message" {
				t.Fatalf("message = %q, want %q", got.Message, "some message")
			}
		})
	}
}

func TestWriteStatus_UnknownStatusFallsBackToInternalError(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteStatus(rec, http.StatusTeapot, "unexpected status")

	got := decodeEnvelope(t, rec)
	if got.Code != "INTERNAL_ERROR" {
		t.Fatalf("code = %q, want INTERNAL_ERROR fallback for an unmapped status", got.Code)
	}
}

func TestCodeForStatus_UnknownReportsNotOK(t *testing.T) {
	code, ok := CodeForStatus(http.StatusTeapot)
	if ok {
		t.Fatalf("CodeForStatus(http.StatusTeapot) = (%q, true), want ok=false", code)
	}
}

func TestStatusCodes_ReturnsIndependentCopy(t *testing.T) {
	m := StatusCodes()
	if len(m) == 0 {
		t.Fatalf("StatusCodes() returned an empty map")
	}
	m[999] = "MUTATED"
	if _, ok := CodeForStatus(999); ok {
		t.Fatalf("mutating the map returned by StatusCodes() leaked into the package's internal table")
	}
}
