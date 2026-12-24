package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

type stubAuditReader struct {
	entries   []*entity.AuditLog
	gotLimit  int
	gotOffset int
	err       error
}

func (s *stubAuditReader) RecentActivity(_ context.Context, limit, offset int) ([]*entity.AuditLog, error) {
	s.gotLimit, s.gotOffset = limit, offset
	return s.entries, s.err
}

// Until now the platform audit_log had no reader at all. The repository
// methods and AuditService.GetRecentActivity both existed and nothing routed to
// them — F145's "built, tested, never wired" pattern. So every row Task 1
// writes could only be read with psql on the Hetzner box, which the operator is
// told not to SSH into. An audit trail nobody can read is storage.
func TestAuditHandler_ReturnsEntries(t *testing.T) {
	appID := uuid.New()
	actor := uuid.New()
	reader := &stubAuditReader{entries: []*entity.AuditLog{
		entity.NewAuditLog(&actor, entity.AuditActionAppDataReset,
			entity.AuditResourceApp, &appID,
			map[string]any{"deleted": map[string]int64{"subscriptions": 3}}, "", ""),
	}}

	h := NewAuditHandler(reader)
	rec := httptest.NewRecorder()
	h.ListAudit(rec, httptest.NewRequest(http.MethodGet, "/admin/audit", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Entries []map[string]any `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(body.Entries))
	}
	if body.Entries[0]["action"] != string(entity.AuditActionAppDataReset) {
		t.Errorf("action = %v, want %s — the one row this endpoint exists to surface",
			body.Entries[0]["action"], entity.AuditActionAppDataReset)
	}
}

// An unbounded limit lets one request pull the whole table.
func TestAuditHandler_CapsTheLimit(t *testing.T) {
	reader := &stubAuditReader{}
	h := NewAuditHandler(reader)

	h.ListAudit(httptest.NewRecorder(),
		httptest.NewRequest(http.MethodGet, "/admin/audit?limit=100000", nil))

	if reader.gotLimit > auditMaxLimit {
		t.Errorf("limit %d passed through, cap is %d — one request should not be able "+
			"to pull the entire audit table", reader.gotLimit, auditMaxLimit)
	}
}

func TestAuditHandler_PassesOffsetThrough(t *testing.T) {
	reader := &stubAuditReader{}
	h := NewAuditHandler(reader)

	h.ListAudit(httptest.NewRecorder(),
		httptest.NewRequest(http.MethodGet, "/admin/audit?limit=10&offset=20", nil))

	if reader.gotOffset != 20 {
		t.Errorf("offset = %d, want 20 — without it the operator can only ever see the "+
			"newest page", reader.gotOffset)
	}
}

// A dependency failure must not read as an empty audit log. "Nothing happened"
// and "we could not look" are opposite answers during an incident.
func TestAuditHandler_ReportsAFailureRatherThanAnEmptyLog(t *testing.T) {
	reader := &stubAuditReader{err: context.DeadlineExceeded}
	h := NewAuditHandler(reader)

	rec := httptest.NewRecorder()
	h.ListAudit(rec, httptest.NewRequest(http.MethodGet, "/admin/audit", nil))

	if rec.Code == http.StatusOK {
		t.Errorf("a failed read returned 200 with body %s — indistinguishable from an "+
			"audit log containing nothing", rec.Body.String())
	}
}

// This endpoint exposes every user's actions across every tenant, so it must
// live inside the group that applies BOTH the auth middleware and the
// platform-admin gate. A source guard, because the router is not constructed in
// a unit test and "it is mounted in the right place" is a composition fact.
func TestAuditRouteIsInsideTheAdminGate(t *testing.T) {
	src, err := os.ReadFile("../router/router.go")
	if err != nil {
		t.Fatalf("read router: %v", err)
	}

	// From the mounting condition to its closing brace.
	group := regexp.MustCompile(`(?s)if cfg\.AdminHandler != nil.*?\n\t\t\}`).FindString(string(src))
	if group == "" {
		t.Fatal("could not find the /admin route group; this guard no longer describes the router")
	}

	// Assert on the r.Use CALLS, not on the middleware names appearing anywhere
	// in the captured text.
	//
	// The first version checked strings.Contains(group, "cfg.AdminMW") — and the
	// captured text BEGINS with `if cfg.AdminHandler != nil && cfg.AuthMW != nil
	// && cfg.AdminMW != nil {`, which already contains both names. So the
	// assertion was satisfied by the condition line alone. Review proved it by
	// deleting r.Use(cfg.AdminMW) — removing the platform-admin gate from the
	// entire /admin group, ResetAppData included — and this test still passed,
	// while TEST_PLAN recorded it as mutation-verified.
	for _, use := range []string{"r.Use(cfg.AuthMW)", "r.Use(cfg.AdminMW)"} {
		if !strings.Contains(group, use) {
			t.Errorf("the /admin group does not apply %s. Every route in it, including "+
				"ResetAppData, is then reachable without that gate.", use)
		}
	}

	if !strings.Contains(group, "AuditHandler") {
		t.Error("the audit route is not inside the /admin group. It exposes every user's " +
			"actions cross-tenant; mounted anywhere else it is reachable by any " +
			"authenticated developer, or by anyone at all")
	}
}
