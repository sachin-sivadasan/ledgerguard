package handler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// SaveSyncWorkspacePreferences (PUT) used to write and echo req.Currency raw,
// with no normalizeDisplayCurrency. Both READ paths normalise (C2, fix round
// 2), so junk never reached a conversion -- but a direct API client could
// still STORE an unsupported currency, and the echo handed it straight back
// as if it had been accepted. That is the write half of a defect fixed only
// on the read half; it was carried to this final sweep.
//
// # Why this is a source guard and not a request test
//
// The handler runs its upsert through *pgxpool.Pool with no seam, and this
// package has no database harness for it, so there is no way to pump a
// request through SaveSyncWorkspacePreferences and observe what it stored.
// A pure-function test of normalizeDisplayCurrency would prove the rule and
// not the WIRING, which is this repo's most frequent defect class -- a check
// keyed to something the real caller never supplies.
//
// So this asserts the one thing that is observable without a database: the
// raw request field does not reach either the store or the echo. It is
// weaker than a behavioural test and it is named so nobody mistakes it for
// one. Replace it the day this handler gets a repository interface.
func TestSyncWorkspaceWriteNormalisesTheCurrency(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "user_preferences.go", nil, 0)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	var fn *ast.FuncDecl
	ast.Inspect(file, func(n ast.Node) bool {
		if d, ok := n.(*ast.FuncDecl); ok && d.Name.Name == "SaveSyncWorkspacePreferences" {
			fn = d
			return false
		}
		return true
	})
	if fn == nil {
		t.Fatal("SaveSyncWorkspacePreferences not found in user_preferences.go; repoint this guard")
	}

	// It must call the normaliser at all.
	var callsNormalise bool
	ast.Inspect(fn, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "normalizeDisplayCurrency" {
			callsNormalise = true
		}
		return true
	})
	if !callsNormalise {
		t.Error("SaveSyncWorkspacePreferences does not call normalizeDisplayCurrency: " +
			"a direct API client can store an unsupported display currency")
	}

	// And the RAW field must not escape into the store or the response. The
	// only legitimate mention is as the normaliser's argument.
	var leaks []string
	ast.Inspect(fn, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "normalizeDisplayCurrency" {
			return false // its argument is allowed to be the raw field
		}
		for _, arg := range call.Args {
			ast.Inspect(arg, func(m ast.Node) bool {
				sel, ok := m.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if x, ok := sel.X.(*ast.Ident); ok && x.Name == "req" && sel.Sel.Name == "Currency" {
					leaks = append(leaks, "req.Currency reaches a call unnormalised")
				}
				return true
			})
		}
		return true
	})

	// The response map is a composite literal, not a call argument.
	ast.Inspect(fn, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		key, ok := kv.Key.(*ast.BasicLit)
		if !ok || strings.Trim(key.Value, `"`) != "currency" {
			return true
		}
		if sel, ok := kv.Value.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == "req" && sel.Sel.Name == "Currency" {
				leaks = append(leaks, `the response echoes req.Currency, handing an unsupported value back as accepted`)
			}
		}
		return true
	})

	for _, l := range leaks {
		t.Error(l)
	}
}
