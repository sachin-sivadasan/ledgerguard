package persistence

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// Anything written to sync_jobs.error_message must be redacted first.
//
// That column is served back over HTTP twice: to the owning user
// (queue_sync.go:331) and to every platform admin (ListSyncJobs). Partner API
// errors carry shpat_ tokens, Bearer headers and database DSNs, which is why
// pkg/redact exists at all — but until 2026-12-24 the redaction was applied
// only in AuditService.LogSyncFailed, a helper with no callers, while ten live
// call sites wrote raw errors here.
//
// The fix is a single choke point inside MarkFailed, and this guard exists
// because that is easy to undo: a later reader sees a reassignment of a
// parameter at the top of a repository method and "cleans it up". It parses the
// AST rather than matching text, because a commented-out call is the shape that
// looks exactly like the bug (PR #174).
func TestMarkFailedRedactsBeforeStoring(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sync_job_repository.go", nil, 0)
	if err != nil {
		t.Fatalf("parse sync_job_repository.go: %v", err)
	}

	var found, redacts bool
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name == nil || fn.Name.Name != "MarkFailed" || fn.Body == nil {
			continue
		}
		found = true
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, _ := sel.X.(*ast.Ident)
			if pkg != nil && pkg.Name == "redact" && sel.Sel.Name == "Error" {
				redacts = true
				return false
			}
			return true
		})
	}

	if !found {
		t.Fatal("MarkFailed is gone from this file; this guard no longer describes the code")
	}
	if !redacts {
		t.Error("MarkFailed writes error_message without calling redact.Error.\n" +
			"That column is served to the owning user and to every platform admin, and " +
			"Partner API errors carry shpat_ tokens, Bearer headers and database DSNs. " +
			"Redact at this choke point, not at the ten call sites.")
	}
}
