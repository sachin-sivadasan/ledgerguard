package service

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// The ledger rebuild and the daily snapshot replay must never be able to reach
// currency conversion (ADR-062, F92).
//
// daily_metrics_snapshot is a DERIVED CACHE replayed entirely from transactions on
// every sync, and that replay is only safe to re-run — the whole reason the
// disaster-recovery plan is allowed to say "re-sync it" instead of "restore it" — if
// a later replay reproduces an earlier day exactly. TestSnapshotsAreReDerivable_
// LaterReplayReproducesEarlierDays (ledger_snapshot_rederivation_test.go) is the
// evidence for that, but its own header admits what it cannot see: both replays in
// that test read fx_rates milliseconds apart, so if conversion ran inside the
// replay, both runs would agree with each other while agreeing on the WRONG number.
// A day whose rate is missing today converts at a carried-forward rate; once the gap
// is backfilled, the next replay converts the same historical day differently —
// "same transactions, different snapshot row" — and the re-derivability test stays
// green the whole time, because it never varies fx_rates between its two runs.
//
// That makes output comparison useless for this hazard. What IS observable is the
// dependency edge: whether the replay code can reach a converter or a rate reader at
// all. If it cannot reference any of these identifiers, it cannot become a function
// of (transactions, fx_rates-as-of-now) no matter what fx_rates contains.
//
// It parses the AST rather than matching text: a commented-out reference to
// CurrencyConverter is the shape that looks exactly like the bug, and both guarded
// files are in the same package as the converter (currency_converter.go), so a real
// reference needs no import to check — the import block alone would miss it.
//
// The forbidden set deliberately includes NewCurrencyConverter and Converted, not
// just the two exported conversion methods: the only way to get hold of a
// *CurrencyConverter in this package is NewCurrencyConverter(...) or a
// CurrencyConverter{} composite literal (both already caught by the type name), so
// catching the constructor closes the path a refactor would actually take — calling
// the unexported convert() through a constructed instance — without the guard having
// to know every method name. It does NOT list the bare words "convert" or "Rate":
// both are common enough in this package's own vocabulary (field names, local
// variables) that forbidding them would fire on unrelated code and make this the
// kind of guard that gets deleted. If a future evasion needs catching that this list
// can't name without collateral damage, prefer asserting on the selector's receiver
// type (any selector on a *CurrencyConverter value) over widening this list further.
func TestLedgerReplayNeverReferencesCurrencyConversion(t *testing.T) {
	forbidden := map[string]bool{
		"CurrencyConverter":    true,
		"NewCurrencyConverter": true,
		"ConvertFlow":          true,
		"ConvertAtPeriodEnd":   true,
		"Converted":            true,
		"FXRateReader":         true,
		"LatestOnOrBefore":     true,
	}
	containsFX := func(name string) bool {
		return strings.Contains(name, "fxRate") || strings.Contains(name, "FXRate")
	}

	guardedFiles := []string{"ledger_service.go", "metrics_engine.go"}

	for _, name := range guardedFiles {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v (if this file moved or was renamed, update the "+
				"guard before trusting it again)", name, err)
		}

		// Vacuity check: a moved/emptied file must not make this guard pass silently.
		if len(file.Decls) == 0 {
			t.Fatalf("%s parses to zero declarations; this guard would pass "+
				"vacuously instead of actually checking the replay path", name)
		}

		var offenders []string
		ast.Inspect(file, func(n ast.Node) bool {
			var name2 string
			switch v := n.(type) {
			case *ast.Ident:
				name2 = v.Name
			case *ast.SelectorExpr:
				name2 = v.Sel.Name
			default:
				return true
			}
			if forbidden[name2] || containsFX(name2) {
				pos := fset.Position(n.Pos())
				offenders = append(offenders, name2+" at "+pos.String())
			}
			return true
		})

		if len(offenders) > 0 {
			t.Errorf("%s references currency conversion (%s).\n"+
				"Conversion must happen only at the HTTP handler boundary. If it runs "+
				"inside the ledger rebuild or snapshot replay, a snapshot becomes a "+
				"function of (transactions, fx_rates-as-of-now) instead of transactions "+
				"alone: a day whose rate was missing converts at a carried-forward rate, "+
				"and once the gap is filled the next replay converts the SAME historical "+
				"day differently. TestSnapshotsAreReDerivable_LaterReplayReproducesEarlierDays "+
				"cannot catch this — both of its replays read fx_rates milliseconds apart "+
				"and so agree with each other while both being wrong.",
				name, strings.Join(offenders, ", "))
		}
	}
}
