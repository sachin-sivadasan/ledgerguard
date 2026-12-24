package persistence

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every audit table must have a pruner, and every pruner must be registered.
//
// `audit_log` had neither. `org_audit_log` and `api_audit_log` were both wired
// into the retention scheduler and the platform log was not, so it grew without
// bound no matter what AUDIT_RETENTION_DAYS was set to — and that is the table
// holding the record of cross-tenant data deletions (ADR-064).
//
// A discovering guard: it finds the audit tables from the migrations rather
// than listing them, so a fourth one added later fails here instead of quietly
// never being pruned. That is the F73 lesson — guards written per known case
// cannot catch the case nobody named.
//
// It reads main.go as a PARSED AST, not as text. The first version matched the
// string `Name: "audit_log"` and so passed when review commented the whole
// registration out and left a TODO in its place — the one shape that looks
// exactly like the bug. It also passed when `Prune` was rewired to a no-op
// closure. Comments are not AST nodes, and a FuncLit is not a method value, so
// neither survives here.
func TestEveryAuditTableHasARegisteredPruner(t *testing.T) {
	root := repoRootFromPersistence(t)
	tables := auditTablesFromMigrations(t, root)

	registered := registeredAuditPruners(t, root)
	for table := range tables {
		prune, ok := registered[table]
		if !ok {
			t.Errorf("%s has no registered audit pruner in main.go.\n"+
				"It will grow without bound whatever AUDIT_RETENTION_DAYS is set to. "+
				"Register it as a NamedAuditPruner, or if it is deliberately kept "+
				"forever, say so where the next reader will look.", table)
			continue
		}
		// A registration whose Prune does not reach a repository's
		// DeleteOlderThan is a name with nothing behind it.
		if !strings.HasSuffix(prune, ".DeleteOlderThan") {
			t.Errorf("%s is registered but its Prune is %q, not a repository's "+
				"DeleteOlderThan. The name is wired up and nothing is deleted.",
				table, prune)
		}
	}
}

// auditTablesFromMigrations returns every table with "audit" in its name that
// the migrations create.
func auditTablesFromMigrations(t *testing.T, root string) map[string]bool {
	t.Helper()
	dir := filepath.Join(root, "backend", "migrations")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	// \s+ rather than a literal space: a CREATE TABLE wrapped across lines is
	// legal SQL and would otherwise be silently undiscovered, which this guard
	// has no way to notice — it can only count what it found.
	createRe := regexp.MustCompile(`(?is)CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?(\w*audit\w*)\s*\(`)
	tables := map[string]bool{}
	for _, f := range entries {
		if !strings.HasSuffix(f.Name(), ".up.sql") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			continue
		}
		for _, m := range createRe.FindAllStringSubmatch(string(b), -1) {
			tables[strings.ToLower(m[1])] = true
		}
	}
	// A sanity floor, not a correctness check: it catches the pattern degrading
	// to nothing, not the pattern finding the wrong three.
	if len(tables) < 3 {
		t.Fatalf("found %d audit tables in the migrations (%v); expected at least 3, so "+
			"the discovery pattern has drifted and this guard would pass vacuously",
			len(tables), tables)
	}
	return tables
}

// registeredAuditPruners maps each table name in a NamedAuditPruner composite
// literal in main.go to the source text of its Prune expression.
func registeredAuditPruners(t *testing.T, root string) map[string]string {
	t.Helper()
	path := filepath.Join(root, "backend", "cmd", "server", "main.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parse main.go: %v", err)
	}

	found := map[string]string{}
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		sel, ok := lit.Type.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "NamedAuditPruner" {
			return true
		}
		var name, prune string
		for _, elt := range lit.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, ok := kv.Key.(*ast.Ident)
			if !ok {
				continue
			}
			switch key.Name {
			case "Name":
				if s, ok := kv.Value.(*ast.BasicLit); ok && s.Kind == token.STRING {
					name = strings.Trim(s.Value, `"`)
				}
			case "Prune":
				prune = exprString(kv.Value)
			}
		}
		if name != "" {
			found[strings.ToLower(name)] = prune
		}
		return true
	})
	if len(found) == 0 {
		t.Fatal("no NamedAuditPruner literals found in main.go — either every " +
			"pruner was removed, or this guard no longer knows how to find them")
	}
	return found
}

// exprString renders the shapes a Prune value legitimately takes (a method
// value such as `repo.DeleteOlderThan`). Anything else — a closure, a bare
// identifier — renders as a description that will not match, which is the
// point.
func exprString(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.SelectorExpr:
		return exprString(v.X) + "." + v.Sel.Name
	case *ast.Ident:
		return v.Name
	case *ast.FuncLit:
		return "<inline closure>"
	default:
		return "<unrecognized expression>"
	}
}

// DeleteOlderThan's doc comment claims it is the only thing that deletes from
// audit_log. That is a claim about the whole tree, so the whole tree is where
// it has to be checked — the retention guard above only checks registration.
//
// A second deleter would be the quiet way the audit trail stops being one.
func TestNothingElseDeletesFromTheAuditLog(t *testing.T) {
	root := repoRootFromPersistence(t)
	backend := filepath.Join(root, "backend")

	// The one legitimate deleter.
	const allowed = "audit_log_repository.go"
	deleteRe := regexp.MustCompile(`(?i)(DELETE\s+FROM|TRUNCATE(\s+TABLE)?)\s+audit_log\b`)

	var offenders []string
	err := filepath.WalkDir(backend, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		if filepath.Base(path) == allowed || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		if deleteRe.MatchString(string(b)) {
			rel, _ := filepath.Rel(root, path)
			offenders = append(offenders, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	if len(offenders) > 0 {
		t.Errorf("audit_log is deleted from outside the retention pruner: %v\n"+
			"DeleteOlderThan's doc comment says it is the only deleter. Either that "+
			"is no longer true and the comment must change, or this is the bug.",
			offenders)
	}
}

func repoRootFromPersistence(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	t.Skip("repo root not found")
	return ""
}
