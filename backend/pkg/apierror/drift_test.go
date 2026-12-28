package apierror

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// This file is the two-way drift guard Task 2 Step 4 asks for: every code
// the Go backend can emit must be documented in docs/api/errors.mdx, and
// every documented code must have an emitter (or be listed in
// notYetEmitted with a reason). Both sides are *discovered* — by parsing
// the Go source with go/ast and by scanning the published docs — rather
// than hand-listed, because a hand-listed guard is blind to anything not
// on the list (the Task 1 lesson: a route-comment guard that only
// recognised comments it already expected went blind the moment one was
// reworded).

// ---------------------------------------------------------------------
// Side A: what docs/api/errors.mdx documents.
// ---------------------------------------------------------------------

// backendModuleRoot returns the backend/ directory (this file's
// grandparent), independent of the test's working directory.
func backendModuleRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("runtime.Caller failed; cannot locate backend module root")
	}
	// thisFile = <root>/backend/pkg/apierror/drift_test.go
	root := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", ".."))
	if _, err := os.Stat(filepath.Join(root, "backend", "go.mod")); err != nil {
		t.Fatalf("computed repo root %q does not contain backend/go.mod: %v", root, err)
	}
	return root
}

var docCodeLine = regexp.MustCompile(`"code"\s*:\s*"([A-Z][A-Z0-9_]*)"`)

// documentedCodes parses every `"code": "SOME_CODE"` occurrence out of
// docs/api/errors.mdx — the file Task 2's spec names as the authority —
// plus the error-response examples inlined in docs/api/openapi.yaml, so a
// code documented only in one of the two still counts. It does not trust
// this plan's or any prompt's summary of the vocabulary.
func documentedCodes(t *testing.T, repoRoot string) map[string]bool {
	t.Helper()
	paths := []string{
		filepath.Join(repoRoot, "docs", "api", "errors.mdx"),
		filepath.Join(repoRoot, "docs", "api", "openapi.yaml"),
	}
	codes := map[string]bool{}
	found := false
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("reading %s: %v", p, err)
		}
		for _, m := range docCodeLine.FindAllStringSubmatch(string(data), -1) {
			if m[1] == "ERROR_CODE" {
				// The literal placeholder used in errors.mdx:13,27's generic
				// "## Error Format" example ({"code": "ERROR_CODE", ...}),
				// not a real documented code — no actual code is ever named
				// that, and every real one also gets its own "### CODE"
				// section, which ERROR_CODE does not.
				continue
			}
			codes[m[1]] = true
			found = true
		}
	}
	if !found {
		t.Fatalf("discovered zero documented error codes in %v — the parser or the docs are broken, not the vocabulary", paths)
	}
	return codes
}

// ---------------------------------------------------------------------
// Side B: what the Go backend can actually emit.
// ---------------------------------------------------------------------

// nameToStatus maps the net/http status-constant identifiers this backend
// is known to use (found by grepping every http.Status* occurrence under
// backend/internal and backend/pkg) to their numeric status. It is used
// only to resolve identifiers found by parsing Go source; it is not itself
// the source of truth for which codes are documented or emitted — that
// comes from walking actual apierror call sites below.
var nameToStatus = map[string]int{
	"StatusOK":                  http.StatusOK,
	"StatusCreated":             http.StatusCreated,
	"StatusAccepted":            http.StatusAccepted,
	"StatusNoContent":           http.StatusNoContent,
	"StatusBadRequest":          http.StatusBadRequest,
	"StatusUnauthorized":        http.StatusUnauthorized,
	"StatusPaymentRequired":     http.StatusPaymentRequired,
	"StatusForbidden":           http.StatusForbidden,
	"StatusNotFound":            http.StatusNotFound,
	"StatusMethodNotAllowed":    http.StatusMethodNotAllowed,
	"StatusConflict":            http.StatusConflict,
	"StatusGone":                http.StatusGone,
	"StatusUnprocessableEntity": http.StatusUnprocessableEntity,
	"StatusTooManyRequests":     http.StatusTooManyRequests,
	"StatusInternalServerError": http.StatusInternalServerError,
	"StatusNotImplemented":      http.StatusNotImplemented,
	"StatusBadGateway":          http.StatusBadGateway,
	"StatusServiceUnavailable":  http.StatusServiceUnavailable,
}

type emission struct {
	code string
	loc  string // file:line, for failure messages
}

// goFiles returns every non-test .go file under root, skipping vendor.
func goFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, "_test.go") || !strings.HasSuffix(path, ".go") {
			return nil
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		t.Fatalf("walking %s: %v", root, err)
	}
	if len(files) == 0 {
		t.Fatalf("discovered zero .go files under %s — the walk is broken", root)
	}
	return files
}

// legacyShapeViolations scans every discovered Go file for a remaining
// use of http.StatusText( outside this package. That substring is exactly
// what the old writeError/writeJSONError/writeJSONErrorResponse/
// writeExportError/writeOnboardingError/writeFeeError helpers used to
// build the non-conforming "code": "Not Found" shape, and it is also
// exactly what Required Mutation 1 (reverting one call site to the old
// shape) reintroduces — so this check, not the vocabulary comparison
// below, is what is expected to name that mutation.
func legacyShapeViolations(files []string) []string {
	var violations []string
	for _, f := range files {
		if strings.Contains(filepath.ToSlash(f), "/pkg/apierror/") {
			continue // the one legitimate mention is in this package's own doc comment, and it is not a call.
		}
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for i, line := range strings.Split(string(data), "\n") {
			if strings.Contains(line, "http.StatusText(") {
				violations = append(violations, f+":"+strconv.Itoa(i+1))
			}
		}
	}
	return violations
}

// resolveStatusLiteral resolves expr to a set of candidate status ints
// using only information visible at parse time: a direct http.StatusXxx
// selector, an integer literal, a local variable resolved from
// assignments earlier in the same function body, or a struct field
// resolved from fieldVals (see structFieldValues below — this is what
// resolves e.g. `lookupErr.statusCode`, a field on a locally defined
// error type, back to the http.StatusXxx values its constructors use). It
// returns ok=false when it cannot resolve the expression at all, which
// callers must treat as a discovery gap, not a silent skip.
func resolveStatusLiteral(expr ast.Expr, localVals map[string][]int, fieldVals map[string][]int) ([]int, bool) {
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		if ident, ok := e.X.(*ast.Ident); ok && ident.Name == "http" {
			if v, ok := nameToStatus[e.Sel.Name]; ok {
				return []int{v}, true
			}
		}
		if vals, ok := fieldVals[e.Sel.Name]; ok && len(vals) > 0 {
			return vals, true
		}
	case *ast.BasicLit:
		if e.Kind == token.INT {
			if v, err := strconv.Atoi(e.Value); err == nil {
				return []int{v}, true
			}
		}
	case *ast.Ident:
		if vals, ok := localVals[e.Name]; ok && len(vals) > 0 {
			return vals, true
		}
	}
	return nil, false
}

// structFieldOrder maps a locally defined struct type name to its field
// names in declaration order, so a positional composite literal (e.g.
// `appLookupError{http.StatusNotFound, "..."}`, as opposed to a keyed one)
// can be matched back to the field it sets.
func structFieldOrder(files map[string]*ast.File) map[string][]string {
	order := map[string][]string{}
	for _, f := range files {
		for _, decl := range f.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.TYPE {
				continue
			}
			for _, spec := range gen.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok {
					continue
				}
				var names []string
				for _, field := range st.Fields.List {
					for _, n := range field.Names {
						names = append(names, n.Name)
					}
				}
				order[ts.Name.Name] = names
			}
		}
	}
	return order
}

// compositeLitTypeName returns the struct type name a composite literal
// constructs, unwrapping the `&T{...}` address-of form this codebase uses
// for its locally defined error types.
func compositeLitTypeName(lit *ast.CompositeLit) (string, bool) {
	switch t := lit.Type.(type) {
	case *ast.Ident:
		return t.Name, true
	case *ast.StarExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			return id.Name, true
		}
	}
	return "", false
}

// structFieldValues scans every composite literal in files for struct
// types declared in this module (via fieldOrder) and collects, per field
// name, every status value a literal assigns to it — keyed or
// positional. Field names are assumed unique enough across this small
// codebase that resolving by name alone (without also matching the
// struct's declared type at the selector-expression use site, which would
// need a real type checker) is an acceptable, discovery-driven
// approximation: it only ever adds candidate emitted codes, so a wrong
// match makes the "every documented code has an emitter" direction too
// lax, never the "every emitted code is documented" direction — and Side
// A is the direction the required mutations exercise.
func structFieldValues(files map[string]*ast.File, fieldOrder map[string][]string) map[string][]int {
	vals := map[string][]int{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			typeName, ok := compositeLitTypeName(lit)
			if !ok {
				return true
			}
			order, ok := fieldOrder[typeName]
			if !ok {
				return true
			}
			for i, elt := range lit.Elts {
				var fieldName string
				var valueExpr ast.Expr
				if kv, ok := elt.(*ast.KeyValueExpr); ok {
					if ident, ok := kv.Key.(*ast.Ident); ok {
						fieldName = ident.Name
						valueExpr = kv.Value
					}
				} else if i < len(order) {
					fieldName = order[i]
					valueExpr = elt
				}
				if fieldName == "" || valueExpr == nil {
					continue
				}
				if resolved, ok := resolveStatusLiteral(valueExpr, nil, nil); ok {
					vals[fieldName] = append(vals[fieldName], resolved...)
				}
			}
			return true
		})
	}
	return vals
}

// collectLocalAssignments walks fn's body and records, for every simple
// identifier assigned (via := or =) a resolvable status expression, every
// value it is ever assigned within the function. This deliberately
// over-collects across branches (e.g. org_handler.go's `status :=
// http.StatusInternalServerError` followed by a switch that reassigns it)
// so every reachable status is discovered, not just the first.
func collectLocalAssignments(fn *ast.FuncDecl, fieldVals map[string][]int) map[string][]int {
	vals := map[string][]int{}
	if fn.Body == nil {
		return vals
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for i, lhs := range assign.Lhs {
			ident, ok := lhs.(*ast.Ident)
			if !ok || i >= len(assign.Rhs) {
				continue
			}
			if resolved, ok := resolveStatusLiteral(assign.Rhs[i], nil, fieldVals); ok {
				vals[ident.Name] = append(vals[ident.Name], resolved...)
			}
		}
		return true
	})
	return vals
}

// callSiteArgsByFuncName finds every call, anywhere in files, to a
// function named funcName (bare identifier — i.e. an unexported,
// same-package call, which is how every wrapper in this codebase calls
// its own error writer), and returns the expression passed at
// paramIndex for each call. This is the one-hop "who calls this wrapper,
// and with what status" lookup used to resolve a status that is itself a
// function parameter (e.g. internal/revenue_api/interfaces/graphql's
// writeGraphQLError) rather than a local variable.
func callSiteArgsByFuncName(fset *token.FileSet, files map[string]*ast.File, funcName string, paramIndex int) []ast.Expr {
	var args []ast.Expr
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			ident, ok := call.Fun.(*ast.Ident)
			if !ok || ident.Name != funcName {
				return true
			}
			if paramIndex < len(call.Args) {
				args = append(args, call.Args[paramIndex])
			}
			return true
		})
	}
	return args
}

// discoverEmittedCodes parses every file, looking for calls into this
// package's Write / WriteStatus / CodeForStatus functions (the only
// sanctioned way to emit the error envelope after Task 2's refactor), and
// resolves each call's code. It returns the emitted codes and the call
// sites it could not resolve at all — an unresolved call site is a
// discovery gap and callers must fail loudly on it, exactly so that
// Required Mutation 4 (make an emission unrecognisable, e.g. by wrapping
// it in a differently-named helper this function has never heard of)
// causes a visible failure instead of a quieter, wrong pass.
func discoverEmittedCodes(t *testing.T, files []string) (map[string][]emission, []string) {
	t.Helper()
	fset := token.NewFileSet()
	parsed := map[string]*ast.File{}
	for _, path := range files {
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parsing %s: %v", path, err)
		}
		parsed[path] = f
	}

	emitted := map[string][]emission{}
	var unresolved []string

	addEmission := func(code string, pos token.Position) {
		emitted[code] = append(emitted[code], emission{code: code, loc: pos.String()})
	}

	fieldVals := structFieldValues(parsed, structFieldOrder(parsed))

	for path, file := range parsed {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			localVals := collectLocalAssignments(fn, fieldVals)

			// Map this function's own parameter names to their index, so
			// a status arg that is itself a parameter (a wrapper function
			// forwarding its caller's status) can be resolved one hop up
			// through callSiteArgsByFuncName.
			paramIndex := map[string]int{}
			if fn.Recv == nil { // only plain functions are called by bare Ident elsewhere
				idx := 0
				for _, field := range fn.Type.Params.List {
					for _, name := range field.Names {
						paramIndex[name.Name] = idx
						idx++
					}
				}
			}

			resolveOneHop := func(expr ast.Expr) ([]int, bool) {
				if vals, ok := resolveStatusLiteral(expr, localVals, fieldVals); ok {
					return vals, true
				}
				ident, ok := expr.(*ast.Ident)
				if !ok {
					return nil, false
				}
				idx, isParam := paramIndex[ident.Name]
				if !isParam {
					return nil, false
				}
				callerArgs := callSiteArgsByFuncName(fset, parsed, fn.Name.Name, idx)
				if len(callerArgs) == 0 {
					return nil, false
				}
				var all []int
				for _, a := range callerArgs {
					if vals, ok := resolveStatusLiteral(a, nil, fieldVals); ok {
						all = append(all, vals...)
					} else {
						return nil, false // a caller passes something we can't resolve even one hop up: fail loud, don't half-report.
					}
				}
				return all, true
			}

			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				pkgIdent, ok := sel.X.(*ast.Ident)
				if !ok || pkgIdent.Name != "apierror" {
					return true
				}

				pos := fset.Position(call.Pos())
				switch sel.Sel.Name {
				case "Write":
					// apierror.Write(w, status, code, message) — explicit code always wins.
					if len(call.Args) < 3 {
						unresolved = append(unresolved, pos.String()+" (apierror.Write with too few args)")
						return true
					}
					lit, ok := call.Args[2].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						unresolved = append(unresolved, pos.String()+" (apierror.Write explicit code is not a string literal)")
						return true
					}
					code, err := strconv.Unquote(lit.Value)
					if err != nil {
						unresolved = append(unresolved, pos.String()+" (apierror.Write explicit code failed to unquote)")
						return true
					}
					addEmission(code, pos)
				case "WriteStatus", "CodeForStatus":
					// WriteStatus(w, status, message) takes status at index 1;
					// CodeForStatus(status) (used by the GraphQL handler, which
					// builds a differently-shaped envelope by hand) takes it at
					// index 0.
					statusArgIndex := 1
					if sel.Sel.Name == "CodeForStatus" {
						statusArgIndex = 0
					}
					if len(call.Args) <= statusArgIndex {
						unresolved = append(unresolved, pos.String()+" ("+sel.Sel.Name+" with too few args)")
						return true
					}
					statuses, ok := resolveOneHop(call.Args[statusArgIndex])
					if !ok {
						unresolved = append(unresolved, pos.String()+" ("+sel.Sel.Name+" status argument not resolvable)")
						return true
					}
					for _, status := range statuses {
						if code, ok := CodeForStatus(status); ok {
							addEmission(code, pos)
						}
						// A status with no table entry falls back to
						// INTERNAL_ERROR at runtime (see WriteStatus) —
						// that fallback is already covered by every other
						// INTERNAL_ERROR emitter, so it does not need its
						// own discovered emission here.
					}
				}
				return true
			})
		}
		_ = path
	}

	return emitted, unresolved
}

// notYetEmitted lists documented codes this backend intentionally does
// not emit anywhere yet, with the reason, per Task 2 Step 4's escape
// hatch ("or is explicitly listed as not-yet-emitted with a reason").
// Keep this empty unless you have an actual reason to write here — an
// empty map is what "every documented code has an emitter" should mean.
var notYetEmitted = map[string]string{}

func TestDriftGuard_EveryEmittedCodeIsDocumented(t *testing.T) {
	root := backendModuleRoot(t)
	documented := documentedCodes(t, root)
	files := goFiles(t, filepath.Join(root, "backend"))

	if violations := legacyShapeViolations(files); len(violations) > 0 {
		t.Fatalf("found the old http.StatusText(status) error shape still in use (bypasses apierror entirely) at:\n%s",
			strings.Join(violations, "\n"))
	}

	emitted, unresolved := discoverEmittedCodes(t, files)
	if len(unresolved) > 0 {
		t.Fatalf("found %d apierror call site(s) whose status/code this guard could not resolve — "+
			"extend discoverEmittedCodes rather than ignoring them, or the guard is blind to them:\n%s",
			len(unresolved), strings.Join(unresolved, "\n"))
	}
	if len(emitted) == 0 {
		t.Fatalf("discovered zero emitted error codes — discovery is broken, the refactor regressed, or both")
	}

	var undocumented []string
	for code, sites := range emitted {
		if documented[code] {
			continue
		}
		var locs []string
		for _, s := range sites {
			locs = append(locs, s.loc)
		}
		sort.Strings(locs)
		undocumented = append(undocumented, code+" emitted at "+strings.Join(locs, ", "))
	}
	if len(undocumented) > 0 {
		sort.Strings(undocumented)
		t.Fatalf("the Go backend emits %d error code(s) that docs/api/errors.mdx does not document:\n%s",
			len(undocumented), strings.Join(undocumented, "\n"))
	}
}

func TestDriftGuard_EveryDocumentedCodeHasAnEmitter(t *testing.T) {
	root := backendModuleRoot(t)
	documented := documentedCodes(t, root)
	files := goFiles(t, filepath.Join(root, "backend"))

	emitted, unresolved := discoverEmittedCodes(t, files)
	if len(unresolved) > 0 {
		t.Fatalf("found %d apierror call site(s) whose status/code this guard could not resolve — "+
			"extend discoverEmittedCodes rather than ignoring them, or the guard is blind to them:\n%s",
			len(unresolved), strings.Join(unresolved, "\n"))
	}
	if len(documented) == 0 {
		t.Fatalf("discovered zero documented error codes — discovery is broken, not the vocabulary")
	}

	var orphaned []string
	for code := range documented {
		if len(emitted[code]) > 0 {
			continue
		}
		if reason, ok := notYetEmitted[code]; ok {
			t.Logf("documented code %q has no emitter yet (recorded reason: %s)", code, reason)
			continue
		}
		orphaned = append(orphaned, code)
	}
	if len(orphaned) > 0 {
		sort.Strings(orphaned)
		t.Fatalf("docs/api/errors.mdx (or openapi.yaml) documents %d error code(s) the Go backend never emits, "+
			"and none of them is listed in notYetEmitted with a reason: %s",
			len(orphaned), strings.Join(orphaned, ", "))
	}
}
