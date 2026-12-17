package graphql

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
)

// Nine of the ten query resolvers took an id straight from the arguments and
// never asked who was calling. Both entry points are client-reachable: the
// /graphql endpoint, and /api/v1/chat, which injects a client-supplied app_id
// into the tool calls. Only Apps consulted identity.
func TestResolvers_RejectAnotherTenantsIDs(t *testing.T) {
	victimApp := &entity.App{ID: uuid.New(), PartnerAccountID: uuid.New(), Name: "Victim App"}
	callerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	caller := &entity.User{ID: callerAccount.UserID, Email: "caller@example.com"}

	victimSub := &entity.Subscription{ID: uuid.New(), AppID: victimApp.ID, MyshopifyDomain: "victim.myshopify.com"}

	r := newTestResolver(func(res *Resolver) {
		res.AppRepo = &mockAppRepo{app: victimApp}
		res.PartnerAccountRepo = &mockPartnerAccountRepo{account: callerAccount}
		res.SubscriptionRepo = &mockSubscriptionRepo{subscription: victimSub}
	})

	ctx := middleware.SetUserContext(context.Background(), caller)
	appID := victimApp.ID.String()

	calls := map[string]func() error{
		"subscriptions": func() error { _, err := r.Subscriptions(ctx, appID, nil, nil, nil, nil, nil); return err },
		"metrics":       func() error { _, err := r.Metrics(ctx, appID); return err },
		"metricsTrend":  func() error { _, err := r.MetricsTrend(ctx, appID, nil, nil); return err },
		"storeHealth":   func() error { _, err := r.StoreHealth(ctx, appID, "victim.myshopify.com"); return err },
		"earnings":      func() error { _, err := r.Earnings(ctx, appID); return err },
		"transactions": func() error {
			_, err := r.Transactions(ctx, appID, nil, nil, nil, nil, nil, nil)
			return err
		},
		"riskSummary":  func() error { _, err := r.RiskSummary(ctx, appID); return err },
		"app":          func() error { _, err := r.App(ctx, appID); return err },
		"subscription": func() error { _, err := r.Subscription(ctx, victimSub.ID.String()); return err },
	}

	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			err := call()
			if err == nil {
				t.Fatal("resolver served another tenant's data")
			}
			if !strings.Contains(err.Error(), "not found") {
				// "not found" rather than "forbidden": confirming the id exists
				// is itself the leak.
				t.Errorf("err = %q, want a not-found error", err)
			}
		})
	}
}

func TestResolvers_RequireAuthentication(t *testing.T) {
	r := newTestResolver()
	if _, err := r.Metrics(context.Background(), uuid.New().String()); err == nil {
		t.Error("an unauthenticated caller reached the metrics resolver")
	}
}
