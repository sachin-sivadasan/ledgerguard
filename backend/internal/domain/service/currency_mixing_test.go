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
func TestCurrencyBreakdown(t *testing.T) {
	tx := func(currency string) *entity.Transaction {
		return &entity.Transaction{Currency: currency}
	}

	cases := []struct {
		name        string
		in          []*entity.Transaction
		want        []string
		wantUnknown int
	}{
		{name: "single currency", in: []*entity.Transaction{tx("USD"), tx("USD")}, want: []string{"USD"}},
		{name: "mixed", in: []*entity.Transaction{tx("USD"), tx("EUR"), tx("USD")}, want: []string{"EUR", "USD"}},
		{
			// An empty currency is not a currency — but it is not nothing
			// either. Counting "" as a distinct currency would make a healthy
			// single-currency app look mixed; DROPPING it silently, which the
			// first version of this did, reports "one currency, no problem" for
			// a set that is one third unknown. It is counted, separately.
			name:        "unknown currencies are counted, not dropped",
			in:          []*entity.Transaction{tx("USD"), tx(""), tx("USD")},
			want:        []string{"USD"},
			wantUnknown: 1,
		},
		{
			name:        "all unknown",
			in:          []*entity.Transaction{tx(""), tx(""), tx("")},
			want:        []string{},
			wantUnknown: 3,
		},
		{name: "no transactions", in: nil, want: []string{}},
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
			got, unknown := CurrencyBreakdown(tc.in)
			if unknown != tc.wantUnknown {
				t.Errorf("unknown count = %d, want %d. A detector that cannot separate "+
					"'several currencies' from 'one plus many unknowns' gives an answer "+
					"that will be quoted and is wrong.", unknown, tc.wantUnknown)
			}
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
