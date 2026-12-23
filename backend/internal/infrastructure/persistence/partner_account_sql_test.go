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

// Every single-row finder in this file, not a named list of them.
//
// F73 was fixed by ordering FindByOrgID and FindByPartnerID and writing one
// guard for each. FindByUserID — same shape, same file, four live callers —
// was left unordered and untested for a day, because the two guards were
// written from the finding's title rather than from the file. A guard per
// known case cannot catch the case nobody named.
//
// So this one DISCOVERS the finders. Any func on the repository returning a
// single *entity.PartnerAccount must either filter on a column the schema
// makes unique, or order and limit. Add a finder without doing so and this
// fails, with no edit here required.
func TestEverySingleRowFinderIsDeterministic(t *testing.T) {
	src := readRepoSource(t, "partner_account_repository.go")

	// Funcs returning exactly one account. A slice return is a list, not a
	// resolution, and carries no uniqueness expectation.
	decl := regexp.MustCompile(`func \(r \*PostgresPartnerAccountRepository\) (\w+)\([^)]*\) \(\*entity\.PartnerAccount, error\)`)
	names := decl.FindAllStringSubmatch(src, -1)
	if len(names) == 0 {
		t.Fatal("found no single-row finders at all; the pattern no longer matches this file and the guard would pass vacuously")
	}

	// id is the primary key — a lookup by it cannot be ambiguous.
	uniqueByConstruction := map[string]bool{"FindByID": true}

	// scanOne matches the signature but takes its query as a PARAMETER, so it
	// has no SELECT of its own and nothing to order. The first version of this
	// guard flagged it — correctly by signature, wrongly in substance — which
	// is why the predicate is "owns a SELECT" rather than "returns one row".

	checked := 0
	for _, m := range names {
		name := m[1]
		if uniqueByConstruction[name] {
			continue
		}
		fn := funcBody(t, src, name)
		if !strings.Contains(fn, "SELECT") {
			continue // a helper executing a caller's query, not a finder
		}
		checked++
		ordered := regexp.MustCompile(`(?i)ORDER\s+BY`).MatchString(fn)
		limited := regexp.MustCompile(`(?i)LIMIT\s+1`).MatchString(fn)
		if !ordered || !limited {
			t.Errorf("%s returns ONE partner account from a non-unique column without ORDER BY (%v) and LIMIT 1 (%v).\n"+
				"Postgres may return a different row between two identical calls, and every tenant check downstream "+
				"inherits whatever this resolves (F73). Order it oldest-first like its siblings, or add the column to "+
				"uniqueByConstruction here with the migration that makes it unique.", name, ordered, limited)
		}
	}
	if checked < 3 {
		t.Fatalf("only %d finders checked; this file had three when the guard was written, so the pattern has drifted", checked)
	}
	t.Logf("checked %d single-row finders", checked)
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
