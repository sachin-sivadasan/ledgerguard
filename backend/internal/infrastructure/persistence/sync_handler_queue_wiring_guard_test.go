package persistence

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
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

// TestSyncHandlerQueueOwnsSyncArgumentReadsConfig: handler.QueueOwnsSync(...)
// — the argument that makes SyncHandler refuse legacy sync routes while the
// queue owns syncing (ADR-073) — must read cfg.Queue.OwnsSync. Reverting it
// to the deprecated cfg.Queue.Enabled alias, or to cfg.Queue.RunsWorkers,
// compiles and stays green: nothing downstream of NewSyncHandler's required
// argument checks which config field fed it, only that one was supplied.
func TestSyncHandlerQueueOwnsSyncArgumentReadsConfig(t *testing.T) {
	run := mainRunFunc(t)

	call := findCallByName(t, run, "NewSyncHandler")
	nested := findNestedCallByName(call, "QueueOwnsSync")
	if nested == nil {
		t.Fatalf("found handler.NewSyncHandler(...) inside run(), but no " +
			"QueueOwnsSync(...) argument — the call may have been restructured, " +
			"which is itself worth investigating")
	}

	paths := collectSelectorPaths(nested)
	if !containsPath(paths, "cfg.Queue.OwnsSync") {
		t.Fatalf("handler.QueueOwnsSync(...) does not read cfg.Queue.OwnsSync "+
			"(found %v); a ROLE=api process needs this gate keyed on OwnsSync "+
			"specifically, not RunsWorkers or the deprecated Enabled alias", paths)
	}
}

// TestWorkerPoolStartupGateReadsRunsWorkers: the if-statement that builds
// the queue's lock manager, progress tracker and worker pools must read
// cfg.Queue.RunsWorkers. Reverting it to cfg.Queue.OwnsSync (or the
// deprecated Enabled alias) compiles and leaves the suite green — a
// ROLE=api process (OwnsSync=true, RunsWorkers=false) would then start
// worker pools it was explicitly configured not to run.
func TestWorkerPoolStartupGateReadsRunsWorkers(t *testing.T) {
	run := mainRunFunc(t)

	// NewProgressTracker, not NewLockManager: since the scheduler lease
	// (multi-instance phase 2, task 4) there are TWO queue.NewLockManager
	// calls in run() — one for the scheduler leases, built early and gated
	// only on `redisClient != nil`, and this block's own. The progress
	// tracker is constructed once, in this block, and nowhere else, so it is
	// the unambiguous marker for the worker-pool gate.
	ifStmt := findIfStmtGuardingCall(t, run, "NewProgressTracker")
	paths := collectSelectorPaths(ifStmt.Cond)
	if !containsPath(paths, "cfg.Queue.RunsWorkers") {
		t.Fatalf("the if-statement guarding queue.NewProgressTracker(...) does not "+
			"read cfg.Queue.RunsWorkers (found %v); a ROLE=api process must not "+
			"start worker pools", paths)
	}
}

// TestSyncSchedulerGateReadsBothQueueFields: the if-statement guarding the
// legacy SyncScheduler's always-erroring Start() must read BOTH
// cfg.Queue.OwnsSync and cfg.Queue.RunsWorkers. SyncScheduler.Start is
// unconditionally fatal at boot (ADR-073 — SyncService has no lock
// manager), so this gate must evaluate false — call Start — only for the
// legacy no-queue config. Keying it on RunsWorkers alone calls Start() for
// OwnsSync=true/RunsWorkers=false (the ROLE=api case this task exists to
// unblock) and crashes boot, which compiles and passes every other test in
// the suite because nothing else exercises main.go's wiring.
func TestSyncSchedulerGateReadsBothQueueFields(t *testing.T) {
	run := mainRunFunc(t)

	ifStmt := findIfStmtGuardingCall(t, run, "NewSyncScheduler")
	paths := collectSelectorPaths(ifStmt.Cond)
	if !containsPath(paths, "cfg.Queue.OwnsSync") || !containsPath(paths, "cfg.Queue.RunsWorkers") {
		t.Fatalf("the if-statement guarding scheduler.NewSyncScheduler(...) does "+
			"not read both cfg.Queue.OwnsSync and cfg.Queue.RunsWorkers (found %v)",
			paths)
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

// calleeName returns the plain function/method name a CallExpr invokes —
// the *ast.Ident name for a bare call, or the Sel name for pkg.Func /
// recv.Method — or "" if the callee is some other shape (e.g. a call
// through a function value).
func calleeName(call *ast.CallExpr) string {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return fun.Name
	case *ast.SelectorExpr:
		return fun.Sel.Name
	default:
		return ""
	}
}

// findCallByName finds the (only) CallExpr inside fn whose callee is named
// name, by calleeName. It fails loudly — rather than returning nil — when
// the call is missing or ambiguous, so a rename or duplication cannot make
// this guard pass quietly on the wrong subject.
func findCallByName(t *testing.T, fn *ast.FuncDecl, name string) *ast.CallExpr {
	t.Helper()

	var found *ast.CallExpr
	var count int
	ast.Inspect(fn, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || calleeName(call) != name {
			return true
		}
		found = call
		count++
		return true
	})

	if count == 0 {
		t.Fatalf("found no call to %s(...) inside run() — the call may have been "+
			"removed, renamed, or restructured, which is itself worth investigating", name)
	}
	if count > 1 {
		t.Fatalf("found %d calls to %s(...) inside run(); this guard assumed "+
			"exactly one and needs updating rather than guessing which one matters",
			count, name)
	}
	return found
}

// findNestedCallByName returns the (only) CallExpr among call's arguments —
// searched recursively, so e.g. a wrapped or parenthesized argument is
// still found — whose callee is named name, or nil if there is none.
func findNestedCallByName(call *ast.CallExpr, name string) *ast.CallExpr {
	var found *ast.CallExpr
	for _, arg := range call.Args {
		ast.Inspect(arg, func(n ast.Node) bool {
			if found != nil {
				return false
			}
			nested, ok := n.(*ast.CallExpr)
			if ok && calleeName(nested) == name {
				found = nested
				return false
			}
			return true
		})
	}
	return found
}

// blockDirectlyContainsCall reports whether one of block's own top-level
// statements — an assignment or a bare expression statement — calls a
// function/method named name. It deliberately does NOT recurse into nested
// blocks (nested if/for/etc.), because an outer if-statement that merely
// wraps a narrower one containing the call would otherwise also count as
// "containing" it, which is exactly how an unrelated enclosing if (e.g. the
// "if subscriptionRepo != nil { ... }" wrapper around the whole sync-wiring
// section) silently matched findIfStmtGuardingCall's first draft here.
func blockDirectlyContainsCall(block *ast.BlockStmt, name string) bool {
	for _, stmt := range block.List {
		var exprs []ast.Expr
		switch s := stmt.(type) {
		case *ast.AssignStmt:
			exprs = s.Rhs
		case *ast.ExprStmt:
			exprs = []ast.Expr{s.X}
		default:
			continue
		}
		for _, e := range exprs {
			if call, ok := e.(*ast.CallExpr); ok && calleeName(call) == name {
				return true
			}
		}
	}
	return false
}

// findIfStmtGuardingCall finds the (only) *ast.IfStmt inside fn whose Body
// directly contains a call named innerName, and returns it. It fails
// loudly when no such if-statement exists, or when more than one does, so
// a restructuring that moves the call elsewhere cannot make the guard pass
// quietly on the wrong condition.
func findIfStmtGuardingCall(t *testing.T, fn *ast.FuncDecl, innerName string) *ast.IfStmt {
	t.Helper()

	var found *ast.IfStmt
	var count int
	ast.Inspect(fn, func(n ast.Node) bool {
		ifStmt, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		if blockDirectlyContainsCall(ifStmt.Body, innerName) {
			found = ifStmt
			count++
		}
		return true
	})

	if count == 0 {
		t.Fatalf("found no if-statement inside run() whose body calls %s(...) — "+
			"the guarded block may have been removed or restructured, which is "+
			"itself worth investigating", innerName)
	}
	if count > 1 {
		t.Fatalf("found %d if-statements inside run() whose body calls %s(...); "+
			"this guard assumed exactly one and needs updating rather than "+
			"guessing which one matters", count, innerName)
	}
	return found
}

// collectSelectorPaths walks n and returns every top-level dotted selector
// chain it finds (e.g. "cfg.Queue.OwnsSync"), without also emitting the
// partial chains nested inside it (e.g. "cfg.Queue"). It stops descending
// once it successfully builds a chain rooted at a plain identifier, so a
// chain whose base is something else (a call result, an index expression,
// ...) is left alone rather than reported as a false partial match.
func collectSelectorPaths(n ast.Node) []string {
	var build func(e ast.Expr) (string, bool)
	build = func(e ast.Expr) (string, bool) {
		switch x := e.(type) {
		case *ast.Ident:
			return x.Name, true
		case *ast.SelectorExpr:
			base, ok := build(x.X)
			if !ok {
				return "", false
			}
			return base + "." + x.Sel.Name, true
		default:
			return "", false
		}
	}

	var paths []string
	ast.Inspect(n, func(node ast.Node) bool {
		sel, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if path, ok := build(sel); ok {
			paths = append(paths, path)
			return false
		}
		return true
	})
	return paths
}

// containsPath reports whether target is present in paths.
func containsPath(paths []string, target string) bool {
	for _, p := range paths {
		if p == target {
			return true
		}
	}
	return false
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

// --- Construction reachability guards (multi-instance phase 2, task 5b) -----
//
// TestEverySubsystemIsGatedOnRole (below) checks the GATE: that a start call
// sits behind a role predicate. It says nothing about whether the thing being
// started was ever CONSTRUCTED on that role in the first place — and
// queueSyncHandler and dailyCatchupScheduler were both nil on a ROLE=api /
// ROLE=scheduler process respectively, with every existing gate test green,
// because they were built inside `if cfg.Queue.RunsWorkers && ... { ... }`
// (a deployment-wide flag, independent of role) rather than reachable
// whenever their dependencies exist. This is the gap task 5b closes: these
// tests evaluate the enclosing if-conditions symbolically against a role's
// actual config, so they fail on UNREACHABLE construction even though no
// start call is gated wrong.

// enclosingIfConditions returns the Cond of every *ast.IfStmt in fn whose
// Body lexically contains pos — i.e. every if-statement that must evaluate
// true for code at pos to run, found by range containment rather than parent
// pointers (go/ast has none). Conditions are returned outer-to-inner-ish
// (Inspect's pre-order), but callers AND them together so order doesn't
// matter.
//
// Blind spot: this only looks at *ast.IfStmt. It models the gating shape that
// exists today in run() — nested `if`s — and nothing else. A `switch`, a
// condition hoisted into a local bool and tested as `if ready { ... }`, or a
// constructor moved into a helper function is invisible to it: pos would
// simply not be lexically inside any IfStmt.Body, so this returns an empty
// slice, and (see evalCond's default case below) an empty condition set reads
// as "always reachable" rather than "unknown — go check." Anyone refactoring
// the gating in run() into one of those shapes must extend this function (and
// evalCond) to still see it, or this reachability guard goes quiet instead of
// failing loudly.
func enclosingIfConditions(fn *ast.FuncDecl, pos token.Pos) []ast.Expr {
	var conds []ast.Expr
	ast.Inspect(fn, func(n ast.Node) bool {
		ifStmt, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		if pos > ifStmt.Body.Pos() && pos < ifStmt.Body.End() {
			conds = append(conds, ifStmt.Cond)
		}
		return true
	})
	return conds
}

// evalCond symbolically evaluates cond against env, a map from a dotted
// selector path (e.g. "cfg.Queue.OwnsSync") or a bare predicate call
// (e.g. "role.RunsWorkers") to its boolean value for one named scenario.
// Anything not present in env — a nil-check like `redisClient != nil`, or a
// predicate this scenario does not care about — is assumed true: these tests
// are about the role/queue-flag gating specifically, not about whether every
// runtime dependency happens to be wired, which the nil-checks already cover
// elsewhere.
func evalCond(cond ast.Expr, env map[string]bool) bool {
	switch e := cond.(type) {
	case *ast.ParenExpr:
		return evalCond(e.X, env)
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			return !evalCond(e.X, env)
		}
		return true
	case *ast.BinaryExpr:
		switch e.Op {
		case token.LAND:
			return evalCond(e.X, env) && evalCond(e.Y, env)
		case token.LOR:
			return evalCond(e.X, env) || evalCond(e.Y, env)
		default:
			// A comparison such as `redisClient != nil`: not a role/queue-flag
			// predicate, assumed satisfied.
			return true
		}
	case *ast.CallExpr:
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok {
			if recv, ok := sel.X.(*ast.Ident); ok {
				if v, ok := env[recv.Name+"."+sel.Sel.Name]; ok {
					return v
				}
			}
		}
		return true
	case *ast.SelectorExpr:
		if path, ok := buildSelectorPath(e); ok {
			if v, ok := env[path]; ok {
				return v
			}
		}
		return true
	default:
		// Same blind spot as enclosingIfConditions, from the other side: an
		// expression shape this function does not recognise — e.g. a
		// *ast.SwitchStmt tag, or anything produced by a gating style this
		// evaluator was not written against — falls through to here and is
		// treated as "assume satisfied," i.e. reachable. That is the correct
		// default for the unmodelled nil-checks and unrelated predicates this
		// function is deliberately permissive about (see the comment above),
		// but it means an unmodelled GATING shape reads as reachable instead
		// of failing loudly. If the gating in run() is ever restructured into
		// a switch, a hoisted bool, or a helper function, this evaluator (and
		// enclosingIfConditions) must be extended to model it explicitly —
		// otherwise TestQueueDependentConstructionIsReachableByRole below
		// keeps passing while no longer checking anything.
		return true
	}
}

// buildSelectorPath renders a dotted selector chain rooted at a plain
// identifier (e.g. "cfg.Queue.OwnsSync"), mirroring collectSelectorPaths'
// inner closure.
func buildSelectorPath(e ast.Expr) (string, bool) {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name, true
	case *ast.SelectorExpr:
		base, ok := buildSelectorPath(x.X)
		if !ok {
			return "", false
		}
		return base + "." + x.Sel.Name, true
	default:
		return "", false
	}
}

// reachabilityCase is one role scenario: the cfg/role values that config and
// ROLE env vars produce for it, and the construction that must be reachable
// under it.
type reachabilityCase struct {
	name         string
	env          map[string]bool
	targetCallee string // the constructor call whose reachability is under test
}

// TestQueueDependentConstructionIsReachableByRole is the reachability guard
// task 5b exists to add. For each scenario it finds the constructor call
// structurally, collects every if-condition enclosing it, and evaluates them
// against that scenario's cfg/role values — not merely checking that SOME
// role predicate appears somewhere nearby, which is what let the original
// defect hide behind a fully-green TestEverySubsystemIsGatedOnRole.
func TestQueueDependentConstructionIsReachableByRole(t *testing.T) {
	run := mainRunFunc(t)
	roleVar := discoverVarAssignedFromCall(t, run, "parseRole")

	cases := []reachabilityCase{
		{
			// The api role: QUEUE_OWNS_SYNC=true, QUEUE_RUNS_WORKERS=false,
			// pinned by queue_flags_test.go. It must be able to SERVE
			// /enqueue and /jobs even though it never drains anything.
			name: "api role reaches queueSyncHandler",
			env: map[string]bool{
				"cfg.Queue.OwnsSync":        true,
				"cfg.Queue.RunsWorkers":     false,
				roleVar + ".RunsWorkers":    false,
				roleVar + ".RunsSchedulers": false,
			},
			targetCallee: "NewQueueSyncHandler",
		},
		{
			// The scheduler role must construct the daily catchup scheduler
			// so its nightly ticker (gated separately on RunsSchedulers) and
			// the admin-trigger consumer both have a non-nil handle.
			name: "scheduler role reaches dailyCatchupScheduler",
			env: map[string]bool{
				"cfg.Queue.OwnsSync":        true,
				"cfg.Queue.RunsWorkers":     false,
				roleVar + ".RunsWorkers":    false,
				roleVar + ".RunsSchedulers": true,
			},
			targetCallee: "NewDailyCatchupScheduler",
		},
		{
			// Negative control: the legitimate "all roles in one process"
			// deployment (QUEUE_ENABLED=true sets both flags; ROLE=all
			// answers true to every predicate) must still reach both.
			// A reachability test that always reports "unreachable" for any
			// scenario touching role.RunsWorkers()/RunsSchedulers() would
			// pass the two cases above for the wrong reason; this one would
			// catch that.
			name: "all role still reaches queueSyncHandler",
			env: map[string]bool{
				"cfg.Queue.OwnsSync":        true,
				"cfg.Queue.RunsWorkers":     true,
				roleVar + ".RunsWorkers":    true,
				roleVar + ".RunsSchedulers": true,
			},
			targetCallee: "NewQueueSyncHandler",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			call := findCallByName(t, run, tc.targetCallee)
			conds := enclosingIfConditions(run, call.Pos())
			for _, cond := range conds {
				if !evalCond(cond, tc.env) {
					t.Fatalf("%s(...) is unreachable under %q: enclosing condition `%s` "+
						"evaluates false against %v — construction, not just startup, "+
						"must follow the role gate", tc.targetCallee, tc.name, exprText(cond), tc.env)
				}
			}
		})
	}
}

// --- Role gating guards (multi-instance phase 2, task 3) ---------------------
//
// Splitting one process into api/worker/scheduler roles is entirely a wiring
// change in run(): every subsystem below is started by a call whose removal
// from, or re-parenting out of, its role gate COMPILES and leaves the rest of
// the suite green, because each subsystem is tested at its own constructor and
// nothing else reads main.go. Four such wiring sites shipped unpinned in phase
// 1 of this project.
//
// The failure mode these pin is not a crash. A ROLE=api instance that still
// starts the daily catchup scheduler runs N copies of a nightly job behind the
// load balancer; a ROLE=worker instance that skips recovery runs with stale
// locks. Both boot cleanly and pass every health check.

// roleGatedSubsystem is one started subsystem and the role predicate that must
// guard it. The variable names are literal on purpose — they are the subject
// of the assertion, and a rename should fail this test loudly (t.Fatalf below)
// rather than let it pass quietly having found nothing.
type roleGatedSubsystem struct {
	varName   string // the variable the subsystem is assigned to in run()
	startCall string // the method whose call actually starts it
	predicate string // the Role predicate that must appear in the guarding if
}

// TestEverySubsystemIsGatedOnRole asserts that each background subsystem's
// start call sits inside an if-statement reading a Role predicate — NOT inside
// the shared `cfg.Queue.RunsWorkers && redisClient != nil && ...` block that
// recovery, both worker pools and the catch-up scheduler all used to share.
// That single gate is the thing this task exists to take apart: it cannot
// distinguish a worker-role subsystem from a scheduler-role one, so keying any
// of these on it again silently restores the un-split process.
func TestEverySubsystemIsGatedOnRole(t *testing.T) {
	run := mainRunFunc(t)

	// Discover the role variable structurally, so renaming it does not retire
	// the guard.
	roleVar := discoverVarAssignedFromCall(t, run, "parseRole")

	subsystems := []roleGatedSubsystem{
		{"recoveryService", "StartPeriodicRecovery", "RunsWorkers"},
		{"regularWorkerPool", "Start", "RunsWorkers"},
		{"fullSyncWorkerPool", "Start", "RunsWorkers"},
		{"adminTriggerConsumer", "Start", "RunsSchedulers"},
	}

	for _, s := range subsystems {
		t.Run(s.varName, func(t *testing.T) {
			ifStmt := findIfStmtGuardingCallOnVar(t, run, s.varName, s.startCall)
			requireRoleGate(t, ifStmt.Cond, roleVar, s.predicate,
				fmt.Sprintf("%s.%s(...)", s.varName, s.startCall))
		})
	}

	// The four schedulers no longer start themselves: they are started
	// through startLeased(...), so the role gate is asserted on that call
	// instead. The lease is INSIDE the role gate, not a replacement for it —
	// re-parenting a startLeased call out of RunsSchedulers() would put the
	// nightly jobs back on every api instance, where they would then fight
	// over the lease instead of simply not running.
	for _, varName := range leasedSchedulerVars() {
		t.Run(varName, func(t *testing.T) {
			ifStmt := findIfStmtGuardingLeasedStart(t, run, varName)
			requireRoleGate(t, ifStmt.Cond, roleVar, "RunsSchedulers",
				fmt.Sprintf("startLeased(... %s ...)", varName))
		})
	}
}

// leasedSchedulerVars is the set of run() variables started through
// startLeased. Literal on purpose, like roleGatedSubsystem's names: a rename
// must fail loudly rather than let the guard find nothing.
func leasedSchedulerVars() []string {
	return []string{
		"notificationScheduler",
		"dailyCatchupScheduler",
		"fxRateScheduler",
		"auditRetentionScheduler",
	}
}

// TestNoSchedulerStartsOutsideItsLease is the guard for the mistake that
// actually matters here, which is NOT "is each start role-gated" — task 3
// already pins that — but "does each start go through the lease at all".
//
// Adding `notificationScheduler.Start(ctx)` back next to the startLeased call
// compiles, boots, passes every scheduler test, and is invisible on one
// instance: it only shows up as N copies of every daily summary once a second
// scheduler replica exists. So every call to a leased scheduler's own
// loop-starting Start(ctx) must sit INSIDE a startLeased(...) argument — which
// is where the no-Redis fallback closure legitimately lives — and nowhere
// else.
func TestNoSchedulerStartsOutsideItsLease(t *testing.T) {
	run := mainRunFunc(t)

	// The lexical extents of every startLeased(...) call in run().
	var leasedCalls [][2]token.Pos
	ast.Inspect(run, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "startLeased" {
			leasedCalls = append(leasedCalls, [2]token.Pos{call.Pos(), call.End()})
		}
		return true
	})
	if want := len(leasedSchedulerVars()); len(leasedCalls) != want {
		t.Fatalf("run() contains %d startLeased(...) calls, want %d (one per leased scheduler); "+
			"a scheduler started without a lease runs on every scheduler replica", len(leasedCalls), want)
	}

	within := func(pos token.Pos) bool {
		for _, extent := range leasedCalls {
			if pos > extent[0] && pos < extent[1] {
				return true
			}
		}
		return false
	}

	for _, varName := range leasedSchedulerVars() {
		var outside int
		ast.Inspect(run, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Start" {
				return true
			}
			recv, ok := sel.X.(*ast.Ident)
			if !ok || recv.Name != varName {
				return true
			}
			if !within(call.Pos()) {
				outside++
			}
			return true
		})
		if outside > 0 {
			t.Errorf("%s.Start(...) is called %d time(s) outside any startLeased(...) call; "+
				"its own ticker loop would then run on every scheduler replica, which is exactly "+
				"what the lease exists to prevent", varName, outside)
		}
	}
}

// findIfStmtGuardingLeasedStart finds the single if-statement whose body
// directly contains a startLeased(...) call mentioning varName.
func findIfStmtGuardingLeasedStart(t *testing.T, fn *ast.FuncDecl, varName string) *ast.IfStmt {
	t.Helper()

	var found *ast.IfStmt
	var count int
	ast.Inspect(fn, func(n ast.Node) bool {
		ifStmt, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		for _, stmt := range ifStmt.Body.List {
			expr, ok := stmt.(*ast.ExprStmt)
			if !ok {
				continue
			}
			call, ok := expr.X.(*ast.CallExpr)
			if !ok {
				continue
			}
			id, ok := call.Fun.(*ast.Ident)
			if !ok || id.Name != "startLeased" {
				continue
			}
			mentions := false
			for _, arg := range call.Args {
				ast.Inspect(arg, func(a ast.Node) bool {
					if ident, ok := a.(*ast.Ident); ok && ident.Name == varName {
						mentions = true
					}
					return true
				})
			}
			if mentions {
				found = ifStmt
				count++
			}
		}
		return true
	})

	if count == 0 {
		t.Fatalf("found no if-statement inside run() whose body directly calls "+
			"startLeased(...) for %s — the scheduler may have been renamed, removed, "+
			"or moved out of its role gate, every one of which is worth investigating", varName)
	}
	if count > 1 {
		t.Fatalf("found %d if-statements inside run() starting %s via startLeased(...); "+
			"this guard assumed exactly one and needs updating rather than guessing "+
			"which one matters", count, varName)
	}
	return found
}

// TestHealthOnlyRouterIsChosenByRole: a non-api role still needs an HTTP
// listener. deploy/cohost/docker-compose.cohost.yml probes
// `wget http://localhost:8080/health` and every service is
// `restart: unless-stopped`, so a listener-less role is permanently unhealthy
// and restarts forever. Collapsing this back to an unconditional
// router.New(routerCfg) compiles and passes every router test — and mounts the
// whole authenticated API on worker and scheduler instances.
func TestHealthOnlyRouterIsChosenByRole(t *testing.T) {
	run := mainRunFunc(t)
	roleVar := discoverVarAssignedFromCall(t, run, "parseRole")

	ifStmt := findIfStmtGuardingCall(t, run, "NewHealthOnly")
	requireRoleGate(t, ifStmt.Cond, roleVar, "ServesOnlyHealth", "router.NewHealthOnly(...)")
}

// requireRoleGate asserts that cond IS the role gate, not merely that it
// mentions one.
//
// The first version of this guard collected the dotted selector paths in cond
// and checked that "role.RunsSchedulers" was among them. That tests for the
// PRESENCE of the identifier and says nothing about polarity or structure, so
// every one of these passed it:
//
//	if !role.RunsSchedulers() { ... }          // inverted: runs on api, not scheduler
//	if role.RunsSchedulers() || true { ... }   // disabled, verbosely
//	if role.RunsSchedulers() || db != nil { }  // satisfiable without the role
//
// An inverted gate is the worst of the three and the easiest to write: the FX
// fetch-and-write loop then runs on every api instance and on no scheduler,
// and the process boots clean. The 13 mutations behind the first commit
// covered removal and re-keying and none covered inversion — which is the same
// family of mistake as a check that matched a list of trailer labels instead
// of the shape of a trailer.
//
// So: the condition must be a conjunction (&&) of which EXACTLY ONE conjunct is
// the bare call roleVar.Predicate(), with the predicate named nowhere else in
// it. An && with nil-checks is the legitimate shape and still passes; a ||
// anywhere is rejected outright, because a disjunct can satisfy the gate on its
// own.
func requireRoleGate(t *testing.T, cond ast.Expr, roleVar, predicate, subject string) {
	t.Helper()

	want := roleVar + "." + predicate

	// Any || makes the gate satisfiable without the predicate. There is no
	// legitimate use of one in a role gate, so this is a flat rejection rather
	// than an attempt to reason about which branch dominates.
	ast.Inspect(cond, func(n ast.Node) bool {
		if bin, ok := n.(*ast.BinaryExpr); ok && bin.Op == token.LOR {
			t.Fatalf("the gate on %s contains a || (%s); a disjunct can satisfy the "+
				"condition on its own, so the role no longer decides whether this "+
				"subsystem starts", subject, exprText(cond))
		}
		return true
	})

	// Exactly one conjunct must be the bare call. A !role.Predicate() conjunct
	// is an *ast.UnaryExpr and so is not one, which is how inversion is caught.
	var bare int
	for _, c := range flattenConjuncts(cond) {
		if isBarePredicateCall(c, roleVar, predicate) {
			bare++
		}
	}
	if bare != 1 {
		t.Fatalf("the gate on %s is not a bare %s() conjunct (found %d; condition is "+
			"`%s`). An inverted or wrapped gate compiles and starts this subsystem on "+
			"exactly the roles that must not run it", subject, want, bare, exprText(cond))
	}

	// ...and the predicate must appear nowhere else, so
	// `role.P() && !role.P()` cannot pass on the strength of its first half.
	var mentions int
	for _, p := range collectSelectorPaths(cond) {
		if p == want {
			mentions++
		}
	}
	if mentions != 1 {
		t.Fatalf("the gate on %s mentions %s %d times (condition is `%s`); this guard "+
			"assumed one and will not guess which mention decides", subject, want,
			mentions, exprText(cond))
	}
}

// flattenConjuncts splits e over && (descending through parentheses) and
// returns the operands. A condition with no && is a single conjunct.
func flattenConjuncts(e ast.Expr) []ast.Expr {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return flattenConjuncts(x.X)
	case *ast.BinaryExpr:
		if x.Op == token.LAND {
			return append(flattenConjuncts(x.X), flattenConjuncts(x.Y)...)
		}
	}
	return []ast.Expr{e}
}

// isBarePredicateCall reports whether e is exactly `roleVar.Predicate()` — a
// zero-argument call, not negated, not wrapped in anything but parentheses.
func isBarePredicateCall(e ast.Expr, roleVar, predicate string) bool {
	if paren, ok := e.(*ast.ParenExpr); ok {
		return isBarePredicateCall(paren.X, roleVar, predicate)
	}
	call, ok := e.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != predicate {
		return false
	}
	recv, ok := sel.X.(*ast.Ident)
	return ok && recv.Name == roleVar
}

// exprText renders an expression back to source for a failure message. A guard
// that reports "the condition is wrong" without showing the condition sends the
// reader back to the file to find out what it caught.
func exprText(e ast.Expr) string {
	var buf bytes.Buffer
	if err := printer.Fprint(&buf, token.NewFileSet(), e); err != nil {
		return "<unprintable>"
	}
	return buf.String()
}

// findIfStmtGuardingCallOnVar finds the (only) *ast.IfStmt inside fn whose
// Body DIRECTLY contains a call `<varName>.<method>(...)`, and returns it.
//
// It exists alongside findIfStmtGuardingCall because the method names that
// start these subsystems are not distinctive — six of them are literally
// Start — so the receiver is the only thing that identifies the subject. It
// fails loudly when the call is absent or duplicated: a guard that cannot find
// its subject must not report success.
func findIfStmtGuardingCallOnVar(t *testing.T, fn *ast.FuncDecl, varName, method string) *ast.IfStmt {
	t.Helper()

	var found *ast.IfStmt
	var count int
	ast.Inspect(fn, func(n ast.Node) bool {
		ifStmt, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		if blockDirectlyContainsCallOnVar(ifStmt.Body, varName, method) {
			found = ifStmt
			count++
		}
		return true
	})

	if count == 0 {
		t.Fatalf("found no if-statement inside run() whose body directly calls "+
			"%s.%s(...) — the subsystem may have been renamed, removed, or moved "+
			"out of its role gate, every one of which is worth investigating",
			varName, method)
	}
	if count > 1 {
		t.Fatalf("found %d if-statements inside run() whose body directly calls "+
			"%s.%s(...); this guard assumed exactly one and needs updating rather "+
			"than guessing which one matters", count, varName, method)
	}
	return found
}

// blockDirectlyContainsCallOnVar reports whether one of block's own top-level
// statements calls `<varName>.<method>(...)`. Like blockDirectlyContainsCall it
// deliberately does not recurse into nested blocks, so an outer if that merely
// wraps a narrower one does not count as guarding the call.
func blockDirectlyContainsCallOnVar(block *ast.BlockStmt, varName, method string) bool {
	for _, stmt := range block.List {
		var exprs []ast.Expr
		switch s := stmt.(type) {
		case *ast.AssignStmt:
			exprs = s.Rhs
		case *ast.ExprStmt:
			exprs = []ast.Expr{s.X}
		default:
			continue
		}
		for _, e := range exprs {
			call, ok := e.(*ast.CallExpr)
			if !ok {
				continue
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != method {
				continue
			}
			if recv, ok := sel.X.(*ast.Ident); ok && recv.Name == varName {
				return true
			}
		}
	}
	return false
}
