package router

import (
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strings"
	"testing"
)

// adminAuditExempt lists /admin routes that deliberately record nothing, with
// the reason. Empty today: every route in the group is cross-tenant.
var adminAuditExempt = map[string]string{}

// The calls that count as recording an admin action.
var adminAuditCalls = map[string]bool{
	"auditOrRefuse":     true, // mutations: refuses if it cannot record
	"auditRead":         true, // reads: records and proceeds
	"auditTheAuditRead": true, // reads OF the audit log
	"ResetAppData":      true, // writes its row inside the delete transaction (ADR-064)
}

// Every route mounted under /admin must record who called it.
//
// This replaces a guard that discovered handlers by TYPE — every exported
// method on *AdminHandler. That guard passed while `/admin/audit` recorded
// nothing, because its handler is an *AuditHandler mounted in the same group:
// the most sensitive read on the platform, returning every tenant's activity,
// and the one cross-tenant read with no record of who performed it.
//
// The lesson is the shape of the blind spot, not the missed route. A guard
// keyed to a type answers "did I cover this type", and the question that
// matters is "did I cover this ROUTE GROUP" — the group is what carries the
// privilege, and anything can be mounted in it. Found 2026-12-24 by sweeping
// the routes that carry no resource id, which the ownership guard skips.
//
// Parses the AST rather than matching text: a commented-out audit call is the
// shape that looks exactly like the bug (PR #174).
func TestEveryAdminRouteRecordsWhoCalledIt(t *testing.T) {
	root := repoRootFromRouter(t)
	backend = root + "/backend"

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, backend+"/internal/interfaces/http/router/router.go", nil, 0)
	if err != nil {
		t.Fatalf("parse router.go: %v", err)
	}

	block := adminGroupBlock(file)
	if block == nil {
		t.Fatal(`could not find the r.Route("/admin", ...) block. Either the admin routes ` +
			`moved or this guard no longer describes the router — it must not pass silently.`)
	}

	bodies, helpers := parseHandlers()
	ft := fieldTypes()

	var all, silent, unresolved, staleExempt []string
	ast.Inspect(block, func(n ast.Node) bool {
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
		if !ok || lit.Kind != token.STRING {
			return true
		}
		h, ok := call.Args[len(call.Args)-1].(*ast.SelectorExpr)
		if !ok {
			return true
		}
		field, ok := h.X.(*ast.SelectorExpr)
		if !ok {
			return true
		}

		pattern := sel.Sel.Name + " " + strings.Trim(lit.Value, `"`)
		all = append(all, pattern)

		typeName := field.Sel.Name
		if resolved, ok := ft[field.Sel.Name]; ok {
			typeName = resolved
		}
		body, found := bodies[typeName+"."+h.Sel.Name]
		if !found {
			// An unresolved handler is indistinguishable from a silent one, so
			// it fails rather than being skipped.
			unresolved = append(unresolved, pattern+"  ->  "+typeName+"."+h.Sel.Name)
			return true
		}

		records := reachesAny(adminAuditCalls, typeName, body, helpers, map[string]bool{})
		reason, exempt := adminAuditExempt[pattern]
		switch {
		case exempt && records:
			staleExempt = append(staleExempt, pattern)
		case exempt && strings.TrimSpace(reason) == "":
			t.Errorf("%s is exempt from admin auditing with no reason given", pattern)
		case exempt:
		case !records:
			silent = append(silent, pattern+"  ->  "+typeName+"."+h.Sel.Name)
		}
		return true
	})

	if len(all) < 6 {
		t.Fatalf("found only %d /admin routes (%v); discovery has drifted and this guard "+
			"would pass vacuously", len(all), all)
	}
	sort.Strings(silent)
	sort.Strings(unresolved)

	if len(silent) > 0 {
		t.Errorf("/admin routes that record nothing about who called them:\n  %s\n"+
			"Every route in this group acts on data the caller does not own, and "+
			"platform-admin is granted by an email allowlist — one compromised account is "+
			"all of it. Call auditOrRefuse (mutations) or auditRead (reads), or add an "+
			"entry to adminAuditExempt with the reason.", strings.Join(silent, "\n  "))
	}
	if len(unresolved) > 0 {
		t.Errorf("could not find the handler body for these /admin routes:\n  %s",
			strings.Join(unresolved, "\n  "))
	}
	for _, p := range staleExempt {
		t.Errorf("%s now records its caller but is still listed in adminAuditExempt. "+
			"Remove the entry — a stale exemption hides the next real one.", p)
	}
}

// adminGroupBlock returns the body of r.Route("/admin", func(r chi.Router){...}).
func adminGroupBlock(file *ast.File) ast.Node {
	var found ast.Node
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 2 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Route" {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || strings.Trim(lit.Value, `"`) != "/admin" {
			return true
		}
		fn, ok := call.Args[1].(*ast.FuncLit)
		if !ok {
			return true
		}
		found = fn.Body
		return false
	})
	return found
}
