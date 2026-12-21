package external

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Shopify tells us the billing interval. We must not guess it.
//
// AppSubscriptionSale exposes billingInterval: AppPricingInterval (ANNUAL or
// EVERY_30_DAYS — the complete enum, confirmed against the Partner API schema).
// The transaction query did not request it, so Transaction.BillingInterval
// arrived empty and LedgerService.detectBillingInterval inferred the interval
// from the average gap between a store's recurring charges — defaulting to
// MONTHLY whenever there are fewer than two.
//
// That default is a money bug, not a cosmetic one. Subscription.MRRCents divides
// an annual price by 12, so a store with a single annual charge is stored MONTHLY
// and its MRR is reported TWELVE TIMES too high — and it is precisely the store
// with too little history for anyone to notice by. A developer's first annual
// customer is the worst case (F132).
//
// The demo fixture already works around this by setting BillingInterval on each
// row explicitly, which is why the demo's annual store reads correctly and a real
// one would not.
func TestParseTransaction_TakesBillingIntervalFromShopify(t *testing.T) {
	c := &ShopifyPartnerClient{}
	appID := uuid.New()

	for _, tc := range []struct {
		name  string
		given string
		want  string
	}{
		{"annual", "ANNUAL", "ANNUAL"},
		{"every 30 days", "EVERY_30_DAYS", "EVERY_30_DAYS"},
		// Absent is still absent — the rebuild's detection is the fallback for a
		// charge type that genuinely has no interval, not something to invent.
		{"absent", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// App must be non-nil: parseTransaction drops a node without one.
			node := transactionNode{
				Typename:        "AppSubscriptionSale",
				ID:              "gid://partners/AppSubscriptionSale/1",
				CreatedAt:       "2026-06-15T12:00:00Z",
				ChargeID:        "gid://shopify/AppSubscription/1",
				BillingInterval: tc.given,
			}
			node.App = &struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			}{ID: "gid://partners/App/1", Name: "Test App"}

			tx := c.parseTransaction(node, appID)
			if tx == nil {
				t.Fatal("parseTransaction returned nil")
			}
			if tx.BillingInterval != tc.want {
				t.Errorf("BillingInterval = %q, want %q — the rebuild then guesses from charge spacing and defaults a single-charge store to MONTHLY",
					tx.BillingInterval, tc.want)
			}
		})
	}
}

// The field has to be in the query, or the struct tag above is decorative. A
// GraphQL response only carries the fields the query asked for, which is the same
// trap that left isDemo unreachable by the chat modules for a day.
func TestTransactionQueryRequestsBillingInterval(t *testing.T) {
	src := readClientSource(t)

	// The AppSubscriptionSale fragment in the transactions query must select it.
	idx := indexOfNth(src, "... on AppSubscriptionSale {", 2)
	if idx < 0 {
		t.Fatal("could not find the transactions query's AppSubscriptionSale fragment")
	}
	fragment := src[idx:]
	if end := indexOf(fragment, "... on AppUsageSale"); end > 0 {
		fragment = fragment[:end]
	}
	if !contains(fragment, "billingInterval") {
		t.Error("the transactions query's AppSubscriptionSale fragment does not select billingInterval, so Transaction.BillingInterval is always empty and the rebuild guesses")
	}
}

func readClientSource(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Clean("shopify_partner_client.go"))
	if err != nil {
		t.Fatalf("read client source: %v", err)
	}
	return string(b)
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
func indexOf(s, sub string) int   { return strings.Index(s, sub) }

// indexOfNth returns the index of the nth occurrence of sub, or -1.
func indexOfNth(s, sub string, n int) int {
	offset := 0
	for i := 0; i < n; i++ {
		idx := strings.Index(s[offset:], sub)
		if idx < 0 {
			return -1
		}
		offset += idx
		if i < n-1 {
			offset += len(sub)
		}
	}
	return offset
}
