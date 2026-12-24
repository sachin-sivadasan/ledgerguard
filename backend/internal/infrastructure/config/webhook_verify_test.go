package config

import (
	"os"
	"testing"
)

// WEBHOOK_VERIFY_MODE gates the token-scoped webhook routes (F74).
//
// It defaults to OFF, which is the user's decision and the tighter one: off
// means the routes are not mounted at all, so there is no surface to protect
// rather than a surface protected by a check. The webhooks have never been
// registered with Shopify, so off also matches the behaviour that exists today.
func TestWebhookVerifyMode_DefaultsToOff(t *testing.T) {
	t.Setenv("WEBHOOK_VERIFY_MODE", "")
	os.Unsetenv("WEBHOOK_VERIFY_MODE")

	cfg := &Config{}
	applyWebhookEnv(cfg)

	if cfg.Webhook.VerifyMode != WebhookVerifyOff {
		t.Errorf("VerifyMode = %q with no env set, want %q. A missing env var must not "+
			"mount an ingress route: the operator has to ask for it",
			cfg.Webhook.VerifyMode, WebhookVerifyOff)
	}
	if cfg.Webhook.Enabled() {
		t.Error("Enabled() is true by default; webhook ingestion would be live on a " +
			"deployment that never opted in")
	}
}

func TestWebhookVerifyMode_OnEnablesIt(t *testing.T) {
	t.Setenv("WEBHOOK_VERIFY_MODE", "on")

	cfg := &Config{}
	applyWebhookEnv(cfg)

	if cfg.Webhook.VerifyMode != WebhookVerifyOn {
		t.Fatalf("VerifyMode = %q, want %q", cfg.Webhook.VerifyMode, WebhookVerifyOn)
	}
	if !cfg.Webhook.Enabled() {
		t.Error("Enabled() is false with the mode explicitly on")
	}
}

// An unrecognised value must fall back to OFF, not to on. A typo in a deploy
// env ("ON ", "enforce", "true") must not be the thing that exposes an ingress
// endpoint — and it must be loud, because silently ignoring it would leave the
// operator believing webhooks are live when they are not.
func TestWebhookVerifyMode_UnknownValueFailsClosed(t *testing.T) {
	// Note what is NOT in this list: "ON " and other case/whitespace variants of
	// "on". An earlier draft had "ON " here AND in the tolerate-case test below,
	// so the two specs contradicted each other and the implementation could not
	// satisfy both. The contradiction was in the spec, not the code — an
	// operator who typed "ON " meant on, while "enforce" and "true" are someone
	// guessing at an API that does not exist.
	for _, v := range []string{"enforce", "true", "yes", "1", "warn", "garbage", "0", "disabled"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv("WEBHOOK_VERIFY_MODE", v)

			cfg := &Config{}
			applyWebhookEnv(cfg)

			if cfg.Webhook.VerifyMode != WebhookVerifyOff {
				t.Errorf("WEBHOOK_VERIFY_MODE=%q gave VerifyMode %q, want %q. "+
					"Any value that is not exactly \"on\" must fail closed",
					v, cfg.Webhook.VerifyMode, WebhookVerifyOff)
			}
		})
	}
}

// Case and surrounding whitespace are the two mistakes an operator actually
// makes in a .env file, and neither should silently disable the feature they
// just tried to turn on. "ON" and " on " mean on; anything else does not.
func TestWebhookVerifyMode_ToleratesCaseAndSpace(t *testing.T) {
	for _, v := range []string{"on", "ON", "On", " on", "on ", "  ON  "} {
		t.Run(v, func(t *testing.T) {
			t.Setenv("WEBHOOK_VERIFY_MODE", v)

			cfg := &Config{}
			applyWebhookEnv(cfg)

			if cfg.Webhook.VerifyMode != WebhookVerifyOn {
				t.Errorf("WEBHOOK_VERIFY_MODE=%q gave %q, want on — an operator who "+
					"typed this meant to enable it", v, cfg.Webhook.VerifyMode)
			}
		})
	}
}
