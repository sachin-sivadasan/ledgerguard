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
// This test pins the CURRENT behaviour, not the desired behaviour. If F76 is ever
// fixed, this test should fail and be rewritten — that failure is the point.
func TestInferChargeType_UnknownTypenameBecomesRecurring(t *testing.T) {
	c := &ShopifyPartnerClient{}

	for _, typename := range []string{"", "AppSubscriptionSaleV2", "SomethingShopifyAddsIn2027"} {
		if got := c.inferChargeType(transactionNode{Typename: typename}); got != valueobject.ChargeTypeRecurring {
			t.Errorf("inferChargeType(%q) = %s, want RECURRING — the default branch (F76)", typename, got)
		}
	}
}

// An empty __typename is the shape the Partner-client fixtures had before F112: they
// identified a transaction kind by a GID substring, which production never reads. This
// asserts the trap directly, so a fixture that reintroduces it fails here rather than
// silently classifying a usage charge as recurring revenue.
func TestInferChargeType_GIDIsNotTheDiscriminator(t *testing.T) {
	c := &ShopifyPartnerClient{}

	node := transactionNode{ID: "gid://partners/AppUsageSale/67890"} // no __typename
	if got := c.inferChargeType(node); got == valueobject.ChargeTypeUsage {
		t.Fatal("inferChargeType read the GID; it must classify on __typename only")
	}
}
