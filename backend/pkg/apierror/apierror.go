// Package apierror writes the HTTP error envelope documented at
// docs/api/errors.mdx:
//
//	{"error": {"code": "ERROR_CODE", "message": "Human-readable description"}}
//
// It is the single place that constructs that envelope. Every HTTP handler
// in this repo that writes a JSON error response should call Write or
// WriteStatus here instead of building the map/json.Encoder sequence by
// hand — that hand-built sequence is exactly what produced the bug this
// package fixes: five-plus copies emitting "code": http.StatusText(status)
// ("Not Found", "Unauthorized", ...) instead of the documented
// SCREAMING_SNAKE codes the published reference pages use.
//
// Adding a status code here is docs-first: the mapping in statusCodes must
// stay in lockstep with the "Error Codes" section of docs/api/errors.mdx.
// backend/pkg/apierror/drift_test.go enforces that in both directions —
// every code this package can emit must be documented, and every
// documented code must have an emitter in the backend (or be listed there
// with a reason it is not yet emitted).
package apierror

import (
	"encoding/json"
	"net/http"
)

// statusCodes maps HTTP status codes this backend actually returns on an
// error path to the documented code string for that status. This is the
// full set found by auditing every call site of the old writeError /
// writeJSONError / writeJSONErrorResponse / writeExportError /
// writeOnboardingError / writeFeeError helpers (and the revenue API's
// GraphQL handler) — not just the five or six codes the original published
// reference pages happened to show examples for.
var statusCodes = map[int]string{
	http.StatusBadRequest:          "BAD_REQUEST",
	http.StatusUnauthorized:        "UNAUTHORIZED",
	http.StatusPaymentRequired:     "PAYMENT_REQUIRED",
	http.StatusForbidden:           "FORBIDDEN",
	http.StatusNotFound:            "NOT_FOUND",
	http.StatusMethodNotAllowed:    "METHOD_NOT_ALLOWED",
	http.StatusConflict:            "CONFLICT",
	http.StatusGone:                "GONE",
	http.StatusTooManyRequests:     "RATE_LIMITED",
	http.StatusInternalServerError: "INTERNAL_ERROR",
	http.StatusNotImplemented:      "NOT_IMPLEMENTED",
	http.StatusBadGateway:          "BAD_GATEWAY",
	http.StatusServiceUnavailable:  "SERVICE_UNAVAILABLE",
}

// CodeForStatus returns the documented error code for status and reports
// whether one is known. Callers that need a code for a status with no
// entry here must pass an explicit code to Write — there is deliberately
// no generic fallback (e.g. deriving one from http.StatusText), because
// that would let a new status code ship with an undocumented, unreviewed
// error code instead of failing a test.
func CodeForStatus(status int) (code string, ok bool) {
	code, ok = statusCodes[status]
	return code, ok
}

// StatusCodes returns a copy of the status->code table. It exists for
// tests (this package's own, and the drift guard) that need to enumerate
// every status/code pair this package can derive.
func StatusCodes() map[int]string {
	out := make(map[int]string, len(statusCodes))
	for status, code := range statusCodes {
		out[status] = code
	}
	return out
}

type envelope struct {
	Error body `json:"error"`
}

type body struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Write writes the standard error envelope with an explicit code. Use this
// when one HTTP status covers more than one condition a client must be
// able to tell apart (see docs/superpowers/plans/2026-12-28-api-error-contract.md,
// "Review Focus": two different 404s cannot both be NOT_FOUND forever) —
// the explicit code always wins; it is never overwritten by a derived one.
func Write(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(envelope{Error: body{Code: code, Message: message}})
}

// WriteStatus writes the standard error envelope, deriving its code from
// status via CodeForStatus. If status has no entry in statusCodes, it
// falls back to the documented INTERNAL_ERROR code rather than status text
// or synthesizing a new code — the honest signal for "status added to a
// handler without updating this table" is drift_test.go failing, not a
// code quietly invented at runtime.
func WriteStatus(w http.ResponseWriter, status int, message string) {
	code, ok := CodeForStatus(status)
	if !ok {
		code = "INTERNAL_ERROR"
	}
	Write(w, status, code, message)
}
