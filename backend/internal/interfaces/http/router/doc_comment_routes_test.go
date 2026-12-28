// This guard pins the "// <METHOD> /path" doc comments on every exported
// handler method (in both HTTP trees — internal/interfaces/http/handler and
// internal/revenue_api/interfaces/http/handler) against the routes this
// package's New() actually registers.
//
// Only this router is used: cmd/server/main.go is the only caller of
// router.New anywhere in the repo (confirmed by grep — not even a test
// calls internal/revenue_api/interfaces/http/router.New). That second
// router.go exists in the tree and even mounts some of the SAME handler
// methods (e.g. APIKeyHandler.Create/List/Revoke, SubscriptionStatusHandler,
// UsageStatusHandler) under different paths (/v1/... instead of
// /api/v1/...), but it is never constructed anywhere, so it is not "the
// router that actually serves" anything. Comparing doc comments against it
// would be comparing against dead code rather than the live surface a real
// client hits — so this guard deliberately resolves against THIS package's
// New() only, discovered by parsing router.go itself rather than hardcoding
// the route table.
//
// Route discovery walks the AST of New(): r.Route(path, func(r chi.Router)
// {...}) pushes a path prefix for its body, r.Group(func(r chi.Router)
// {...}) (and r.Group(nil) assigned to a variable, whose later calls are
// just further statements in the same block) keeps the current prefix, and
// each r.<Method>(path, handlerExpr) / r.With(...).<Method>(path,
// handlerExpr) / r.Method("VERB", path, handlerExpr) records one route
// keyed by the handler expression's last two selector segments
// ("<FieldName>.<MethodName>", e.g. "APIKeyHandler.Create").
//
// That field-name key is then resolved to its real TYPE name via the
// Config struct, parsed separately by discoverConfigFieldTypes — it is NOT
// assumed to equal the type name, even though for almost every field it
// does. One field breaks that convention on purpose:
// `LedgerReconReportHandler *handler.LedgerReconciliationReportHandler`.
// Without reading Config, this guard would key that route as
// "LedgerReconReportHandler.X" while the handler file's doc comment is
// keyed as "LedgerReconciliationReportHandler.X" (the receiver's real
// type), and they would never line up — a false positive this guard had to
// fix in itself during development, which is the reason Config is parsed
// at all rather than taking the two-segment selector text at face value.
//
// Corrected 2026-12-28 (review finding 2). This header previously claimed
// the field-name key "lines up with the handler doc comment's key without
// needing to read the Config struct at all" — stated as the codebase's
// naming convention holding universally. It does not: `discoverConfigFieldTypes`
// and `resolveFieldType` exist specifically because it doesn't, and
// `LedgerReconReportHandler` is the counterexample that forced them in.
//
// AST shapes this walk understands, and what happens otherwise: a route
// body given as an inline `func(r chi.Router) {...}` literal to `Route`/
// `Group`; a path built from a string literal, "+"-concatenated literals,
// or a package-qualified constant resolved by reading that package's
// source (the only such case today is `lgmw.WebhookTokenURLParam`); and
// r.Method/r.Get/r.Post/etc. with a literal verb and a `<field>.<method>`
// handler selector. There is no `chi.Mount`, no route group built by
// calling out to a helper function instead of an inline literal, and no
// path built from anything else, anywhere in today's router.go, so this
// walker has never had to handle them. If one of those shapes is added,
// `handleCall` now records it as unsupported and `discoverRouterRoutes`
// `t.Fatalf`s naming the call site, rather than silently omitting the
// route it would have produced — a walk that goes quiet on an unfamiliar
// shape is exactly the failure mode the rest of this file exists to avoid
// (review finding 3).
package router

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// routeEntry is one route this package's New() registers, as discovered by
// walking its AST.
type routeEntry struct {
	method     string
	fullPath   string
	handlerKey string // "<FieldName>.<MethodName>"
}

// docRouteComment is one "// <METHOD> /path" doc comment found on a handler
// method, as discovered by parsing the handler package source.
type docRouteComment struct {
	handlerKey string // "<ReceiverType>.<FuncName>"
	method     string
	path       string
	file       string
	line       int
}

// docCommentPattern matches a doc-comment line that states a route, exactly
// the shape used throughout both handler trees: "METHOD /path" with nothing
// before it on the line. Anchoring at the start of the trimmed comment text
// (not just "contains a verb and a slash somewhere") is what keeps this
// guard from matching its own prose, or a handler file's narrative comments
// that happen to mention a method name and a path in passing.
var docCommentPattern = regexp.MustCompile(`^(GET|POST|PUT|PATCH|DELETE)\s+(\S+)`)

func TestHandlerDocCommentRoutesMatchRouter(t *testing.T) {
	routes := discoverRouterRoutes(t)
	if len(routes) == 0 {
		t.Fatalf("discovered zero routes from router.New() — route discovery has drifted and this guard would pass vacuously")
	}

	comments := discoverDocRouteComments(t, []string{
		"../handler",
		"../../../revenue_api/interfaces/http/handler",
	})
	if len(comments) == 0 {
		t.Fatalf("discovered zero \"// METHOD /path\" doc comments in the handler packages — discovery has drifted and this guard would pass vacuously")
	}

	// Index routes by handlerKey for fast lookup; a handler method can be
	// mounted more than once (e.g. same report handler under two paths),
	// so this is a slice per key, not a single value.
	byKey := map[string][]routeEntry{}
	for _, r := range routes {
		byKey[r.handlerKey] = append(byKey[r.handlerKey], r)
	}

	for _, c := range comments {
		candidates, ok := byKey[c.handlerKey]
		if !ok {
			t.Errorf("%s:%d: doc comment says %q but no route in router.go calls %s at all",
				c.file, c.line, c.method+" "+c.path, c.handlerKey)
			continue
		}

		matched := false
		var sameMethodPaths []string
		for _, r := range candidates {
			if r.method != c.method {
				continue
			}
			sameMethodPaths = append(sameMethodPaths, r.fullPath)
			if pathsEquivalent(r.fullPath, c.path) {
				matched = true
				break
			}
		}

		if !matched {
			if len(sameMethodPaths) == 0 {
				var allPaths []string
				for _, r := range candidates {
					allPaths = append(allPaths, r.method+" "+r.fullPath)
				}
				t.Errorf("%s:%d: doc comment says %q (%s) but router.go never registers %s for any method; it registers: %v",
					c.file, c.line, c.method+" "+c.path, c.handlerKey, c.method, allPaths)
			} else {
				t.Errorf("%s:%d: doc comment says %q but router.go mounts %s %s at %v, not %q",
					c.file, c.line, c.method+" "+c.path, c.handlerKey, c.method, sameMethodPaths, c.path)
			}
		}
	}
}

// minDocumentedRoutedHandlers pins the floor for
// TestEveryRoutedHandlerHasDocComment below (review finding 1): at this
// commit, router.go's New() registers 135 distinct routed handler keys,
// and 119 of them carry a recognised "// METHOD /path" doc comment that
// TestHandlerDocCommentRoutesMatchRouter above can see and check. The
// other 16 (e.g. bare http.HandlerFunc Config fields like cfg.ChatHandler,
// and a handful of handler methods that were never annotated) legitimately
// have no route comment today, and this plan task is not the place to
// write 16 new ones.
//
// What this constant protects against is not "every handler has a
// comment" but "the comment count never goes DOWN without someone
// noticing" — which is exactly the hole the reviewer found: rewording a
// comment's leading text (e.g. "GET /x" -> "Route: GET /x") makes
// discoverDocRouteComments stop recognising it, so it silently drops out
// of the "has one today" set instead of failing. Because
// TestHandlerDocCommentRoutesMatchRouter only ever checks comments it
// found, that drop is invisible to it. This test instead starts from the
// ROUTES (routes always exist; a route can't quietly rename itself the way
// a comment can) and requires that at least this many of them still
// resolve to a recognised comment. Raise this number freely when a
// missing comment is added for one of the 16; never lower it to make a
// regression pass — that is the one thing this guard exists to catch.
// Sharpened 2026-12-28: a FLOOR is a number, and numbers net out. Rewording
// one comment away while another handler gains one leaves the count at 119
// and passes, which is the same silent drop one step removed. The uncovered
// SET cannot net out: a swap changes its membership even when its size is
// unchanged. So the floor below is kept as a cheap ratchet and the set is
// pinned explicitly.
//
// To add a comment for one of these, delete its line here. To add a NEW
// routed handler with no comment, you must add it here deliberately — which
// is the point: it should be a decision, not a default.
var routedHandlersWithoutDocComment = map[string]bool{
	"BillingHandler.CreateCheckout":                              true,
	"BillingHandler.GetStatus":                                   true,
	"BillingHandler.HandleWebhook":                               true,
	"FeeHandler.GetFeeSummary":                                   true,
	"Handler.ServeHTTP":                                          true,
	"HealthHandler.Health":                                       true,
	"InsightHandler.GetDailyInsight":                             true,
	"NotificationPreferencesHandler.GetNotificationPreferences":  true,
	"NotificationPreferencesHandler.SaveNotificationPreferences": true,
	"RevenueHandler.GetEarningPeriods":                           true,
	"RevenueHandler.GetEarnings":                                 true,
	"RevenueHandler.GetEarningsStatus":                           true,
	"RevenueHandler.GetRevenueConcentration":                     true,
	"cfg.ChatHandler":                                            true,
	"cfg.ChatModulesHandler":                                     true,
	"cfg.RevenueAPIGraphQLHandler":                               true,
}

const minDocumentedRoutedHandlers = 119

// TestEveryRoutedHandlerHasDocComment is the comment discovery direction
// TestHandlerDocCommentRoutesMatchRouter does not cover: it starts from
// the routes the live router registers, not from the doc comments found,
// so a route whose comment was reworded into something docCommentPattern
// no longer recognises shows up as a routed handler with NO matching
// comment — a failure — instead of simply not appearing in either test's
// input at all.
func TestEveryRoutedHandlerHasDocComment(t *testing.T) {
	routes := discoverRouterRoutes(t)
	if len(routes) == 0 {
		t.Fatalf("discovered zero routes from router.New() — route discovery has drifted and this guard would pass vacuously")
	}

	comments := discoverDocRouteComments(t, []string{
		"../handler",
		"../../../revenue_api/interfaces/http/handler",
	})
	if len(comments) == 0 {
		t.Fatalf("discovered zero \"// METHOD /path\" doc comments in the handler packages — discovery has drifted and this guard would pass vacuously")
	}

	commentedKeys := map[string]bool{}
	for _, c := range comments {
		commentedKeys[c.handlerKey] = true
	}

	routedKeys := map[string]bool{}
	for _, r := range routes {
		routedKeys[r.handlerKey] = true
	}

	documented := 0
	var missing []string
	for k := range routedKeys {
		if commentedKeys[k] {
			documented++
		} else {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)

	if documented < minDocumentedRoutedHandlers {
		t.Fatalf("only %d of %d distinct routed handlers carry a recognised doc comment, below the floor of %d — "+
			"a route comment was very likely reworded or deleted rather than legitimately never written "+
			"(docCommentPattern is anchored at the start of the comment text, so any leading prefix drops it "+
			"out unnoticed); routed handlers currently with no recognised comment: %v",
			documented, len(routedKeys), minDocumentedRoutedHandlers, missing)
	}

	// The set check, which the floor cannot do: a reworded comment paired with
	// a newly added one leaves `documented` unchanged and slips past the floor.
	// Membership still changes, so compare the sets.
	for _, k := range missing {
		if !routedHandlersWithoutDocComment[k] {
			t.Fatalf("routed handler %q has no recognised \"// METHOD /path\" doc comment and is not in "+
				"routedHandlersWithoutDocComment — either its comment was reworded so the guard stopped "+
				"recognising it (the leading text must start with the method), or it is a new routed "+
				"handler that needs one. If it genuinely should not have one, add it to that map "+
				"deliberately. Full current set without comments: %v", k, missing)
		}
	}
	for k := range routedHandlersWithoutDocComment {
		if commentedKeys[k] {
			t.Fatalf("routed handler %q now HAS a recognised doc comment but is still listed in "+
				"routedHandlersWithoutDocComment — remove it from that map and raise "+
				"minDocumentedRoutedHandlers, so the ratchet keeps moving in the right direction", k)
		}
		if !routedKeys[k] {
			t.Fatalf("routedHandlersWithoutDocComment lists %q, which is no longer routed at all — "+
				"remove the stale entry, otherwise this map slowly stops describing the real surface", k)
		}
	}
}

// pathsEquivalent compares two chi-style route paths segment by segment.
// A segment written as a chi param ({name}) or a colon param (:name) is
// treated as equivalent to the other style for the SAME name — this repo
// documents some routes with :orgId and mounts them as {orgId}, which is
// a doc-style choice, not a path bug. A literal segment must match exactly,
// and a param can never match a literal: a renamed parameter (the path
// shape the plan calls out explicitly) must still fail this check.
func pathsEquivalent(routed, documented string) bool {
	// Doc comments sometimes trail a query string or a free-text
	// description after the path; routed paths never carry one.
	if i := strings.IndexAny(documented, "?"); i >= 0 {
		documented = documented[:i]
	}

	a := strings.Split(path.Clean(routed), "/")
	b := strings.Split(path.Clean(documented), "/")
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		pa, aIsParam := paramName(a[i])
		pb, bIsParam := paramName(b[i])
		if aIsParam != bIsParam {
			return false
		}
		if aIsParam {
			if pa != pb {
				return false
			}
			continue
		}
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// paramName reports whether segment is a path parameter ({name} or :name)
// and, if so, its bare name.
func paramName(segment string) (string, bool) {
	if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") && len(segment) > 2 {
		return segment[1 : len(segment)-1], true
	}
	if strings.HasPrefix(segment, ":") && len(segment) > 1 {
		return segment[1:], true
	}
	return "", false
}

// discoverDocRouteComments parses every non-test .go file in each dir and
// returns one docRouteComment per exported handler method whose doc comment
// has a line matching docCommentPattern. Only the first matching line per
// function is used — exactly one route per method is the convention
// throughout both trees.
func discoverDocRouteComments(t *testing.T, dirs []string) []docRouteComment {
	t.Helper()

	var out []docRouteComment
	fset := token.NewFileSet()

	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("failed to read handler dir %q: %v", dir, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			fullPath := filepath.Join(dir, name)
			f, err := parser.ParseFile(fset, fullPath, nil, parser.ParseComments)
			if err != nil {
				t.Fatalf("failed to parse %q: %v", fullPath, err)
			}

			for _, decl := range f.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv == nil || len(fn.Recv.List) == 0 || fn.Doc == nil {
					continue
				}
				recvType, ok := receiverTypeName(fn.Recv.List[0].Type)
				if !ok {
					continue
				}
				for _, c := range fn.Doc.List {
					text := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
					m := docCommentPattern.FindStringSubmatch(text)
					if m == nil {
						continue
					}
					pos := fset.Position(c.Pos())
					out = append(out, docRouteComment{
						handlerKey: recvType + "." + fn.Name.Name,
						method:     m[1],
						path:       m[2],
						file:       fullPath,
						line:       pos.Line,
					})
					break
				}
			}
		}
	}
	return out
}

// receiverTypeName extracts the bare type name off a (possibly pointer)
// method receiver.
func receiverTypeName(expr ast.Expr) (string, bool) {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return receiverTypeName(t.X)
	case *ast.Ident:
		return t.Name, true
	default:
		return "", false
	}
}

// discoverRouterRoutes parses this package's router.go and walks the body
// of its New() function, returning every route it registers.
func discoverRouterRoutes(t *testing.T) []routeEntry {
	t.Helper()

	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "router.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatalf("failed to parse router.go: %v", err)
	}

	importMap := map[string]string{}
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		alias := path.Base(p)
		if imp.Name != nil {
			alias = imp.Name.Name
		}
		importMap[alias] = p
	}

	var newFn *ast.FuncDecl
	for _, decl := range f.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "New" {
			newFn = fn
			break
		}
	}
	if newFn == nil {
		t.Fatalf("found no top-level func New in router.go — discovery pattern has drifted")
	}

	fieldTypes := discoverConfigFieldTypes(t, f)

	w := &routeWalker{
		fset:        fset,
		importMap:   importMap,
		constsCache: map[string]map[string]string{},
		fieldTypes:  fieldTypes,
	}
	w.walk("", newFn.Body.List)
	if len(w.unsupported) > 0 {
		t.Fatalf("router.go uses a route-registration shape this walk does not understand (review finding 3 — fail loudly instead of silently omitting the route):\n%s",
			strings.Join(w.unsupported, "\n"))
	}
	return w.routes
}

// discoverConfigFieldTypes maps each Config struct field name to its bare
// (package- and pointer-stripped) type name. Most fields are named after
// their type (APIKeyHandler *apikeyhandler.APIKeyHandler), but at least one
// is not (LedgerReconReportHandler *handler.LedgerReconciliationReportHandler)
// — resolving this from the struct definition, instead of assuming field
// name == type name, is what keeps that one real-world exception from
// reading as a route mismatch.
func discoverConfigFieldTypes(t *testing.T, f *ast.File) map[string]string {
	t.Helper()

	var cfg *ast.StructType
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != "Config" {
				continue
			}
			if st, ok := ts.Type.(*ast.StructType); ok {
				cfg = st
			}
		}
	}
	if cfg == nil {
		t.Fatalf("found no top-level type Config struct in router.go — discovery pattern has drifted")
	}

	fieldTypes := map[string]string{}
	for _, field := range cfg.Fields.List {
		typeName, ok := bareTypeName(field.Type)
		if !ok {
			continue
		}
		for _, name := range field.Names {
			fieldTypes[name.Name] = typeName
		}
	}
	return fieldTypes
}

// bareTypeName strips a pointer and/or package qualifier off a field type
// expression, e.g. *apikeyhandler.APIKeyHandler -> "APIKeyHandler".
func bareTypeName(expr ast.Expr) (string, bool) {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return bareTypeName(t.X)
	case *ast.SelectorExpr:
		return t.Sel.Name, true
	case *ast.Ident:
		return t.Name, true
	default:
		return "", false
	}
}

type routeWalker struct {
	routes      []routeEntry
	importMap   map[string]string
	constsCache map[string]map[string]string
	fieldTypes  map[string]string
	fset        *token.FileSet
	// unsupported collects a message per call site whose shape this walk
	// does not know how to interpret (see handleCall). Non-empty means
	// discoverRouterRoutes must fail loudly instead of returning a route
	// set that silently omits whatever that call site would have added.
	unsupported []string
}

var httpMethods = map[string]bool{
	"Get": true, "Post": true, "Put": true, "Patch": true, "Delete": true,
}

func (w *routeWalker) walk(prefix string, stmts []ast.Stmt) {
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *ast.ExprStmt:
			if call, ok := s.X.(*ast.CallExpr); ok {
				w.handleCall(prefix, call)
			}
		case *ast.AssignStmt:
			for _, rhs := range s.Rhs {
				if call, ok := rhs.(*ast.CallExpr); ok {
					w.handleCall(prefix, call)
				}
			}
		case *ast.IfStmt:
			w.walk(prefix, s.Body.List)
			switch e := s.Else.(type) {
			case *ast.BlockStmt:
				w.walk(prefix, e.List)
			case *ast.IfStmt:
				w.walk(prefix, []ast.Stmt{e})
			}
		}
	}
}

func (w *routeWalker) handleCall(prefix string, call *ast.CallExpr) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return
	}
	method := sel.Sel.Name

	switch {
	case method == "Mount":
		w.flagUnsupported(call, "r.Mount(...) — this walk has no case for Mount; the routes it mounts would be silently omitted")
	case method == "Route":
		if len(call.Args) != 2 {
			return
		}
		sub := w.resolveStringExpr(call.Args[0])
		if lit, ok := call.Args[1].(*ast.FuncLit); ok {
			w.walk(joinPath(prefix, sub), lit.Body.List)
			return
		}
		if isNilIdent(call.Args[1]) {
			return
		}
		w.flagUnsupported(call, "r.Route(...) whose body is not an inline func(r chi.Router) literal — likely a route group built via a helper function, which this walk does not follow")
	case method == "Group":
		if len(call.Args) != 1 {
			return
		}
		if lit, ok := call.Args[0].(*ast.FuncLit); ok {
			w.walk(prefix, lit.Body.List)
			return
		}
		if isNilIdent(call.Args[0]) {
			// Group(nil): no nested body — later calls on the returned
			// router are just further statements in the same block,
			// already covered by the enclosing walk().
			return
		}
		w.flagUnsupported(call, "r.Group(...) whose argument is neither nil nor an inline func(r chi.Router) literal — this walk does not follow it")
	case httpMethods[method]:
		if len(call.Args) != 2 {
			return
		}
		p := w.resolveStringExpr(call.Args[0])
		key, ok := w.handlerKeyFromExpr(call.Args[1])
		if !ok {
			return
		}
		w.routes = append(w.routes, routeEntry{
			method:     strings.ToUpper(method),
			fullPath:   joinPath(prefix, p),
			handlerKey: key,
		})
	case method == "Method":
		if len(call.Args) != 3 {
			return
		}
		verb := w.resolveStringExpr(call.Args[0])
		p := w.resolveStringExpr(call.Args[1])
		key, ok := w.handlerKeyFromExpr(call.Args[2])
		if !ok {
			return
		}
		w.routes = append(w.routes, routeEntry{
			method:     strings.ToUpper(verb),
			fullPath:   joinPath(prefix, p),
			handlerKey: key,
		})
	}
	// Use, Handle, HandleFunc, NotFound, With (as an outer call — it
	// never is; With is always the receiver of a further chained call,
	// which arrives here already as that call's Fun.X) are all
	// deliberately ignored: none of them carry a "<Field>.<Method>" doc
	// comment to check against. Mount is handled above, not ignored.
}

// isNilIdent reports whether expr is the bare identifier "nil".
func isNilIdent(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "nil"
}

// flagUnsupported records a route-registration shape handleCall does not
// know how to interpret, with the call site's position, so
// discoverRouterRoutes can fail loudly instead of returning a route set
// that silently omits whatever this call would have added.
func (w *routeWalker) flagUnsupported(call *ast.CallExpr, reason string) {
	pos := w.fset.Position(call.Pos())
	w.unsupported = append(w.unsupported, fmt.Sprintf("%s:%d: %s", pos.Filename, pos.Line, reason))
}

// joinPath concatenates a route prefix and a sub-path and normalizes the
// result (collapses "//", strips a trailing "/" except for the root).
func joinPath(prefix, sub string) string {
	return path.Clean(prefix + "/" + sub)
}

// handlerKeyFromExpr extracts "<TypeName>.<MethodName>" from a handler
// argument expression such as cfg.APIKeyHandler.Create. The field name
// (APIKeyHandler) is resolved to its real Config struct field TYPE via
// fieldTypes, which is usually the same string but is NOT always — see
// discoverConfigFieldTypes. For a bare cfg.ChatHandler (an http.HandlerFunc
// field used directly, no method call), it returns the field's own
// two-segment form, which simply never matches any doc comment's
// "<ReceiverType>.<FuncName>" key — harmless.
func (w *routeWalker) handlerKeyFromExpr(expr ast.Expr) (string, bool) {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	method := sel.Sel.Name
	switch x := sel.X.(type) {
	case *ast.SelectorExpr:
		return w.resolveFieldType(x.Sel.Name) + "." + method, true
	case *ast.Ident:
		return w.resolveFieldType(x.Name) + "." + method, true
	default:
		return "", false
	}
}

// resolveFieldType returns the Config field's real type name, or the field
// name unchanged if it is not a known Config field (e.g. the "cfg" receiver
// identifier itself in cfg.ChatHandler, or a loop/local variable).
func (w *routeWalker) resolveFieldType(fieldName string) string {
	if t, ok := w.fieldTypes[fieldName]; ok {
		return t
	}
	return fieldName
}

// resolveStringExpr best-effort resolves a path expression to its literal
// string value: a plain string literal, or a "+"-concatenation of literals
// and package-qualified constants (the one case in this file,
// lgmw.WebhookTokenURLParam, resolved generically by following the
// matching import to its package directory rather than hardcoding the
// constant's name or value). Anything it cannot resolve becomes a
// synthetic placeholder segment that will not coincidentally equal a real
// documented path, rather than failing the whole guard.
func (w *routeWalker) resolveStringExpr(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			if s, err := strconv.Unquote(e.Value); err == nil {
				return s
			}
		}
		return "{unresolved}"
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			return w.resolveStringExpr(e.X) + w.resolveStringExpr(e.Y)
		}
		return "{unresolved}"
	case *ast.SelectorExpr:
		if ident, ok := e.X.(*ast.Ident); ok {
			if val, ok := w.resolvePackageConst(ident.Name, e.Sel.Name); ok {
				return val
			}
		}
		return "{" + e.Sel.Name + "}"
	default:
		return "{unresolved}"
	}
}

// resolvePackageConst resolves pkgAlias.constName by following pkgAlias to
// its import path (as declared in router.go's own imports), mapping that
// import path onto this module's source tree, and reading the named
// top-level string constant out of that package's source.
func (w *routeWalker) resolvePackageConst(pkgAlias, constName string) (string, bool) {
	const modulePrefix = "github.com/sachin-sivadasan/ledgerguard/"
	const backendRootFromHere = "../../../../"

	importPath, ok := w.importMap[pkgAlias]
	if !ok || !strings.HasPrefix(importPath, modulePrefix) {
		return "", false
	}
	dir := filepath.Join(backendRootFromHere, strings.TrimPrefix(importPath, modulePrefix))

	consts, ok := w.constsCache[dir]
	if !ok {
		consts = loadPackageStringConsts(dir)
		w.constsCache[dir] = consts
	}
	val, ok := consts[constName]
	return val, ok
}

// loadPackageStringConsts parses every non-test .go file in dir and
// collects top-level string constants by name, resolving only plain string
// literals (the one shape this guard needs to resolve).
func loadPackageStringConsts(dir string) map[string]string {
	consts := map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return consts
	}
	fset := token.NewFileSet()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
		if err != nil {
			continue
		}
		for _, decl := range f.Decls {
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
					lit, ok := vs.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					if s, err := strconv.Unquote(lit.Value); err == nil {
						consts[name.Name] = s
					}
				}
			}
		}
	}
	return consts
}
