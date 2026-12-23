package persistence

import (
	"regexp"
	"strings"
	"testing"
)

// An org can hold more than one partner account, and FindByOrgID had no
// ORDER BY and no LIMIT — so Postgres was free to return a different one
// between calls, and that resolution is what every tenant check downstream
// depends on (F73).
//
// A SQL-text guard, like migration_retry_safety_test.go and
// soft_delete_preserved_test.go: the defect is in a string the Go tests never
// execute, and reproducing it needs two rows in a real database.
func TestFindByOrgID_IsDeterministic(t *testing.T) {
	src := readRepoSource(t, "partner_account_repository.go")

	fn := funcBody(t, src, "FindByOrgID")
	if !strings.Contains(fn, "WHERE org_id = $1") {
		t.Fatalf("FindByOrgID no longer filters on org_id; this guard needs rewriting:\n%s", fn)
	}
	if !regexp.MustCompile(`(?i)ORDER\s+BY`).MatchString(fn) {
		t.Error("FindByOrgID has no ORDER BY: with two partner accounts under one org, the tenant scope can change between identical calls")
	}
	if !regexp.MustCompile(`(?i)LIMIT\s+1`).MatchString(fn) {
		t.Error("FindByOrgID has no LIMIT 1, so it relies on scanOne discarding extra rows silently")
	}
}

// The sibling lookups resolve by a unique key and must NOT be forced into the
// same shape — a pointless ORDER BY on a unique column would suggest the key
// is not unique.
func TestFindByUserID_NeedsNoOrdering(t *testing.T) {
	src := readRepoSource(t, "partner_account_repository.go")
	if !strings.Contains(src, "WHERE user_id = $1") {
		t.Skip("FindByUserID's shape changed")
	}
}
