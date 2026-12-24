package external

import (
	"encoding/json"
	"testing"
)

// "USD" was both the sentinel for "no currency seen yet" and a real currency.
//
//	currency = "USD"
//	if node.GrossAmount != nil { currency = node.GrossAmount.CurrencyCode }
//	if node.NetAmount  != nil { if currency == "USD" && ... { currency = ... } }
//
// The second test is the one that exposes it: the `currency == "USD"` check is
// asking "has anything set this yet?", and the only vocabulary it has for "not
// yet" is a value a partner can genuinely be paid in. So a transaction whose
// gross really is USD gets its currency overwritten by the net's.
//
// It matters beyond tidiness. DistinctCurrencies was built to measure whether
// this product has any multi-currency data at all — the answer gates a sprint
// of per-currency aggregation (F27). With "USD" standing in for unknown, that
// measurement can only ever return one currency, and would have been reported
// as "no problem found" when the truth was "I cannot see".
//
// The general rule, which this repo has now broken three ways: never use a
// valid value as the marker for a missing one. Compare AUDIT_RETENTION_DAYS=0
// meaning keep-forever, and DateTime.now() standing in for an unparsed date.
func parseNode(t *testing.T, raw string) transactionNode {
	t.Helper()
	var node transactionNode
	if err := json.Unmarshal([]byte(raw), &node); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return node
}

func TestParseAmounts_NoAmountsYieldsNoCurrency(t *testing.T) {
	// The client's own comment says this path is reachable: "Anything else
	// arrives with no app and no amounts."
	node := parseNode(t, `{"id":"gid://x/1","__typename":"AppSubscriptionSale"}`)

	c := &ShopifyPartnerClient{}
	_, _, currency := c.parseAmounts(node)

	if currency != "" {
		t.Errorf("a transaction carrying no amount was given currency %q.\n"+
			"Nothing told us the currency, so the honest answer is none. Storing USD "+
			"here invents a fact and makes every currency measurement read as "+
			"single-currency.", currency)
	}
}

func TestParseAmounts_GenuineUSDGrossIsNotOverwritten(t *testing.T) {
	// Gross is really USD; net reports something else. Whatever the right
	// answer is, it is not "silently prefer the net because the gross happened
	// to equal the sentinel".
	node := parseNode(t, `{
		"id":"gid://x/2",
		"grossAmount":{"amount":"100.00","currencyCode":"USD"},
		"netAmount":{"amount":"80.00","currencyCode":"EUR"}
	}`)

	c := &ShopifyPartnerClient{}
	_, _, currency := c.parseAmounts(node)

	if currency != "USD" {
		t.Errorf("gross was USD and net was EUR; got %q.\n"+
			"The `currency == \"USD\"` check reads a real value as 'unset', so a "+
			"genuine USD gross is overwritten. Gross is the charge's own currency "+
			"and wins.", currency)
	}
}

func TestParseAmounts_NetFillsOnlyWhenGrossIsAbsent(t *testing.T) {
	node := parseNode(t, `{
		"id":"gid://x/3",
		"netAmount":{"amount":"80.00","currencyCode":"INR"}
	}`)

	c := &ShopifyPartnerClient{}
	_, _, currency := c.parseAmounts(node)

	if currency != "INR" {
		t.Errorf("no gross amount, net was INR; got %q. The net is the only source "+
			"of a currency here and must be used.", currency)
	}
}

func TestParseAmounts_EmptyCurrencyCodeIsNotACurrency(t *testing.T) {
	// An amount present with a blank currencyCode. Taking it verbatim would
	// store "" where the gross exists, which is right — but it must not then be
	// backfilled to USD further down.
	node := parseNode(t, `{
		"id":"gid://x/4",
		"grossAmount":{"amount":"100.00","currencyCode":""}
	}`)

	c := &ShopifyPartnerClient{}
	_, _, currency := c.parseAmounts(node)

	if currency != "" {
		t.Errorf("gross carried a blank currencyCode; got %q, want \"\"", currency)
	}
}
