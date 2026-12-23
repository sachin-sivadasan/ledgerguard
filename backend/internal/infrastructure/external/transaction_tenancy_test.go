package external

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// mixedOrgStream serves what the Partner API actually returns: the WHOLE
// organization's transactions. `transactions(...)` takes no app argument, so
// there is no way to ask for less.
func mixedOrgStream(t *testing.T, capturedQuery *string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if capturedQuery != nil {
			*capturedQuery = req.Query
		}

		node := func(id, appGID, amount string) map[string]any {
			return map[string]any{
				"node": map[string]any{
					"__typename":  "AppSubscriptionSale",
					"id":          id,
					"createdAt":   "2024-01-15T10:00:00Z",
					"app":         map[string]any{"id": appGID, "name": "App " + appGID},
					"shop":        map[string]any{"id": "gid://shopify/Shop/1", "myshopifyDomain": "s.myshopify.com", "name": "S"},
					"grossAmount": map[string]any{"amount": amount, "currencyCode": "USD"},
					"netAmount":   map[string]any{"amount": amount, "currencyCode": "USD"},
				},
				"cursor": "c" + id,
			}
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"transactions": map[string]any{
					"edges": []map[string]any{
						node("gid://partners/AppSubscriptionSale/1", "gid://partners/App/MINE", "10.00"),
						node("gid://partners/AppSubscriptionSale/2", "gid://partners/App/THEIRS", "999.00"),
						node("gid://partners/AppSubscriptionSale/3", "gid://partners/App/MINE", "20.00"),
					},
					"pageInfo": map[string]any{"hasNextPage": false},
				},
			},
		})
	}))
}

// The request asks for the organization's entire transaction stream, and
// parseTransaction stamps every surviving node with the CALLER's appID. So
// another app's revenue landed in this app's ledger, inflating its MRR and
// earnings (F94/F82).
//
// A variable named appId was sent under the comment "Pass app GID so the API
// returns only this app's transactions". The query declares only
// ($first, $after, $createdAtMin, $createdAtMax) — the string appId appears
// nowhere in it — so it was accepted and ignored.
func TestFetchTransactions_ExcludesOtherAppsInTheSameOrg(t *testing.T) {
	var query string
	server := mixedOrgStream(t, &query)
	defer server.Close()

	client := &ShopifyPartnerClient{httpClient: server.Client(), baseURL: server.URL}

	ctx := WithPartnerAppGID(
		WithOrganizationID(context.Background(), "org123"),
		"gid://partners/App/MINE",
	)
	txns, err := client.FetchTransactions(ctx, "test-token", uuid.New(),
		time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(txns) != 2 {
		t.Fatalf("got %d transactions, want 2 — the third belongs to another app in this org", len(txns))
	}
	for _, tx := range txns {
		if tx.PartnerAppGID != "gid://partners/App/MINE" {
			t.Errorf("a transaction from %s was kept: another app's revenue is in this app's ledger", tx.PartnerAppGID)
		}
		if tx.GrossAmountCents == 99900 {
			t.Error("the other app's $999 charge was attributed to this app")
		}
	}

	// The comment claimed a server-side filter. There isn't one — if a future
	// change adds a real appId argument this assertion should be revisited
	// deliberately, not silently.
	if strings.Contains(query, "appId") {
		t.Errorf("the query now references appId; the client-side filter may be redundant — check the Partner API schema:\n%s", query)
	}
}

// Without the GID there is no way to tell this app's transactions from the
// organization's, and the failure mode is silent mis-attribution. Both
// production callers set it, so this can only fire on a new caller that
// forgot — which is exactly when it should.
func TestFetchTransactions_RefusesWithoutTheAppGID(t *testing.T) {
	server := mixedOrgStream(t, nil)
	defer server.Close()

	client := &ShopifyPartnerClient{httpClient: server.Client(), baseURL: server.URL}

	ctx := WithOrganizationID(context.Background(), "org123") // no app GID
	_, err := client.FetchTransactions(ctx, "test-token", uuid.New(),
		time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC))

	if err == nil {
		t.Fatal("transactions were fetched with no app GID — every node would be stamped with the caller's appID")
	}
	if !strings.Contains(err.Error(), "GID") {
		t.Errorf("error does not name the missing GID: %v", err)
	}
}
