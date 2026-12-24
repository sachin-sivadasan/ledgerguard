package router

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

// crossTenantByDesign lists the routes that deliberately act outside one
// tenant, each with the control that makes that safe. An entry is a decision
// someone made; an absent entry is broken object-level authorization.
var crossTenantByDesign = map[string]string{
	"Delete /apps/{appID}/data": "Platform admin only (AuthMW + AdminMW, and the " +
		"group is not mounted at all unless both exist). Requires confirm_app_id in " +
		"the body and writes an audit row inside the delete transaction (ADR-064).",
	"Post /apps/{appID}/rebuild-read-model": "Platform admin only. Records an audit " +
		"row synchronously and refuses to run if it cannot (ADR-065).",
}

// The calls that constitute a real tenant check.
var ownershipCalls = map[string]bool{
	"resolveAppFromRequest": true,
	"resolvePartnerAccount": true,
}

// Every route carrying an {appID} must reach an ownership check.
//
// Hiding a button stops the button. Anyone can call the API directly, so the
// refusal has to happen on the server — and three times in this repo a
// server-side check existed but was keyed to an identifier the real caller
// never supplies, which reads as correct in review and in tests.
//
// A full sweep on 2026-12-24 found no holes: 60 of 62 {appID} routes resolved
// ownership and the other two are the admin routes above. This guard exists
// because nothing KEPT that true — route 63 would have arrived with no warning.
// It discovers routes from router.go rather than listing them, for the same
// reason.
//
// Two bugs in the first version of this sweep are worth knowing, because both
// made an unchecked route look safe: the router Config field name is not always
// the handler's type name (LedgerReconReportHandler holds a
// *LedgerReconciliationReportHandler), and a handler that delegates to its own
// method (h.findApp) needs the receiver-qualified key to resolve. Both showed
// up as "handler not found" or as a false positive, which is exactly the shape
// a real hole has.
func TestEveryAppScopedRouteChecksOwnership(t *testing.T) {
	root := repoRootFromRouter(t)
	backend = filepath.Join(root, "backend")

	routes := parseRoutes()
	if len(routes) < 40 {
		t.Fatalf("found only %d {appID} routes; discovery has drifted and this guard "+
			"would pass vacuously", len(routes))
	}
	bodies, helpers := parseHandlers()
	ft := fieldTypes()

	var unchecked, unresolved, staleExempt []string
	for _, rt := range routes {
		typeName := rt.handlerType
		if resolved, ok := ft[rt.handlerType]; ok {
			typeName = resolved
		}
		body, found := bodies[typeName+"."+rt.method]
		if !found {
			// Never silently skipped: an unresolved handler is indistinguishable
			// from an unchecked one, so it fails until someone looks.
			unresolved = append(unresolved, rt.pattern+"  ->  "+typeName+"."+rt.method)
			continue
		}

		checks := reachesOwnership(typeName, body, helpers, map[string]bool{})
		reason, exempt := crossTenantByDesign[rt.pattern]
		switch {
		case exempt && checks:
			staleExempt = append(staleExempt, rt.pattern)
		case exempt && strings.TrimSpace(reason) == "":
			t.Errorf("%s is listed as cross-tenant by design with no reason given", rt.pattern)
		case exempt:
			// deliberate, and said so
		case !checks:
			unchecked = append(unchecked, rt.pattern+"  ->  "+typeName+"."+rt.method)
		}
	}
	sort.Strings(unchecked)
	sort.Strings(unresolved)

	if len(unchecked) > 0 {
		t.Errorf("app-scoped routes that never check who owns the app:\n  %s\n"+
			"Each one lets any authenticated caller read or change another tenant's data "+
			"by passing its appID. Call resolveAppFromRequest, or add an entry to "+
			"crossTenantByDesign with the control that makes it safe.",
			strings.Join(unchecked, "\n  "))
	}
	if len(unresolved) > 0 {
		t.Errorf("could not find the handler body for these routes:\n  %s\n"+
			"This guard cannot tell an unresolved handler from an unchecked one, so it "+
			"fails rather than passing over them.", strings.Join(unresolved, "\n  "))
	}
	for _, p := range staleExempt {
		t.Errorf("%s now performs an ownership check but is still listed in "+
			"crossTenantByDesign. Remove the entry — a stale exemption hides the next "+
			"real one.", p)
	}
}

func repoRootFromRouter(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	t.Skip("repo root not found")
	return ""
}

var backend string

type route struct{ pattern, handlerType, method string }

// fieldTypes maps a router Config field name to the concrete handler type it
// holds. The two differ (LedgerReconReportHandler holds a
// *LedgerReconciliationReportHandler), which made the first run of this sweep
// report a handler as "not found" — an unresolved route looks exactly like a
// safe one if you only read the summary count.
func fieldTypes() map[string]string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(backend, "internal/interfaces/http/router/router.go"), nil, 0)
	if err != nil {
		panic(err)
	}
	out := map[string]string{}
	ast.Inspect(f, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok || ts.Name.Name != "Config" {
			return true
		}
		st, ok := ts.Type.(*ast.StructType)
		if !ok {
			return true
		}
		for _, fl := range st.Fields.List {
			star, ok := fl.Type.(*ast.StarExpr)
			if !ok {
				continue
			}
			sel, ok := star.X.(*ast.SelectorExpr)
			if !ok {
				continue
			}
			for _, nm := range fl.Names {
				out[nm.Name] = sel.Sel.Name
			}
		}
		return false
	})
	return out
}

func parseRoutes() []route {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(backend, "internal/interfaces/http/router/router.go"), nil, 0)
	if err != nil {
		panic(err)
	}
	var out []route
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		switch sel.Sel.Name {
		case "Get", "Post", "Put", "Patch", "Delete":
		default:
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || !strings.Contains(lit.Value, "{appID}") {
			return true
		}
		// handler arg: cfg.XHandler.Method
		h, ok := call.Args[len(call.Args)-1].(*ast.SelectorExpr)
		if !ok {
			return true
		}
		inner, ok := h.X.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		out = append(out, route{
			pattern:     sel.Sel.Name + " " + strings.Trim(lit.Value, `"`),
			handlerType: inner.Sel.Name,
			method:      h.Sel.Name,
		})
		return true
	})
	return out
}

// parseHandlers returns method bodies keyed "FieldName.Method" plus every
// package-level func body for transitive lookup.
func parseHandlers() (map[string]*ast.BlockStmt, map[string]*ast.BlockStmt) {
	bodies := map[string]*ast.BlockStmt{}
	helpers := map[string]*ast.BlockStmt{}
	dir := filepath.Join(backend, "internal/interfaces/http/handler")
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, 0)
		if err != nil {
			continue
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if fn.Recv == nil {
				helpers[fn.Name.Name] = fn.Body
				continue
			}
			star, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
			if !ok {
				continue
			}
			id, ok := star.X.(*ast.Ident)
			if !ok {
				continue
			}
			// router refers to it by config FIELD name, which matches the type name here
			bodies[id.Name+"."+fn.Name.Name] = fn.Body
			helpers[id.Name+"."+fn.Name.Name] = fn.Body
		}
	}
	return bodies, helpers
}

// reachesOwnership follows calls one or two hops, since several handlers
// delegate to a shared private method.
func reachesOwnership(recv string, body *ast.BlockStmt, helpers map[string]*ast.BlockStmt, seen map[string]bool) bool {
	return reachesAny(ownershipCalls, recv, body, helpers, seen)
}

// reachesAny is the shared traversal: does this body, or anything it calls one
// or two hops down, reach one of `calls`? Parameterised so the admin-audit
// guard can ask the same question about a different set of calls.
func reachesAny(calls map[string]bool, recv string, body *ast.BlockStmt, helpers map[string]*ast.BlockStmt, seen map[string]bool) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		var name string
		switch fn := call.Fun.(type) {
		case *ast.Ident:
			name = fn.Name
		case *ast.SelectorExpr:
			name = fn.Sel.Name
		}
		if calls[name] {
			found = true
			return false
		}
		// A bare h.findApp() is a method on the SAME receiver, so try the
		// qualified key first. Missing this made two correctly-scoped
		// ReviewHandler routes look like holes.
		for _, k := range []string{recv + "." + name, name} {
			if b, ok := helpers[k]; ok && !seen[k] && len(seen) < 8 {
				seen[k] = true
				if reachesAny(calls, recv, b, helpers, seen) {
					found = true
					return false
				}
			}
		}
		return true
	})
	return found
}
