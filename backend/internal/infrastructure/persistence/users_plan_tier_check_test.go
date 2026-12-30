package persistence

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F47: a STARTER purchase could never be recorded because users.plan_tier's
// CHECK constraint (migration 000001) only ever allowed FREE/PRO, even though
// valueobject.PlanTierStarter is a legal PlanTier value and MapToPlanTier
// returns it for a STARTER purchase. Migration 000063 widens the CHECK.
//
// No live DB is available to this test suite, so this discovers and reads
// the actual migration file on disk (the thing that will run against a real
// database) rather than asserting against a copy of the DDL pasted into the
// test — the guard is on the artifact that ships, not a restatement of it.
func TestUsersPlanTierCheckAllowsStarter(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "migrations")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read migrations dir: %v", err)
	}

	var found string
	for _, e := range entries {
		if strings.Contains(e.Name(), "allow_starter_user_plan_tier") && strings.HasSuffix(e.Name(), ".up.sql") {
			found = e.Name()
			break
		}
	}
	if found == "" {
		t.Fatal("no migration file found adding STARTER to users.plan_tier's CHECK constraint")
	}

	data, err := os.ReadFile(filepath.Join(dir, found))
	if err != nil {
		t.Fatalf("read %s: %v", found, err)
	}
	sql := string(data)

	if !strings.Contains(sql, "ALTER TABLE users") {
		t.Errorf("%s does not touch the users table", found)
	}
	if !strings.Contains(sql, "'STARTER'") {
		t.Errorf("%s does not add STARTER to the plan_tier CHECK — a STARTER purchase would still be rejected by the constraint; got:\n%s", found, sql)
	}
	if !strings.Contains(sql, "'FREE'") || !strings.Contains(sql, "'PRO'") {
		t.Errorf("%s dropped an existing allowed value (FREE/PRO) instead of only adding STARTER; got:\n%s", found, sql)
	}
}
