package persistence

import (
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
func TestEveryAuditTableHasARegisteredPruner(t *testing.T) {
	root := repoRootFromPersistence(t)

	// Discover: any table whose name ends in _log or is audit_log.
	migrations, err := os.ReadDir(filepath.Join(root, "backend", "migrations"))
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	createRe := regexp.MustCompile(`(?i)CREATE TABLE (?:IF NOT EXISTS )?(\w*audit\w*)\s*\(`)
	tables := map[string]bool{}
	for _, f := range migrations {
		if !strings.HasSuffix(f.Name(), ".up.sql") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, "backend", "migrations", f.Name()))
		if err != nil {
			continue
		}
		for _, m := range createRe.FindAllStringSubmatch(string(b), -1) {
			tables[strings.ToLower(m[1])] = true
		}
	}
	if len(tables) < 3 {
		t.Fatalf("found %d audit tables in the migrations (%v); expected at least 3, so "+
			"the discovery pattern has drifted and this guard would pass vacuously",
			len(tables), tables)
	}

	mainGo, err := os.ReadFile(filepath.Join(root, "backend", "cmd", "server", "main.go"))
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	wiring := string(mainGo)

	for table := range tables {
		if !strings.Contains(wiring, `Name: "`+table+`"`) {
			t.Errorf("%s has no registered audit pruner in main.go.\n"+
				"It will grow without bound whatever AUDIT_RETENTION_DAYS is set to. "+
				"Register it as a NamedAuditPruner, or if it is deliberately kept "+
				"forever, say so where the next reader will look.", table)
		}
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
