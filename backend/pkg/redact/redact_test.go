package redact

import (
	"strings"
	"testing"
)

// The shapes a Shopify Partner API sync failure actually produces. These are
// the reason this package exists: until 2026-12-24 every one of them was
// written verbatim into sync_jobs.error_message and served back over HTTP to
// the owning user and to platform admins.
func TestError_RedactsTheShapesASyncFailureProduces(t *testing.T) {
	cases := []struct {
		name   string
		in     string
		secret string // must NOT survive
		keep   string // must survive: a record nobody can read is not a record
	}{
		{
			name:   "shopify access token in a wrapped error",
			in:     `partner api: 401 Unauthorized (token shpat_a1b2c3d4e5f6a7b8c9d0)`,
			secret: "shpat_a1b2c3d4e5f6a7b8c9d0",
			keep:   "401 Unauthorized",
		},
		{
			name:   "bearer header echoed back",
			in:     `GET https://partners.shopify.com: Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.abc`,
			secret: "eyJhbGciOiJIUzI1NiJ9.abc",
			keep:   "partners.shopify.com",
		},
		{
			name:   "json response body",
			in:     `unexpected body: {"access_token":"shpat_zzz","errors":"rate limited"}`,
			secret: "shpat_zzz",
			keep:   "rate limited",
		},
		{
			name:   "database dsn in a connection error",
			in:     `dial postgres://ledgerguard:hunter2@10.0.0.5:5432/lg: timeout`,
			secret: "hunter2",
			keep:   "10.0.0.5:5432",
		},
		{
			name:   "this product's own webhook url token",
			in:     `post https://api.ledgerspear.com/webhooks/shopify/t/9f3c1a2b4d5e: 500`,
			secret: "9f3c1a2b4d5e",
			keep:   "500",
		},
		{
			name:   "snake_case assignment",
			in:     `request failed: client_secret=abcdef123456 rejected`,
			secret: "abcdef123456",
			keep:   "rejected",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Error(tc.in)
			if strings.Contains(got, tc.secret) {
				t.Errorf("the credential survived redaction.\n  in:  %s\n  out: %s", tc.in, got)
			}
			if !strings.Contains(got, tc.keep) {
				t.Errorf("the diagnostic part was destroyed; nobody will read this record.\n"+
					"  want to keep: %q\n  out: %s", tc.keep, got)
			}
		})
	}
}

// Over-redaction is its own failure. Ordinary Go error wrapping must survive:
// `fmt.Errorf("refresh token: %w", err)` is a sentence, not a credential.
func TestError_LeavesCleanErrorsAlone(t *testing.T) {
	clean := []string{
		"refresh token: context deadline exceeded",
		"partner api: 429 Too Many Requests, retry after 2s",
		"dial tcp 10.0.0.5:5432: connect: connection refused",
		"app not found",
	}
	for _, in := range clean {
		if got := Error(in); got != in {
			t.Errorf("a clean error was altered:\n  in:  %s\n  out: %s", in, got)
		}
	}
}
