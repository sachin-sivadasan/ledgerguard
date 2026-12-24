package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
)

// Every /admin route is cross-tenant: the actor is not the owner of the data.
// Until 2026-12-24 exactly one of the eight wrote a record (ResetAppData,
// ADR-064). A platform admin could enumerate every user on the platform and
// every tenant's billing and leave no trace anywhere — and platform-admin is
// granted by an email allowlist, so one misconfigured env var or one
// compromised account is that access.
//
// The reads and the writes take DELIBERATELY DIFFERENT failure rules, and these
// tests exist as much to pin the asymmetry as the coverage: refusing a
// destructive action we cannot record loses nothing, while refusing a list
// because a bookkeeping insert failed turns a fault into an outage.

// recordingAuditor captures what the handler tried to record.
type recordingAuditor struct {
	err  error
	rows []auditedRow
}

type auditedRow struct {
	userID  *uuid.UUID
	action  entity.AuditAction
	details map[string]any
}

func (a *recordingAuditor) LogSync(_ context.Context, userID *uuid.UUID,
	action entity.AuditAction, _ entity.AuditResourceType, _ *uuid.UUID,
	details map[string]any, _, _ string) error {
	if a.err != nil {
		return a.err
	}
	a.rows = append(a.rows, auditedRow{userID: userID, action: action, details: details})
	return nil
}

func adminReq(t *testing.T, method, target string, actor *entity.User) *http.Request {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	if actor != nil {
		req = req.WithContext(middleware.SetUserContext(req.Context(), actor))
	}
	return req
}

func testAdmin() *entity.User {
	return &entity.User{ID: uuid.New(), Email: "admin@ledgerspear.com"}
}

// --- The cross-tenant reads -------------------------------------------------

func TestAdminReads_AreRecorded(t *testing.T) {
	cases := []struct {
		name     string
		endpoint string
		call     func(*AdminHandler, http.ResponseWriter, *http.Request)
		repo     *mockAdminRepository
		wantRows int
	}{
		{"users", "admin/users",
			(*AdminHandler).ListUsers,
			&mockAdminRepository{users: []repository.AdminUserRow{{}, {}, {}}}, 3},
		{"billing", "admin/billing",
			(*AdminHandler).ListBilling,
			&mockAdminRepository{billing: []repository.AdminBillingRow{{}, {}}}, 2},
		{"sync", "admin/sync",
			(*AdminHandler).ListSyncJobs,
			&mockAdminRepository{jobs: []repository.AdminSyncJobRow{{}}}, 1},
		{"onboarding", "admin/onboarding",
			(*AdminHandler).OnboardingFunnel,
			&mockAdminRepository{funnel: &repository.OnboardingFunnel{}}, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			auditor := &recordingAuditor{}
			h := NewAdminHandler(tc.repo).WithAuditor(auditor)
			actor := testAdmin()

			rec := httptest.NewRecorder()
			tc.call(h, rec, adminReq(t, http.MethodGet, "/", actor))

			if rec.Code != http.StatusOK {
				t.Fatalf("read failed: %d %s", rec.Code, rec.Body.String())
			}
			if len(auditor.rows) != 1 {
				t.Fatalf("a cross-tenant read wrote %d audit rows, want 1", len(auditor.rows))
			}
			row := auditor.rows[0]
			if row.action != entity.AuditActionAdminRead {
				t.Errorf("action = %v, want ADMIN_READ", row.action)
			}
			if row.userID == nil || *row.userID != actor.ID {
				t.Errorf("the row does not name the acting admin: %v", row.userID)
			}
			if got := row.details["endpoint"]; got != tc.endpoint {
				t.Errorf("endpoint = %v, want %q", got, tc.endpoint)
			}
			if got, _ := row.details["result_count"].(int); got != tc.wantRows {
				t.Errorf("result_count = %v, want %d", row.details["result_count"], tc.wantRows)
			}
		})
	}
}

// A failed audit insert must not take down an admin read. The opposite rule
// from the mutating actions below, on purpose.
func TestAdminRead_SurvivesAuditFailure(t *testing.T) {
	auditor := &recordingAuditor{err: errors.New("audit table is gone")}
	h := NewAdminHandler(&mockAdminRepository{users: []repository.AdminUserRow{{}}}).
		WithAuditor(auditor)

	rec := httptest.NewRecorder()
	h.ListUsers(rec, adminReq(t, http.MethodGet, "/", testAdmin()))

	if rec.Code != http.StatusOK {
		t.Fatalf("a failed audit write broke the read: %d %s", rec.Code, rec.Body.String())
	}
}

// details carries the SHAPE of the query, never its results. These handlers
// return every user's email and every tenant's billing; copying any of that
// into audit_log would mean the record of the access is itself a second,
// longer-lived copy of the data the access exposed.
func TestAdminRead_DetailsCarryNoPersonalData(t *testing.T) {
	const secretEmail = "victim@othertenant.example"
	auditor := &recordingAuditor{}
	h := NewAdminHandler(&mockAdminRepository{
		users: []repository.AdminUserRow{{Email: secretEmail}},
	}).WithAuditor(auditor)

	rec := httptest.NewRecorder()
	h.ListUsers(rec, adminReq(t, http.MethodGet, "/", testAdmin()))

	if !strings.Contains(rec.Body.String(), secretEmail) {
		t.Fatalf("the handler did not return the user at all, so this test proves " +
			"nothing about what it recorded")
	}
	// %+v, not json.Marshal. The first version of this test marshalled
	// auditor.rows, whose fields are unexported, so it produced "[{}]" and
	// passed while details carried the whole user list — the mutation that
	// found it put `users` straight into details and this test said nothing.
	// Reflection-based formatting reaches unexported fields; encoding/json
	// does not.
	blob := fmt.Sprintf("%+v", auditor.rows)
	if strings.Contains(blob, secretEmail) {
		t.Errorf("the audit row carries personal data from the result set: %s\n"+
			"details must describe the query (endpoint, count, filters), not the rows.",
			blob)
	}
}

// --- The mutating actions ---------------------------------------------------

func mutatingActions() []struct {
	name   string
	action entity.AuditAction
	call   func(*AdminHandler, http.ResponseWriter, *http.Request)
	setup  func(*AdminHandler)
} {
	return []struct {
		name   string
		action entity.AuditAction
		call   func(*AdminHandler, http.ResponseWriter, *http.Request)
		setup  func(*AdminHandler)
	}{
		{"rebuild-read-model", entity.AuditActionAdminRebuildReadModel,
			(*AdminHandler).RebuildReadModel,
			func(h *AdminHandler) { h.SetReadModelBuilder(&okRebuilder{}) }},
	}
}

type okRebuilder struct{ called bool }

func (o *okRebuilder) RebuildForApp(context.Context, uuid.UUID) error {
	o.called = true
	return nil
}

// An action we cannot record does not run. "It happened" and "we know who did
// it" have to be the same statement for a cross-tenant mutation.
func TestMutatingAdminAction_RefusesWhenTheAuditWriteFails(t *testing.T) {
	for _, tc := range mutatingActions() {
		t.Run(tc.name, func(t *testing.T) {
			builder := &okRebuilder{}
			h := NewAdminHandler(&mockAdminRepository{}).
				WithAuditor(&recordingAuditor{err: errors.New("audit table is gone")})
			h.SetReadModelBuilder(builder)

			appID := uuid.New()
			rec := httptest.NewRecorder()
			tc.call(h, rec, withAppID(adminReq(t, http.MethodPost,
				fmt.Sprintf("/%s", appID), testAdmin()), appID))

			if rec.Code != http.StatusInternalServerError {
				t.Errorf("status = %d, want 500 when the action cannot be recorded", rec.Code)
			}
			if builder.called {
				t.Error("the action ran even though it could not be recorded")
			}
		})
	}
}

// Not wired is not a reason to act unrecorded.
func TestMutatingAdminAction_RefusesWithNoAuditorConfigured(t *testing.T) {
	builder := &okRebuilder{}
	h := NewAdminHandler(&mockAdminRepository{})
	h.SetReadModelBuilder(builder)

	appID := uuid.New()
	rec := httptest.NewRecorder()
	h.RebuildReadModel(rec, withAppID(adminReq(t, http.MethodPost, "/", testAdmin()), appID))

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503 with no auditor configured", rec.Code)
	}
	if builder.called {
		t.Error("the action ran with no audit sink at all")
	}
}

// A record naming nobody is not a record.
func TestMutatingAdminAction_RefusesWithNoActor(t *testing.T) {
	builder := &okRebuilder{}
	h := NewAdminHandler(&mockAdminRepository{}).WithAuditor(&recordingAuditor{})
	h.SetReadModelBuilder(builder)

	appID := uuid.New()
	rec := httptest.NewRecorder()
	h.RebuildReadModel(rec, withAppID(adminReq(t, http.MethodPost, "/", nil), appID))

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401 with no resolvable actor", rec.Code)
	}
	if builder.called {
		t.Error("the action ran with no identified actor")
	}
}

func TestMutatingAdminAction_RecordsOnSuccess(t *testing.T) {
	auditor := &recordingAuditor{}
	builder := &okRebuilder{}
	h := NewAdminHandler(&mockAdminRepository{}).WithAuditor(auditor)
	h.SetReadModelBuilder(builder)

	appID := uuid.New()
	actor := testAdmin()
	rec := httptest.NewRecorder()
	h.RebuildReadModel(rec, withAppID(adminReq(t, http.MethodPost, "/", actor), appID))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if !builder.called {
		t.Fatal("the action did not run")
	}
	if len(auditor.rows) != 1 || auditor.rows[0].action != entity.AuditActionAdminRebuildReadModel {
		t.Fatalf("expected one ADMIN_REBUILD_READ_MODEL row, got %+v", auditor.rows)
	}
	if auditor.rows[0].userID == nil || *auditor.rows[0].userID != actor.ID {
		t.Error("the row does not name the acting admin")
	}
}

// withAppID puts an appID into the chi route context, as the real router does.
func withAppID(req *http.Request, appID uuid.UUID) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("appID", appID.String())
	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
}
