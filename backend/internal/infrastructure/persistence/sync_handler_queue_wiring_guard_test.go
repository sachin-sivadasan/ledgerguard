package persistence

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

// Wiring guards for cmd/server/main.go.
//
// Each one pins a line whose deletion COMPILES and leaves the rest of the
// suite green, because the behaviour behind it is tested at the function
// being called rather than at the call. They read main.go as a parsed AST,
// not as text, for the same reason schema_boot_guard_test.go and
// audit_retention_coverage_test.go do: a call sitting inside a comment is
// text-identical to the real wiring and would defeat a naive grep. Where a
// variable is involved they discover its name structurally, so a rename
// does not retire the guard.
//
// SyncHandler's queueEnabled wiring used to be guarded here too. It no
// longer needs to be: QueueOwnsSync is a required argument of
// handler.NewSyncHandler, so the compiler enforces what this test
// approximated (PR #183, I7). A guard that only approximates a compiler
// check is worth deleting once the compiler can do it.

// TestBillingHandlerIsWiredWithADeliveryClaimer: BillingHandler.claimer is
// nil-checked at every use, so deleting
// billingHandler.SetDeliveryClaimer(processedWebhookRepo) from main.go
// compiles, keeps every handler test green (they call SetDeliveryClaimer
// themselves), and silently turns off Razorpay webhook dedupe in
// production only — every retry of an at-least-once delivery then re-runs
// updateUserPlanTier and, now, the claim-release path too.
func TestBillingHandlerIsWiredWithADeliveryClaimer(t *testing.T) {
	run := mainRunFunc(t)
	varName := discoverVarAssignedFromCall(t, run, "NewBillingHandler")

	if !hasMethodCallOnVar(run, varName, "SetDeliveryClaimer") {
		t.Fatalf("found handler.NewBillingHandler(...) assigned to %q, but no "+
			"%s.SetDeliveryClaimer(...) call anywhere in run(); webhook dedupe is "+
			"nil-checked, so this disables it in production and nothing else in "+
			"the build would catch it", varName, varName)
	}
}

// TestAutoSyncTriggerGoesThroughChooseSyncTriggerMode: the auto-sync
// trigger wiring must route through chooseSyncTriggerMode, whose
// syncTriggerModeRefused branch is the only thing stopping a boot with
// cfg.Queue.Enabled and no queue sync service (Redis down at startup —
// logged as a Warn, not fatal) from falling back to the unlocked
// SyncService. That fallback is the fifth unguarded
// RebuildFromTransactions caller, reachable through POST
// /api/v1/apps/select, which ADR-073's SyncHandler guard does not touch.
//
// Reverting to the old `if queueSyncService != nil { ... } else if
// syncService != nil { ... }` compiles and leaves the whole suite green —
// sync_trigger_test.go tests the decision function, not whether main.go
// still calls it.
func TestAutoSyncTriggerGoesThroughChooseSyncTriggerMode(t *testing.T) {
	run := mainRunFunc(t)

	if n := countCallsTo(run, "chooseSyncTriggerMode"); n != 1 {
		t.Fatalf("run() contains %d calls to chooseSyncTriggerMode(...), want exactly 1; "+
			"without it the auto-sync wiring falls back to the unlocked SyncService "+
			"when the queue owns syncing but could not be built (ADR-073)", n)
	}
}

// TestShutdownGoesThroughShutdownSequence: the shutdown ordering —
// stop accepting work, flush the audit log against its own bounded budget,
// THEN run the unbounded drains — lives in shutdownSequence. Inlining the
// old order (drains first, flush last, against Docker's SIGKILL grace
// period) compiles and passes shutdown_test.go, which tests the function
// and not whether main.go calls it; the audit flush is then starved by a
// slow-draining worker pool and the "rows were lost" line meant to catch
// that never runs either.
func TestShutdownGoesThroughShutdownSequence(t *testing.T) {
	run := mainRunFunc(t)

	if n := countCallsTo(run, "shutdownSequence"); n != 1 {
		t.Fatalf("run() contains %d calls to shutdownSequence(...), want exactly 1; "+
			"an inlined shutdown reopens the starved audit flush", n)
	}
}

// mainRunFunc parses cmd/server/main.go and returns its top-level run().
func mainRunFunc(t *testing.T) *ast.FuncDecl {
	t.Helper()

	root := repoRootFromPersistence(t)
	path := filepath.Join(root, "backend", "cmd", "server", "main.go")

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parse main.go: %v", err)
	}

	run := findFunc(file, "run")
	if run == nil {
		t.Fatal("found no top-level func run() in main.go — the discovery pattern has drifted")
	}
	return run
}

// countCallsTo counts calls to a plain function named name (an *ast.Ident
// callee — i.e. a function in package main, not pkg.Func or recv.Method).
// A call named inside a comment is invisible to this, which is the reason
// these guards parse rather than grep.
func countCallsTo(fn *ast.FuncDecl, name string) int {
	count := 0
	ast.Inspect(fn, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == name {
			count++
		}
		return true
	})
	return count
}

// discoverVarAssignedFromCall finds the (only) call to a function or method
// literally named method (matched by the last segment of the call
// expression, so it works for both pkg.Func(...) and recv.Method(...)
// shapes) and returns the name of the variable its result was assigned to.
func discoverVarAssignedFromCall(t *testing.T, fn *ast.FuncDecl, method string) string {
	t.Helper()

	var found string
	var count int
	ast.Inspect(fn, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for i, rhs := range assign.Rhs {
			call, ok := rhs.(*ast.CallExpr)
			if !ok {
				continue
			}
			var name string
			switch fun := call.Fun.(type) {
			case *ast.SelectorExpr:
				name = fun.Sel.Name
			case *ast.Ident:
				name = fun.Name
			default:
				continue
			}
			if name != method {
				continue
			}
			if i >= len(assign.Lhs) {
				continue
			}
			ident, ok := assign.Lhs[i].(*ast.Ident)
			if !ok {
				continue
			}
			found = ident.Name
			count++
		}
		return true
	})

	if count == 0 {
		t.Fatalf("found no call to %s(...) assigned to a variable inside run() — "+
			"the call may have been removed, renamed, or restructured, which is "+
			"itself worth investigating", method)
	}
	if count > 1 {
		t.Fatalf("found %d calls to %s(...) inside run(); this guard assumed "+
			"exactly one and needs updating rather than guessing which one matters",
			count, method)
	}
	return found
}

// hasMethodCallOnVar reports whether fn contains a call `<varName>.<method>(...)`
// anywhere — as a bare expression statement or on the right-hand side of an
// assignment (e.g. `syncHandler = syncHandler.WithQueueEnabled(...)`).
func hasMethodCallOnVar(fn *ast.FuncDecl, varName, method string) bool {
	found := false
	ast.Inspect(fn, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != method {
			return true
		}
		recv, ok := sel.X.(*ast.Ident)
		if !ok || recv.Name != varName {
			return true
		}
		found = true
		return true
	})
	return found
}
