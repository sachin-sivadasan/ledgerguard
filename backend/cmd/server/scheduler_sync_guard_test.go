package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// TestRequireBootableRoleConfig pins the sixteen boot-time scenarios for the
// ROLE / QUEUE_OWNS_SYNC / QUEUE_RUNS_WORKERS coupling (RoleScheduler and
// RoleAPI, each refused without OwnsSync regardless of RunsWorkers;
// RoleWorker refused only when BOTH flags are false; RoleAll always
// accepted regardless of either flag). See requireBootableRoleConfig's own
// comment in roles.go for why the predicates are role == RoleScheduler /
// role == RoleAPI / role == RoleWorker and not role.RunsSchedulers() /
// role.ServesHTTP() / role.RunsWorkers().
//
// Renamed from TestRequireSchedulerOwnsSync alongside the function it tests
// (requireBootableRoleConfig, formerly requireSchedulerOwnsSync) — the name
// "SchedulerOwnsSync" named only the first of what are now three cases.
func TestRequireBootableRoleConfig(t *testing.T) {
	// Iterates allRoles() rather than a hand-picked literal: a role added to
	// that enumeration (roles.go) is covered by this guard automatically,
	// instead of silently passing untested the way a fixed
	// []Role{scheduler, all, api} list previously did for RoleWorker.
	for _, role := range allRoles() {
		for _, ownsSync := range []bool{false, true} {
			for _, runsWorkers := range []bool{false, true} {
				// Exactly three combinations are refused: RoleScheduler
				// without OwnsSync (pre-existing), RoleAPI without OwnsSync
				// (I4, 2026-12-26), and RoleWorker with BOTH flags false
				// (I-last, 2026-12-26). See requireBootableRoleConfig's own
				// comment in roles.go for why the predicates are the literal
				// role values and not role.RunsSchedulers() /
				// role.ServesHTTP() / role.RunsWorkers() (RoleAll satisfies
				// all three of those but must stay un-refused HERE).
				//
				// "all/ownsSync=false/runsWorkers=false" below pins that
				// RoleAll is not refused by THIS guard. Corrected
				// 2026-12-26: it does not pin a bootable process — RoleAll
				// with the queue off still fails at SyncScheduler.Start
				// (ADR-073) — and it is not production's config, which sets
				// QUEUE_ENABLED=true and so has OwnsSync true.
				wantError := (role == RoleScheduler && !ownsSync) ||
					(role == RoleAPI && !ownsSync) ||
					(role == RoleWorker && !ownsSync && !runsWorkers)

				name := string(role) + "/ownsSync=" + boolString(ownsSync) +
					"/runsWorkers=" + boolString(runsWorkers)
				t.Run(name, func(t *testing.T) {
					err := requireBootableRoleConfig(role, ownsSync, runsWorkers)
					if wantError {
						if err == nil {
							t.Fatalf("requireBootableRoleConfig(%s, %v, %v) = nil, want an error",
								role, ownsSync, runsWorkers)
						}
						if !strings.Contains(err.Error(), "QUEUE_OWNS_SYNC") &&
							!strings.Contains(err.Error(), "QUEUE_RUNS_WORKERS") {
							t.Errorf("requireBootableRoleConfig(%s, %v, %v) error %q does not "+
								"mention QUEUE_OWNS_SYNC or QUEUE_RUNS_WORKERS, the env vars an "+
								"operator needs to set", role, ownsSync, runsWorkers, err)
						}
					} else if err != nil {
						t.Errorf("requireBootableRoleConfig(%s, %v, %v) = %v, want nil",
							role, ownsSync, runsWorkers, err)
					}
				})
			}
		}
	}
}

// TestRoleAllWithQueueOffIsNotRefused pins that requireBootableRoleConfig
// refuses the three dedicated-role cases and nothing else: re-keying any of
// them onto a predicate RoleAll also satisfies — RunsSchedulers(),
// ServesHTTP(), RunsWorkers() are all true for RoleAll — would widen it to a
// role whose misconfiguration is already loud elsewhere.
//
// Renamed and rewritten 2026-12-26. It was called
// ...ProductionConfigRegression and claimed RoleAll with the queue off was
// "today's production config" that "must keep booting". Both halves were
// wrong: the live deploy sets QUEUE_ENABLED, whose default is true
// (docker-compose.cohost.yml, deploy/.env.example), so production runs with
// OwnsSync TRUE; and a RoleAll process with the queue genuinely off does not
// boot at all, because SyncScheduler.Start unconditionally errors
// (sync_scheduler.go:57-59, ADR-073). What this test pins is the guard's
// scope, not a working configuration.
func TestRoleAllWithQueueOffIsNotRefused(t *testing.T) {
	if err := requireBootableRoleConfig(RoleAll, false, false); err != nil {
		t.Fatalf("requireBootableRoleConfig(RoleAll, false, false) = %v, want nil — "+
			"this guard refuses only the dedicated scheduler, api, and worker roles; "+
			"a misconfigured RoleAll already fails loudly at "+
			"SyncScheduler.Start naming QUEUE_ENABLED, and refusing it here "+
			"under a different variable name would misdirect the operator", err)
	}
}

func boolString(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// TestRequireBootableRoleConfigIsCalledInRunBeforeConstruction is an AST
// guard pinning that run() actually calls requireBootableRoleConfig, and
// that it does so before the queue-dependent construction block — not
// merely that the predicate above is correct in isolation. Calling the
// predicate and discarding the result, or calling it after queueSyncService
// / queueSyncHandler / dailyCatchupScheduler are already built, compiles and
// passes TestRequireBootableRoleConfig while leaving production unprotected.
func TestRequireBootableRoleConfigIsCalledInRunBeforeConstruction(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatalf("parse main.go: %v", err)
	}

	run := findFuncDecl(file, "run")
	if run == nil {
		t.Fatal("found no top-level func run() in main.go — the discovery pattern has drifted")
	}

	guardPos := findOnlyCallPos(t, run, "requireBootableRoleConfig")
	// NewDailyCatchupScheduler is the construction this whole guard exists to
	// protect: if it is reachable before requireBootableRoleConfig runs, a
	// misconfigured scheduler process can still get partway through building
	// queue wiring before (if ever) being refused.
	constructionPos := findOnlyCallPos(t, run, "NewDailyCatchupScheduler")

	if guardPos >= constructionPos {
		t.Fatalf("requireBootableRoleConfig(...) is called at or after " +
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
