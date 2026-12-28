package handler

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"

	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

// webhookTokenResponse is returned ONCE, at mint time.
//
// Token is the only moment the plaintext exists outside the developer's
// clipboard: only its SHA-256 is stored, so there is nothing to re-read later.
// WebhookURL is the whole point — the developer pastes it into the Shopify
// Partner Dashboard, and assembling it here means they cannot get the shape
// wrong.
type webhookTokenResponse struct {
	Token      string `json:"token"`
	WebhookURL string `json:"webhook_url"`
	// Note is shown in the UI. The irreversibility is the thing a developer
	// most needs told before they navigate away.
	Note string `json:"note"`
}

// MintWebhookToken issues (or re-issues) an app's webhook URL token.
//
// POST /api/v1/apps/{appID}/webhook-token
//
// The token is BOTH the app identity and the credential (F74, ADR-063): a
// Shopify webhook names the shop and never the app, so the delivery URL has to
// carry the app — and that makes the URL the thing an attacker would want.
// This endpoint therefore creates a credential, which is why it goes through
// resolveAppFromRequest: minting for an app you do not own would be write
// access to another tenant's subscriptions, which is the F6/F7/F8/F72 shape on
// the worst possible endpoint.
//
// Re-minting REVOKES the previous token. That is the only revocation there is,
// because the plaintext is never stored.
func (h *AppHandler) MintWebhookToken(w http.ResponseWriter, r *http.Request) {
	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	token, err := app.MintWebhookToken()
	if err != nil {
		logging.FromContext(r.Context()).Error("failed to generate webhook token",
			zap.String("app_id", app.ID.String()), zap.Error(err))
		apierror.WriteStatus(w, http.StatusInternalServerError, "could not generate a token")
		return
	}

	if err := h.appRepo.SetWebhookTokenHash(r.Context(), app.ID, app.WebhookTokenHash); err != nil {
		logging.FromContext(r.Context()).Error("failed to persist webhook token",
			zap.String("app_id", app.ID.String()), zap.Error(err))
		apierror.WriteStatus(w, http.StatusServiceUnavailable, "service temporarily unavailable")
		return
	}

	// The token is NOT logged. It is live, and a log line outlives the session
	// the developer copied it in.
	logging.FromContext(r.Context()).Info("webhook token minted",
		zap.String("app_id", app.ID.String()))

	w.Header().Set("Content-Type", "application/json")
	// Never cached: this body carries a live credential, and a proxy or browser
	// holding it is one more place it can be read from.
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(webhookTokenResponse{
		Token:      token,
		WebhookURL: webhookURLFor(token),
		Note: "Paste this URL into your Shopify Partner Dashboard. It is shown once — " +
			"we store only a hash, so it cannot be recovered. Generating a new one " +
			"immediately stops the old URL working.",
	})
}

// RevokeWebhookToken clears an app's token, stopping its URL working.
//
// DELETE /api/v1/apps/{appID}/webhook-token
//
// Separate from re-minting because the reason differs: re-minting replaces a
// URL the developer still wants, revoking turns ingestion off. It is also the
// only answer to a leaked URL, since the plaintext cannot be looked up to
// compare against.
func (h *AppHandler) RevokeWebhookToken(w http.ResponseWriter, r *http.Request) {
	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	if err := h.appRepo.SetWebhookTokenHash(r.Context(), app.ID, ""); err != nil {
		logging.FromContext(r.Context()).Error("failed to revoke webhook token",
			zap.String("app_id", app.ID.String()), zap.Error(err))
		apierror.WriteStatus(w, http.StatusServiceUnavailable, "service temporarily unavailable")
		return
	}

	logging.FromContext(r.Context()).Info("webhook token revoked",
		zap.String("app_id", app.ID.String()))
	w.WriteHeader(http.StatusNoContent)
}

// webhookURLFor assembles the URL the developer pastes into Shopify.
//
// PUBLIC_API_BASE_URL because this URL is for Shopify to call, not for the
// client that requested it: deriving it from the inbound request would produce
// an internal hostname behind a proxy. Falls back to the production host
// rather than to something relative, because a relative webhook URL is not a
// thing Shopify can be given.
func webhookURLFor(token string) string {
	base := strings.TrimRight(os.Getenv("PUBLIC_API_BASE_URL"), "/")
	if base == "" {
		base = "https://api.ledgerspear.com"
	}
	return base + "/webhooks/shopify/t/" + token + "/subscriptions"
}
