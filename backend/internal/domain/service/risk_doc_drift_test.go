package service_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repoRoot walks up from this package to the directory holding CLAUDE.md.
func repoRoot(t *testing.T) string {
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
	t.Skip("CLAUDE.md not found above the working directory; skipping doc guard")
	return ""
}

// The risk rule was restated in six documents and every one of them drifted —
// one taught the fixed 200-day FROZEN bug as intended behaviour, and PRD.md
// carried an "Authoritative" implementation whose first line reported an
// ACTIVE subscription 200 days overdue as SAFE (F137).
//
// This guard does not try to verify prose. It fails on the specific claims
// that were wrong, so they cannot be reintroduced by a copy-paste from an old
// revision. Files that are dated RECORDS of the drift are exempt: correcting
// history would destroy the evidence of why these claims are listed here.
func TestRiskRuleIsNotRestatedWrongly(t *testing.T) {
	root := repoRoot(t)

	// Substrings that were each false when removed, with why they were wrong.
	banned := map[string]string{
		"The two implementations follow identical logic": "there is one classifier; RiskEngine.ClassifyRisk delegates to the entity method",
		"always returns ONE_CYCLE_MISSED":                "FROZEN takes the WORSE of ONE_CYCLE_MISSED and timing (ADR-058) — a store frozen 200 days is CHURNED",
		"if sub.Status == ACTIVE {":                      "this was PRD.md's 'Authoritative' body; it reports an ACTIVE subscription 200 days overdue as SAFE",
	}

	// Dated records of the findings themselves, and the correction notes that
	// cite the old wording in order to retract it.
	exempt := map[string]bool{
		"docs/DERIVATION_FINDINGS.md": true,
		"verification.md":             true,
		"prompts.md":                  true,
		"IMPLEMENTATION_LOG.md":       true,
		"PRD.md":                      true, // carries the retraction, quoting the old line
		"future.md":                   true,
	}

	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			if info != nil && info.IsDir() {
				switch info.Name() {
				case ".git", "node_modules", "build", ".dart_tool", "vendor":
					return filepath.SkipDir
				}
			}
			return nil
		}
		ext := filepath.Ext(path)
		if ext != ".md" && ext != ".mdx" && ext != ".puml" {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		if exempt[rel] {
			return nil
		}
		body, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		text := string(body)
		for claim, why := range banned {
			if strings.Contains(text, claim) {
				t.Errorf("%s restates the risk rule wrongly:\n  found: %q\n  why it is wrong: %s\n  the normative rule is CLAUDE.md §13 — cite it, do not copy it",
					rel, claim, why)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
}

// CLAUDE.md §13 is the one place the rule is stated. If it stops describing
// the behaviour the code implements, everything that cites it is wrong too.
func TestClaudeMdStatesTheRule(t *testing.T) {
	root := repoRoot(t)
	body, err := os.ReadFile(filepath.Join(root, "CLAUDE.md"))
	if err != nil {
		t.Fatalf("read CLAUDE.md: %v", err)
	}
	text := string(body)

	for _, required := range []string{
		"RiskFromStatusAndTiming", // the classifier's real name
		"UNINSTALLED",             // terminal, and was missing for a long time
		"AtLeast(timing)",         // FROZEN is the worse of the two
		"UNKNOWN",                 // an unmodelled status is not ACTIVE (F131)
	} {
		if !strings.Contains(text, required) {
			t.Errorf("CLAUDE.md §13 no longer mentions %q — it is the normative statement of the risk rule and six documents cite it", required)
		}
	}
}
