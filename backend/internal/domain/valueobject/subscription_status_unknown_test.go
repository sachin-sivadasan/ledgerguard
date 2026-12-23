package valueobject

import "testing"

// An unrecognised status used to parse to ACTIVE. That is not a neutral
// default: ACTIVE takes the days-past-due path, so a status we do not model
// reads as SAFE for any store charged in the last 30 days — the healthiest
// possible verdict for the one case where we know the least (F131).
func TestParseSubscriptionStatus_UnknownIsNotActive(t *testing.T) {
	for _, in := range []string{"SOMETHING_NEW", "declined_lowercase", "garbage", ""} {
		got := ParseSubscriptionStatus(in)
		if got == SubscriptionStatusActive {
			t.Errorf("ParseSubscriptionStatus(%q) = ACTIVE; an unmodelled status must not impersonate a healthy one", in)
		}
		if got != SubscriptionStatusUnknown {
			t.Errorf("ParseSubscriptionStatus(%q) = %q, want UNKNOWN", in, got)
		}
		if got.IsKnown() {
			t.Errorf("%q reports IsKnown() = true", in)
		}
	}
}

func TestParseSubscriptionStatus_KnownValuesRoundTrip(t *testing.T) {
	for _, s := range []SubscriptionStatus{
		SubscriptionStatusActive, SubscriptionStatusCancelled, SubscriptionStatusFrozen,
		SubscriptionStatusExpired, SubscriptionStatusPending, SubscriptionStatusUninstalled,
	} {
		if got := ParseSubscriptionStatus(string(s)); got != s {
			t.Errorf("ParseSubscriptionStatus(%q) = %q", s, got)
		}
		if !s.IsKnown() {
			t.Errorf("%q reports IsKnown() = false", s)
		}
	}
}

// UNKNOWN must not answer yes to any of the classifier's questions — each one
// would route it to a verdict we have no evidence for.
func TestUnknownStatus_AnswersNoToEveryPredicate(t *testing.T) {
	u := SubscriptionStatusUnknown
	if u.IsActive() || u.IsFrozen() || u.IsPending() || u.IsTerminal() {
		t.Errorf("UNKNOWN claimed a category: active=%v frozen=%v pending=%v terminal=%v",
			u.IsActive(), u.IsFrozen(), u.IsPending(), u.IsTerminal())
	}
}

// Shopify's AppSubscription enum is wider than ours. DECLINED is the one that
// matters: it is a payment failure, the event mapper already collapses it to
// FROZEN, and the webhook path took payload.Status raw — so a DECLINED webhook
// landed in the status column unmodelled and read as SAFE.
func TestNormalizeShopifyStatus(t *testing.T) {
	cases := map[string]SubscriptionStatus{
		"ACTIVE":      SubscriptionStatusActive,
		"CANCELLED":   SubscriptionStatusCancelled,
		"FROZEN":      SubscriptionStatusFrozen,
		"EXPIRED":     SubscriptionStatusExpired,
		"PENDING":     SubscriptionStatusPending,
		"UNINSTALLED": SubscriptionStatusUninstalled,
		// Shopify vocabulary we do not store verbatim, mapped the same way
		// GetLatestSubscriptionStatus maps the equivalent events.
		"DECLINED": SubscriptionStatusFrozen,
		"ACCEPTED": SubscriptionStatusActive,
	}
	for in, want := range cases {
		got, ok := NormalizeShopifyStatus(in)
		if !ok {
			t.Errorf("NormalizeShopifyStatus(%q) reported unrecognised", in)
			continue
		}
		if got != want {
			t.Errorf("NormalizeShopifyStatus(%q) = %q, want %q", in, got, want)
		}
	}

	for _, in := range []string{"", "WAT", "active"} {
		if got, ok := NormalizeShopifyStatus(in); ok {
			t.Errorf("NormalizeShopifyStatus(%q) = (%q, true); an unrecognised status must be reported so the caller can refuse it", in, got)
		}
	}
}
