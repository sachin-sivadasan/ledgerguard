package main

import (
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
