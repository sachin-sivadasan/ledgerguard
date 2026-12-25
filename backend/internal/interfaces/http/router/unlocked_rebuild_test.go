package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	appservice "github.com/sachin-sivadasan/ledgerguard/internal/application/service"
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
	syncHandler := handler.NewSyncHandler(nil, nil, nil).WithQueueEnabled(true)
	return New(Config{
		SyncHandler: syncHandler,
		AuthMW:      authPass,
	})
}

// routerWithQueueDisabled mirrors main.go's construction when
// cfg.Queue.Enabled is false: there is no /enqueue alternative, and
// SyncScheduler already refuses to boot in that configuration, so this
// route is the only sync path that exists. It must keep working — and
// "working" here is proven by actually letting the request run the real
// (if trivial) SyncService.SyncAllApps rather than merely observing that
// the response isn't 409, which a 401, a 404 or a panic-turned-500 would
// also satisfy.
func routerWithQueueDisabled(t *testing.T) http.Handler {
	t.Helper()
	account := &entity.PartnerAccount{ID: uuid.New()}
	partnerRepo := fakePartnerRepoByUser{account: account}
	syncService := appservice.NewSyncService(nil, nil, fakeEmptyAppRepo{}, nil, nil, nil)
	syncHandler := handler.NewSyncHandler(syncService, partnerRepo, nil).WithQueueEnabled(false)
	return New(Config{
		SyncHandler: syncHandler,
		AuthMW:      authPass,
	})
}

const testSyncAppID = "11111111-1111-1111-1111-111111111111"

func TestLegacySyncRoutesRefuseWhenQueueEnabled(t *testing.T) {
	// The unlocked rebuild path must not be reachable while the queue owns syncing.
	// 409 Conflict: the request is well-formed, the server state forbids it.
	rec := postTo(t, routerWithQueueEnabled(t), "/api/v1/sync/"+testSyncAppID)
	if rec.Code != http.StatusConflict {
		t.Fatalf("legacy sync route returned %d, want 409 while QUEUE_ENABLED is true", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "enqueue") {
		t.Error("the refusal must name the endpoint to use instead")
	}
}

func TestLegacySyncAllAppsRefusesWhenQueueEnabled(t *testing.T) {
	rec := postTo(t, routerWithQueueEnabled(t), "/api/v1/sync/")
	if rec.Code != http.StatusConflict {
		t.Fatalf("legacy sync-all route returned %d, want 409 while QUEUE_ENABLED is true", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "enqueue") {
		t.Error("the refusal must name the endpoint to use instead")
	}
}

func TestLegacySyncRoutesStillWorkWhenQueueDisabled(t *testing.T) {
	// With the queue off there is no alternative, and SyncScheduler already
	// refuses to boot — so the route is the only sync there is. Authenticated
	// and wired with a real (if empty) SyncService, the request must reach
	// all the way through: resolvePartnerAccount, then
	// SyncService.SyncAllApps actually running against a real (zero-app)
	// AppRepository, and succeeding. Anything other than 200 here means the
	// guard — or something else — stopped the request from doing real work,
	// which is the one thing "still works when disabled" promises.
	rec := postTo(t, routerWithQueueDisabled(t), "/api/v1/sync/")
	if rec.Code != http.StatusOK {
		t.Fatalf("legacy sync-all route returned %d (body %q), want 200 — "+
			"the route must actually run SyncService when the queue is off, "+
			"not merely avoid answering 409",
			rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Sync completed") {
		t.Errorf("response body %q does not look like a completed sync — "+
			"the request may not have reached SyncService at all", rec.Body.String())
	}
}
