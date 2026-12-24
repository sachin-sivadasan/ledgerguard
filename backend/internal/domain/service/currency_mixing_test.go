package service

import (
	"testing"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

// Every money report picks its currency by taking the first non-empty one it
// finds, then sums cents across all rows regardless of currency — there is no
// GROUP BY currency anywhere in this backend (F27). With one currency that is
// harmless; with two the total is not a quantity of anything.
//
// The real fix is per-currency buckets. This is the cheap half: detect the
// condition, so the question "is multi-currency data real?" is answered by
// production rather than by inference. Shopify is understood to settle partner
// earnings in a single payout currency, which would make F27 unreachable — but
// that is domain knowledge, and this is the measurement.
func TestDistinctCurrencies(t *testing.T) {
	tx := func(currency string) *entity.Transaction {
		return &entity.Transaction{Currency: currency}
	}

	cases := []struct {
		name string
		in   []*entity.Transaction
		want []string
	}{
		{"single currency", []*entity.Transaction{tx("USD"), tx("USD")}, []string{"USD"}},
		{"mixed", []*entity.Transaction{tx("USD"), tx("EUR"), tx("USD")}, []string{"EUR", "USD"}},
		{
			// An empty currency is not a currency. Counting "" as distinct would
			// make a single-currency app with one unparsed row look mixed, and a
			// warning that fires on healthy data is a warning people learn to
			// ignore.
			name: "empty values are not currencies",
			in:   []*entity.Transaction{tx("USD"), tx(""), tx("USD")},
			want: []string{"USD"},
		},
		{"no transactions", nil, []string{}},
		{
			// Sorted, so the log line is stable across runs — otherwise map
			// iteration order makes two identical states look like two findings.
			name: "sorted",
			in:   []*entity.Transaction{tx("USD"), tx("INR"), tx("EUR")},
			want: []string{"EUR", "INR", "USD"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DistinctCurrencies(tc.in)
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("got %v, want %v", got, tc.want)
					break
				}
			}
		})
	}
}
