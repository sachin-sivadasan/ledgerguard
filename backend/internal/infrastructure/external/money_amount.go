package external

import (
	"strconv"
	"strings"

	"go.uber.org/zap"
)

// parseAmountCents converts a Shopify decimal money string ("19.99", "-0.29",
// "249.00") to integer cents.
//
// It parses the decimal digits directly rather than going through float64.
// Binary floating point cannot represent most two-decimal amounts exactly —
// 19.99 is stored as 19.989999999999998, so int64(f*100) truncates to 1998 and
// every affected transaction lands a cent light. That error accumulates across
// a full ledger rebuild and shows up as an unexplained reconciliation gap.
//
// Amounts with more than two decimals are rounded half-away-from-zero at the
// cent. ok is false when the string is empty or not a decimal number, so the
// caller can log it: the old fmt.Sscanf prefix-parsed ("19.99USD" gave 1999),
// where this returns 0, and a silent zero on a money field is indistinguishable
// from a genuinely free transaction.
func parseAmountCents(amount string) (cents int64, ok bool) {
	s := strings.TrimSpace(amount)
	if s == "" {
		return 0, false
	}

	negative := false
	switch s[0] {
	case '-':
		negative = true
		s = s[1:]
	case '+':
		s = s[1:]
	}

	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if !isDigits(whole) || !isDigits(frac) {
		return 0, false
	}

	units, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, false
	}

	// Pad/truncate the fraction to two digits, keeping the third for rounding.
	frac += "000"
	fracCents := int64(frac[0]-'0')*10 + int64(frac[1]-'0')
	if frac[2] >= '5' {
		fracCents++
	}

	total := units*100 + fracCents
	if negative {
		return -total, true
	}
	return total, true
}

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// parseAmountOrWarn converts a money string to cents and logs when it cannot.
// A 0 returned from an unparseable amount is persisted and then reconciled
// against, so it has to be visible — the date parse a few lines away in
// parseTransaction logs for the same reason.
func parseAmountOrWarn(amount, field, nodeID string) int64 {
	cents, ok := parseAmountCents(amount)
	if !ok {
		zap.L().Warn("failed to parse Shopify money amount; recording 0",
			zap.String("field", field),
			zap.String("amount", amount),
			zap.String("transaction_gid", nodeID))
	}
	return cents
}
