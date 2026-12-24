package router

import (
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strings"
	"testing"
)

// roleGateExempt lists org-scoped mutations that deliberately carry no route
// middleware, each with the control that replaces it. An entry is a decision
// someone made; an absent entry is a privilege-escalation hole.
var roleGateExempt = map[string]string{
	"Put /members/{userId}/notifications": "Self-or-admin, enforced in the handler because " +
		"the rule depends on WHO the target is, which route middleware cannot see: a member " +
		"may edit their own preferences, and editing someone else's needs " +
		"CanManageMembers(). See OrgHandler.UpdateNotificationPrefs.",
}

// The gates that count as a role gate.
var roleGateFuncs = map[string]bool{
	"RequireOrgOwner": true,
	"RequireOrgAdmin": true,
	"RequireOrgRole":  true,
}

// Every mutation under /orgs/{orgId} must be gated by role.
//
// PRD 14 listed "RBAC middleware is largely unused — privileged handlers appear
// to lack role/org-context gating, risking self-escalation" as an open security
// question for three months after it had been closed. Reading the routes shows
// every one of them is in fact gated.
//
// So this guard is not closing a hole. It is stopping the decay: the gates are
// correct today and NOTHING fails when route N+1 omits one. A new org mutation
// added without `RequireOrgOwner()` compiles, passes every existing test, and
// lets a VIEWER delete the organization. That is the shape of the problem — not
// a bug anyone wrote, but a bug nothing prevents.
//
// It discovers the routes from the AST rather than listing them, for the same
// reason, and parses rather than matching text: a commented-out `.With(...)` is
// the shape that looks exactly like the bug (PR #174).
func TestEveryOrgMutationIsRoleGated(t *testing.T) {
	root := repoRootFromRouter(t)
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, root+"/backend/internal/interfaces/http/router/router.go", nil, 0)
	if err != nil {
		t.Fatalf("parse router.go: %v", err)
	}

	block := orgScopedBlock(file)
	if block == nil {
		t.Fatal(`could not find the r.Route("/{orgId}", ...) block. Either the org routes ` +
			`moved or this guard no longer describes the router — it must not pass silently.`)
	}

	var all, ungated, staleExempt []string
	ast.Inspect(block, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		verb := sel.Sel.Name
		mutating := verb == "Post" || verb == "Put" || verb == "Patch" || verb == "Delete"
		if !mutating && verb != "Get" {
			return true
		}
		if len(call.Args) == 0 {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		pattern := verb + " " + strings.Trim(lit.Value, `"`)
		gated := hasRoleGate(sel.X)

		// Reads are intentionally open to any active member — OrgContextMW has
		// already proved membership — EXCEPT the audit log, which is a record of
		// other people's actions.
		requiresGate := mutating || strings.Contains(pattern, "audit-log")
		if !requiresGate {
			return true
		}

		all = append(all, pattern)
		reason, exempt := roleGateExempt[pattern]
		switch {
		case exempt && gated:
			staleExempt = append(staleExempt, pattern)
		case exempt && strings.TrimSpace(reason) == "":
			t.Errorf("%s is exempt from role gating with no reason given. An exemption "+
				"without a reason is an omission that looks like a decision.", pattern)
		case exempt:
			// deliberate, and said so
		case !gated:
			ungated = append(ungated, pattern)
		}
		return true
	})

	if len(all) < 8 {
		t.Fatalf("found only %d privileged org routes (%v); discovery has drifted and this "+
			"guard would pass vacuously", len(all), all)
	}
	sort.Strings(ungated)
	if len(ungated) > 0 {
		t.Errorf("org routes that change state with no role gate:\n  %s\n"+
			"OrgContextMW proves membership, not privilege — any active member, including a "+
			"VIEWER, reaches these. Add RequireOrgOwner()/RequireOrgAdmin(), or add an entry "+
			"to roleGateExempt naming the control that replaces it.",
			strings.Join(ungated, "\n  "))
	}
	for _, p := range staleExempt {
		t.Errorf("%s now carries a role gate but is still listed in roleGateExempt. Remove "+
			"the entry — a stale exemption hides the next real one.", p)
	}
}

// orgScopedBlock returns the body of r.Route("/{orgId}", func(r chi.Router){...}).
func orgScopedBlock(file *ast.File) ast.Node {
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
		if !ok || strings.Trim(lit.Value, `"`) != "/{orgId}" {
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

// hasRoleGate reports whether a verb call's receiver is r.With(...) carrying a
// RequireOrg* middleware.
//
// Checks the ARGUMENTS of With, not merely that With was called: `r.With(
// someLoggingMW).Delete(...)` is chained middleware with no gate at all, and a
// guard that only looked for ".With(" would accept it.
func hasRoleGate(recv ast.Expr) bool {
	call, ok := recv.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "With" {
		return false
	}
	for _, arg := range call.Args {
		inner, ok := arg.(*ast.CallExpr)
		if !ok {
			continue
		}
		switch f := inner.Fun.(type) {
		case *ast.SelectorExpr:
			if roleGateFuncs[f.Sel.Name] {
				return true
			}
		case *ast.Ident:
			if roleGateFuncs[f.Name] {
				return true
			}
		}
	}
	return false
}
