package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// TestNormalBootLogsBeforeMigratorUp is the I2 (2026-12-26) guard: every
// role calls migrator.Up() on every normal boot (run(), without
// --migrate-only) — the one-shot "migrate" compose service and
// depends_on: condition: service_completed_successfully only serialise the
// DEPLOY case, not a replica started afterwards (e.g. `docker compose
// --scale ledgerguard-api=2`). golang-migrate's Up() blocks indefinitely on
// Postgres's pg_advisory_lock if another migrator process already holds it,
// so a replica stuck there must say so, the same way runMigrateOnly already
// does for --migrate-only.
//
// This is an AST guard, not a behavioural one: miniredis/an in-memory
// migrator are not available here to actually provoke the lock wait, so
// this asserts the SOURCE SHAPE of run() instead — a zap.L().Info call
// whose string argument mentions "pg_advisory_lock" must appear, inside
// run(), strictly before the call to migrator.Up(). That is enough to catch
// the regression this guard exists for: deleting the log line (I2's third
// required mutation) makes this test fail because the "before Up()" log
// call this test looks for is gone entirely, not because of what the log
// line happens to say.
func TestNormalBootLogsBeforeMigratorUp(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatalf("parse main.go: %v", err)
	}

	run := findFuncDecl(file, "run")
	if run == nil {
		t.Fatal("found no top-level func run() in main.go — the discovery pattern has drifted")
	}

	upPos := findOnlyUpCallPos(t, run)
	logPos := findOnlyAdvisoryLockLogPos(t, run)

	if logPos >= upPos {
		t.Fatalf("the pg_advisory_lock log line is at or after the call to migrator.Up() " +
			"inside run(); it must be logged BEFORE Up() is invoked, so a replica blocked " +
			"on the lock is visible as waiting rather than looking hung")
	}
}

// findOnlyUpCallPos finds the position of the single `migrator.Up()` call
// inside fn (a SelectorExpr whose method name is "Up"), failing loudly if it
// is missing or ambiguous.
func findOnlyUpCallPos(t *testing.T, fn *ast.FuncDecl) token.Pos {
	t.Helper()

	var pos token.Pos
	var count int
	ast.Inspect(fn, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Up" {
			return true
		}
		pos = call.Pos()
		count++
		return true
	})

	if count == 0 {
		t.Fatal("found no call to migrator.Up() inside run() — the call may have been " +
			"removed, renamed, or restructured, which is itself worth investigating")
	}
	if count > 1 {
		t.Fatalf("found %d calls to *.Up() inside run(); this guard assumed exactly "+
			"one and needs updating rather than guessing which one matters", count)
	}
	return pos
}

// findOnlyAdvisoryLockLogPos finds the position of the single zap.L().Info(...)
// call inside fn whose argument text mentions "pg_advisory_lock", failing
// loudly if it is missing or ambiguous.
func findOnlyAdvisoryLockLogPos(t *testing.T, fn *ast.FuncDecl) token.Pos {
	t.Helper()

	var pos token.Pos
	var count int
	ast.Inspect(fn, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Info" {
			return true
		}
		for _, arg := range call.Args {
			if containsStringLit(arg, "pg_advisory_lock") {
				pos = call.Pos()
				count++
				break
			}
		}
		return true
	})

	if count == 0 {
		t.Fatal("found no zap.L().Info(...) call inside run() mentioning \"pg_advisory_lock\" — " +
			"the normal-boot path no longer warns that migrator.Up() can block on the " +
			"migration lock, which is exactly the regression this guard exists to catch")
	}
	if count > 1 {
		t.Fatalf("found %d zap.L().Info(...) calls inside run() mentioning "+
			"\"pg_advisory_lock\"; this guard assumed exactly one and needs updating "+
			"rather than guessing which one matters", count)
	}
	return pos
}

// containsStringLit reports whether expr is, or contains as a direct binary
// "+" concatenation operand, a string literal containing substr.
func containsStringLit(expr ast.Expr, substr string) bool {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING && strings.Contains(e.Value, substr) {
			return true
		}
	case *ast.BinaryExpr:
		return containsStringLit(e.X, substr) || containsStringLit(e.Y, substr)
	}
	return false
}
