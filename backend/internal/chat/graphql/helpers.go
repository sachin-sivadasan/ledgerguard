package graphql

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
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

// authorizeApp parses an app id from the arguments and confirms it belongs to
// the caller's partner account.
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

	account, err := r.PartnerAccountRepo.FindByUserID(ctx, user.ID)
	if err != nil || account == nil {
		return uuid.Nil, fmt.Errorf("app %w", ErrNotFound)
	}

	app, err := r.AppRepo.FindByID(ctx, appUUID)
	if err != nil || app == nil || app.PartnerAccountID != account.ID {
		return uuid.Nil, fmt.Errorf("app %w", ErrNotFound)
	}

	return appUUID, nil
}
