package graphql

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
)

func mapEntitySubscription(sub *entity.Subscription, now time.Time) *AppSubscription {
	s := &AppSubscription{
		ID:              sub.ID.String(),
		Domain:          sub.MyshopifyDomain,
		ShopName:        sub.ShopName,
		Status:          AppSubscriptionStatus(sub.Status),
		RiskState:       RiskState(sub.RiskState),
		MrrCents:        int(sub.MRRCents()),
		Currency:        sub.Currency,
		BillingInterval: BillingInterval(sub.BillingInterval),
	}

	if sub.PlanName != "" {
		plan := sub.PlanName
		s.Plan = &plan
	}

	if sub.LastRecurringChargeDate != nil {
		s.LastPaymentDate = sub.LastRecurringChargeDate
	}

	if sub.ExpectedNextChargeDate != nil {
		s.ExpectedNextCharge = sub.ExpectedNextChargeDate
	}

	if sub.ExpectedNextChargeDate != nil && now.After(*sub.ExpectedNextChargeDate) {
		days := int(now.Sub(*sub.ExpectedNextChargeDate).Hours() / 24)
		s.DaysPastDue = &days
	}

	return s
}

func mapEntityTransaction(tx *entity.Transaction) *Transaction {
	t := &Transaction{
		ID:               tx.ID.String(),
		Domain:           tx.MyshopifyDomain,
		ShopName:         tx.ShopName,
		ChargeType:       ChargeType(tx.ChargeType),
		GrossAmountCents: int(tx.GrossAmountCents),
		NetAmountCents:   int(tx.AmountCents()),
		Currency:         tx.Currency,
		TransactionDate:  tx.CreatedDate,
	}
	if tx.SubscriptionGID != "" {
		t.SubscriptionGid = &tx.SubscriptionGID
	}
	if tx.BillingInterval != "" {
		bi := BillingInterval(tx.BillingInterval)
		t.BillingInterval = &bi
	}
	return t
}

func derefInt(p *int, def int) int {
	if p != nil {
		return *p
	}
	return def
}

// ErrNotFound is what every resolver returns for an id the caller may not see.
// It deliberately does not distinguish "no such app" from "someone else's app":
// confirming that an id exists is itself the leak.
var ErrNotFound = errors.New("not found")

// ErrUnavailable is returned when authorization could not be DECIDED because a
// dependency failed. It must not be collapsed into ErrNotFound: an answer of
// "that app does not exist" during a database outage is a lie the chat model
// will repeat to the user with confidence.
var ErrUnavailable = errors.New("service temporarily unavailable")

func isNotFound(err error) bool {
	return errors.Is(err, persistence.ErrAppNotFound) ||
		errors.Is(err, persistence.ErrPartnerAccountNotFound)
}

// callerAccountIDs returns every partner account the caller can legitimately
// reach.
//
// This is NOT just FindByUserID. partner_accounts carries a single user_id —
// whoever connected it — plus an org_id, so an org with several members has one
// row naming only the connector. Resolving by user alone would deny every other
// member of that org, which is why the REST side resolves org-first
// (handler.resolvePartnerAccount). /graphql and /api/v1/chat carry no
// OrgContextMW, so there is no org in context to prefer and the memberships are
// resolved here instead.
func (r *queryResolver) callerAccountIDs(ctx context.Context, user *entity.User) (map[uuid.UUID]struct{}, error) {
	ids := make(map[uuid.UUID]struct{}, 2)
	failed := false

	add := func(acc *entity.PartnerAccount, err error) {
		switch {
		case err != nil && !isNotFound(err):
			failed = true
		case acc != nil:
			ids[acc.ID] = struct{}{}
		}
	}

	// Prefer an org already on the context, for callers that do have one.
	if org := middleware.OrgFromContext(ctx); org != nil {
		add(r.PartnerAccountRepo.FindByOrgID(ctx, org.ID))
	}

	add(r.PartnerAccountRepo.FindByUserID(ctx, user.ID))

	if r.MemberRepo != nil {
		memberships, err := r.MemberRepo.FindByUserID(ctx, user.ID)
		if err != nil {
			failed = true
		}
		for _, m := range memberships {
			if !m.IsActive() {
				continue
			}
			add(r.PartnerAccountRepo.FindByOrgID(ctx, m.OrgID))
		}
	}

	// Only report a dependency failure when it could have changed the answer.
	if failed && len(ids) == 0 {
		return nil, ErrUnavailable
	}
	return ids, nil
}

// authorizeApp parses an app id from the arguments and confirms it belongs to
// a partner account the caller can reach.
//
// Nine of the ten query resolvers used to take an id straight from the
// arguments and query on it. Both entry points are client-reachable — the
// /graphql endpoint, and /api/v1/chat, which injects a client-supplied app_id
// into tool calls — so any authenticated user could read any tenant's
// subscriptions, metrics, earnings and transactions by passing their app id.
func (r *queryResolver) authorizeApp(ctx context.Context, appID string) (uuid.UUID, error) {
	appUUID, err := uuid.Parse(appID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("invalid app ID: %w", err)
	}

	user := middleware.UserFromContext(ctx)
	if user == nil {
		return uuid.Nil, errors.New("authentication required")
	}

	accountIDs, err := r.callerAccountIDs(ctx, user)
	if err != nil {
		return uuid.Nil, err
	}

	app, err := r.AppRepo.FindByID(ctx, appUUID)
	if err != nil && !isNotFound(err) {
		return uuid.Nil, ErrUnavailable
	}
	if app == nil || err != nil {
		return uuid.Nil, fmt.Errorf("app %w", ErrNotFound)
	}
	if _, ok := accountIDs[app.PartnerAccountID]; !ok {
		return uuid.Nil, fmt.Errorf("app %w", ErrNotFound)
	}

	return appUUID, nil
}
