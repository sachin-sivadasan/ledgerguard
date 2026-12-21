package graphql

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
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
			// Not-found rather than forbidden: confirming the id exists is
			// itself the leak. Asserted on the sentinel, not the wording.
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("err = %v, want ErrNotFound", err)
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

type stubMemberRepo struct {
	memberships []*entity.OrgMember
	err         error
}

func (s *stubMemberRepo) Create(context.Context, *entity.OrgMember) error { return nil }
func (s *stubMemberRepo) FindByID(context.Context, uuid.UUID) (*entity.OrgMember, error) {
	return nil, nil
}
func (s *stubMemberRepo) FindByOrgAndUser(context.Context, uuid.UUID, uuid.UUID) (*entity.OrgMember, error) {
	return nil, nil
}
func (s *stubMemberRepo) FindByOrgID(context.Context, uuid.UUID) ([]*entity.OrgMember, error) {
	return nil, nil
}
func (s *stubMemberRepo) FindByUserID(context.Context, uuid.UUID) ([]*entity.OrgMember, error) {
	return s.memberships, s.err
}
func (s *stubMemberRepo) CountByOrgID(context.Context, uuid.UUID) (int, error) { return 0, nil }
func (s *stubMemberRepo) Update(context.Context, *entity.OrgMember) error      { return nil }
func (s *stubMemberRepo) Delete(context.Context, uuid.UUID) error              { return nil }

// partner_accounts carries ONE user_id — whoever connected it — so resolving
// the caller's account by user alone denies every other member of the org.
// /graphql and /api/v1/chat carry no org middleware, so the memberships have to
// be resolved inside the resolver. Caught in review of PR #119 before merge.
func TestAuthorizeApp_AllowsOrgMemberWhoDidNotConnectTheAccount(t *testing.T) {
	orgID := uuid.New()
	accountID := uuid.New()
	connector := uuid.New()

	// The app belongs to the org's account, which names the connector only.
	app := &entity.App{ID: uuid.New(), PartnerAccountID: accountID, Name: "Team App"}
	colleague := &entity.User{ID: uuid.New(), Email: "colleague@example.com"}

	r := newTestResolver(func(res *Resolver) {
		res.AppRepo = &mockAppRepo{app: app, apps: []*entity.App{app}}
		res.PartnerAccountRepo = &orgOnlyPartnerRepo{
			orgID:   orgID,
			account: &entity.PartnerAccount{ID: accountID, UserID: connector, OrgID: orgID},
		}
		res.MemberRepo = &stubMemberRepo{memberships: []*entity.OrgMember{
			{ID: uuid.New(), OrgID: orgID, UserID: colleague.ID, Role: valueobject.OrgRoleViewer, Status: valueobject.MemberStatusActive},
		}}
	})

	ctx := middleware.SetUserContext(context.Background(), colleague)

	if _, err := r.authorizeApp(ctx, app.ID.String()); err != nil {
		t.Fatalf("org member denied their own org's app: %v", err)
	}

	apps, err := r.Apps(ctx)
	if err != nil {
		t.Fatalf("Apps: %v", err)
	}
	if len(apps) != 1 {
		t.Errorf("Apps returned %d apps, want 1 — the member saw an empty list", len(apps))
	}
}

// orgOnlyPartnerRepo answers by org and reports not-found by user, which is the
// real shape: one row, one user_id, one org_id.
type orgOnlyPartnerRepo struct {
	orgID   uuid.UUID
	account *entity.PartnerAccount
}

func (m *orgOnlyPartnerRepo) Create(context.Context, *entity.PartnerAccount) error { return nil }
func (m *orgOnlyPartnerRepo) FindByID(context.Context, uuid.UUID) (*entity.PartnerAccount, error) {
	return m.account, nil
}
func (m *orgOnlyPartnerRepo) FindByUserID(_ context.Context, userID uuid.UUID) (*entity.PartnerAccount, error) {
	if m.account != nil && m.account.UserID == userID {
		return m.account, nil
	}
	return nil, persistence.ErrPartnerAccountNotFound
}
func (m *orgOnlyPartnerRepo) FindByOrgID(_ context.Context, orgID uuid.UUID) (*entity.PartnerAccount, error) {
	if orgID == m.orgID {
		return m.account, nil
	}
	return nil, persistence.ErrPartnerAccountNotFound
}
func (m *orgOnlyPartnerRepo) FindByPartnerID(context.Context, string) (*entity.PartnerAccount, error) {
	return nil, persistence.ErrPartnerAccountNotFound
}
func (m *orgOnlyPartnerRepo) Update(context.Context, *entity.PartnerAccount) error { return nil }
func (m *orgOnlyPartnerRepo) Delete(context.Context, uuid.UUID) error              { return nil }
func (m *orgOnlyPartnerRepo) GetAllIDs(context.Context) ([]uuid.UUID, error)       { return nil, nil }

// A dependency failure must not be reported as "that app does not exist" — the
// chat model repeats the answer to the user as fact.
func TestAuthorizeApp_ReportsDependencyFailureSeparately(t *testing.T) {
	user := &entity.User{ID: uuid.New(), Email: "user@example.com"}
	r := newTestResolver(func(res *Resolver) {
		res.PartnerAccountRepo = &mockPartnerAccountRepo{err: errors.New("dial tcp: connection refused")}
		res.MemberRepo = &stubMemberRepo{err: errors.New("dial tcp: connection refused")}
	})

	_, err := r.authorizeApp(middleware.SetUserContext(context.Background(), user), uuid.New().String())
	if !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v, want ErrUnavailable", err)
	}
	if errors.Is(err, ErrNotFound) {
		t.Error("a database outage was reported as a missing app")
	}
}

// The apps query INCLUDES demo apps, mirroring handler.ListApps — it is the
// switcher's equivalent, so the demo app must be selectable. That makes
// labelling mandatory: the AI chat reads this type, and without isDemo a chat
// answer aggregating "your MRR across apps" quotes a seeded demo app's fixture
// revenue as the developer's own. The HTTP switcher's client can tell them
// apart because ListApps emits is_demo; the model cannot, and the "[DEMO] "
// name prefix is not something it is instructed to read.
func TestAppType_CarriesIsDemo(t *testing.T) {
	var a App
	if _, err := json.Marshal(a); err != nil {
		t.Fatalf("marshal: %v", err)
	}
	raw, _ := json.Marshal(App{IsDemo: true})
	if !strings.Contains(string(raw), `"isDemo":true`) {
		t.Errorf("App does not serialise isDemo: %s", raw)
	}
}
