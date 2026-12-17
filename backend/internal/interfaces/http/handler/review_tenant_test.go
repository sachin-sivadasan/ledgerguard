package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
)

type stubReviewRepo struct{}

func (s *stubReviewRepo) UpsertBatch(context.Context, []*entity.AppReview) error { return nil }
func (s *stubReviewRepo) FindByAppID(context.Context, uuid.UUID, int, int) ([]*entity.AppReview, error) {
	return nil, nil
}
func (s *stubReviewRepo) FindAllByAppID(context.Context, uuid.UUID) ([]*entity.AppReview, error) {
	return nil, nil
}
func (s *stubReviewRepo) CountByAppID(context.Context, uuid.UUID) (int, error) { return 0, nil }

// ADR-036 made UUIDs the only form the client sends, which left findApp's UUID
// branch — the one with no ownership check — as the only reachable path.
// GET /apps/{another_org's_uuid}/reviews served that org's reviews.
func TestReviewList_DeniesAnotherOrgsApp(t *testing.T) {
	victimAccount := uuid.New()
	attackerAccount := uuid.New()
	attackerUser := &entity.User{ID: uuid.New(), Email: "attacker@example.com"}
	victimApp := &entity.App{ID: uuid.New(), PartnerAccountID: victimAccount, Name: "Victim App"}

	h := NewReviewHandler(
		&stubReviewRepo{},
		&mockAppRepoForQueueSync{apps: map[uuid.UUID]*entity.App{victimApp.ID: victimApp}},
		&mockPartnerRepoForQueueSync{accounts: map[uuid.UUID]*entity.PartnerAccount{
			attackerUser.ID: {ID: attackerAccount, UserID: attackerUser.ID},
		}},
		nil,
	)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/"+victimApp.ID.String()+"/reviews", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("appID", victimApp.ID.String())
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	ctx = middleware.SetUserContext(ctx, attackerUser)
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()
	h.List(rec, req)

	// 404, not 403: confirming the app exists is itself a leak.
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404 — another org's reviews were served", rec.Code)
	}
}

func TestReviewList_AllowsOwnApp(t *testing.T) {
	account := uuid.New()
	user := &entity.User{ID: uuid.New(), Email: "owner@example.com"}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account, Name: "My App"}

	h := NewReviewHandler(
		&stubReviewRepo{},
		&mockAppRepoForQueueSync{apps: map[uuid.UUID]*entity.App{app.ID: app}},
		&mockPartnerRepoForQueueSync{accounts: map[uuid.UUID]*entity.PartnerAccount{
			user.ID: {ID: account, UserID: user.ID},
		}},
		nil,
	)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/"+app.ID.String()+"/reviews", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("appID", app.ID.String())
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	ctx = middleware.SetUserContext(ctx, user)
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()
	h.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 for the caller's own app", rec.Code)
	}
}
