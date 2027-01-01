package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
)

type mockDBChecker struct {
	healthy bool
}

func (m *mockDBChecker) Ping(ctx context.Context) error {
	if m.healthy {
		return nil
	}
	return context.DeadlineExceeded
}

func TestHealthHandler_Healthy(t *testing.T) {
	handler := NewHealthHandler(&mockDBChecker{healthy: true})

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()

	handler.Health(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var resp HealthResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if resp.Status != "ok" {
		t.Errorf("expected status 'ok', got '%s'", resp.Status)
	}

	if resp.Database != "connected" {
		t.Errorf("expected database 'connected', got '%s'", resp.Database)
	}
}

func TestHealthHandler_DatabaseUnhealthy(t *testing.T) {
	handler := NewHealthHandler(&mockDBChecker{healthy: false})

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()

	handler.Health(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected status %d, got %d", http.StatusServiceUnavailable, rec.Code)
	}

	var resp HealthResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if resp.Status != "degraded" {
		t.Errorf("expected status 'degraded', got '%s'", resp.Status)
	}

	if resp.Database != "disconnected" {
		t.Errorf("expected database 'disconnected', got '%s'", resp.Database)
	}
}

// mockSchemaDBChecker implements both DBChecker and SchemaChecker.
type mockSchemaDBChecker struct {
	healthy   bool
	version   int64
	dirty     bool
	schemaErr error
}

func (m *mockSchemaDBChecker) Ping(ctx context.Context) error {
	if m.healthy {
		return nil
	}
	return context.DeadlineExceeded
}

func (m *mockSchemaDBChecker) MigrationStatus(ctx context.Context) (int64, bool, error) {
	return m.version, m.dirty, m.schemaErr
}

func TestHealthHandler_SchemaMigrated(t *testing.T) {
	// Must be at least ExpectedSchemaVersion: a lower version is now the
	// schema-behind-binary case (health_schema_test.go), not the healthy one.
	version := persistence.ExpectedSchemaVersion
	handler := NewHealthHandler(&mockSchemaDBChecker{healthy: true, version: version, dirty: false})
	rec := httptest.NewRecorder()
	handler.Health(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var resp HealthResponse
	_ = json.NewDecoder(rec.Body).Decode(&resp)
	wantSchema := fmt.Sprintf("migrated (v%d)", version)
	if resp.Status != "ok" || resp.Schema != wantSchema {
		t.Errorf("expected ok + %q, got '%s' / '%s'", wantSchema, resp.Status, resp.Schema)
	}
}

func TestHealthHandler_SchemaDirty(t *testing.T) {
	handler := NewHealthHandler(&mockSchemaDBChecker{healthy: true, version: 17, dirty: true})
	rec := httptest.NewRecorder()
	handler.Health(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for dirty schema, got %d", rec.Code)
	}
	var resp HealthResponse
	_ = json.NewDecoder(rec.Body).Decode(&resp)
	if resp.Status != "degraded" || resp.Schema != "dirty at version 17" {
		t.Errorf("expected degraded + 'dirty at version 17', got '%s' / '%s'", resp.Status, resp.Schema)
	}
}

func TestHealthHandler_SchemaNotApplied(t *testing.T) {
	handler := NewHealthHandler(&mockSchemaDBChecker{healthy: true, schemaErr: context.DeadlineExceeded})
	rec := httptest.NewRecorder()
	handler.Health(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when migrations not applied, got %d", rec.Code)
	}
	var resp HealthResponse
	_ = json.NewDecoder(rec.Body).Decode(&resp)
	if resp.Status != "degraded" || resp.Schema != "migrations not applied" {
		t.Errorf("expected degraded + 'migrations not applied', got '%s' / '%s'", resp.Status, resp.Schema)
	}
}

// TestHealthHandler_TypedNilDB pins F52: main.go stores a typed
// *persistence.PostgresDB in the DBChecker interface even when that pointer
// is nil (the unparseable-DSN boot path). A typed nil in an interface makes
// the interface itself non-nil, so without WithDatabaseConfigured, Health's
// `h.db != nil` check is true and Ping runs on a nil receiver, panicking.
// This constructs the handler exactly as main.go's fixed call site does —
// NewHealthHandler(db).WithDatabaseConfigured(db != nil) — and asserts the
// unreachable-database response: degraded, 503, nothing internal leaked.
func TestHealthHandler_TypedNilDB(t *testing.T) {
	var db *persistence.PostgresDB // nil, as when NewPostgresDB fails to construct

	handler := NewHealthHandler(db).WithDatabaseConfigured(db != nil)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()

	handler.Health(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected status %d, got %d", http.StatusServiceUnavailable, rec.Code)
	}

	var resp HealthResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if resp.Status != "degraded" {
		t.Errorf("expected status 'degraded', got '%s'", resp.Status)
	}

	if resp.Database == "" || resp.Database == "connected" || resp.Database == "not configured" {
		t.Errorf("expected a non-healthy database value, got '%s'", resp.Database)
	}

	body := rec.Body.String()
	lowerBody := strings.ToLower(body)
	for _, leak := range []string{"pgx", "dsn", "password", "localhost", ".go:"} {
		if strings.Contains(lowerBody, leak) {
			t.Errorf("response body leaked internal detail %q: %s", leak, body)
		}
	}
}

// TestHealthHandler_NilDB covers the other nil case: an untyped nil passed
// directly (what the existing test predates WithDatabaseConfigured with, and
// still a valid scenario — e.g. a caller that never had a database to
// configure at all). This is a genuinely nil interface, takes the
// h.db != nil == false branch directly, and never reaches Ping.
func TestHealthHandler_NilDB(t *testing.T) {
	handler := NewHealthHandler(nil)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()

	handler.Health(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var resp HealthResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if resp.Status != "ok" {
		t.Errorf("expected status 'ok', got '%s'", resp.Status)
	}

	if resp.Database != "not configured" {
		t.Errorf("expected database 'not configured', got '%s'", resp.Database)
	}
}

// TestHealthHandler_DatabaseConfiguredTrue_Healthy covers the happy path
// through WithDatabaseConfigured that nothing previously exercised (F52
// round 2, Minor): dbConfigured=true with a real, reachable DBChecker must
// still reach Ping and report connected/200, same as never calling the
// setter at all.
func TestHealthHandler_DatabaseConfiguredTrue_Healthy(t *testing.T) {
	handler := NewHealthHandler(&mockDBChecker{healthy: true}).WithDatabaseConfigured(true)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	handler.Health(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var resp HealthResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Status != "ok" {
		t.Errorf("expected status 'ok', got '%s'", resp.Status)
	}
	if resp.Database != "connected" {
		t.Errorf("expected database 'connected', got '%s'", resp.Database)
	}
}

// TestHealthHandler_DatabaseConfiguredTrue_Unhealthy is the failing-ping
// counterpart: dbConfigured=true with a DBChecker that's present but
// unreachable must still reach Ping (not short-circuit into the
// not-configured or inconsistent-wiring branches) and report
// disconnected/503.
func TestHealthHandler_DatabaseConfiguredTrue_Unhealthy(t *testing.T) {
	handler := NewHealthHandler(&mockDBChecker{healthy: false}).WithDatabaseConfigured(true)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	handler.Health(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected status %d, got %d", http.StatusServiceUnavailable, rec.Code)
	}

	var resp HealthResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Status != "degraded" {
		t.Errorf("expected status 'degraded', got '%s'", resp.Status)
	}
	if resp.Database != "disconnected" {
		t.Errorf("expected database 'disconnected', got '%s'", resp.Database)
	}
}

// TestHealthHandler_DatabaseConfiguredTrue_UntypedNilChecker pins F52 round
// 2: if WithDatabaseConfigured(true) is ever called without a real
// DBChecker — dbConfigured and h.db disagreeing, which nothing currently
// prevents from being constructed — the original if/else-if chain had no
// final else, so this combination matched neither branch and fell through
// to the zero-value-initialised response: status "ok", database "not
// configured", HTTP 200. That is the exact worst-case outcome F52 exists to
// prevent, just relocated from Ping's nil-receiver panic into the wiring
// layer. The handler must instead fail closed: degraded/503, never ok/200.
//
// This is the UNTYPED-nil form of the inconsistent wiring (a plain `nil`
// literal passed to NewHealthHandler) — the easy, harmless-looking case.
// See TestHealthHandler_DatabaseConfiguredTrue_TypedNilChecker below for the
// TYPED-nil form, which is the one this whole task is actually about and
// which round 2's `h.db == nil` check alone did not catch.
func TestHealthHandler_DatabaseConfiguredTrue_UntypedNilChecker(t *testing.T) {
	handler := NewHealthHandler(nil).WithDatabaseConfigured(true)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	handler.Health(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected status %d, got %d — an uninterpretable db state must never report 200", http.StatusServiceUnavailable, rec.Code)
	}

	var resp HealthResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Status != "degraded" {
		t.Errorf("expected status 'degraded', got '%s' — must never fall through to 'ok'", resp.Status)
	}
	if resp.Database == "" || resp.Database == "connected" || resp.Database == "not configured" {
		t.Errorf("expected a non-healthy database value, got '%s'", resp.Database)
	}
}

// TestHealthHandler_DatabaseConfiguredTrue_TypedNilChecker pins F52 round 3:
// the coordinator reproduced a panic against round 2's committed code with
// exactly this construction — `var db *persistence.PostgresDB` (a TYPED nil
// pointer) passed into NewHealthHandler, then WithDatabaseConfigured(true).
// A typed nil stored in the DBChecker interface makes the interface itself
// non-nil, so round 2's `h.db == nil` case silently failed to match, and
// execution fell into the `h.db != nil` Ping case and panicked on the nil
// receiver — the exact F52 bug, now reintroduced inside the inconsistent-
// wiring guard meant to fix it. The handler must fail closed here exactly
// as it does for the untyped-nil form above: degraded/503, never a panic
// and never ok/200.
func TestHealthHandler_DatabaseConfiguredTrue_TypedNilChecker(t *testing.T) {
	var db *persistence.PostgresDB // typed nil, not an untyped nil interface

	handler := NewHealthHandler(db).WithDatabaseConfigured(true)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	handler.Health(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected status %d, got %d — an uninterpretable db state must never report 200", http.StatusServiceUnavailable, rec.Code)
	}

	var resp HealthResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Status != "degraded" {
		t.Errorf("expected status 'degraded', got '%s' — must never fall through to 'ok'", resp.Status)
	}
	if resp.Database == "" || resp.Database == "connected" || resp.Database == "not configured" {
		t.Errorf("expected a non-healthy database value, got '%s'", resp.Database)
	}
}
