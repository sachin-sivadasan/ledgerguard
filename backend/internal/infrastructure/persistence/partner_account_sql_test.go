package persistence

import (
	"os"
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

// Same shape as FindByOrgID: partner_id has a plain index and NO unique
// constraint in any migration, so two accounts can carry the same Shopify
// Partner organisation id — and this was a single-row QueryRow over it (F84).
func TestFindByPartnerID_IsDeterministic(t *testing.T) {
	fn := funcBody(t, readRepoSource(t, "partner_account_repository.go"), "FindByPartnerID")

	if !strings.Contains(fn, "WHERE partner_id = $1") {
		t.Fatalf("FindByPartnerID no longer filters on partner_id:\n%s", fn)
	}
	if !regexp.MustCompile(`(?i)ORDER\s+BY`).MatchString(fn) {
		t.Error("FindByPartnerID has no ORDER BY: partner_id is not unique, so the account it resolves can change between identical calls")
	}
	if !regexp.MustCompile(`(?i)LIMIT\s+1`).MatchString(fn) {
		t.Error("FindByPartnerID has no LIMIT 1")
	}
}

// partner_id is deliberately NOT unique — see the comment on FindByPartnerID
// and future.md. If a migration ever adds the constraint, the ordering above
// becomes redundant and this test should be revisited rather than deleted.
func TestPartnerID_HasNoUniqueConstraint(t *testing.T) {
	b, err := os.ReadFile("../../../migrations/000002_create_partner_accounts_table.up.sql")
	if err != nil {
		t.Skipf("migration 000002 not found: %v", err)
	}
	src := strings.ToUpper(string(b))
	if strings.Contains(src, "UNIQUE") && strings.Contains(src, "PARTNER_ID") {
		idx := strings.Index(src, "PARTNER_ID")
		window := src[max0(idx-80):idx]
		if strings.Contains(window, "UNIQUE") {
			t.Error("partner_id gained a UNIQUE constraint; that answers a product question (can two users connect the same Partner org?) and FindByPartnerID's ordering is now redundant")
		}
	}
}

func max0(i int) int {
	if i < 0 {
		return 0
	}
	return i
}
