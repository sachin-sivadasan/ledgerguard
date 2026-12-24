package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// WebhookAppLookup resolves the app a webhook delivery URL names.
//
// Declared here rather than taking repository.AppRepository so this package
// depends on the one method it uses — and because persistence imports
// middleware, so the concrete repository cannot be referenced from here.
type WebhookAppLookup interface {
	FindByWebhookTokenHash(ctx context.Context, tokenHash string) (*entity.App, error)
}

type webhookAppKey struct{}

// WebhookTokenURLParam is the chi route parameter carrying the token, and the
// path segment ResponseLogger redacts. Both refer to this constant so the two
// cannot drift apart: a renamed route with an un-renamed redactor would log
// live credentials and nothing would fail.
const WebhookTokenURLParam = "token"

// WebhookTokenPathPrefix is the path under which a token appears. See
// redactWebhookToken.
const WebhookTokenPathPrefix = "/webhooks/shopify/t/"

// AppFromWebhookContext returns the app a verified webhook delivery belongs to,
// or nil. Nil means the middleware did not run, which on a mounted route is a
// wiring mistake rather than an anonymous caller — the middleware refuses
// rather than passing an unidentified request through.
func AppFromWebhookContext(ctx context.Context) *entity.App {
	app, _ := ctx.Value(webhookAppKey{}).(*entity.App)
	return app
}

// WebhookIdentity resolves and authenticates a Shopify webhook delivery by the
// token in its URL (F74).
//
// A Shopify webhook names the SHOP and never the APP, so the delivery URL
// carries the app — and because that URL is then also the only thing standing
// between a delivery and a write, the same segment is the credential. One
// opaque token does both jobs.
//
// Everything here fails CLOSED. An absent token, an unknown token and a lookup
// error are all 401, and in every case the handler does not run. That last part
// is the property worth protecting: these handlers mutate subscription state
// and fire churn alerts that no later sync retracts, so "rejected but
// processed" would be worse than no check at all.
//
// A lookup error is refused rather than retried or passed through. A database
// outage is not a reason to accept an unverified delivery; Shopify will see a
// non-2xx and the operator will see the log.
func WebhookIdentity(lookup WebhookAppLookup) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := chi.URLParam(r, WebhookTokenURLParam)

			// HashWebhookToken maps "" to "", and the repository refuses an
			// empty hash — so an absent token cannot resolve to an app that
			// happens to hold the hash of the empty string.
			app, err := lookup.FindByWebhookTokenHash(r.Context(), entity.HashWebhookToken(token))
			if err != nil || app == nil {
				// The token is NOT logged, here or anywhere: it is a live
				// credential, and a failed attempt is exactly when one is most
				// likely to be an attacker's guess worth not recording.
				logging.FromContext(r.Context()).Warn("webhook delivery refused: token did not resolve to an app",
					zap.String("path", redactWebhookToken(r.URL.Path)),
					zap.Error(err))
				// No detail in the body either — an error that echoes the URL
				// hands the token to whatever renders or forwards the response.
				w.WriteHeader(http.StatusUnauthorized)
				return
			}

			ctx := context.WithValue(r.Context(), webhookAppKey{}, app)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// redactWebhookToken replaces the token segment of a webhook path.
//
// The token travels in the URL because Partner Dashboard webhook configuration
// is a URL field, and ResponseLogger logs r.URL.Path on every request — so
// without this, each delivery writes a live credential to the log store, which
// is searchable, shipped off-box and retained.
//
// Redaction keeps the prefix and the suffix: an operator still has to be able
// to tell WHICH endpoint was hit, or the logs stop being useful in exchange
// for the secrecy.
func redactWebhookToken(path string) string {
	if !strings.HasPrefix(path, WebhookTokenPathPrefix) {
		return path
	}
	rest := path[len(WebhookTokenPathPrefix):]
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		return WebhookTokenPathPrefix + "<redacted>" + rest[i:]
	}
	return WebhookTokenPathPrefix + "<redacted>"
}
