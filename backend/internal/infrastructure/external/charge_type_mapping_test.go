package external

import (
	"testing"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// The complete __typename → ChargeType map, which nothing tested until F112.
//
// Two things make this worth a dedicated test rather than a fixture assertion.
// First, `default:` returns RECURRING, so a test asserting RECURRING for
// AppSubscriptionSale passes even if the entire switch is deleted — which is how
// TEST_PLAN.md's RC-001 was passing. Every RECURRING case here therefore has to be
// read alongside the unknown-typename case below, which pins what `default:`
// actually does.
//
// Second, CLAUDE.md §7 requires RECURRING and USAGE never to be mixed and MRR to be
// RECURRING-only, so the USAGE branch misclassifying is a money bug, not a cosmetic
// one. Before this test, no fixture anywhere set __typename: "AppUsageSale".
//
// Established by mutation testing (2026-12-21): deleting `case "AppSubscriptionSale"`
// entirely breaks NO test in this package, and cannot be made to — it falls through to
// `default:`, which returns the same value. **While F76 stands, the RECURRING cases here
// are characterisation, not verification.** Adding __typename to the fixtures (done) makes
// them exercise the real path instead of the fallthrough, which is worth having, but it
// does not make them falsifiable. Only fixing F76 can. The USAGE, ONE_TIME and REFUND
// cases are falsifiable today — verified by mutating each to a wrong value.
func TestInferChargeType(t *testing.T) {
	c := &ShopifyPartnerClient{}

	cases := []struct {
		typename string
		want     valueobject.ChargeType
		why      string
	}{
		{"AppSubscriptionSale", valueobject.ChargeTypeRecurring, "the monthly/annual plan charge — the only input to MRR"},
		{"AppUsageSale", valueobject.ChargeTypeUsage, "metered billing; must never be summed into MRR"},
		{"AppOneTimeSale", valueobject.ChargeTypeOneTime, "setup fees and add-ons"},
		{"AppSaleAdjustment", valueobject.ChargeTypeRefund, "refund, downgrade or chargeback; net is negative"},
		{"AppSaleCredit", valueobject.ChargeTypeRefund, "credit against an app charge; net is negative"},
	}

	for _, tc := range cases {
		t.Run(tc.typename, func(t *testing.T) {
			got := c.inferChargeType(transactionNode{Typename: tc.typename})
			if got != tc.want {
				t.Errorf("inferChargeType(%q) = %s, want %s — %s", tc.typename, got, tc.want, tc.why)
			}
		})
	}
}

// An unrecognised __typename becomes RECURRING, which is what makes every RECURRING
// assertion above weak on its own — and is itself finding F76: a charge type Shopify
// adds later is silently counted as recurring revenue, feeding MRR, with no log and no
// classification error.
//
// FIXED 2026-12-23 (F76). This test used to pin the bug and said: "If F76 is ever
// fixed, this test should fail and be rewritten — that failure is the point." It did,
// and this is the rewrite.
//
// An unrecognised __typename no longer maps to RECURRING. RECURRING is the one answer
// that corrupts MRR, which CLAUDE.md §7 requires to be recurring charges only, and an
// unmodelled type is exactly the case with no evidence for it. ONE_TIME keeps real
// money in total revenue while keeping it out of the recurring figure.
//
// Note what the original finding got wrong about the CONSEQUENCE: this default is
// unreachable for a type Shopify adds on its own, because `app` is selected only inside
// the five fragments the query requests, so such a node arrives with no app and
// parseTransaction drops it before reaching here. The real failure today is silent
// DROPPING, not inflation — see TestFetchTransactions_UnknownTypeIsDroppedAndReported.
// This branch becomes reachable when someone adds a fragment and forgets the mapping.
func TestInferChargeType_UnknownTypenameIsNotRecurring(t *testing.T) {
	c := &ShopifyPartnerClient{}

	for _, typename := range []string{"", "AppSubscriptionSaleV2", "SomethingShopifyAddsIn2027"} {
		got := c.inferChargeType(transactionNode{Typename: typename})
		if got == valueobject.ChargeTypeRecurring {
			t.Errorf("inferChargeType(%q) = RECURRING — an unmodelled charge type must not feed MRR", typename)
		}
		if got != valueobject.ChargeTypeOneTime {
			t.Errorf("inferChargeType(%q) = %s, want ONE_TIME", typename, got)
		}
	}
}

// An empty __typename is the shape the Partner-client fixtures had before F112: they
// identified a transaction kind by a GID substring, which production never reads. This
// asserts the trap directly, so a fixture that reintroduces it fails here rather than
// silently classifying a usage charge as recurring revenue.
func TestInferChargeType_GIDIsNotTheDiscriminator(t *testing.T) {
	c := &ShopifyPartnerClient{}

	// Compared against the no-GID result rather than against RECURRING by name, so this
	// stays meaningful if F76 is ever fixed: whatever an unknown __typename yields, a GID
	// must not change it.
	noGID := c.inferChargeType(transactionNode{})
	withGID := c.inferChargeType(transactionNode{ID: "gid://partners/AppUsageSale/67890"})
	if withGID != noGID {
		t.Fatalf("inferChargeType read the GID: %s with a GID vs %s without. It must classify on __typename only", withGID, noGID)
	}
}
