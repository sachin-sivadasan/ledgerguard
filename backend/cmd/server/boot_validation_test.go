package main

import (
	"go/parser"
	"go/token"
	"testing"
)

// TestRunCallsConfigValidate is an AST guard pinning that run() actually
// invokes cfg.Validate() at boot — config.Validate() (config.go:537) and
// config.HasCriticalWarnings() (config.go:587) were written with zero
// callers anywhere, including tests, so an operator booting with a blank
// DB password, missing Firebase credentials, or no encryption master key
// saw nothing (F55).
//
// This parses cmd/server/main.go as a PARSED AST, not as text: a text match
// over source (e.g. grepping for "Validate") would pass on a commented-out
// call, or on an unrelated identifer that merely contains the substring —
// the discovery must see the call as a real *ast.CallExpr inside run(),
// with its callee's method name resolved, the same way
// TestRequireBootableRoleConfigIsCalledInRunBeforeConstruction
// (scheduler_sync_guard_test.go) and TestMigrationFailureAbortsBootRatherThanWarning
// (schema_boot_guard_test.go) already do for their own calls. It reuses
// findFuncDecl and findOnlyCallPos from scheduler_sync_guard_test.go rather
// than re-implementing call discovery.
func TestRunCallsConfigValidate(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatalf("parse main.go: %v", err)
	}

	run := findFuncDecl(file, "run")
	if run == nil {
		t.Fatal("found no top-level func run() in main.go — the discovery pattern has drifted")
	}

	// findOnlyCallPos also fails loudly (t.Fatalf) if the call is missing
	// entirely or ambiguous, so reaching the line below is itself proof the
	// call exists exactly once inside run().
	_ = findOnlyCallPos(t, run, "Validate")
}
