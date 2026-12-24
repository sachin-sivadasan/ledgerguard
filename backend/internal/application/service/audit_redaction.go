package service

import "regexp"

// auditSecretPatterns match secrets by SHAPE, in the body of a string.
//
// A key denylist — the nine-key list in revenue_api's audit logger, and every
// list like it — matches on a field NAME. It cannot catch a token inside an
// error message, because that value sits under the key "error". Both layers are
// needed and neither substitutes for the other.
//
// Each pattern keeps the label and replaces only the value, so the record still
// says *what kind* of credential was involved. "A token was in the URL" is
// useful; the token is not.
var auditSecretPatterns = []struct {
	re   *regexp.Regexp
	with string
}{
	// Shopify tokens are self-identifying by prefix — shpat_ (admin),
	// shpca_ (custom app), shppa_ (private app), shpss_ (shared secret).
	{regexp.MustCompile(`shp(at|ca|pa|ss)_[A-Za-z0-9]+`), "shp$1_[redacted]"},

	// token / access_token / api_key / secret as a query parameter or an
	// assignment. The value runs to the next delimiter.
	{regexp.MustCompile(`(?i)\b((?:access_|api_|auth_)?(?:token|key|secret|password))\s*[=:]\s*[^\s&"';,)]+`),
		"$1=[redacted]"},

	// Authorization: Bearer <jwt-or-opaque>
	{regexp.MustCompile(`(?i)\b(bearer)\s+[A-Za-z0-9\-._~+/]+=*`), "$1 [redacted]"},

	// A header echoed into an error text.
	{regexp.MustCompile(`(?i)(X-[A-Za-z-]*(?:Token|Key|Secret|Hmac)[A-Za-z-]*)\s*:\s*[^\s,;)]+`),
		"$1: [redacted]"},

	// This product's own webhook URL token (F74) — the whole path segment after
	// /webhooks/shopify/t/ is the credential.
	{regexp.MustCompile(`(/webhooks/shopify/t/)[^/\s"']+`), "$1[redacted]"},
}

// RedactErrorForAudit strips credential-shaped substrings from an error message
// before it is written to the audit log.
//
// The audit log is the worst place for a leaked secret: AUDIT_RETENTION_DAYS
// defaults to 0, so nothing prunes it, and this is also the one table a
// platform admin can now read over HTTP.
//
// It deliberately keeps the host, the status code and the surrounding prose. An
// error with the useful part stripped out is why nobody reads audit logs, and a
// record nobody reads is the thing this plan set out to fix.
func RedactErrorForAudit(msg string) string {
	for _, p := range auditSecretPatterns {
		msg = p.re.ReplaceAllString(msg, p.with)
	}
	return msg
}
