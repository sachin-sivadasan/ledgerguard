// Package redact strips credential-shaped substrings out of free text before
// it is stored anywhere a person or an admin can read it back.
//
// It lives in pkg/ rather than in an application service because BOTH layers
// need it and infrastructure must not import application (CLAUDE.md §3). That
// was not a style problem: the redaction was written for the audit path and
// the audit path has no callers, while the live sync-failure path wrote raw
// errors into sync_jobs.error_message — served to the user at
// queue_sync.go:331 and to platform admins via ListSyncJobs. A guard that only
// one layer can reach is a guard on the layer that was not leaking.
package redact

import "regexp"

// secretPatterns match credentials by SHAPE, inside a free-text message.
//
// A key denylist — the nine names in revenue_api's audit logger, and every list
// like it — matches a field NAME. It cannot reach a token inside an error
// string, because that value lives under the key "error". Both layers are
// needed and neither substitutes for the other.
//
// Each pattern keeps enough of the surroundings to say what KIND of credential
// was involved, and removes the value. "An access token was in the URL" is
// useful; the token is not.
//
// Corrected 2026-12-24 after review proved five realistic shapes passed through
// untouched and one clean error was mangled. See the notes on each pattern —
// the original was tested only against URL and query shapes, which is why the
// JSON and snake_case holes were never hit.
var secretPatterns = []struct {
	re   *regexp.Regexp
	with string
}{
	// Shopify tokens are self-identifying by prefix, so they are caught even
	// with no surrounding key: shpat_ (admin), shpca_ (custom app),
	// shppa_ (private app), shpss_ (shared secret).
	{regexp.MustCompile(`shp(at|ca|pa|ss)_[A-Za-z0-9]+`), "shp${1}_[redacted]"},

	// key=value, query parameters and assignments.
	//
	// The key prefix is [A-Za-z0-9_-]* and NOT \b(access_|api_|auth_)? — the
	// original used \b, and `_` is a word character, so the boundary never
	// matched before an underscore. client_secret=, refresh_token=,
	// webhook_token= and partner_token= all passed through; only the three
	// hard-coded prefixes worked.
	//
	// Requires `=`, deliberately. The original also accepted `:`, which made
	// `fmt.Errorf("refresh token: %w", err)` — ordinary Go error wrapping —
	// come out as "refresh token=[redacted] deadline exceeded": a word lost AND
	// a false claim that a credential was present. `:` is handled by the JSON
	// and header patterns below, which require quoting or an X- prefix.
	{regexp.MustCompile(`(?i)([A-Za-z0-9_-]*(?:token|key|secret|password))\s*=\s*"?[^\s&"';,)}]+`),
		"${1}=[redacted]"},

	// JSON, which the original could not match at all: its value class excluded
	// `"`, so in {"token":"abc"} the first character after the colon ended the
	// match. An HTTP client error wrapping a response body is the single most
	// likely way a secret reaches LogSyncFailed.
	{regexp.MustCompile(`(?i)"([A-Za-z0-9_-]*(?:token|key|secret|password))"\s*:\s*"[^"]*"`),
		`"${1}": "[redacted]"`},

	// Authorization: Bearer … and Basic … (Basic is base64 user:password).
	{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9\-._~+/]+=*`), "${1} [redacted]"},

	// A credential-bearing header echoed into an error. Reached only for forms
	// the `=` pattern above does not consume, which is every real header.
	{regexp.MustCompile(`(?i)(X-[A-Za-z-]*(?:Token|Key|Secret|Hmac)[A-Za-z-]*)\s*:\s*[^\s,;)]+`),
		"${1}: [redacted]"},

	// Connection strings — postgres://user:password@host. A DSN in an error is
	// how a database password reaches a log.
	{regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^:/@\s]+):[^@\s]+@`), "${1}:[redacted]@"},

	// This product's own webhook URL token (F74): the path segment after
	// /webhooks/shopify/t/ IS the credential.
	{regexp.MustCompile(`(/webhooks/shopify/t/)[^/\s"']+`), "${1}[redacted]"},
}

// Error strips credential-shaped substrings from an error message before it is
// stored.
//
// Stored errors are the worst place for a leaked secret: they are retained for
// as long as the row is, and both the owning user and a platform admin can read
// them back over HTTP.
//
// It deliberately keeps the host, the status code and the surrounding prose. An
// error with the useful part stripped out is why nobody reads audit logs, and a
// record nobody reads is what this work set out to fix.
func Error(msg string) string {
	for _, p := range secretPatterns {
		msg = p.re.ReplaceAllString(msg, p.with)
	}
	return msg
}
