package persistence

import (
	"os"
	"strings"
	"testing"
)

// readRepoSource reads a file from this package as text, for the SQL-text
// guards. The queries are strings the Go tests never execute.
func readRepoSource(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(b)
}

// funcBody returns the named function's source with // comments stripped.
//
// Comments are removed because a guard that greps for "ORDER BY" matches the
// COMMENT explaining why an ORDER BY is needed — so the assertion passed with
// the clause deleted. Caught by mutation; the same shape as a guard that
// names the symbol it forbids.
func funcBody(t *testing.T, src, funcName string) string {
	t.Helper()
	marker := ") " + funcName + "("
	i := strings.Index(src, marker)
	if i < 0 {
		t.Fatalf("function %s not found", funcName)
	}
	rest := src[i:]
	if j := strings.Index(rest, "\n}\n"); j >= 0 {
		rest = rest[:j]
	}
	return stripLineComments(rest)
}

func stripLineComments(src string) string {
	var out []string
	for _, line := range strings.Split(src, "\n") {
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = line[:idx]
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
