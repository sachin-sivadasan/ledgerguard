package persistence

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

// SyncHandler.SyncApp/SyncAllApps refuse the legacy unlocked-rebuild routes
// only when the handler's queueEnabled field was actually set via
// WithQueueEnabled(cfg.Queue.Enabled) in cmd/server/main.go (ADR-073,
// internal/interfaces/http/handler/sync.go). queueEnabled defaults to false
// on a bare *SyncHandler, so deleting that one wiring line does not break
// the build, does not fail router_gates_test.go or
// unlocked_rebuild_test.go (which call WithQueueEnabled themselves, not
// through main.go), and does not fail sync_test.go's eight construction
// sites either — it just silently disables the guard everywhere the real
// server runs. This is the same unwired-guard shape
// schema_boot_guard_test.go exists to catch for the migration-failure
// guard, applied to this one.
//
// Reads main.go as a parsed AST, not as text, for the same reason
// schema_boot_guard_test.go and audit_retention_coverage_test.go do: a
// `.WithQueueEnabled(...)` sitting inside a comment reads as text-identical
// to the real wiring and would defeat a naive grep.
//
// It discovers the variable name structurally — whatever variable the
// handler.NewSyncHandler(...) call result is assigned to — rather than
// hardcoding "syncHandler", so a rename does not retire this guard. Only
// removing the .WithQueueEnabled(...) call on that variable does.
func TestSyncHandlerIsWiredWithQueueEnabled(t *testing.T) {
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

	varName := discoverVarAssignedFromCall(t, run, "NewSyncHandler")

	if !hasMethodCallOnVar(run, varName, "WithQueueEnabled") {
		t.Fatalf("found handler.NewSyncHandler(...) assigned to %q, but no "+
			"%s.WithQueueEnabled(...) call anywhere in run(); the legacy sync "+
			"routes' 409 guard (ADR-073) defaults to disabled (queueEnabled "+
			"false) and nothing else in the build would catch this", varName, varName)
	}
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
