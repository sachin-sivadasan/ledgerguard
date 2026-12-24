package service

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// uncalledAuditHelpers records each helper that deliberately has no caller, and
// why. An entry is a decision someone made; an absent entry is a defect.
//
// This is the point of the whole guard: 12 of 15 Log* helpers had no caller on
// 2026-12-24, and nothing anywhere said whether that was intent or omission.
// A helper with no caller compiles, has passing unit tests, and reads exactly
// like a working feature — AuditService.LogSyncFailed even had a dedicated
// redaction test for its call site, while the live path it mirrored stored raw
// credentials (fixed separately).
var uncalledAuditHelpers = map[string]string{
	"LogLogin": "The backend never sees an authentication. Firebase authenticates the " +
		"client directly and middleware only receives an already-minted token, so a " +
		"LOGIN row here would be dated when a request arrived, not when the user signed " +
		"in. Firebase Identity Platform holds the real history. See the withdrawn plan " +
		"docs/superpowers/plans/2026-12-24-audit-the-events-that-matter-WITHDRAWN.md.",

	"LogSyncStart": "sync_jobs already records this better: status, started_at, " +
		"completed_at and error_message, per job, queryable, and not pruned at 180 days. " +
		"A second copy in audit_log would be the worse of the two.",
	"LogSyncComplete": "Same as LogSyncStart — sync_jobs.completed_at is the record.",
	"LogSyncFailed": "Same as LogSyncStart — sync_jobs.error_message is the record, and " +
		"as of 2026-12-24 it is redacted at the MarkFailed choke point. Kept because " +
		"TestLogSyncFailed_RedactsBeforeStoring is the only test that exercises a CALL " +
		"SITE rather than the redaction function, and that distinction is what found the " +
		"leak.",

	"LogAPIKeyCreate": "API keys live in internal/revenue_api/ with their own " +
		"api_audit_log table (migration 000015). Wiring the platform service in would " +
		"give key lifecycle two audit homes across a module boundary. Needs its own ADR " +
		"before either is chosen.",
	"LogAPIKeyRevoke": "Same as LogAPIKeyCreate.",

	"LogWebhookReceived": "One row per delivery, with no actor — Shopify is not a user. " +
		"At webhook volume it would bury every row a person wrote, and the deliveries " +
		"are already observable in the request log. Revisit if deliveries ever need " +
		"to be reconciled.",
}

// Every typed audit helper either has a caller or an entry above.
//
// Discovers the helpers from the AST rather than listing them, so a new one
// added and never called fails here instead of joining the dead twelve. Parses
// rather than matching text: a commented-out call site is the shape that looks
// exactly like the bug (PR #174).
func TestEveryAuditHelperIsCalledOrExplained(t *testing.T) {
	root := repoRootFromService(t)

	helpers := auditHelperNames(t)
	if len(helpers) < 10 {
		t.Fatalf("found only %d Log* helpers (%v); discovery has drifted and this "+
			"guard would pass vacuously", len(helpers), helpers)
	}

	called := calledSelectors(t, filepath.Join(root, "backend"))

	for _, name := range helpers {
		reason, explained := uncalledAuditHelpers[name]
		switch {
		case called[name] && explained:
			t.Errorf("%s has a caller but is still listed as deliberately uncalled.\n"+
				"Remove its entry from uncalledAuditHelpers — a stale exemption hides "+
				"the next real omission.", name)
		case called[name]:
			// wired, nothing to say
		case explained && strings.TrimSpace(reason) == "":
			t.Errorf("%s is listed as uncalled with an empty reason. An exemption "+
				"without a reason is an omission that looks like a decision.", name)
		case !explained:
			t.Errorf("%s has no caller and no recorded reason.\n"+
				"Either call it, or add an entry to uncalledAuditHelpers saying why "+
				"not. A helper with no caller reads exactly like a working feature.",
				name)
		}
	}
}

// auditHelperNames returns the typed Log* helpers on *AuditService, excluding
// the two generic writers (Log, LogSync) that the helpers themselves call.
func auditHelperNames(t *testing.T) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "audit_service.go", nil, 0)
	if err != nil {
		t.Fatalf("parse audit_service.go: %v", err)
	}
	var names []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name == nil || !strings.HasPrefix(fn.Name.Name, "Log") {
			continue
		}
		if fn.Name.Name == "Log" || fn.Name.Name == "LogSync" {
			continue // the generic writers the helpers delegate to
		}
		star, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		if id, ok := star.X.(*ast.Ident); !ok || id.Name != "AuditService" {
			continue
		}
		names = append(names, fn.Name.Name)
	}
	return names
}

// calledSelectors walks every non-test Go file under dir and records the name
// of every method called through a selector (x.Foo()).
func calledSelectors(t *testing.T, dir string) map[string]bool {
	t.Helper()
	called := map[string]bool{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") ||
			strings.HasSuffix(path, "_test.go") {
			return nil
		}
		// The helpers' own definitions and their internal delegation do not
		// count as callers.
		if filepath.Base(path) == "audit_service.go" {
			return nil
		}
		fset := token.NewFileSet()
		file, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			return nil
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
				called[sel.Sel.Name] = true
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	return called
}

func repoRootFromService(t *testing.T) string {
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
	t.Skip("repo root not found")
	return ""
}
