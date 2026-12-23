package external

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// A node of a type Shopify adds later matches none of the five fragments the
// query requests, so it arrives with __typename set and nothing else — no
// app, no amounts.
func serveUnknownType(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"transactions": map[string]any{
					"edges": []map[string]any{
						{
							"cursor": "c1",
							"node": map[string]any{
								"__typename": "AppFutureRevenueSale",
								"id":         "gid://partners/AppFutureRevenueSale/1",
								"createdAt":  "2024-01-15T10:00:00Z",
							},
						},
						{
							"cursor": "c2",
							"node": map[string]any{
								"__typename":  "AppSubscriptionSale",
								"id":          "gid://partners/AppSubscriptionSale/2",
								"createdAt":   "2024-01-16T10:00:00Z",
								"app":         map[string]any{"id": "gid://partners/App/MINE", "name": "Mine"},
								"shop":        map[string]any{"id": "gid://shopify/Shop/1", "myshopifyDomain": "s.myshopify.com", "name": "S"},
								"grossAmount": map[string]any{"amount": "10.00", "currencyCode": "USD"},
								"netAmount":   map[string]any{"amount": "10.00", "currencyCode": "USD"},
							},
						},
					},
					"pageInfo": map[string]any{"hasNextPage": false},
				},
			},
		})
	}))
}

// F76 says an unrecognised __typename "becomes recurring revenue" via
// inferChargeType's `default`. It does not — and the truth is worth pinning,
// because it is the opposite failure.
//
// parseTransaction returns nil when node.App == nil, and `app` is selected
// only INSIDE the five fragments the query asks for. A type Shopify adds
// later therefore has no app, is dropped before inferChargeType is ever
// reached, and the revenue silently vanishes from the ledger rather than
// inflating MRR. Totals quietly understate, and nothing says so.
func TestFetchTransactions_UnknownTypeIsDroppedAndReported(t *testing.T) {
	server := serveUnknownType(t)
	defer server.Close()

	core, recorded := observer.New(zapcore.WarnLevel)
	ctx := logging.ContextWithLogger(
		WithPartnerAppGID(WithOrganizationID(context.Background(), "org123"), "gid://partners/App/MINE"),
		zap.New(core),
	)

	client := &ShopifyPartnerClient{httpClient: server.Client(), baseURL: server.URL}
	txns, err := client.FetchTransactions(ctx, "test-token", uuid.New(),
		time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// The known node survives; the unknown one is not silently turned into MRR.
	if len(txns) != 1 {
		t.Fatalf("got %d transactions, want 1", len(txns))
	}
	if txns[0].ChargeType != valueobject.ChargeTypeRecurring {
		t.Errorf("the known subscription node parsed as %s", txns[0].ChargeType)
	}

	// Dropping revenue is not harmless. A new Shopify revenue type must be
	// visible, or the ledger understates and nothing explains the gap.
	var named bool
	for _, e := range recorded.All() {
		if tn, ok := e.ContextMap()["typename"]; ok && tn == "AppFutureRevenueSale" {
			named = true
		}
	}
	if !named {
		t.Errorf("a transaction of an unmodelled type was dropped and never named in a log; %d lines at Warn+", recorded.Len())
	}
}

// Defence in depth for the path that WOULD make F76 real: someone adds a
// fragment for a new sale type and forgets inferChargeType. The default then
// fires, and RECURRING is the one answer that corrupts MRR — which CLAUDE.md
// §7 requires to be recurring charges only.
func TestInferChargeType_UnknownIsNotRecurring(t *testing.T) {
	c := &ShopifyPartnerClient{}
	got := c.inferChargeType(transactionNode{Typename: "AppFutureRevenueSale"})

	if got == valueobject.ChargeTypeRecurring {
		t.Error("an unmodelled charge type defaulted to RECURRING, which counts it as MRR")
	}
	if got != valueobject.ChargeTypeOneTime {
		t.Errorf("got %s, want ONE_TIME — revenue we received but cannot classify as recurring", got)
	}
}

// The five types the query fetches must each still map to their own meaning;
// the new default must not have swallowed one.
func TestInferChargeType_KnownTypesUnchanged(t *testing.T) {
	c := &ShopifyPartnerClient{}
	for typename, want := range map[string]valueobject.ChargeType{
		"AppSubscriptionSale": valueobject.ChargeTypeRecurring,
		"AppUsageSale":        valueobject.ChargeTypeUsage,
		"AppOneTimeSale":      valueobject.ChargeTypeOneTime,
		"AppSaleAdjustment":   valueobject.ChargeTypeRefund,
		"AppSaleCredit":       valueobject.ChargeTypeRefund,
	} {
		if got := c.inferChargeType(transactionNode{Typename: typename}); got != want {
			t.Errorf("%s → %s, want %s", typename, got, want)
		}
	}
}
