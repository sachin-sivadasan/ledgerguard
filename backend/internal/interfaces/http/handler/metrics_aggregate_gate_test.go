package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// aggregateFor runs GET /metrics/aggregate for an org on the given tier.
// A nil tier means no organization in context at all.
func aggregateFor(t *testing.T, tier *valueobject.PlanTier) (int, map[string]any) {
	t.Helper()

	userID := uuid.New()
	pa := &entity.PartnerAccount{ID: uuid.New(), UserID: userID}
	h := NewMetricsHandler(
		&mockMetricsAggregator{},
		&mockAppRepoForSub{app: &entity.App{ID: uuid.New(), PartnerAccountID: pa.ID}},
		&mockPartnerRepoForSub{account: pa},
	)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/aggregate", nil)
	ctx := contextWithUser(req.Context(), &entity.User{ID: userID, Role: valueobject.RoleOwner})
	if tier != nil {
		ctx = contextWithOrg(ctx, &entity.Organization{ID: uuid.New(), PlanTier: *tier})
	}
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()
	h.GetAggregateMetrics(rec, req)

	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body
}

func tierPtr(t valueobject.PlanTier) *valueobject.PlanTier { return &t }

// proOrgContext is for the OTHER aggregate tests: the endpoint is PRO-gated
// now (F101), so a test exercising anything past the gate must pass it. In
// production OrgContextMW always supplies an org on this route.
func proOrgContext(ctx context.Context) context.Context {
	return contextWithOrg(ctx, &entity.Organization{ID: uuid.New(), PlanTier: valueobject.PlanTierPro})
}

// The portfolio view is a PRO feature per ADR-037 point 5, and the gate lived
// ONLY in the Flutter chip: the endpoint had no tier check of any kind, so any
// authenticated FREE caller got per-app MRR, at-risk cents, and subscription
// and at-risk counts for every app under the partner account (F101).
//
// Hiding a chip is not a gate. A gate is something curl runs into.
func TestGetAggregateMetrics_RefusesBelowPro(t *testing.T) {
	for name, tier := range map[string]valueobject.PlanTier{
		"free":    valueobject.PlanTierFree,
		"starter": valueobject.PlanTierStarter,
	} {
		t.Run(name, func(t *testing.T) {
			code, body := aggregateFor(t, tierPtr(tier))

			if code == http.StatusOK {
				t.Fatalf("a %s org received the portfolio view", name)
			}
			if code != http.StatusPaymentRequired {
				t.Errorf("status = %d, want 402 (the convention for a plan refusal here)", code)
			}
			// The refusal must not leak the thing it refuses.
			if _, leaked := body["total_mrr_cents"]; leaked {
				t.Errorf("the refusal body carries portfolio figures: %v", body)
			}
		})
	}
}

func TestGetAggregateMetrics_AllowsPro(t *testing.T) {
	code, _ := aggregateFor(t, tierPtr(valueobject.PlanTierPro))
	if code != http.StatusOK {
		t.Errorf("a PRO org was refused the portfolio view: status %d", code)
	}
}

// OrgContextMW is applied CONDITIONALLY in the router (`if cfg.OrgContextMW != nil`),
// so a nil org is reachable. With no org there is no entitlement to establish,
// which must mean refuse — not allow.
func TestGetAggregateMetrics_FailsClosedWithoutAnOrg(t *testing.T) {
	code, body := aggregateFor(t, nil)

	if code == http.StatusOK {
		t.Fatal("the portfolio view was served with no organization in context — the gate fails OPEN")
	}
	if code != http.StatusPaymentRequired {
		t.Errorf("status = %d, want 402", code)
	}
	if _, leaked := body["total_mrr_cents"]; leaked {
		t.Errorf("the refusal body carries portfolio figures: %v", body)
	}
}
