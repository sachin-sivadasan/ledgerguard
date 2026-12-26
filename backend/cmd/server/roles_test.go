package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"strconv"
	"testing"
)

// TestParseRole tests the parseRole function.
func TestParseRole_EmptyDefaultsToAll(t *testing.T) {
	r, err := parseRole("")
	if err != nil {
		t.Fatalf("parseRole(\"\") returned error: %v", err)
	}
	if r != RoleAll {
		t.Errorf("parseRole(\"\") = %q, want %q", r, RoleAll)
	}
}

func TestParseRole_UnrecognisedReturnsError(t *testing.T) {
	_, err := parseRole("nonsense")
	if err == nil {
		t.Error("parseRole(\"nonsense\") returned nil error, want an error")
	}
}

func TestParseRole_CaseInsensitive(t *testing.T) {
	for _, variant := range []string{"api", "API", "Api", " api "} {
		r, err := parseRole(variant)
		if err != nil {
			t.Errorf("parseRole(%q) returned error: %v", variant, err)
		}
		if r != RoleAPI {
			t.Errorf("parseRole(%q) = %q, want %q", variant, r, RoleAPI)
		}
	}
}

// TestRolePredicates tests all four predicates across all four roles.
// This is the comprehensive table test covering 4 roles × 4 predicates = 16 cases.
func TestRolePredicates(t *testing.T) {
	tests := []struct {
		role             Role
		servesHTTP       bool
		servesOnlyHealth bool
		runsWorkers      bool
		runsSchedulers   bool
	}{
		// RoleAPI: serves HTTP (authenticated routes), runs nothing else
		{
			role:             RoleAPI,
			servesHTTP:       true,
			servesOnlyHealth: false,
			runsWorkers:      false,
			runsSchedulers:   false,
		},
		// RoleWorker: runs workers and recovery, serves /health only.
		// servesOnlyHealth is TRUE: a worker instance still needs a listener,
		// because the compose health check probes /health on every service
		// under restart: unless-stopped.
		{
			role:             RoleWorker,
			servesHTTP:       false,
			servesOnlyHealth: true,
			runsWorkers:      true,
			runsSchedulers:   false,
		},
		// RoleScheduler: serves only health, runs schedulers
		{
			role:             RoleScheduler,
			servesHTTP:       false,
			servesOnlyHealth: true,
			runsWorkers:      false,
			runsSchedulers:   true,
		},
		// RoleAll: serves HTTP, runs workers, schedulers, and recovery
		{
			role:             RoleAll,
			servesHTTP:       true,
			servesOnlyHealth: false,
			runsWorkers:      true,
			runsSchedulers:   true,
		},
	}

	for _, tt := range tests {
		t.Run(string(tt.role), func(t *testing.T) {
			if got := tt.role.ServesHTTP(); got != tt.servesHTTP {
				t.Errorf("%s.ServesHTTP() = %v, want %v", tt.role, got, tt.servesHTTP)
			}
			if got := tt.role.ServesOnlyHealth(); got != tt.servesOnlyHealth {
				t.Errorf("%s.ServesOnlyHealth() = %v, want %v", tt.role, got, tt.servesOnlyHealth)
			}
			if got := tt.role.RunsWorkers(); got != tt.runsWorkers {
				t.Errorf("%s.RunsWorkers() = %v, want %v", tt.role, got, tt.runsWorkers)
			}
			if got := tt.role.RunsSchedulers(); got != tt.runsSchedulers {
				t.Errorf("%s.RunsSchedulers() = %v, want %v", tt.role, got, tt.runsSchedulers)
			}
		})
	}
}

// TestUnrecognisedRolePredicates tests that unrecognised roles (empty string as Role) have all false predicates
func TestUnrecognisedRolePredicates(t *testing.T) {
	unrecognised := Role("")
	if unrecognised.ServesHTTP() {
		t.Error("unrecognised role.ServesHTTP() = true, want false")
	}
	if unrecognised.ServesOnlyHealth() {
		t.Error("unrecognised role.ServesOnlyHealth() = true, want false")
	}
	if unrecognised.RunsWorkers() {
		t.Error("unrecognised role.RunsWorkers() = true, want false")
	}
	if unrecognised.RunsSchedulers() {
		t.Error("unrecognised role.RunsSchedulers() = true, want false")
	}
}

// nonSubsystemPredicates lists Role predicates that do NOT start a subsystem,
// each with the reason. An entry here is a decision; an absent entry for a
// newly added predicate is a defect, and TestEveryRolePredicateIsAccountedFor
// below fails until one or the other is true.
var nonSubsystemPredicates = map[string]string{
	"ServesHTTP": "describes the HTTP surface rather than a background subsystem; " +
		"paired with ServesOnlyHealth and asserted by TestEveryRoleHasAListener",
	"ServesOnlyHealth": "a narrowing of the HTTP surface, not a subsystem; " +
		"asserted by TestEveryRoleHasAListener",
}

// TestRoleAllStartsEverySubsystemAnyOtherRoleStarts is the "nothing changed"
// test for the single-process deployment.
//
// ROLE defaults to "all" (config.go) and the live Hetzner box sets no ROLE at
// all, so every gate added in run() is evaluated against RoleAll in
// production TODAY. A role split that quietly stops a subsystem starting on
// the only deployment that exists is worse than no split, and it would show up
// as a feature silently not working — no nightly catch-up, no daily summary —
// rather than as a failure.
//
// Both the roles and the predicates are DISCOVERED: the roles from allRoles(),
// the predicates by parsing roles.go for methods on Role returning bool, then
// called through reflection. An earlier version of this test iterated a literal
// []Role{...} and a hardcoded predicate map while its own comment claimed a
// fifth role was covered without editing it — it was not. A sixth role with
// both HTTP predicates false would have reproduced the RoleWorker
// no-listener defect with this guard green.
func TestRoleAllStartsEverySubsystemAnyOtherRoleStarts(t *testing.T) {
	for _, name := range boolPredicatesOnRole(t) {
		if _, skip := nonSubsystemPredicates[name]; skip {
			continue
		}
		for _, other := range allRoles() {
			if other == RoleAll {
				continue
			}
			if callPredicate(t, other, name) && !callPredicate(t, RoleAll, name) {
				t.Errorf("%s() is true for %s but false for %s; the single-process "+
					"deployment (ROLE unset => all) would stop running it",
					name, other, RoleAll)
			}
		}
	}

	// And the complement: "all" serves the full API, not the health-only mux.
	if RoleAll.ServesOnlyHealth() {
		t.Error("RoleAll.ServesOnlyHealth() = true; the default deployment would " +
			"serve /health and nothing else")
	}
}

// TestEveryRoleHasAListener: a role that serves neither the full API nor
// /health has no HTTP listener at all, and compose probes
// `wget http://localhost:8080/health` on every service under
// restart: unless-stopped — so such a role restarts forever while looking
// like a crash. RoleWorker WAS exactly that until this task.
//
// Iterates allRoles(), so a role added to the enumeration is checked here
// without this test being edited.
func TestEveryRoleHasAListener(t *testing.T) {
	for _, r := range allRoles() {
		if !r.ServesHTTP() && !r.ServesOnlyHealth() {
			t.Errorf("role %q serves neither the API nor /health: it has no listener, "+
				"so its container health check fails forever", r)
		}
	}
}

// TestAllRolesCoversEveryDeclaredRole closes the gap allRoles() would otherwise
// have: it is a hand-written slice, and a role declared in the const block but
// left out of it would make every test above iterate a list that silently
// excludes the new role.
//
// Discovered by parsing roles.go — the same technique the main.go wiring guards
// use, and for the same reason: a declaration sitting in a comment is
// text-identical to a real one, and comments are not AST nodes.
func TestAllRolesCoversEveryDeclaredRole(t *testing.T) {
	declared := declaredRoleConsts(t)

	if len(declared) < 4 {
		t.Fatalf("found only %d Role constants in roles.go (%v); the discovery has "+
			"drifted and this guard would pass vacuously", len(declared), declared)
	}

	listed := map[Role]bool{}
	for _, r := range allRoles() {
		listed[r] = true
	}
	for _, r := range declared {
		if !listed[r] {
			t.Errorf("Role constant %q is declared in roles.go but missing from "+
				"allRoles(); parseRole would refuse it and every test that iterates "+
				"allRoles() would skip it while appearing to cover every role", r)
		}
	}
	if len(listed) != len(declared) {
		t.Errorf("allRoles() has %d entries but roles.go declares %d (%v); the two "+
			"must agree", len(listed), len(declared), declared)
	}
}

// TestEveryRolePredicateIsAccountedFor: a predicate added to Role must either
// be checked by the subsystem test above or be listed in
// nonSubsystemPredicates with a reason. A new predicate that is silently
// neither is a gate nobody is asserting anything about.
func TestEveryRolePredicateIsAccountedFor(t *testing.T) {
	predicates := boolPredicatesOnRole(t)
	if len(predicates) < 4 {
		t.Fatalf("found only %d bool predicates on Role (%v); the discovery has "+
			"drifted", len(predicates), predicates)
	}
	for name, reason := range nonSubsystemPredicates {
		if reason == "" {
			t.Errorf("%s is excluded with no reason given. An exclusion without a "+
				"reason is an omission that looks like a decision.", name)
		}
		found := false
		for _, p := range predicates {
			if p == name {
				found = true
			}
		}
		if !found {
			t.Errorf("nonSubsystemPredicates names %s, which is no longer a bool "+
				"predicate on Role; a stale exclusion hides the next one", name)
		}
	}
}

// --- discovery helpers ------------------------------------------------------

// parseRolesFile parses roles.go from the package directory.
func parseRolesFile(t *testing.T) *ast.File {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "roles.go", nil, 0)
	if err != nil {
		t.Fatalf("parse roles.go: %v", err)
	}
	return file
}

// declaredRoleConsts returns every constant declared with the explicit type
// Role in roles.go, by its VALUE (the role string).
func declaredRoleConsts(t *testing.T) []Role {
	t.Helper()

	var roles []Role
	for _, decl := range parseRolesFile(t).Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			ident, ok := vs.Type.(*ast.Ident)
			if !ok || ident.Name != "Role" {
				continue
			}
			for _, v := range vs.Values {
				lit, ok := v.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					t.Fatalf("a Role constant in roles.go is not a plain string "+
						"literal (%T); this guard cannot read its value and will not "+
						"guess", v)
				}
				unquoted, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatalf("unquote %s: %v", lit.Value, err)
				}
				roles = append(roles, Role(unquoted))
			}
		}
	}
	return roles
}

// boolPredicatesOnRole returns the names of every exported method on Role that
// takes no arguments and returns a single bool — which is what a predicate is.
func boolPredicatesOnRole(t *testing.T) []string {
	t.Helper()

	var names []string
	for _, decl := range parseRolesFile(t).Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name == nil || !fn.Name.IsExported() {
			continue
		}
		if len(fn.Recv.List) != 1 {
			continue
		}
		ident, ok := fn.Recv.List[0].Type.(*ast.Ident)
		if !ok || ident.Name != "Role" {
			continue
		}
		if fn.Type.Params != nil && len(fn.Type.Params.List) != 0 {
			continue
		}
		res := fn.Type.Results
		if res == nil || len(res.List) != 1 {
			continue
		}
		if rt, ok := res.List[0].Type.(*ast.Ident); !ok || rt.Name != "bool" {
			continue
		}
		names = append(names, fn.Name.Name)
	}
	return names
}

// callPredicate calls a discovered predicate by name.
func callPredicate(t *testing.T, r Role, name string) bool {
	t.Helper()
	m := reflect.ValueOf(r).MethodByName(name)
	if !m.IsValid() {
		t.Fatalf("predicate %s was discovered in roles.go but is not callable on "+
			"Role; the discovery and the type disagree", name)
	}
	out := m.Call(nil)
	if len(out) != 1 || out[0].Kind() != reflect.Bool {
		t.Fatalf("predicate %s does not return a single bool", name)
	}
	return out[0].Bool()
}
