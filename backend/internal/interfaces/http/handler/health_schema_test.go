package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
)

// TestHealthReports503WhenSchemaIsBehind pins the defect this task closes: a
// clean-but-old schema used to return 200 "migrated (vN)" because the health
// handler only ever compared against `dirty`, never against the binary's own
// expectation.
func TestHealthReports503WhenSchemaIsBehind(t *testing.T) {
	handler := NewHealthHandler(&mockSchemaDBChecker{
		healthy: true,
		version: persistence.ExpectedSchemaVersion - 1,
		dirty:   false,
	})
	rec := httptest.NewRecorder()
	handler.Health(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for a schema behind the binary, got %d", rec.Code)
	}

	var resp HealthResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Status != "degraded" {
		t.Errorf("expected status 'degraded', got %q", resp.Status)
	}
}

// TestPublicHealthBodyDoesNotDiscloseSchemaVersions: /health is
// unauthenticated and publicly reachable (router.go, proxied by nginx at
// `location /`). The 503 is the signal an operator's monitor needs; the
// expected/actual version numbers and the word "behind" are not the
// public's business — they go to the log instead. Do not weaken this test.
func TestPublicHealthBodyDoesNotDiscloseSchemaVersions(t *testing.T) {
	handler := NewHealthHandler(&mockSchemaDBChecker{
		healthy: true,
		version: persistence.ExpectedSchemaVersion - 1,
		dirty:   false,
	})
	rec := httptest.NewRecorder()
	handler.Health(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}

	body := rec.Body.String()
	if strings.Contains(body, strconv.FormatInt(persistence.ExpectedSchemaVersion, 10)) {
		t.Errorf("public health body discloses the expected schema version: %s", body)
	}
	if strings.Contains(body, "behind") {
		t.Errorf("public health body discloses 'behind': %s", body)
	}
}

// TestHealthHandler_SchemaExactlyAtExpected_StillOK is the forward-compat
// side of the handler's own comparison: a schema exactly at the expected
// version, or ahead of it (the rolling-deploy case — an old binary serving
// against a newer schema), must still report healthy. Mutating the handler's
// `version < persistence.ExpectedSchemaVersion` to `version !=
// persistence.ExpectedSchemaVersion` must fail this test.
func TestHealthHandler_SchemaAheadOfExpected_StillOK(t *testing.T) {
	handler := NewHealthHandler(&mockSchemaDBChecker{
		healthy: true,
		version: persistence.ExpectedSchemaVersion + 1,
		dirty:   false,
	})
	rec := httptest.NewRecorder()
	handler.Health(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for a schema ahead of the binary (rolling deploy), got %d", rec.Code)
	}
}
