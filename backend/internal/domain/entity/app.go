package entity

import (
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

type App struct {
	ID               uuid.UUID
	PartnerAccountID uuid.UUID
	PartnerAppID     string // Shopify app GID
	Name             string
	TrackingEnabled  bool
	RevenueShareTier valueobject.RevenueShareTier // Shopify revenue share tier
	InstallCount     int                          // Number of shops with app installed
	AppStoreSlug     string                       // Shopify app store slug (e.g. "whatsapp-button-chat")
	// IsDemo marks a seeded sample app. Its subscriptions, transactions and
	// snapshots are real rows produced by the production ledger rebuild from a
	// fixture, so every read path treats it normally; the flag exists so the app
	// can be EXCLUDED from a developer's real totals, plan limits, onboarding
	// state, public API responses and scheduled work. NewApp never sets it —
	// only DemoService does.
	IsDemo    bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

func NewApp(partnerAccountID uuid.UUID, partnerAppID, name string) *App {
	now := time.Now()
	return &App{
		ID:               uuid.New(),
		PartnerAccountID: partnerAccountID,
		PartnerAppID:     partnerAppID,
		Name:             name,
		TrackingEnabled:  true,
		// No guess. The tier is an OVERRIDE; when unset, consumers infer it
		// from what Shopify actually deducted. This used to write SMALL_DEV_0
		// while the column default said DEFAULT_20 and every SELECT coalesced
		// NULL to DEFAULT_20 — three disagreeing answers, one of them dead
		// code (F91).
		RevenueShareTier: valueobject.RevenueShareTierUnset,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
}

// SetRevenueShareTier updates the revenue share tier for this app
func (a *App) SetRevenueShareTier(tier valueobject.RevenueShareTier) {
	if tier.IsValid() {
		a.RevenueShareTier = tier
		a.UpdatedAt = time.Now()
	}
}

// CalculateFeeBreakdown calculates the expected fee breakdown for a given gross amount
func (a *App) CalculateFeeBreakdown(grossAmountCents int64, taxRate float64) valueobject.FeeBreakdown {
	return a.RevenueShareTier.CalculateFeeBreakdown(grossAmountCents, taxRate)
}

// ExcludeDemoApps returns the apps that are not seeded demo apps.
//
// A demo app is an ordinary row in the apps table, so every surface that
// enumerates a developer's apps sees it, and each such surface has to decide.
// The rule, rather than a census that the next caller invalidates: the app
// SWITCHER includes demo apps (handler.ListApps and its GraphQL mirror, which
// label them with is_demo); everything else excludes them. Most must not
// include them because: a demo app in a cross-app aggregate corrupts the number a developer
// checks against their bank; in the plan's app limit it locks a FREE developer
// out of connecting their first real app; in onboarding's "has apps" test it
// tells someone who has connected nothing that they are done; in the public
// Revenue API it serves sample stores to a paying API consumer; and in either
// scheduler it gets the demo re-aged nightly and the developer emailed about
// fake stores.
//
// The two that must INCLUDE demo apps are the app switcher (handler.ListApps and
// its GraphQL mirror), which is where the developer picks the demo app at all.
// They call neither this nor anything else — the decision is recorded at those
// sites.
func ExcludeDemoApps(apps []*App) []*App {
	out := make([]*App, 0, len(apps))
	for _, app := range apps {
		if app != nil && !app.IsDemo {
			out = append(out, app)
		}
	}
	return out
}
