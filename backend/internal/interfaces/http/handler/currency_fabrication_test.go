package handler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// No handler may invent a currency.
//
// Before 2026-12-25 this package fabricated "USD" in eighteen places: three
// near-identical helpers ending `return "USD"`, eight inline `currency := "USD"`
// loops (four of which also carried the sentinel-collision bug — testing
// `currency == "USD"` to mean "unset"), and two reports that stamped
// `Currency: "USD"` on the response without reading the data at all.
//
// USD is a currency partners are genuinely paid in, so every one of those made
// "we do not know" indistinguishable from "it is dollars" — and a fee report
// labelled USD on no evidence is a claim about every figure in it.
//
// They all go through reportCurrency / reportCurrencyFromSubs now, which return
// "" when the data does not say. This guard stops the nineteenth.
//
// It parses the AST rather than matching text: a commented-out or
// string-concatenated fabrication is the shape that looks exactly like the bug
// (PR #174).
func TestNoHandlerFabricatesACurrency(t *testing.T) {
	// The honest resolvers, and the one place "USD" may legitimately appear as
	// a literal: tests, and the tier/plan constants that are not currencies.
	// user_preferences.go's "USD" literal was removed in fix round 2 of
	// Task 4f (the allow-list entry existed only as an IOU for exactly this
	// -- it was never collected until this guard's own author went looking).
	// Removing the entry is what makes the guard enforce that this file
	// stays clean going forward, rather than merely documenting that it was
	// clean once.
	allowedFiles := map[string]string{
		"report_currency.go": "defines the honest resolvers",
	}
	// currency_display.go had an entry here until 2026-12-25, for declaring
	// USD as one of the product's SUPPORTED display options. That list now
	// lives in internal/domain/currency (DisplayCurrencies), so the file has
	// no currency literal left and needs no exemption -- the second IOU this
	// guard has been able to collect rather than carry.

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}

	var offenders []string
	var scanned int
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") ||
			strings.HasSuffix(name, "_test.go") {
			continue
		}
		if reason, exempt := allowedFiles[name]; exempt {
			if strings.TrimSpace(reason) == "" {
				t.Errorf("%s is exempt with no reason given. An exemption without a "+
					"reason is an omission that looks like a decision.", name)
			}
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			continue
		}
		scanned++

		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			if strings.Trim(lit.Value, `"`) != "USD" {
				return true
			}
			pos := fset.Position(lit.Pos())
			offenders = append(offenders,
				filepath.Base(pos.Filename)+":"+itoa(pos.Line))
			return true
		})
	}

	if scanned < 20 {
		t.Fatalf("only scanned %d handler files; discovery has drifted and this guard "+
			"would pass vacuously", scanned)
	}

	sort.Strings(offenders)
	if len(offenders) > 0 {
		t.Errorf("a currency literal \"USD\" appears in handler code:\n  %s\n"+
			"USD is a real currency, so it cannot also mean \"unknown\". Use "+
			"reportCurrency / reportCurrencyFromSubs, which return \"\" when the data "+
			"does not say — the client renders no symbol rather than the wrong one.",
			strings.Join(offenders, "\n  "))
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
