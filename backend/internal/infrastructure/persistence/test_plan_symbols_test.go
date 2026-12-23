package persistence

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TEST_PLAN.md named four OAuth functions that had not existed since commit
// 76dc996 — see §3.1, where the rows are struck through. Seven rows carried a
// ✓ for them. The rows outlived their code by one deletion commit and nobody
// swept the table (F114).
//
// Those four names are deliberately NOT written here. An earlier version of
// this comment listed them as the motivating example, and because the scan
// reads every .go file, it found them in ITSELF and concluded they existed —
// so the guard passed while TEST_PLAN still claimed those functions were real.
// (This comment named one of them until a mutation caught that too.) The
// first fix was to skip this file, which then broke differently: TEST_PLAN
// cites this test BY NAME, and the only definition of that name is in the
// file being skipped. A guard that excludes itself cannot vouch for itself.
// Naming nothing it forbids is the version that works.
//
// That class of drift IS mechanically detectable: a symbol the plan names in
// backticks either exists somewhere in the codebase or the plan is describing
// something that is gone. This guard is the sweep, run on every build.
//
// It deliberately does NOT try to verify that a ✓ means the behaviour is
// tested — that is a judgement no scan can make, which is why the file carries
// a sampled audit instead. It catches only the unambiguous case.
func TestPlanNamesNoDeletedSymbols(t *testing.T) {
	root := planRepoRoot(t)

	body, err := os.ReadFile(filepath.Join(root, "TEST_PLAN.md"))
	if err != nil {
		t.Fatalf("read TEST_PLAN.md: %v", err)
	}

	// Go-exported-looking identifiers in backticks. Qualified names
	// (`queue.ErrPartialFailure`) are reduced to the final segment.
	tokenRe := regexp.MustCompile("`([A-Za-z_][A-Za-z0-9_.]{2,})`")
	identRe := regexp.MustCompile(`^[A-Z][A-Za-z0-9]{3,}$`)

	// A row that declares it describes removed code is allowed to name it —
	// that is the honest record, not drift.
	strikethrough := regexp.MustCompile(`~~[^~]*~~`)

	seen := map[string]bool{}
	var missing []string

	for _, line := range strings.Split(string(body), "\n") {
		if strings.Contains(line, "DELETED CODE") || strikethrough.MatchString(line) {
			continue
		}
		for _, m := range tokenRe.FindAllStringSubmatch(line, -1) {
			tok := m[1]
			if i := strings.LastIndex(tok, "."); i >= 0 {
				tok = tok[i+1:]
			}
			if !identRe.MatchString(tok) || seen[tok] {
				continue
			}
			seen[tok] = true
			if !symbolExistsInRepo(root, tok) {
				missing = append(missing, tok)
			}
		}
	}

	if len(missing) > 0 {
		t.Errorf("TEST_PLAN.md names %d symbol(s) that exist nowhere in the codebase: %v\n"+
			"Either the code was deleted and the row was not swept (F114), or the row names something that never existed (RC-004's `AppRefund`).\n"+
			"If a row intentionally records removed code, strike it through or mark it DELETED CODE and this guard will skip it.",
			len(missing), missing)
	}
	if len(seen) == 0 {
		t.Fatal("matched no symbols at all; the guard would pass vacuously")
	}
	t.Logf("checked %d distinct symbols named in TEST_PLAN.md", len(seen))
}

// symbolExistsInRepo looks in the Go backend and both Flutter apps — the plan
// covers all three, and a Dart symbol is not a missing Go one.
func symbolExistsInRepo(root, symbol string) bool {
	dirs := []string{
		filepath.Join(root, "backend"),
		filepath.Join(root, "frontend-flutter", "lib"),
		filepath.Join(root, "frontend", "app", "lib"),
	}
	for _, dir := range dirs {
		if found, _ := grepTree(dir, symbol); found {
			return true
		}
	}
	return false
}

func grepTree(dir, symbol string) (bool, error) {
	found := false
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || found {
			return nil
		}
		if info.IsDir() {
			switch info.Name() {
			case ".git", "node_modules", "build", ".dart_tool", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(path) {
		case ".go", ".dart":
		default:
			return nil
		}
		b, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		if strings.Contains(string(b), symbol) {
			found = true
		}
		return nil
	})
	return found, err
}

func planRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(dir, "TEST_PLAN.md")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	t.Skip("TEST_PLAN.md not found above the working directory")
	return ""
}
