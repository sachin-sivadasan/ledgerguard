package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
)

// LogSyncFailed wrote the error string straight into audit_log.details.
//
// Shopify Partner API errors routinely carry the request URL, and this product
// puts an access token in every Partner API call — so a wrapped HTTP error is
// the classic way a credential reaches a log. The audit log is the worst place
// for one: AUDIT_RETENTION_DAYS defaults to 0, so nothing ever prunes it.
//
// A key denylist cannot catch this. The secret is in the VALUE, under the key
// "error", which no list of sensitive key names will ever match. That is why
// this is a call-site fix and not another entry in a denylist.
func TestRedactErrorForAudit_RemovesSecretsFromTheMessage(t *testing.T) {
	cases := []struct {
		name string
		in   string
		gone string
	}{
		{"partner api url with token",
			`Post "https://partners.shopify.com/42/api/2026-04/graphql.json?access_token=shpat_abc123": 401`,
			"shpat_abc123"},
		{"header echoed in an error",
			`request failed: X-Shopify-Access-Token: shpat_deadbeef`,
			"shpat_deadbeef"},
		{"bearer token",
			`unauthorized: Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.abc`,
			"eyJhbGciOiJIUzI1NiJ9.abc"},
		{"bare token in prose — no key, so only the prefix pattern can catch it",
			`sync aborted: the token shpat_bareInProse1234 was rejected`,
			"shpat_bareInProse1234"},
		// All five below passed through UNCHANGED until a review proved it on
		// 2026-12-24. The original patterns were written against URL and query
		// shapes only, so the snake_case and JSON holes were never exercised.
		{"snake_case key — \\b never matches before an underscore",
			`oauth failed: client_secret=sk_live_9f3a2b`,
			"sk_live_9f3a2b"},
		{"another snake_case key",
			`refresh_token=rt_abcdef expired`,
			"rt_abcdef"},
		{"JSON body — the old value class excluded a quote, so it stopped at one",
			`{"api_key":"lg_live_abc123"}`,
			"lg_live_abc123"},
		{"JSON with a space after the colon",
			`request body {"token": "tok_secret_value"}`,
			"tok_secret_value"},
		{"Basic auth — base64 of user:password",
			`Authorization: Basic dXNlcjpwYXNzd29yZA==`,
			"dXNlcjpwYXNzd29yZA=="},
		{"connection string",
			`dial error: postgres://ledgerguard:S3cretPw@db:5432/lg`,
			"S3cretPw"},
		{"webhook url token",
			`dial failed for https://api.ledgerspear.com/webhooks/shopify/t/Sup3rSecret/subscriptions`,
			"Sup3rSecret"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := RedactErrorForAudit(c.in)
			if strings.Contains(got, c.gone) {
				t.Errorf("the secret survived redaction.\n  in:  %s\n  out: %s\n  "+
					"leaked: %s", c.in, got, c.gone)
			}
		})
	}
}

// Redaction that removes the diagnostic is its own failure: the only reason
// anyone reads a failed-sync record is to find out what went wrong.
func TestRedactErrorForAudit_KeepsTheDiagnostic(t *testing.T) {
	in := `Post "https://partners.shopify.com/42/api/2026-04/graphql.json?access_token=shpat_abc123": 401 Unauthorized`
	got := RedactErrorForAudit(in)

	for _, keep := range []string{"partners.shopify.com", "401"} {
		if !strings.Contains(got, keep) {
			t.Errorf("redaction removed %q as well as the secret: %s\n"+
				"An error with the useful part stripped out is why nobody reads "+
				"audit logs", keep, got)
		}
	}
}

// An ordinary error must pass through intact.
func TestRedactErrorForAudit_LeavesCleanErrorsAlone(t *testing.T) {
	// fmt.Errorf("refresh token: %w", err) is ordinary Go error wrapping, and
	// the original pattern accepted ':' as an assignment — so this came out as
	// "refresh token=[redacted] deadline exceeded": a word destroyed AND a
	// false claim that a credential was present. The earlier version of this
	// test used only "connection refused: no route to host", which contains no
	// trigger word and so could never have caught it.
	for _, in := range []string{
		"connection refused: no route to host",
		"refresh token: context deadline exceeded",
		"secret: the config value is missing",
		"api key rotation scheduled for tomorrow",
	} {
		if got := RedactErrorForAudit(in); got != in {
			t.Errorf("a clean error was altered:\n  in:  %s\n  out: %s\n"+
				"Over-redaction is its own failure: the only reason anyone reads a "+
				"failed-sync record is to find out what went wrong.", in, got)
		}
	}
}

// The tests above exercise RedactErrorForAudit. This one exercises the CALL
// SITE, because mutation showed the unit tests stay green when LogSyncFailed is
// reverted to writing the raw string — the function being correct says nothing
// about whether anyone uses it.
func TestLogSyncFailed_RedactsBeforeStoring(t *testing.T) {
	repo := &capturingAuditRepo{done: make(chan struct{}, 1)}
	svc := NewAuditService(repo)
	appID := uuid.New()

	svc.LogSyncFailed(context.Background(), nil, appID,
		`Post "https://partners.shopify.com/1/api/graphql.json?access_token=shpat_leak123": 401`,
		"", "")

	select {
	case <-repo.done:
	case <-time.After(2 * time.Second):
		t.Fatal("no audit entry was written within 2s; Log is async so this test waits, " +
			"but nothing arrived")
	}

	got, _ := repo.last.Details["error"].(string)
	if strings.Contains(got, "shpat_leak123") {
		t.Errorf("LogSyncFailed stored the raw error, token included: %s", got)
	}
	if !strings.Contains(got, "partners.shopify.com") {
		t.Errorf("the diagnostic was lost along with the secret: %s", got)
	}
}

type capturingAuditRepo struct {
	repository.AuditLogRepository
	last *entity.AuditLog
	done chan struct{}
}

func (c *capturingAuditRepo) Create(_ context.Context, log *entity.AuditLog) error {
	c.last = log
	select {
	case c.done <- struct{}{}:
	default:
	}
	return nil
}
