package persistence

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

// The schema-version guard (schema_version.go) is pinned at the comparison
// level by TestSchemaBehindBinaryIsAnError / TestSchemaAheadOfBinaryIsAccepted,
// and the health-handler case is pinned by health_schema_test.go. Neither
// touches the boot path itself: cmd/server/main.go's run() is what turns a
// failed migrator.Up() or a *SchemaBehindError into the process refusing to
// serve. A reviewer could delete the two `return` statements there, replace
// them with zap.L().Warn(...), and every other test in this task would stay
// green — the headline behaviour, "refuse to serve", would be pinned by
// nothing.
//
// This guard reads cmd/server/main.go as a PARSED AST, not as text, for the
// reason audit_retention_coverage_test.go gives for doing the same thing to
// the same file: a `return` sitting inside a comment, or a commented-out
// `return` left beside a live Warn, is the exact shape that looks like the
// fix and reads as text-identical to one. Comments are not AST nodes, so
// neither survives a parse.
//
// It also does not hardcode the variable names `migrateErr`/`verifyErr`. It
// finds the two call sites structurally — the call to migrator.Up() and the
// call to (*Migrator).VerifyVersion — and discovers whatever variable each
// one's error was assigned to from the AssignStmt itself, then checks how
// THAT variable is handled. A rename of either variable does not retire this
// guard; only removing the call, or removing the nil-check on its error,
// does — and both of those are caught below as "found no call" / "found no
// guard" failures, not silent passes.
func TestMigrationFailureAbortsBootRatherThanWarning(t *testing.T) {
	root := repoRootFromPersistence(t)
	path := filepath.Join(root, "backend", "cmd", "server", "main.go")

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parse main.go: %v", err)
	}

	run := findFunc(file, "run")
	if run == nil {
		t.Fatal("found no top-level func run() in main.go — the discovery pattern " +
			"has drifted, or run() was renamed/removed")
	}

	cases := []struct {
		label  string // for error messages only
		method string // the method name that produces the error being checked
	}{
		{label: "migrator.Up()", method: "Up"},
		{label: "(*Migrator).VerifyVersion", method: "VerifyVersion"},
		{label: "persistence.NewMigrator", method: "NewMigrator"},
	}

	for _, c := range cases {
		varName := discoverErrVarForMethodCall(t, run, c.method)

		guards := findNilCheckIfs(run, varName)
		if len(guards) == 0 {
			t.Fatalf("found no `if %s != nil` guard on the error from %s inside run(); "+
				"either the error is silently discarded, or this guard's discovery has drifted",
				varName, c.label)
		}

		for _, ifStmt := range guards {
			hasReturn, onlyLogging := analyzeErrorHandling(ifStmt.Body)
			if !hasReturn {
				t.Errorf("the %s != nil branch for %s does not reach a return statement — "+
					"a failed %s must abort boot, not merely log and continue",
					varName, c.label, c.label)
			}
			if onlyLogging {
				t.Errorf("the %s != nil branch for %s is handled solely by a zap/logging "+
					"call, with no return — this is exactly the defect this task fixes",
					varName, c.label)
			}
		}
	}
}

// findFunc returns the top-level (non-method) function declaration named
// name, or nil.
func findFunc(file *ast.File, name string) *ast.FuncDecl {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != name {
			continue
		}
		return fn
	}
	return nil
}

// discoverErrVarForMethodCall finds the (only) call to <recv>.<method>(...)
// inside fn and returns the name of the variable its result was assigned to.
// It does not care what the receiver is named, only that the method name
// matches — so it discovers the real variable rather than trusting one
// pinned here by name, which a rename would silently defeat.
func discoverErrVarForMethodCall(t *testing.T, fn *ast.FuncDecl, method string) string {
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
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != method {
				continue
			}
			// lhsIdx is the Lhs slot holding this call's error result. When
			// len(Rhs) == len(Lhs), each Rhs lines up 1:1 with its Lhs (i
			// works directly). But a single call returning multiple values
			// (e.g. `x, err := f()`) is ONE Rhs entry feeding several Lhs
			// entries — by Go idiom the error is the LAST return value, i.e.
			// the last Lhs slot.
			lhsIdx := i
			if len(assign.Rhs) == 1 && len(assign.Lhs) > 1 {
				lhsIdx = len(assign.Lhs) - 1
			}
			if lhsIdx >= len(assign.Lhs) {
				continue
			}
			ident, ok := assign.Lhs[lhsIdx].(*ast.Ident)
			if !ok {
				continue
			}
			found = ident.Name
			count++
		}
		return true
	})

	if count == 0 {
		t.Fatalf("found no call to .%s(...) assigned to a variable inside run() — "+
			"the call may have been removed, which is itself the defect this guard "+
			"exists to catch", method)
	}
	if count > 1 {
		t.Fatalf("found %d calls to .%s(...) inside run(); this guard assumed exactly "+
			"one and needs updating rather than guessing which one matters", count, method)
	}
	return found
}

// findNilCheckIfs returns every `if <varName> != nil { ... }` (in either
// operand order) inside fn.
func findNilCheckIfs(fn *ast.FuncDecl, varName string) []*ast.IfStmt {
	var out []*ast.IfStmt
	ast.Inspect(fn, func(n ast.Node) bool {
		ifStmt, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		bin, ok := ifStmt.Cond.(*ast.BinaryExpr)
		if !ok || bin.Op != token.NEQ {
			return true
		}
		isVar := func(e ast.Expr) bool {
			id, ok := e.(*ast.Ident)
			return ok && id.Name == varName
		}
		isNil := func(e ast.Expr) bool {
			id, ok := e.(*ast.Ident)
			return ok && id.Name == "nil"
		}
		if (isVar(bin.X) && isNil(bin.Y)) || (isVar(bin.Y) && isNil(bin.X)) {
			out = append(out, ifStmt)
		}
		return true
	})
	return out
}

// analyzeErrorHandling inspects an if-statement's body and reports whether it
// reaches a return statement anywhere within it (not descending into nested
// function literals, which would be a different control flow entirely), and
// whether every top-level statement in it is a bare logging call — the exact
// "Warn-and-continue" shape this guard exists to reject.
func analyzeErrorHandling(block *ast.BlockStmt) (hasReturn, onlyLogging bool) {
	ast.Inspect(block, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.ReturnStmt:
			hasReturn = true
			return true
		case *ast.FuncLit:
			return false
		}
		return true
	})

	onlyLogging = len(block.List) > 0
	for _, stmt := range block.List {
		if !isLoggingExprStmt(stmt) {
			onlyLogging = false
			break
		}
	}
	return hasReturn, onlyLogging
}

// isLoggingExprStmt reports whether stmt is a bare expression statement
// calling into zap or this project's logging package (e.g.
// zap.L().Warn(...) or logging.FromContext(ctx).Error(...)).
func isLoggingExprStmt(stmt ast.Stmt) bool {
	exprStmt, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := exprStmt.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	found := false
	ast.Inspect(call.Fun, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && (id.Name == "zap" || id.Name == "logging") {
			found = true
		}
		return true
	})
	return found
}

// TestSchemaGuardBypassesAreLoggedAtError pins NON-BLOCKING finding 2 from the
// whole-branch review: the schema guard (migrator.Up + VerifyVersion) never
// runs at all when either (a) the database connection failed, or (b)
// MigrationsPath is configured empty. Both are legitimate, pre-existing
// operational paths (the server deliberately boots without a DB, and an
// unconfigured migrations path is a valid deployment choice) — this task
// does not change that boot behaviour. What it fixes is that NEITHER bypass
// used to leave any trace: an operator reading logs from a host that never
// verified its schema would see nothing unusual.
//
// The chosen policy is "log at Error, keep booting" rather than "refuse to
// boot" in either case, because refusing to boot without a DB connection (or
// without a migrations path) would reverse an already-deliberate decision
// made elsewhere in run() ("Server will start without database connection").
// This guard only pins that each bypass is now loud.
func TestSchemaGuardBypassesAreLoggedAtError(t *testing.T) {
	root := repoRootFromPersistence(t)
	path := filepath.Join(root, "backend", "cmd", "server", "main.go")

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parse main.go: %v", err)
	}

	run := findFunc(file, "run")
	if run == nil {
		t.Fatal("found no top-level func run() in main.go")
	}

	// Case 1: the `if err != nil { ... }` branch following the
	// persistence.NewPostgresDB(...) call (the "no DB connection" bypass).
	dbConnectIf := findIfFollowingCallAssign(run, "NewPostgresDB")
	if dbConnectIf == nil {
		t.Fatal("found no if-statement guarding the error from persistence.NewPostgresDB(...) " +
			"inside run() — discovery has drifted or the call was removed/restructured")
	}
	if !blockHasErrorLog(dbConnectIf.Body) {
		t.Error("the branch taken when the database connection fails does not log at Error " +
			"level — the schema guard silently never runs on this path and nothing says so")
	}

	// Case 2: the `if cfg.Database.MigrationsPath == "" { ... }` branch.
	emptyPathIf := findIfOnEmptyMigrationsPath(run)
	if emptyPathIf == nil {
		t.Fatal("found no `if ... MigrationsPath == \"\"` branch inside run() — discovery has " +
			"drifted or the check was removed/restructured")
	}
	if !blockHasErrorLog(emptyPathIf.Body) {
		t.Error("the branch taken when MigrationsPath is empty does not log at Error level — " +
			"the schema guard silently never runs on this path and nothing says so")
	}
}

// findIfFollowingCallAssign finds the AssignStmt whose RHS calls a function
// or method named method, then returns the very next statement in the same
// block if it is an *ast.IfStmt (the idiomatic `x, err := f(); if err != nil`
// pairing this codebase uses throughout run()).
func findIfFollowingCallAssign(fn *ast.FuncDecl, method string) *ast.IfStmt {
	var found *ast.IfStmt
	ast.Inspect(fn, func(n ast.Node) bool {
		block, ok := n.(*ast.BlockStmt)
		if !ok {
			return true
		}
		for i, stmt := range block.List {
			assign, ok := stmt.(*ast.AssignStmt)
			if !ok {
				continue
			}
			callsMethod := false
			for _, rhs := range assign.Rhs {
				call, ok := rhs.(*ast.CallExpr)
				if !ok {
					continue
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if ok && sel.Sel.Name == method {
					callsMethod = true
				}
			}
			if !callsMethod {
				continue
			}
			if i+1 < len(block.List) {
				if ifStmt, ok := block.List[i+1].(*ast.IfStmt); ok {
					found = ifStmt
				}
			}
		}
		return true
	})
	return found
}

// findIfOnEmptyMigrationsPath finds the `if <expr>.MigrationsPath == ""`
// statement inside fn, regardless of the receiver expression's exact shape.
func findIfOnEmptyMigrationsPath(fn *ast.FuncDecl) *ast.IfStmt {
	var found *ast.IfStmt
	ast.Inspect(fn, func(n ast.Node) bool {
		ifStmt, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		bin, ok := ifStmt.Cond.(*ast.BinaryExpr)
		if !ok || bin.Op != token.EQL {
			return true
		}
		sel, ok := bin.X.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "MigrationsPath" {
			return true
		}
		lit, ok := bin.Y.(*ast.BasicLit)
		if !ok || lit.Value != `""` {
			return true
		}
		found = ifStmt
		return true
	})
	return found
}

// blockHasErrorLog reports whether block contains an expression statement
// calling some chain ending in .Error(...) — e.g. zap.L().Error(...) or
// logging.FromContext(ctx).Error(...) — anywhere at its top level or nested
// if/else branches (not descending into func literals).
func blockHasErrorLog(block *ast.BlockStmt) bool {
	found := false
	ast.Inspect(block, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		// Only a top-level EXPRESSION STATEMENT counts as "the log call" —
		// not any nested CallExpr. zap.L().Warn("...", zap.Error(err)) also
		// contains a CallExpr whose Fun selector is named "Error" (the
		// zapcore.Field constructor zap.Error, an ARGUMENT, not a log call),
		// and a naive ast.Inspect over every CallExpr would wrongly treat a
		// plain Warn call carrying a wrapped error as if it were an Error-level
		// log line.
		exprStmt, ok := n.(*ast.ExprStmt)
		if !ok {
			return true
		}
		call, ok := exprStmt.X.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if ok && sel.Sel.Name == "Error" {
			found = true
		}
		return true
	})
	return found
}
