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
		RevenueShareTier: valueobject.RevenueShareTierSmallDev0, // Default to 0% tier (most indie devs)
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
