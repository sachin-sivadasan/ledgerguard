package external

import (
	"encoding/json"
	"testing"
)

// Shopify returns money as a decimal string. Binary float cannot represent most
// of these exactly ("19.99" is 19.989999...), so truncating the scaled value
// loses a cent on the majority of real amounts. These cases are the ones that
// used to come back a cent light.
func TestParseAmountCents(t *testing.T) {
	cases := []struct {
		amount string
		want   int64
	}{
		{"19.99", 1999},
		{"0.29", 29},
		{"249.00", 24900},
		{"0.07", 7},
		{"1.005", 101}, // half-up at the cent boundary
		{"-19.99", -1999},
		{"-0.29", -29},
		{"0", 0},
		{"", 0},
		{"not-a-number", 0},
		{"1234567.89", 123456789},
	}

	for _, tc := range cases {
		if got := parseAmountCents(tc.amount); got != tc.want {
			t.Errorf("parseAmountCents(%q) = %d, want %d", tc.amount, got, tc.want)
		}
	}
}

func TestParseAmounts_NoCentLoss(t *testing.T) {
	var node transactionNode
	if err := json.Unmarshal([]byte(`{
		"grossAmount": {"amount": "19.99", "currencyCode": "USD"},
		"netAmount":   {"amount": "16.99", "currencyCode": "USD"}
	}`), &node); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	c := &ShopifyPartnerClient{}
	gross, net, currency := c.parseAmounts(node)
	if gross != 1999 || net != 1699 || currency != "USD" {
		t.Errorf("parseAmounts = (%d, %d, %q), want (1999, 1699, \"USD\")", gross, net, currency)
	}
}
