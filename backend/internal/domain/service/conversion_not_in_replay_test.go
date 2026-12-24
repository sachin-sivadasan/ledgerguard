package service

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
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
// That makes output comparison useless for this hazard, and it is why this guard
// exists at all. Two earlier versions of it were defeated live, in order:
//
//  1. It checked this file's own AST for conversion-shaped identifiers
//     (CurrencyConverter, ConvertFlow, FXRateReader, ...). Beaten by a same-package
//     helper with an innocuous name (rateHelper) returning the converter type: the
//     guarded file never had to spell a forbidden identifier to reach and call the
//     real conversion arithmetic through it. A per-file AST walk has no cross-file
//     type resolution, so no name list could close that.
//  2. CurrencyConverter moved to its own package, internal/domain/currency (see
//     converter.go there), and the guard became an import check — but one that only
//     read ledger_service.go and metrics_engine.go by name. Beaten again, by the
//     SAME helper trick one level up: a third file in this package
//     (zzz_rate_helper.go) imported currency and returned *currency.Converter;
//     metrics_engine.go called it via `h := rateHelper()` and needed no import of
//     its own — Go's `:=` type inference and method-selector resolution don't
//     require the calling file to import the package that defines the receiver's
//     type, only the file that NAMES the type explicitly does. The helper itself
//     DOES import currency — it has to, to name *currency.Converter as a return
//     type — so the fix was never about the mechanism (an import check is right);
//     it was about scope. Reading two named files can never see a helper that
//     doesn't exist yet when those two names are chosen.
//
// So this version scans every non-test file THIS PACKAGE CONTAINS, discovered by
// reading the directory rather than listing filenames, so tomorrow's helper is
// caught the same way today's would be. A conversion path routed through a file in
// this package cannot exist without that file importing currency somewhere, however
// many functions it takes to get from here to there, as long as the indirection
// stays inside this package.
//
// Known residual, accepted deliberately rather than closed: a TWO-package hop —
// some other package X imports currency, and X is what this package's files import
// instead — still evades a per-file import scan of THIS directory, because no file
// here would ever import currency directly. That is laundering a dependency through
// a third package rather than the natural shape of a same-package refactor, and
// closing it needs a transitive dependency check (e.g. `go list -deps` on this
// package, asking whether internal/domain/currency appears anywhere in the closure)
// rather than parsing files in this directory. Not attempted here.
func TestLedgerReplayNeverImportsCurrencyPackage(t *testing.T) {
	const forbiddenImport = "github.com/sachin-sivadasan/ledgerguard/internal/domain/currency"

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read internal/domain/service: %v", err)
	}

	var scanned int
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		scanned++

		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}

		for _, imp := range file.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			if path == forbiddenImport {
				pos := fset.Position(imp.Pos())
				t.Errorf("%s imports %q at %s.\n"+
					"Conversion must happen only at the HTTP handler boundary. If it runs "+
					"inside the ledger rebuild or snapshot replay, a snapshot becomes a "+
					"function of (transactions, fx_rates-as-of-now) instead of transactions "+
					"alone: a day whose rate was missing converts at a carried-forward rate, "+
					"and once the gap is filled the next replay converts the SAME historical "+
					"day differently. TestSnapshotsAreReDerivable_LaterReplayReproducesEarlierDays "+
					"cannot catch this — both of its replays read the same fx_rates table "+
					"milliseconds apart and so agree with each other while both being wrong.",
					filepath.Base(name), forbiddenImport, pos.String())
			}
		}
	}

	// Vacuity check: fewer files than this package is known to hold means the scan
	// found the wrong directory, or the package was gutted/moved, and this guard
	// would otherwise pass by having nothing left to check.
	if scanned < 5 {
		t.Fatalf("only scanned %d non-test files in internal/domain/service; this "+
			"package normally holds more, so the guard would pass vacuously instead "+
			"of actually checking the replay path", scanned)
	}
}
