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

// funcBody returns the source of the named function, so a guard asserts
// against one query rather than the whole file.
func funcBody(t *testing.T, src, funcName string) string {
	t.Helper()
	marker := ") " + funcName + "("
	i := strings.Index(src, marker)
	if i < 0 {
		t.Fatalf("function %s not found", funcName)
	}
	rest := src[i:]
	if j := strings.Index(rest, "\n}\n"); j >= 0 {
		return rest[:j]
	}
	return rest
}
