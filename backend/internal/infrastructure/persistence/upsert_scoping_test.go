package persistence

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every table in THIS package that carries both app_id and shopify_gid is
// per-app data. The scan is package-local by design and does not reach
// internal/revenue_api/.../usage_status_repository.go, which still has the same
// unscoped upsert on a table with no app_id column at all — tracked as F70 in
// docs/DERIVATION_FINDINGS.md, since fixing it needs a schema change. An ON CONFLICT on shopify_gid alone makes one app's upsert
// update ANOTHER app's row — silently, with no error — so a sync that reports
// success can move rows between tenants (ADR-048, migrations 45 and 48).
//
// This guards the shape rather than the database, because this package has no
// DB harness: the mistake is easy to reintroduce by copying a nearby query.
func TestUpsertsAreScopedByAppID(t *testing.T) {
	unscoped := regexp.MustCompile(`ON CONFLICT \(shopify_gid\)`)

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package dir: %v", err)
	}

	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(filepath.Clean(name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if unscoped.MatchString(line) {
				t.Errorf("%s:%d: ON CONFLICT (shopify_gid) is not app-scoped; use (app_id, shopify_gid)", name, i+1)
			}
		}
	}
}
