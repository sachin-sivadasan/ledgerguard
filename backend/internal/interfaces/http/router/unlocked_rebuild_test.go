package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/handler"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
)

// SyncService holds no lock manager. Task 8 made SyncScheduler refuse to
// start over exactly this property; these tests pin the HTTP route to the
// same unlocked service.
//
// postTo issues a POST with no body against the given mux and returns the
// recorded response.
func postTo(t *testing.T, mux http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
	return rec
}

// authPass is an AuthMW stand-in that, unlike a bare pass-through, actually
// authenticates the request by injecting a user into context — the same
// context key the real AuthMiddleware sets. Without this, any handler-level
// "user == nil" check (SyncHandler's included) answers 401 regardless of
// whether an earlier guard ran, which is indistinguishable from the guard
// itself firing and proves nothing about what happens AFTER the guard.
func authPass(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := middleware.SetUserContext(r.Context(), &entity.User{ID: uuid.New()})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// fakePartnerRepoByUser satisfies repository.PartnerAccountRepository by
// embedding it (panicking on any method this test does not exercise) and
// answers FindByUserID — the lookup resolvePartnerAccount's fallback path
// uses when there is no OrgContextMW — with a fixed account.
type fakePartnerRepoByUser struct {
	repository.PartnerAccountRepository
	account *entity.PartnerAccount
}

func (f fakePartnerRepoByUser) FindByUserID(ctx context.Context, userID uuid.UUID) (*entity.PartnerAccount, error) {
	return f.account, nil
}

// fakeEmptyAppRepo satisfies repository.AppRepository by embedding it and
// answers FindByPartnerAccountID — the only method SyncService.SyncAllApps
// calls — with no apps, so the real (not mocked-out) rebuild loop has
// nothing to iterate and returns cleanly.
type fakeEmptyAppRepo struct {
	repository.AppRepository
}

func (fakeEmptyAppRepo) FindByPartnerAccountID(ctx context.Context, partnerAccountID uuid.UUID) ([]*entity.App, error) {
	return nil, nil
}

// routerWithQueueEnabled builds a router whose SyncHandler was constructed
// the way main.go constructs it when cfg.Queue.Enabled is true: the legacy
// sync routes exist (so operators hitting them get an explanation, not a
// 404) but refuse to run.
func routerWithQueueEnabled(t *testing.T) http.Handler {
	t.Helper()
	syncHandler := handler.NewSyncHandler(nil, nil, nil, true)
	return New(Config{
		SyncHandler: syncHandler,
		AuthMW:      authPass,
	})
}

// TestLegacySyncRoutesRefuseWhileTheQueueOwnsSyncing pins ADR-073's actual
// BEHAVIOUR, which nothing asserted: routerWithQueueEnabled had no callers
// at all, so the 409 existed only in the handler's own source. The wiring
// half is now the compiler's job (handler.QueueOwnsSync is a required
// constructor argument); this is the half the compiler cannot do.
//
// The routes must still EXIST — an operator hitting them deserves the
// explanation, not a 404 — and must refuse, because SyncService has no lock
// manager and RebuildFromTransactions is not safe to run concurrently for
// one app.
func TestLegacySyncRoutesRefuseWhileTheQueueOwnsSyncing(t *testing.T) {
	mux := routerWithQueueEnabled(t)
	appID := uuid.New().String()

	for _, path := range []string{
		"/api/v1/sync",
		"/api/v1/sync/" + appID,
	} {
		t.Run(path, func(t *testing.T) {
			rec := postTo(t, mux, path)
			if rec.Code == http.StatusNotFound {
				t.Fatalf("%s is a 404; the route must exist so an operator gets the explanation", path)
			}
			if rec.Code != http.StatusConflict {
				t.Fatalf("POST %s = %d, want 409 — this unlocked rebuild route must refuse while the "+
					"queue owns syncing (ADR-073); body: %s", path, rec.Code, rec.Body.String())
			}
		})
	}
}
