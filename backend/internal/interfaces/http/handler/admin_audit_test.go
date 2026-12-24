package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
)

// resetRecordingRepo captures what ResetAppData was called with.
type resetRecordingRepo struct {
	mockAdminRepository
	gotAppID uuid.UUID
	gotActor uuid.UUID
	called   bool
}

func (r *resetRecordingRepo) ResetAppData(_ context.Context, appID, actorID uuid.UUID) (map[string]int64, error) {
	r.called = true
	r.gotAppID = appID
	r.gotActor = actorID
	if r.err != nil {
		return nil, r.err
	}
	return map[string]int64{"subscriptions": 3}, nil
}

// ResetAppData deletes every subscription, transaction, snapshot, sync job,
// event and review for ANY app, cross-tenant, and until now its entire record
// was two zap.Warn lines — the comment at admin.go:120 called that "the only
// audit trail for the deletion". Log lines rotate, are not in any audit table,
// and are the first thing lost when the host is rebuilt.
//
// The row itself is written inside the repository's existing transaction, so
// it cannot be asserted here: this handler's repo is a mock and there is no
// database-backed test harness anywhere in this project. What IS observable at
// this layer, and what nothing checked before, is that the handler identifies
// the actor and passes it down. Without that, no row can name who did it.
func TestResetAppData_PassesTheActorToTheRepository(t *testing.T) {
	actor := &entity.User{ID: uuid.New(), Email: "op@example.com"}
	appID := uuid.New()
	repo := &resetRecordingRepo{}

	h := NewAdminHandler(repo)

	r := chi.NewRouter()
	r.Delete("/admin/apps/{appID}/data", h.ResetAppData)

	// The body repeats the app id — see TestResetAppData_RequiresTheAppIDConfirmed.
	req := httptest.NewRequest(http.MethodDelete, "/admin/apps/"+appID.String()+"/data",
		strings.NewReader(`{"confirm_app_id":"`+appID.String()+`"}`))
	req = req.WithContext(middleware.SetUserContext(req.Context(), actor))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if !repo.called {
		t.Fatalf("ResetAppData was never called (status %d)", rec.Code)
	}
	if repo.gotActor != actor.ID {
		t.Errorf("actor passed down = %v, want %v. The handler already reads the "+
			"authenticated user for its log line (admin.go:120) and takes only .Email — "+
			"an audit row needs the id, because audit_log.user_id is an FK to users",
			repo.gotActor, actor.ID)
	}
	if repo.gotAppID != appID {
		t.Errorf("appID = %v, want %v", repo.gotAppID, appID)
	}
}

// An unauthenticated caller must not reach the deletion. The route is mounted
// behind AuthMW + AdminMW in production, so this cannot happen there — but the
// handler must not rely on that, because an audit row with no actor records a
// destruction nobody can be asked about.
func TestResetAppData_RefusesWithoutAnIdentifiedActor(t *testing.T) {
	repo := &resetRecordingRepo{}
	h := NewAdminHandler(repo)

	r := chi.NewRouter()
	r.Delete("/admin/apps/{appID}/data", h.ResetAppData)

	id := uuid.New()
	req := httptest.NewRequest(http.MethodDelete, "/admin/apps/"+id.String()+"/data",
		strings.NewReader(`{"confirm_app_id":"`+id.String()+`"}`))
	// no user on the context
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if repo.called {
		t.Error("data was deleted for a caller the handler could not identify. The row " +
			"would say an unknown party destroyed it, which is not an audit trail")
	}
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

// ResetAppData deletes every subscription, transaction, snapshot, sync job,
// event and review for an app, cross-tenant, with no restore path — the backup
// scripts and docs/DISASTER_RECOVERY.md are the only answer, and they restore
// the whole database, not one app.
//
// A single DELETE with a parsed UUID was enough to fire it. A mistyped or
// stale app id in a URL is an ordinary mistake with an unrecoverable result,
// and ADR-064 gave the operator attribution for it — which says WHO destroyed
// the data, not how to get it back.
//
// Requiring the app's id to be repeated in the body makes a wrong id a 400
// rather than a wipe. It is not a security control — the route is already
// behind the platform-admin gate — it is a guard against the operator's own
// slip, which is the realistic failure for a single-operator tool.
func TestResetAppData_RequiresTheAppIDConfirmed(t *testing.T) {
	actor := &entity.User{ID: uuid.New(), Email: "op@example.com"}
	appID := uuid.New()

	cases := []struct {
		name       string
		body       string
		wantCalled bool
		wantStatus int
	}{
		{"no body at all", ``, false, http.StatusBadRequest},
		{"empty confirmation", `{"confirm_app_id":""}`, false, http.StatusBadRequest},
		{"a different app id", `{"confirm_app_id":"` + uuid.New().String() + `"}`, false, http.StatusBadRequest},
		{"the right app id", `{"confirm_app_id":"` + appID.String() + `"}`, true, http.StatusOK},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &resetRecordingRepo{}
			h := NewAdminHandler(repo)

			r := chi.NewRouter()
			r.Delete("/admin/apps/{appID}/data", h.ResetAppData)

			req := httptest.NewRequest(http.MethodDelete,
				"/admin/apps/"+appID.String()+"/data", strings.NewReader(c.body))
			req = req.WithContext(middleware.SetUserContext(req.Context(), actor))
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if repo.called != c.wantCalled {
				t.Errorf("called = %v, want %v (status %d). An unconfirmed or mismatched "+
					"id must not reach the deletion — there is no undo",
					repo.called, c.wantCalled, rec.Code)
			}
			if rec.Code != c.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, c.wantStatus)
			}
		})
	}
}
