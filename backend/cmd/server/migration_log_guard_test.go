package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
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
//
// The message itself moved to the migrationLockWaitLogMsg constant
// (log_messages.go, 2026-12-26) once main.go and migrate_only.go turned out
// to carry the same string as two independent literals with nothing keeping
// them in sync. That changed the call's argument from a string literal to a
// plain identifier, which the original containsStringLit (BasicLit /
// BinaryExpr only) does not see into — parsing main.go alone, this guard
// would find zero matching log calls and fail outright (proven by deleting
// the constant's string content: it fails the same "found no ... call" way
// as deleting the log line entirely, so it is not a silently-stopped-working
// guard, but it would also wrongly report the line as MISSING, not reworded,
// on every normal run). So this guard now parses every .go file in the
// package (not just main.go), collects top-level string constants by name,
// and resolves an Ident argument back to its literal value before checking
// for "pg_advisory_lock" — an Ident whose constant cannot be resolved, or
// whose value no longer mentions pg_advisory_lock, is treated as "no match"
// exactly like a bare literal would be.
func TestNormalBootLogsBeforeMigratorUp(t *testing.T) {
	// parser.ParseDir and ast.Package are both deprecated, and staticcheck's
	// SA1019 fails the build on the latter (it is golangci-lint's default set
	// and this repo runs it in CI). Parsing the directory's files directly
	// avoids both and needs no package-level type information: this guard
	// only reads syntax.
	fset := token.NewFileSet()
	files := parsePackageFiles(t, fset, ".")

	consts := packageStringConsts(files)
	if len(consts) == 0 {
		t.Fatal("found no top-level string constants anywhere in the package — the " +
			"discovery has drifted and the Ident-resolution path below would be untested")
	}

	var mainFile *ast.File
	for name, f := range files {
		if strings.HasSuffix(name, "main.go") {
			mainFile = f
		}
	}
	if mainFile == nil {
		t.Fatal("found no main.go among the parsed package files — the discovery pattern has drifted")
	}

	run := findFuncDecl(mainFile, "run")
	if run == nil {
		t.Fatal("found no top-level func run() in main.go — the discovery pattern has drifted")
	}

	upPos := findOnlyUpCallPos(t, run)
	logPos := findOnlyAdvisoryLockLogPos(t, run, consts)

	if logPos >= upPos {
		t.Fatalf("the pg_advisory_lock log line is at or after the call to migrator.Up() " +
			"inside run(); it must be logged BEFORE Up() is invoked, so a replica blocked " +
			"on the lock is visible as waiting rather than looking hung")
	}
}

// packageStringConsts returns every top-level string constant declared
// anywhere in pkg, by name, resolved to its literal value. Only plain string
// literals and "+"-concatenations of them are resolved (the same shape
// containsStringLit already understands); anything else is skipped rather
// than guessed at.
func packageStringConsts(files map[string]*ast.File) map[string]string {
	consts := map[string]string{}
	for _, file := range files {
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, name := range vs.Names {
					if i >= len(vs.Values) {
						continue
					}
					if lit := stringLitValue(vs.Values[i]); lit != "" {
						consts[name.Name] = lit
					}
				}
			}
		}
	}
	return consts
}

// stringLitValue returns the concatenated string value of expr if it is a
// plain string literal or a "+"-chain of them, else "".
func stringLitValue(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			if v, err := strconv.Unquote(e.Value); err == nil {
				return v
			}
		}
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			return stringLitValue(e.X) + stringLitValue(e.Y)
		}
	}
	return ""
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
// call inside fn whose argument text mentions "pg_advisory_lock" — either
// directly as a string literal, or indirectly through a package-level string
// constant (resolved via consts) — failing loudly if it is missing or
// ambiguous.
func findOnlyAdvisoryLockLogPos(t *testing.T, fn *ast.FuncDecl, consts map[string]string) token.Pos {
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
			if containsStringLit(arg, "pg_advisory_lock") ||
				containsConstMentioning(arg, consts, "pg_advisory_lock") {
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

// containsConstMentioning reports whether expr is a plain identifier naming
// a package-level string constant (from consts) whose resolved value
// contains substr. It does not recurse into binary expressions — an
// identifier is either the whole argument or it is handled by
// containsStringLit's literal/concatenation case above.
func containsConstMentioning(expr ast.Expr, consts map[string]string, substr string) bool {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	val, ok := consts[ident.Name]
	if !ok {
		return false
	}
	return strings.Contains(val, substr)
}

// parsePackageFiles parses every non-test .go file in dir and returns them by
// path. It replaces parser.ParseDir, which is deprecated and whose
// map[string]*ast.Package result drags in ast.Package — deprecated too, and
// a hard CI failure under staticcheck SA1019.
//
// Test files are skipped deliberately: this guard asserts about the package's
// production source, and a constant declared only in a _test.go file must not
// satisfy it.
func parsePackageFiles(t *testing.T, fset *token.FileSet, dir string) map[string]*ast.File {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read package directory %q: %v", dir, err)
	}
	files := map[string]*ast.File{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		path := filepath.Join(dir, name)
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		files[path] = f
	}
	if len(files) == 0 {
		t.Fatalf("found no non-test .go files in %q — the discovery has drifted and this "+
			"guard would check nothing", dir)
	}
	return files
}
