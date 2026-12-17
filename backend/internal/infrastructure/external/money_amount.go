package external

import (
	"strconv"
	"strings"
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
// cent. An empty or unparseable string returns 0, matching the previous
// behaviour of the ignored fmt.Sscanf error.
func parseAmountCents(amount string) int64 {
	s := strings.TrimSpace(amount)
	if s == "" {
		return 0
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
		return 0
	}

	units, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0
	}

	// Pad/truncate the fraction to two digits, keeping the third for rounding.
	frac += "000"
	cents := int64(frac[0]-'0')*10 + int64(frac[1]-'0')
	if frac[2] >= '5' {
		cents++
	}

	total := units*100 + cents
	if negative {
		return -total
	}
	return total
}

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
