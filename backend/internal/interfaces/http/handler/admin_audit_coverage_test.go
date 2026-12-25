package handler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// auditExemptAdminHandlers lists handlers that deliberately do not audit, each
// with the reason. An entry here is a decision someone made; an absent entry is
// a defect. Empty today on purpose — every cross-tenant handler audits.
var auditExemptAdminHandlers = map[string]string{}

// Every exported HTTP handler on AdminHandler must record the action.
//
// The defect this guards was invisible for the obvious reason: a handler that
// does not audit compiles, passes its tests, and reads exactly like one that
// does. Eight cross-tenant handlers existed and one wrote a record. A guard
// naming today's eight could not catch the ninth, so this one DISCOVERS them:
// it finds every method on *AdminHandler with an (http.ResponseWriter,
// *http.Request) signature, which is what makes it a route, and requires each
// body to reach an audit call.
//
// It parses the AST rather than matching text. PR #174's retention guard
// matched a string and therefore passed when the registration it was guarding
// was commented out and replaced with a TODO — the one shape that looks exactly
// like the bug. Comments are not AST nodes.
func TestEveryAdminHandlerAudits(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "admin.go", nil, 0)
	if err != nil {
		t.Fatalf("parse admin.go: %v", err)
	}

	// The audit entry points. auditOrRefuse gates a mutation; auditRead records
	// a read; ResetAppData's row is written inside the repository transaction
	// (ADR-064) and so is named here too.
	auditCalls := map[string]bool{
		"auditOrRefuse": true,
		"auditRead":     true,
	}

	// A handler may audit through a shared helper on the same receiver rather
	// than calling an entry point itself — publishTrigger, which records the
	// action and then publishes it, is the first. Close over that indirection
	// by DISCOVERING which *AdminHandler methods reach an audit call and
	// treating those as audit calls too, to a fixpoint.
	//
	// Discovered rather than listed: naming publishTrigger here would be the
	// same mistake as a guard naming today's eight handlers — the next helper
	// would be unguarded and look guarded.
	for changed := true; changed; {
		changed = false
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || fn.Name == nil || fn.Body == nil {
				continue
			}
			if !isAdminHandlerReceiver(fn) || auditCalls[fn.Name.Name] {
				continue
			}
			// Only non-route helpers propagate: a route is the thing being
			// checked, not a way for another route to satisfy the check.
			if isHTTPHandlerSignature(fn) {
				continue
			}
			if bodyCallsAny(fn.Body, auditCalls) {
				auditCalls[fn.Name.Name] = true
				changed = true
			}
		}
	}

	var handlers, unaudited []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name == nil || !fn.Name.IsExported() || fn.Body == nil {
			continue
		}
		if !isAdminHandlerReceiver(fn) || !isHTTPHandlerSignature(fn) {
			continue
		}
		handlers = append(handlers, fn.Name.Name)
		if reason, exempt := auditExemptAdminHandlers[fn.Name.Name]; exempt {
			if reason == "" {
				t.Errorf("%s is exempt with no reason given. An exemption without a "+
					"reason is an omission that looks like a decision.", fn.Name.Name)
			}
			continue
		}
		if !bodyCallsAny(fn.Body, auditCalls) && !writesAuditInRepository(fn) {
			unaudited = append(unaudited, fn.Name.Name)
		}
	}

	// Vacuity floor: if the discovery stops finding handlers this guard passes
	// while checking nothing.
	if len(handlers) < 5 {
		t.Fatalf("found only %d admin handlers (%v); the discovery has drifted and "+
			"this guard would pass vacuously", len(handlers), handlers)
	}

	if len(unaudited) > 0 {
		t.Errorf("cross-tenant admin handlers that record nothing: %v\n"+
			"Every /admin route acts on data the caller does not own. Either call "+
			"auditOrRefuse (mutations) or auditRead (reads), or add an entry to "+
			"auditExemptAdminHandlers with the reason.", unaudited)
	}
}

func isAdminHandlerReceiver(fn *ast.FuncDecl) bool {
	if len(fn.Recv.List) != 1 {
		return false
	}
	star, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	ident, ok := star.X.(*ast.Ident)
	return ok && ident.Name == "AdminHandler"
}

// isHTTPHandlerSignature matches (http.ResponseWriter, *http.Request) with no
// results. This is what distinguishes a route from the With*/Set* builders
// without having to name them — the builders would otherwise each need an
// exemption entry, and a list of exemptions nobody revisits is how a guard
// stops guarding.
func isHTTPHandlerSignature(fn *ast.FuncDecl) bool {
	if fn.Type.Results != nil && len(fn.Type.Results.List) > 0 {
		return false
	}
	params := fn.Type.Params
	if params == nil || len(params.List) != 2 {
		return false
	}
	return exprIs(params.List[0].Type, "http.ResponseWriter") &&
		exprIs(params.List[1].Type, "*http.Request")
}

func exprIs(e ast.Expr, want string) bool {
	switch v := e.(type) {
	case *ast.StarExpr:
		return "*"+exprToString(v.X) == want
	default:
		return exprToString(e) == want
	}
}

func exprToString(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return exprToString(v.X) + "." + v.Sel.Name
	case *ast.StarExpr:
		return "*" + exprToString(v.X)
	}
	return ""
}

func bodyCallsAny(body *ast.BlockStmt, names map[string]bool) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && names[sel.Sel.Name] {
			found = true
			return false
		}
		return true
	})
	return found
}

// writesAuditInRepository covers ResetAppData, whose row is written inside the
// repository's delete transaction (ADR-064) rather than by a handler helper —
// deliberately, so the record and the deletion commit together. Recognised by
// the repository call it makes, not by its name, so a second handler adopting
// the same pattern is covered automatically.
func writesAuditInRepository(fn *ast.FuncDecl) bool {
	found := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok &&
			strings.HasPrefix(sel.Sel.Name, "ResetAppData") {
			found = true
			return false
		}
		return true
	})
	return found
}
