package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// TestRequireSchedulerOwnsSync pins the four boot-time scenarios for the
// ROLE=scheduler / QUEUE_OWNS_SYNC coupling. See requireSchedulerOwnsSync's
// own comment in roles.go for why the predicate is role == RoleScheduler and
// not role.RunsSchedulers().
func TestRequireSchedulerOwnsSync(t *testing.T) {
	// Iterates allRoles() rather than a hand-picked literal: a role added to
	// that enumeration (roles.go) is covered by this guard automatically,
	// instead of silently passing untested the way a fixed
	// []Role{scheduler, all, api} list previously did for RoleWorker.
	for _, role := range allRoles() {
		for _, ownsSync := range []bool{false, true} {
			// Exactly one combination is refused: RoleScheduler without
			// OwnsSync. See requireSchedulerOwnsSync's own comment in
			// roles.go for why the predicate is role == RoleScheduler and
			// not role.RunsSchedulers() (RoleAll also runs schedulers but
			// must stay accepted — today's production config sets neither
			// ROLE nor QUEUE_OWNS_SYNC).
			wantError := role == RoleScheduler && !ownsSync

			name := string(role) + "/ownsSync=" + boolString(ownsSync)
			t.Run(name, func(t *testing.T) {
				err := requireSchedulerOwnsSync(role, ownsSync)
				if wantError {
					if err == nil {
						t.Fatalf("requireSchedulerOwnsSync(%s, %v) = nil, want an error", role, ownsSync)
					}
					if !strings.Contains(err.Error(), "QUEUE_OWNS_SYNC") {
						t.Errorf("requireSchedulerOwnsSync(%s, %v) error %q does not mention "+
							"QUEUE_OWNS_SYNC, the env var an operator needs to set", role, ownsSync, err)
					}
				} else if err != nil {
					t.Errorf("requireSchedulerOwnsSync(%s, %v) = %v, want nil", role, ownsSync, err)
				}
			})
		}
	}
}

func boolString(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// TestRequireSchedulerOwnsSyncIsCalledInRunBeforeConstruction is an AST guard
// pinning that run() actually calls requireSchedulerOwnsSync, and that it
// does so before the queue-dependent construction block — not merely that
// the predicate above is correct in isolation. Calling the predicate and
// discarding the result, or calling it after queueSyncService /
// queueSyncHandler / dailyCatchupScheduler are already built, compiles and
// passes TestRequireSchedulerOwnsSync while leaving production unprotected.
func TestRequireSchedulerOwnsSyncIsCalledInRunBeforeConstruction(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatalf("parse main.go: %v", err)
	}

	run := findFuncDecl(file, "run")
	if run == nil {
		t.Fatal("found no top-level func run() in main.go — the discovery pattern has drifted")
	}

	guardPos := findOnlyCallPos(t, run, "requireSchedulerOwnsSync")
	// NewDailyCatchupScheduler is the construction this whole guard exists to
	// protect: if it is reachable before requireSchedulerOwnsSync runs, a
	// misconfigured scheduler process can still get partway through building
	// queue wiring before (if ever) being refused.
	constructionPos := findOnlyCallPos(t, run, "NewDailyCatchupScheduler")

	if guardPos >= constructionPos {
		t.Fatalf("requireSchedulerOwnsSync(...) is called at or after " +
			"scheduler.NewDailyCatchupScheduler(...) inside run(); it must run first, " +
			"so a misconfigured ROLE=scheduler process is refused before any " +
			"queue-dependent construction begins")
	}
}

// findFuncDecl returns the top-level function named name, or nil.
func findFuncDecl(file *ast.File, name string) *ast.FuncDecl {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name == nil {
			continue
		}
		if fn.Name.Name == name {
			return fn
		}
	}
	return nil
}

// findOnlyCallPos finds the position of the (only) call to a plain function
// named name (an *ast.Ident callee) inside fn, failing loudly if it is
// missing or ambiguous.
func findOnlyCallPos(t *testing.T, fn *ast.FuncDecl, name string) token.Pos {
	t.Helper()

	var pos token.Pos
	var count int
	ast.Inspect(fn, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == name {
			pos = call.Pos()
			count++
			return true
		}
		// Also match pkg.Func / recv.Method shapes (e.g. scheduler.NewDailyCatchupScheduler).
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == name {
			pos = call.Pos()
			count++
		}
		return true
	})

	if count == 0 {
		t.Fatalf("found no call to %s(...) inside run() — the call may have been "+
			"removed, renamed, or restructured, which is itself worth investigating", name)
	}
	if count > 1 {
		t.Fatalf("found %d calls to %s(...) inside run(); this guard assumed exactly "+
			"one and needs updating rather than guessing which one matters", count, name)
	}
	return pos
}
