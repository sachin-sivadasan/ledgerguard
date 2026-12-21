package persistence

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every migration that ADDs a named constraint must also DROP IF EXISTS that
// same name first.
//
// ALTER TABLE ... ADD CONSTRAINT has no IF NOT EXISTS form. A migration
// interrupted after the ADD — a lost connection, an OOM kill, a deploy timeout —
// leaves golang-migrate's version row marked dirty, and the retry fails with
// "already exists". Recovering means editing schema_migrations by hand, which is
// §12 of docs/GCP_SETUP_LOG.md and has already happened on this project.
//
// Dropping the constraint the migration itself adds makes the file idempotent.
// Migrations 49 and 50 did this; 45 and 48 only appeared to, because each dropped
// a differently NAMED legacy constraint and added a new one — and 49's comment
// cited them as precedent for being retry-safe, a claim that was then copied
// verbatim into 50. Three files asserted it before anyone checked (F128).
//
// This guard is why there is no fourth copy.
func TestMigrationsThatAddConstraintsAreRetrySafe(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "migrations")

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read migrations dir: %v", err)
	}

	addRe := regexp.MustCompile(`(?i)ADD\s+CONSTRAINT\s+([a-z0-9_]+)`)
	checked := 0

	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".up.sql") {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		// Strip -- comments before scanning. Every one of these migrations EXPLAINS
		// the ADD CONSTRAINT hazard in prose, so a naive scan matches the sentence
		// "ADD CONSTRAINT has no IF NOT EXISTS form" and reports a constraint named
		// "has" in four files — which is how the first version of this guard failed.
		sql := stripSQLComments(string(body))

		for _, m := range addRe.FindAllStringSubmatch(sql, -1) {
			constraint := m[1]
			checked++
			// The DROP must name the same constraint and must appear before the ADD,
			// or the retry still fails.
			dropIdx := strings.Index(strings.ToUpper(sql),
				strings.ToUpper("DROP CONSTRAINT IF EXISTS "+constraint+";"))
			addIdx := strings.Index(strings.ToUpper(sql), strings.ToUpper(m[0]))
			if dropIdx < 0 {
				t.Errorf("%s adds constraint %q without dropping it first; an interrupted run leaves the version dirty and the retry fails with \"already exists\"",
					name, constraint)
				continue
			}
			if dropIdx > addIdx {
				t.Errorf("%s drops constraint %q AFTER adding it, so the retry still fails", name, constraint)
			}
		}
	}

	if checked == 0 {
		t.Fatal("found no ADD CONSTRAINT statements; the guard matched nothing and would pass vacuously")
	}
	t.Logf("checked %d ADD CONSTRAINT statements across the migration set", checked)
}

// stripSQLComments removes -- line comments, leaving the statements.
func stripSQLComments(sql string) string {
	var out []string
	for _, line := range strings.Split(sql, "\n") {
		if idx := strings.Index(line, "--"); idx >= 0 {
			line = line[:idx]
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
