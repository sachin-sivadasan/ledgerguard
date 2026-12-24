package service

import (
	"context"
	"encoding/json"
	"reflect"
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
// RESOLVED 2026-12-24 (F74, ADR-063). The app identity now travels in the
// delivery URL as a token, verified by middleware before any handler runs, and
// arrives on the event as VerifiedAppID. appGIDFromWebhook — which returned ""
// and logged that it could not act — is gone, replaced by appsForVerifiedEvent.
//
// What this test now guards is the other half of the same property: the
// handlers must still do NOTHING when no verified app is present, and must say
// so. They soft-delete subscriptions and fire churn notifications, so "we could
// not tell which app" must never become "act on all of them".
func TestAppsForVerifiedEvent_RefusesAndSaysSoWithoutAVerifiedApp(t *testing.T) {
	core, recorded := observer.New(zapcore.WarnLevel)
	ctx := logging.ContextWithLogger(context.Background(), zap.New(core))

	svc := NewWebhookService(&webhookSubRepo{}, &webhookAppRepo{})

	apps, err := svc.appsForVerifiedEvent(ctx, WebhookEvent{
		Topic:     "app/uninstalled",
		ShopID:    "shop.myshopify.com",
		WebhookID: "b4f1c0de-0000-4000-8000-000000000001",
		// VerifiedAppID deliberately zero
	})
	if err != nil {
		t.Fatalf("an unverified event is not an error, it is a no-op: %v", err)
	}
	if len(apps) != 0 {
		t.Errorf("resolved %d app(s) from an event with no verified app id", len(apps))
	}

	if recorded.Len() == 0 {
		t.Fatal("nothing was logged — a handler that will not act must say so, or " +
			"silence reads as 'no apps matched' rather than 'this was never verified'")
	}
	entry := recorded.All()[0]
	if shop, _ := entry.ContextMap()["shop"].(string); shop != "shop.myshopify.com" {
		t.Errorf("the log does not name the shop: %v", entry.ContextMap())
	}
	if reason, _ := entry.ContextMap()["reason"].(string); !strings.Contains(reason, "F74") {
		t.Errorf("the log does not say what the app identity's only source is: %v",
			entry.ContextMap())
	}
}

// The delivery id must not be reachable under a name that invites using it as
// an app identity. It was called AppID and documented "Shopify app GID".
//
// There IS an app field now — VerifiedAppID — and the name is the point: it
// records that the value came from the verified URL token and from nowhere
// else. A bare `AppID` would read as "the app this is about", which is what any
// caller would then populate from the payload or a header, recreating F80.
//
// Reads the struct's own field names rather than a hand-built copy. The
// original marshalled a struct literal listing three fields, so it could only
// ever have found what it already listed — it would have passed unchanged if
// AppID had come back.
func TestWebhookEvent_HasNoBareAppIDField(t *testing.T) {
	var names []string
	ty := reflect.TypeOf(WebhookEvent{})
	for i := 0; i < ty.NumField(); i++ {
		names = append(names, ty.Field(i).Name)
	}

	var sawVerified bool
	for _, n := range names {
		if n == "AppID" {
			t.Error("WebhookEvent carries a bare AppID again. Nothing on a Shopify " +
				"delivery identifies an app except the verified URL token, so a field " +
				"by that name can only be populated dishonestly (F80).")
		}
		if n == "VerifiedAppID" {
			sawVerified = true
		}
	}
	if !sawVerified {
		t.Fatalf("no VerifiedAppID field; this guard no longer describes the type: %v", names)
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
