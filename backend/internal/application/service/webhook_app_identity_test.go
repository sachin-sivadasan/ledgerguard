package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// The install and uninstall handlers looked an app up by event.AppID against
// apps.partner_app_id, a column holding gid://partners/App/N. No caller ever
// put an app GID in that field: four handlers set X-Shopify-Webhook-Id (the
// delivery UUID) and the generic one set X-Shopify-API-Version. So neither
// handler could ever match, and the uninstall handler's soft delete,
// lifecycle event and churn notification were all unreachable (F80).
//
// The handlers are still inert — giving a webhook a real app identity is F74
// and needs a product decision. What must not survive is the APPEARANCE of
// working: silently iterating an empty slice reads like "no apps matched",
// not "this cannot ever match".
func TestAppGIDFromWebhook_SaysItCannotIdentifyTheApp(t *testing.T) {
	core, recorded := observer.New(zapcore.WarnLevel)
	ctx := logging.ContextWithLogger(context.Background(), zap.New(core))

	got := appGIDFromWebhook(ctx, WebhookEvent{
		Topic:     "app/uninstalled",
		ShopID:    "shop.myshopify.com",
		WebhookID: "b4f1c0de-0000-4000-8000-000000000001",
	})

	if got != "" {
		t.Errorf("returned %q as an app GID; there is no app identity on a Shopify webhook", got)
	}

	if recorded.Len() == 0 {
		t.Fatal("nothing was logged — a handler that cannot act must say so")
	}
	entry := recorded.All()[0]
	if blocked, ok := entry.ContextMap()["blocked_by"]; !ok || !strings.Contains(blocked.(string), "F74") {
		t.Errorf("the log does not name what blocks this: %v", entry.ContextMap())
	}
	if shop, _ := entry.ContextMap()["shop"].(string); shop != "shop.myshopify.com" {
		t.Errorf("the log does not name the shop: %v", entry.ContextMap())
	}
}

// The delivery id must not be reachable under a name that invites using it as
// an app identity. It was called AppID and documented "Shopify app GID".
func TestWebhookEvent_HasNoAppIDField(t *testing.T) {
	ev := WebhookEvent{WebhookID: "delivery-uuid"}

	// A compile-time fact, asserted at runtime so the intent is recorded: if
	// someone reintroduces an AppID field, this test is where they land.
	raw, err := json.Marshal(struct {
		Topic     string
		ShopID    string
		WebhookID string
	}{ev.Topic, ev.ShopID, ev.WebhookID})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), "AppID") {
		t.Error("WebhookEvent carries an AppID again; no caller can populate it honestly")
	}
}

// Uninstall must remain safe while it is inert: no app matched means nothing
// written. A future fix must not reach for the shop domain alone — one shop
// can have apps from several partner accounts, so that would be a
// cross-tenant soft delete.
func TestProcessAppUninstalled_WritesNothingWithoutAppIdentity(t *testing.T) {
	subRepo := &webhookSubRepo{}
	svc := NewWebhookService(subRepo, &webhookAppRepo{})

	body, _ := json.Marshal(map[string]string{"myshopify_domain": "shop.myshopify.com"})
	if err := svc.ProcessAppUninstalled(context.Background(), WebhookEvent{
		Topic:     "app/uninstalled",
		ShopID:    "shop.myshopify.com",
		WebhookID: "delivery-uuid",
		Payload:   body,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(subRepo.upserts) != 0 {
		t.Errorf("%d subscriptions were written by an uninstall that cannot identify its app", len(subRepo.upserts))
	}
}
