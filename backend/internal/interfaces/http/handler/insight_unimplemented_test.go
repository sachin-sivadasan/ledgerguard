package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
)

type countingInsightRepo struct{ queries int }

func (r *countingInsightRepo) Upsert(context.Context, *entity.DailyInsight) error { return nil }
func (r *countingInsightRepo) FindByAppIDAndDate(context.Context, uuid.UUID, time.Time) (*entity.DailyInsight, error) {
	r.queries++
	return nil, persistence.ErrDailyInsightNotFound
}
func (r *countingInsightRepo) FindLatestByAppID(context.Context, uuid.UUID) (*entity.DailyInsight, error) {
	r.queries++
	return nil, persistence.ErrDailyInsightNotFound
}
func (r *countingInsightRepo) FindByAppIDRange(context.Context, uuid.UUID, time.Time, time.Time) ([]*entity.DailyInsight, error) {
	r.queries++
	return nil, nil
}

// GetDailyInsight answered 200 with:
//
//	"No insights available yet. Insights are generated daily after your first sync."
//
// They are not generated daily, or ever. NewAIInsightService — the only writer
// of daily_insight tree-wide — has five call sites, all in its own test file,
// and main.go never constructs it. So a shipped endpoint permanently served an
// empty table behind a sentence promising it would fill (F103).
//
// AI insights are a planned feature, so the route stays. The promise does not.
// InsightsService.fetchInsights already returns [] on any DioException, so a
// 501 renders exactly as today's empty state — no new error surface.
func TestGetDailyInsight_ReportsNotImplemented(t *testing.T) {
	userID := uuid.New()
	pa := &entity.PartnerAccount{ID: uuid.New(), UserID: userID}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: pa.ID}

	repo := &countingInsightRepo{}
	h := NewInsightHandler(repo, &mockAppRepoForSub{app: app}, &mockPartnerRepoForSub{account: pa})

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	ctx := contextWithUser(req.Context(), &entity.User{ID: userID, Role: valueobject.RoleOwner})
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("appID", app.ID.String())
	req = req.WithContext(context.WithValue(ctx, chi.RouteCtxKey, rctx))

	rec := httptest.NewRecorder()
	h.GetDailyInsight(rec, req)

	if rec.Code == http.StatusOK {
		t.Fatalf("answered 200: %s", rec.Body.String())
	}
	if rec.Code != http.StatusNotImplemented {
		t.Errorf("status = %d, want 501", rec.Code)
	}

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %q", rec.Body.String())
	}
	msg := strings.ToLower(rec.Body.String())
	// The old copy promised daily generation. Nothing generates them.
	if strings.Contains(msg, "generated daily") || strings.Contains(msg, "after your first sync") {
		t.Errorf("the response still promises insights will appear: %s", rec.Body.String())
	}

	// And it must not have touched the table it cannot usefully read.
	if repo.queries != 0 {
		t.Errorf("queried daily_insight %d time(s) for a feature with no writer", repo.queries)
	}
}
