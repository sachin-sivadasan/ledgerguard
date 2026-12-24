package entity

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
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
	IsDemo bool
	// WebhookTokenHash is the hex SHA-256 of the app's webhook URL token (F74).
	//
	// A Shopify webhook names the SHOP and never the APP, so the delivery URL
	// carries the app identity — and because that segment is also the only thing
	// standing between a delivery and a write, it is a credential too. One value
	// does both jobs, hashed here exactly as api_keys stores its key (migration
	// 000012); the plaintext is shown once at mint time and never persisted.
	//
	// Empty means webhooks are DISABLED for this app, which is the default and
	// is also the per-app switch — there is no separate flag. An endpoint that
	// cannot resolve an app refuses.
	WebhookTokenHash string
	CreatedAt        time.Time
	UpdatedAt        time.Time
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

// webhookTokenBytes is the entropy behind a webhook URL token. 24 bytes is 192
// bits, base64url-encoded to 32 characters — long enough that guessing is not a
// threat model, short enough to paste into a Partner Dashboard URL field.
const webhookTokenBytes = 24

// MintWebhookToken generates this app's webhook URL token, stores its hash and
// returns the PLAINTEXT — which is the only time it exists in readable form.
//
// The token is both the app's identity and its credential (F74). A Shopify
// webhook names the shop and never the app, so the delivery URL has to carry
// the app; and since that URL is also all that stands between a delivery and a
// write, the same value has to be unguessable. One opaque segment does both.
//
// Re-minting REVOKES the previous token by replacing the hash. That is the only
// revocation mechanism there is: the plaintext is never stored, so a leaked URL
// cannot be invalidated any other way.
//
// The caller must show the plaintext to the developer and then forget it. If it
// is lost, mint again — there is nothing to recover.
func (a *App) MintWebhookToken() (string, error) {
	buf := make([]byte, webhookTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		// Fail rather than fall back to a weaker source. A predictable token
		// here is an open endpoint, not a degraded feature.
		return "", fmt.Errorf("generate webhook token: %w", err)
	}

	token := base64.RawURLEncoding.EncodeToString(buf)
	a.WebhookTokenHash = HashWebhookToken(token)
	return token, nil
}

// HashWebhookToken returns the hex SHA-256 of a token, matching what
// MintWebhookToken stored — the same scheme api_keys uses (migration 000012).
//
// An EMPTY token hashes to EMPTY, deliberately, and not to the SHA-256 of the
// empty string. A request arriving with no token must not produce a hash that
// could match a stored row: that would hand the endpoint to whichever app
// happened to hold it. Absence is not a value to be looked up.
func HashWebhookToken(token string) string {
	if token == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// WebhooksEnabled reports whether this app can receive webhooks.
//
// There is no separate flag: a token is what makes the endpoint able to resolve
// the app, so minting one enables the feature and clearing the hash disables
// it. New apps start disabled, which is the behaviour before F74.
func (a *App) WebhooksEnabled() bool {
	return a.WebhookTokenHash != ""
}
