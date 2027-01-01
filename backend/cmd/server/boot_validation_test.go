package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/config"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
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

// TestValidateResultsReachLogConfigWarning is the final-review (I1) guard.
//
// The whole-branch reviewer mutated
//
//	for _, warning := range cfg.Validate() { logConfigWarning(warning) }
//
// into
//
//	_ = cfg.Validate(); _ = logConfigWarning
//
// and BOTH TestRunCallsConfigValidate and
// TestLogConfigWarningSeverityTracksCriticality stayed green: the first
// only proves Validate() is called somewhere in run(), the second only
// proves logConfigWarning maps levels correctly when called DIRECTLY, by
// the test itself, never through run() at all. Neither pins that
// Validate()'s results actually reach logConfigWarning — which is the
// entire F55 defect restated: an operator with a blank DB_PASSWORD would
// see nothing, and both existing guards would stay green.
//
// This guard requires the specific shape run() has today: a `for ... range`
// over a call to Validate(), whose loop variable is passed as an argument
// to a call to logConfigWarning inside that same range's body. Discovered
// structurally (AST), not by name-matching two unrelated facts about the
// file: the range's source expression must itself be the Validate() call,
// and the loop variable identifier must itself appear as an argument to
// logConfigWarning — so discarding Validate()'s result (the reviewer's
// mutation), wiring a DIFFERENT variable into logConfigWarning, or calling
// logConfigWarning with no arguments at all are all caught the same way:
// the wire is missing, named as such.
func TestValidateResultsReachLogConfigWarning(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatalf("parse main.go: %v", err)
	}

	run := findFuncDecl(file, "run")
	if run == nil {
		t.Fatal("found no top-level func run() in main.go — the discovery pattern has drifted")
	}

	rangeStmt := findOnlyRangeOverCall(t, run, "Validate")

	loopVar, ok := rangeStmt.Value.(*ast.Ident)
	if !ok || loopVar.Name == "" || loopVar.Name == "_" {
		t.Fatal("the `for ... range cfg.Validate()` loop in run() does not bind a named " +
			"loop value variable — Validate()'s results are discarded as they are ranged " +
			"over, so they cannot reach logConfigWarning or anything else")
	}

	if !bodyCallsFuncWithArgIdent(rangeStmt.Body, "logConfigWarning", loopVar.Name) {
		t.Fatalf("the `for %s := range cfg.Validate()` loop body in run() does not call "+
			"logConfigWarning(%s) — Validate()'s results are computed (and the range exists) "+
			"but never reach the function that decides log severity; an operator with e.g. "+
			"a blank DB_PASSWORD would see nothing, which is the exact F55 defect this whole "+
			"task exists to close", loopVar.Name, loopVar.Name)
	}
}

// findOnlyRangeOverCall finds the (only) *ast.RangeStmt inside fn whose
// range source (X) is a call to a method/function named name, failing
// loudly if it is missing or ambiguous.
func findOnlyRangeOverCall(t *testing.T, fn *ast.FuncDecl, name string) *ast.RangeStmt {
	t.Helper()

	var found *ast.RangeStmt
	var count int
	ast.Inspect(fn, func(n ast.Node) bool {
		rs, ok := n.(*ast.RangeStmt)
		if !ok {
			return true
		}
		call, ok := rs.X.(*ast.CallExpr)
		if !ok {
			return true
		}
		matched := false
		if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == name {
			matched = true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == name {
			matched = true
		}
		if matched {
			found = rs
			count++
		}
		return true
	})

	if count == 0 {
		t.Fatalf("found no `for ... range` loop inside run() whose source is a call to "+
			"%s(...) — the call may have been reduced to a discarded expression statement "+
			"(e.g. `_ = cfg.%s()`), which keeps the call but severs the wire to whatever "+
			"used to consume its results", name, name)
	}
	if count > 1 {
		t.Fatalf("found %d `for ... range` loops over a call to %s(...) inside run(); "+
			"this guard assumed exactly one and needs updating rather than guessing "+
			"which one matters", count, name)
	}
	return found
}

// TestDBConnectFailureLogsAtErrorLikeHealthDegrades is the final-review (I2)
// guard.
//
// Task 4 made /health report 503 "degraded" whenever db == nil after the
// connect attempt in run() (healthHandler.WithDatabaseConfigured(db !=
// nil), wired in health.go's switch). That is EXACTLY the branch that used
// to log "failed to connect to database" at Warn, while a blank
// database.password config warning (same underlying problem: no usable
// database) logs at Error. An operator grepping logs for Error on a host
// whose /health is already 503 would find nothing — the log whispers about
// the one case /health is loudest about.
//
// This does not re-derive the health-handler's condition structurally
// (that lives in a different package and is already pinned by
// health_test.go); it pins the one thing this package controls: the
// "failed to connect to database" log call itself must be at Error, by
// finding it as a real *ast.CallExpr (zap.L().<Level>(...)) whose argument
// is that exact string literal, not by a text search over the file that
// would pass on a commented-out line or a reworded one sitting beside a
// stale original.
func TestDBConnectFailureLogsAtErrorLikeHealthDegrades(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatalf("parse main.go: %v", err)
	}

	run := findFuncDecl(file, "run")
	if run == nil {
		t.Fatal("found no top-level func run() in main.go — the discovery pattern has drifted")
	}

	level := findOnlyLogCallLevelForLiteral(t, run, "failed to connect to database")
	if level != "Error" {
		t.Fatalf("the \"failed to connect to database\" log call is at %s, want Error — "+
			"this is the branch that sets db = nil, which makes /health report 503 "+
			"\"degraded\" (Task 4); the log and /health must agree on severity", level)
	}
}

// findOnlyLogCallLevelForLiteral finds the (only) zap.L().<Level>(...) call
// inside fn whose first argument is EXACTLY the given string literal
// (a plain BasicLit, not a constant or concatenation — this call site is a
// literal in main.go today), and returns the level method name (e.g.
// "Error", "Warn"), failing loudly if it is missing or ambiguous.
func findOnlyLogCallLevelForLiteral(t *testing.T, fn *ast.FuncDecl, literal string) string {
	t.Helper()

	var level string
	var count int
	ast.Inspect(fn, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if len(call.Args) == 0 {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		// lit.Value includes the surrounding quotes from the source.
		if lit.Value != `"`+literal+`"` {
			return true
		}
		level = sel.Sel.Name
		count++
		return true
	})

	if count == 0 {
		t.Fatalf("found no zap.L().<Level>(%q, ...) call inside run() — the call may have "+
			"been removed, reworded, or restructured, which is itself worth investigating", literal)
	}
	if count > 1 {
		t.Fatalf("found %d calls logging %q inside run(); this guard assumed exactly one "+
			"and needs updating rather than guessing which one matters", count, literal)
	}
	return level
}

// bodyCallsFuncWithArgIdent reports whether body contains a call to a plain
// function or method named funcName with at least one argument that is the
// identifier argIdent — i.e. whether the named call is actually invoked
// with that specific variable, not merely invoked somewhere with anything.
func bodyCallsFuncWithArgIdent(body *ast.BlockStmt, funcName, argIdent string) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		nameMatches := false
		if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == funcName {
			nameMatches = true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == funcName {
			nameMatches = true
		}
		if !nameMatches {
			return true
		}
		for _, arg := range call.Args {
			if ident, ok := arg.(*ast.Ident); ok && ident.Name == argIdent {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

// TestLogConfigWarningSeverityTracksCriticality is the fix-round-1 guard
// for F55: logging every ValidationWarning at Error (round 1's behaviour)
// trains operators to scroll past Error lines on a perfectly healthy boot —
// a dev box with no Shopify OAuth creds is not broken — which recreates the
// exact silence this task exists to remove, just louder. Severity must
// track criticality: Error only for the fields config.go's
// criticalConfigFields already calls critical, Warn for everything else.
//
// wantCritical below is deliberately NOT derived from
// warning.IsCritical() — if it were, this test would pass under a mutation
// that changes criticalConfigFields, because the expectation would move
// right along with the code under test. It is an independent, hardcoded
// expectation of what THIS task decided is critical, so a change to
// criticalConfigFields (e.g. demoting database.password) is caught here,
// not rubber-stamped.
//
// It uses zaptest/observer and asserts on the captured records' zapcore
// level, not on any text representation — so a change to the message
// wording, or to stdout formatting, cannot make this pass or fail for the
// wrong reason.
func TestLogConfigWarningSeverityTracksCriticality(t *testing.T) {
	wantCritical := map[string]bool{
		"database.password":         true,
		"firebase.credentials_file": true,
		"encryption.master_key":     true,
		"shopify.client_id":         false,
		"shopify.client_secret":     false,
	}

	// A zero-value Config fails every check inside config.Validate(), so
	// this discovers the warnings from real behaviour rather than
	// constructing ValidationWarning literals by hand.
	cfg := &config.Config{}
	warnings := cfg.Validate()
	if len(warnings) == 0 {
		t.Fatal("cfg.Validate() on a zero-value Config returned no warnings — " +
			"the discovery has drifted and this test would exercise nothing")
	}

	core, observed := observer.New(zapcore.DebugLevel)
	restoreGlobals := zap.ReplaceGlobals(zap.New(core))
	defer restoreGlobals()

	for _, w := range warnings {
		logConfigWarning(w)
	}

	entries := observed.All()
	if len(entries) == 0 {
		t.Fatal("observer captured zero log records from logConfigWarning — " +
			"a test that silently observes nothing would pass for the wrong reason")
	}
	if len(entries) != len(warnings) {
		t.Fatalf("observer captured %d records for %d warnings — logConfigWarning "+
			"may be logging zero or more than once per warning", len(entries), len(warnings))
	}

	seenCritical := map[string]bool{}
	for i, entry := range entries {
		field, ok := entry.ContextMap()["field"].(string)
		if !ok || field == "" {
			t.Fatalf("log record %d has no string \"field\" context value — "+
				"logConfigWarning's zap.String(\"field\", ...) call may have changed shape", i)
		}
		wantIsCritical, known := wantCritical[field]
		if !known {
			t.Fatalf("log record for field %q has no expectation in this test's "+
				"wantCritical map — a field was added to config.Validate() without "+
				"updating this guard", field)
		}
		if wantIsCritical {
			seenCritical[field] = true
		}

		wantLevel := zapcore.WarnLevel
		if wantIsCritical {
			wantLevel = zapcore.ErrorLevel
		}
		if entry.Level != wantLevel {
			t.Errorf("field %q logged at %v, want %v (critical=%v)",
				field, entry.Level, wantLevel, wantIsCritical)
		}
	}

	for field, critical := range wantCritical {
		if critical && !seenCritical[field] {
			t.Fatalf("critical field %q produced no log record — this test's "+
				"critical-path assertion was never actually exercised", field)
		}
	}
}
