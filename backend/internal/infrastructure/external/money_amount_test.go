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
		ok     bool
	}{
		{"19.99", 1999, true},
		{"0.29", 29, true},
		{"249.00", 24900, true},
		{"0.07", 7, true},
		{"1.005", 101, true}, // half-up at the cent boundary
		{"-19.99", -1999, true},
		{"-0.29", -29, true},
		{"0", 0, true},
		{"", 0, false},
		{"not-a-number", 0, false},
		{"1234567.89", 123456789, true},
	}

	for _, tc := range cases {
		got, ok := parseAmountCents(tc.amount)
		if got != tc.want || ok != tc.ok {
			t.Errorf("parseAmountCents(%q) = (%d, %t), want (%d, %t)", tc.amount, got, ok, tc.want, tc.ok)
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
