package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// A demo app is an ordinary row in the apps table, so every surface that
// enumerates a developer's apps sees it. Eleven call sites do, and each needs a
// decision. These four are the ones where the wrong decision is an outright bug
// rather than a judgment call.

// demoAwareAggregator reports MRR per app so the exclusion is measurable:
// a real app with 1000, a demo app with 99999.
type demoAwareAggregator struct {
	byApp map[uuid.UUID]int64
}

func (a *demoAwareAggregator) GetPeriodMetrics(ctx context.Context, appID uuid.UUID, dr valueobject.DateRange) (*entity.PeriodMetrics, error) {
	mrr, ok := a.byApp[appID]
	if !ok {
		return &entity.PeriodMetrics{Period: dr}, nil
	}
	return &entity.PeriodMetrics{
		Period:  dr,
		Current: &entity.MetricsSummary{ActiveMRRCents: mrr, SafeCount: 1},
	}, nil
}

// The aggregate is the developer's "all apps" number — the one they would quote
// to an investor or check against their bank. Sample data in it is the same
// defect as the fabrication Task 3 deleted, arriving by a different route.
//
// AppCount must drop the demo app too, or the header count disagrees with the
// list beneath it.
func TestGetAggregateMetrics_ExcludesDemoApps(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	real := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/4599915", Name: "Real App"}
	demo := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/lg-demo", Name: "[DEMO] Sample App", IsDemo: true}

	agg := &demoAwareAggregator{byApp: map[uuid.UUID]int64{real.ID: 1000, demo.ID: 99999}}
	h := NewMetricsHandler(agg, &mockAppRepo{apps: []*entity.App{real, demo}}, &mockPartnerRepoForApp{account: account})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/aggregate", nil)
	req = req.WithContext(proOrgContext(contextWithUser(req.Context(), &entity.User{ID: account.UserID, Role: valueobject.RoleOwner})))

	rec := httptest.NewRecorder()
	h.GetAggregateMetrics(rec, req)

	var resp AggregateMetricsResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.TotalMRRCents != 1000 {
		t.Errorf("aggregate MRR is %d, want 1000 — the demo app's 99999 leaked into the developer's own total", resp.TotalMRRCents)
	}
	if resp.AppCount != 1 {
		t.Errorf("app_count is %d, want 1 — it disagrees with the apps list", resp.AppCount)
	}
	for _, s := range resp.Apps {
		if s.Name == demo.Name {
			t.Error("the demo app appears in the aggregate's per-app breakdown")
		}
	}
}

// A FREE or STARTER developer gets one app. If the demo app consumes it, then
// turning demo mode on to evaluate the product locks them out of connecting the
// real app they came to track — and the error says "app limit reached", which
// gives them no way to work out why.
func TestSelectApp_DemoAppDoesNotConsumeTheAppLimit(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	demo := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/lg-demo", Name: "[DEMO] Sample App", IsDemo: true}

	appRepo := &mockAppRepo{apps: []*entity.App{demo}, findErr: errors.New("not found")}
	h := NewAppHandler(nil, &mockPartnerRepoForApp{account: account}, appRepo, nil)

	body := `{"partner_app_id": "gid://partners/App/4599915", "name": "Real App"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/select", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	ctx := contextWithUser(req.Context(), &entity.User{ID: account.UserID, Role: valueobject.RoleOwner})
	ctx = contextWithOrg(ctx, &entity.Organization{ID: uuid.New(), PlanTier: valueobject.PlanTierStarter})
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()
	h.SelectApp(rec, req)

	if rec.Code != http.StatusCreated {
		t.Errorf("a developer whose only app is the demo app could not add their first real one: %d (%s)", rec.Code, rec.Body.String())
	}
}

type onboardingUserRepo struct {
	user *entity.User
}

func (r *onboardingUserRepo) FindByID(ctx context.Context, id uuid.UUID) (*entity.User, error) {
	return r.user, nil
}

func (r *onboardingUserRepo) FindByFirebaseUID(ctx context.Context, uid string) (*entity.User, error) {
	return r.user, nil
}

func (r *onboardingUserRepo) Create(ctx context.Context, u *entity.User) error { return nil }
func (r *onboardingUserRepo) Update(ctx context.Context, u *entity.User) error { return nil }
func (r *onboardingUserRepo) UpdatePlanTier(ctx context.Context, id uuid.UUID, tier valueobject.PlanTier) (valueobject.PlanTier, error) {
	return valueobject.PlanTierFree, nil
}

// Onboarding's whole job is getting the developer to connect a real app. A demo
// app satisfying "has apps" tells someone who has connected nothing that they
// are done, and next_step jumps to "complete" — so they never reach the step the
// product depends on.
func TestOnboardingStatus_DemoAppDoesNotCountAsHavingApps(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	user := &entity.User{ID: account.UserID, Role: valueobject.RoleOwner}
	demo := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/lg-demo", Name: "[DEMO] Sample App", IsDemo: true}

	h := NewOnboardingHandler(
		&onboardingUserRepo{user: user},
		&mockPartnerRepoForApp{account: account},
		&mockAppRepo{apps: []*entity.App{demo}},
	)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/users/onboarding-status", nil)
	req = req.WithContext(contextWithUser(req.Context(), user))

	rec := httptest.NewRecorder()
	h.GetStatus(rec, req)

	var resp OnboardingStatusResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.HasApps {
		t.Error("has_apps is true when the only app is the demo app")
	}
	if resp.NextStep != "select_app" {
		t.Errorf("next_step is %q, want \"select_app\" — the developer has connected nothing", resp.NextStep)
	}
}

// The same test on the other side of the same question: Complete's precondition
// is "must select at least one app", and a demo app must not satisfy it.
func TestOnboardingComplete_DemoAppDoesNotSatisfyThePrecondition(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	user := &entity.User{ID: account.UserID, Role: valueobject.RoleOwner}
	demo := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, PartnerAppID: "gid://partners/App/lg-demo", Name: "[DEMO] Sample App", IsDemo: true}

	h := NewOnboardingHandler(
		&onboardingUserRepo{user: user},
		&mockPartnerRepoForApp{account: account},
		&mockAppRepo{apps: []*entity.App{demo}},
	)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/onboarding-complete", nil)
	req = req.WithContext(contextWithUser(req.Context(), user))

	rec := httptest.NewRecorder()
	h.Complete(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("onboarding completed with only a demo app connected: %d (%s)", rec.Code, rec.Body.String())
	}
}
