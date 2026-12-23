package valueobject

// SubscriptionStatus represents the Shopify subscription status
type SubscriptionStatus string

const (
	// SubscriptionStatusActive - The subscription is active and charging
	SubscriptionStatusActive SubscriptionStatus = "ACTIVE"
	// SubscriptionStatusCancelled - The subscription has been cancelled
	SubscriptionStatusCancelled SubscriptionStatus = "CANCELLED"
	// SubscriptionStatusFrozen - The subscription is frozen due to payment failure
	SubscriptionStatusFrozen SubscriptionStatus = "FROZEN"
	// SubscriptionStatusExpired - The subscription has expired
	SubscriptionStatusExpired SubscriptionStatus = "EXPIRED"
	// SubscriptionStatusPending - The subscription is pending activation
	SubscriptionStatusPending SubscriptionStatus = "PENDING"
	// SubscriptionStatusUninstalled - The app was uninstalled, or Shopify
	// deactivated the relationship (store closed/frozen). Produced by
	// GetLatestSubscriptionStatus and written to subscriptions.status, but absent
	// from this enum until F131 — so ParseSubscriptionStatus coerced it to ACTIVE
	// and an uninstalled store classified as healthy.
	SubscriptionStatusUninstalled SubscriptionStatus = "UNINSTALLED"
	// SubscriptionStatusUnknown - a status we do not model.
	//
	// It exists so "we do not know" is representable. It previously was not:
	// ParseSubscriptionStatus returned ACTIVE for anything unrecognised, and
	// ACTIVE takes the days-past-due path, so an unmodelled status read as SAFE
	// for any store charged in the last 30 days — the healthiest verdict for the
	// case with the least evidence (F131). It answers no to every predicate
	// below, so it can never be mistaken for a category.
	SubscriptionStatusUnknown SubscriptionStatus = "UNKNOWN"
)

// IsKnown reports whether this is a status we model. Callers persisting a
// status from outside (a webhook payload) should refuse an unknown one rather
// than writing it to the status column.
func (s SubscriptionStatus) IsKnown() bool {
	switch s {
	case SubscriptionStatusActive, SubscriptionStatusCancelled, SubscriptionStatusFrozen,
		SubscriptionStatusExpired, SubscriptionStatusPending, SubscriptionStatusUninstalled:
		return true
	default:
		return false
	}
}

// NormalizeShopifyStatus maps a status as Shopify's AppSubscription enum
// spells it onto the set we store, reporting ok=false for anything it does not
// recognise.
//
// Shopify's enum is wider than ours. DECLINED is the one that bites: it is a
// payment failure, GetLatestSubscriptionStatus already collapses the
// equivalent EVENT to FROZEN, but the webhook path assigned payload.Status
// verbatim — so a DECLINED webhook wrote an unmodelled status that then read
// as SAFE. ACCEPTED is mapped to ACTIVE for the same reason the
// SUBSCRIPTION_CHARGE_ACCEPTED event is.
func NormalizeShopifyStatus(s string) (SubscriptionStatus, bool) {
	switch s {
	case "DECLINED":
		return SubscriptionStatusFrozen, true
	case "ACCEPTED":
		return SubscriptionStatusActive, true
	}
	if parsed := ParseSubscriptionStatus(s); parsed.IsKnown() {
		return parsed, true
	}
	return SubscriptionStatusUnknown, false
}

// String returns the string representation
func (s SubscriptionStatus) String() string {
	return string(s)
}

// IsTerminal returns true if the subscription has ended
func (s SubscriptionStatus) IsTerminal() bool {
	return s == SubscriptionStatusCancelled ||
		s == SubscriptionStatusExpired ||
		s == SubscriptionStatusUninstalled
}

// IsActive returns true if the subscription is active
func (s SubscriptionStatus) IsActive() bool {
	return s == SubscriptionStatusActive
}

// IsFrozen returns true if the subscription is frozen
func (s SubscriptionStatus) IsFrozen() bool {
	return s == SubscriptionStatusFrozen
}

// IsPending returns true if the subscription is pending
func (s SubscriptionStatus) IsPending() bool {
	return s == SubscriptionStatusPending
}

// ParseSubscriptionStatus parses a string to SubscriptionStatus
func ParseSubscriptionStatus(s string) SubscriptionStatus {
	switch s {
	case "ACTIVE":
		return SubscriptionStatusActive
	case "CANCELLED":
		return SubscriptionStatusCancelled
	case "FROZEN":
		return SubscriptionStatusFrozen
	case "EXPIRED":
		return SubscriptionStatusExpired
	case "PENDING":
		return SubscriptionStatusPending
	case "UNINSTALLED":
		return SubscriptionStatusUninstalled
	default:
		// Anything else — including "" — is UNKNOWN, not ACTIVE. See the comment
		// on SubscriptionStatusUnknown for why the old default was a hazard
		// rather than a neutral choice (F131).
		return SubscriptionStatusUnknown
	}
}
