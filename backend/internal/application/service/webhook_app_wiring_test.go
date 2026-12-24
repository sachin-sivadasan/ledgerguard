package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

const wiringDomain = "leaving.myshopify.com"

func wiringSub(status string, risk valueobject.RiskState) *entity.Subscription {
	return &entity.Subscription{
		ID:              uuid.New(),
		AppID:           uuid.New(),
		ShopifyGID:      "gid://shopify/AppSubscription/9001",
		MyshopifyDomain: wiringDomain,
		Status:          status,
		RiskState:       risk,
	}
}

// A webhook delivery now arrives with a VERIFIED app id, taken from the token
// in its URL (F74) — not from the payload, and not from a header. These two
// handlers have never executed for a single delivery because
// appGIDFromWebhook returned "" and an empty GID matched no app (F80).
func TestAppUninstalled_ActsOnTheVerifiedApp(t *testing.T) {
	sub := wiringSub("ACTIVE", valueobject.RiskStateSafe)
	subRepo := &webhookSubRepo{byDomain: map[string]*entity.Subscription{wiringDomain: sub}}
	appRepo := &webhookAppRepo{byID: map[uuid.UUID]*entity.App{
		sub.AppID: {ID: sub.AppID, Name: "ChatBox"},
	}}
	svc := NewWebhookService(subRepo, appRepo)

	body, _ := json.Marshal(map[string]any{"myshopify_domain": wiringDomain})
	err := svc.ProcessAppUninstalled(context.Background(), WebhookEvent{
		Topic:         "app/uninstalled",
		ShopID:        wiringDomain,
		VerifiedAppID: sub.AppID,
		Payload:       body,
		Timestamp:     time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("ProcessAppUninstalled: %v", err)
	}

	if sub.Status != "UNINSTALLED" {
		t.Errorf("status = %q, want UNINSTALLED — the handler still did nothing, "+
			"which is the F80 condition this change exists to end", sub.Status)
	}
	if sub.RiskState != valueobject.RiskStateChurned {
		t.Errorf("risk = %v, want CHURNED", sub.RiskState)
	}
	if sub.DeletedAt == nil {
		t.Error("the subscription was not soft-deleted, so an uninstalled store stays " +
			"in the paying counts")
	}
}

// (The no-op-without-a-verified-app case is covered by
// TestProcessAppUninstalled_WritesNothingWithoutAppIdentity, F80's own guard,
// which predates this change and still states it exactly.)

// The uninstall handler must only touch the app the token named. It used to
// loop over FindAllByPartnerAppID — every app sharing a partner_app_id ACROSS
// ACCOUNTS — which was a tenant-isolation hazard that never fired only because
// the lookup never matched.
func TestAppUninstalled_TouchesOnlyTheNamedApp(t *testing.T) {
	mine := wiringSub("ACTIVE", valueobject.RiskStateSafe)
	theirs := wiringSub("ACTIVE", valueobject.RiskStateSafe) // same domain, other app

	subRepo := &webhookSubRepo{
		byAppDomain: map[string]*entity.Subscription{
			mine.AppID.String() + "|" + wiringDomain:   mine,
			theirs.AppID.String() + "|" + wiringDomain: theirs,
		},
	}
	appRepo := &webhookAppRepo{byID: map[uuid.UUID]*entity.App{
		mine.AppID:   {ID: mine.AppID},
		theirs.AppID: {ID: theirs.AppID},
	}}
	svc := NewWebhookService(subRepo, appRepo)

	body, _ := json.Marshal(map[string]any{"myshopify_domain": wiringDomain})
	if err := svc.ProcessAppUninstalled(context.Background(), WebhookEvent{
		Topic: "app/uninstalled", ShopID: wiringDomain,
		VerifiedAppID: mine.AppID, Payload: body,
	}); err != nil {
		t.Fatal(err)
	}

	if mine.Status != "UNINSTALLED" {
		t.Errorf("the named app's subscription was not uninstalled (status %q)", mine.Status)
	}
	if theirs.Status != "ACTIVE" || theirs.DeletedAt != nil {
		t.Errorf("another app's subscription for the same shop was also soft-deleted "+
			"(status %q) — one tenant's uninstall must not reach another's data",
			theirs.Status)
	}
}

// Reinstall: the mirror case.
func TestAppInstalled_ReactivatesOnTheVerifiedApp(t *testing.T) {
	sub := wiringSub("UNINSTALLED", valueobject.RiskStateChurned)
	subRepo := &webhookSubRepo{byDomain: map[string]*entity.Subscription{wiringDomain: sub}}
	appRepo := &webhookAppRepo{byID: map[uuid.UUID]*entity.App{sub.AppID: {ID: sub.AppID}}}
	svc := NewWebhookService(subRepo, appRepo)

	body, _ := json.Marshal(map[string]any{"myshopify_domain": wiringDomain})
	if err := svc.ProcessAppInstalled(context.Background(), WebhookEvent{
		Topic: "app/installed", ShopID: wiringDomain,
		VerifiedAppID: sub.AppID, Payload: body,
	}); err != nil {
		t.Fatal(err)
	}

	if sub.Status != "PENDING" {
		t.Errorf("status = %q, want PENDING — a reinstalled store is a trial again, "+
			"not still churned", sub.Status)
	}
	if sub.RiskState != valueobject.RiskStateSafe {
		t.Errorf("risk = %v, want SAFE", sub.RiskState)
	}
}
