package service

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The documents that describe webhook authentication must not outrun the code
// that performs it (F147).
//
// Five records claimed the signature was verified: the route group's comment,
// the generic handler's in-line note, ValidateHMAC's own doc comment,
// docs/SEQUENCE_current.puml (which drew the call AND a 401 branch), and
// docs/api/openapi.yaml — the PUBLISHED contract, which told integrators
// "Validates HMAC signature before processing" and declared `security: []` on
// that basis. Only one of the five was honest, and it was the only one written
// next to the code it described.
//
// That is the general shape, and the reason this guard is keyed on the code
// rather than on a wording blacklist: a claim drifts in proportion to how far
// it sits from what it claims about. So the test asks the code first — does
// ValidateHMAC have a caller? — and only then holds the distant documents to
// the answer. Wire the check and this guard stops complaining on its own; no
// edit here is needed, and the docs become true rather than merely unpoliced.
func TestHMACClaimsMatchTheCode(t *testing.T) {
	root := repoRootFrom(t)

	svc := mustRead(t, filepath.Join(root, "backend", "internal", "application", "service", "webhook_service.go"))

	// Does anything actually call it? Count non-definition occurrences across
	// the whole backend, tests included.
	callers := 0
	err := filepath.Walk(filepath.Join(root, "backend"), func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || filepath.Ext(path) != ".go" {
			return nil
		}
		if filepath.Base(path) == "hmac_claim_consistency_test.go" {
			return nil // this file names it only to count it
		}
		b, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		for _, line := range strings.Split(string(b), "\n") {
			if !strings.Contains(line, "ValidateHMAC") {
				continue
			}
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "//") || strings.HasPrefix(t, "func ") {
				continue
			}
			callers++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	if !strings.Contains(svc, "func (s *WebhookService) ValidateHMAC") {
		t.Fatal("ValidateHMAC no longer exists; this guard needs rewriting rather than deleting")
	}

	if callers > 0 {
		t.Logf("ValidateHMAC has %d call site(s) — verification appears wired, so the docs are "+
			"free to say so. Re-read them and drop the F147 caveats if they are now stale.", callers)
		return
	}

	// Unwired. No document may assert otherwise.
	type claim struct{ file, pattern, why string }
	for _, c := range []claim{
		{"docs/api/openapi.yaml", `(?i)validates\s+HMAC\s+signature\s+before\s+processing`,
			"this is the PUBLISHED contract — an integrator reads it and may skip adding their own protection"},
		{"docs/api/openapi.yaml", `(?i)security:\s*\[\]\s*#[^\n]*validated\s+via\s+HMAC`,
			"declaring no auth BECAUSE of HMAC asserts the HMAC is real"},
		{"docs/SEQUENCE_current.puml", `(?i)->\s*Webhook:\s*ValidateHMAC`,
			"the diagram draws a call that does not happen"},
		// Scoped to the MESSAGE ARROW, not the words. A bare `401 Unauthorized`
		// matched two innocent things on its first run: the API-key flow's
		// legitimate 401 at :708, and — for the third time in this codebase — the
		// guard's own explanatory note saying the branch never existed. A
		// text-matching guard that reads prose will eventually read a sentence
		// written to explain it.
		{"docs/SEQUENCE_current.puml", `(?m)^\s*\w+\s*-->\s*Shopify:\s*401`,
			"an arrow returning 401 to Shopify; no webhook handler can do that, all five answer 200 unconditionally"},
	} {
		body, readErr := os.ReadFile(filepath.Join(root, c.file))
		if readErr != nil {
			t.Errorf("cannot read %s to check its HMAC claims: %v", c.file, readErr)
			continue
		}
		if regexp.MustCompile(c.pattern).MatchString(string(body)) {
			t.Errorf("%s asserts webhook HMAC verification, which has ZERO call sites (F147).\n"+
				"  why it matters: %s\n"+
				"  fix the document, or wire ValidateHMAC and this check passes by itself.",
				c.file, c.why)
		}
	}
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(b)
}

func repoRootFrom(t *testing.T) string {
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
	t.Skip("repo root not found above the working directory")
	return ""
}
