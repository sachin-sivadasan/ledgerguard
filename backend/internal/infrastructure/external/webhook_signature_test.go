package external

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// An empty secret makes the MAC HMAC-SHA256("", body), which any caller can
// compute. The handler is constructed on RAZORPAY_KEY_ID plus two repository
// nil-guards — the webhook secret is NOT among them — and .env.example ships
// it empty, so this was the shipped configuration. Nothing else intervened:
// no middleware, no signature-presence check, no allowlist, no replay guard
// (F102).
//
// CreateCheckout persists the row BEFORE payment and hands the subscription
// id back, so an abandoned checkout supplies everything a forged
// subscription.activated needs. The forgery succeeds.
func TestVerifyWebhookSignature_EmptySecretRejectsEverything(t *testing.T) {
	body := []byte(`{"event":"subscription.activated","payload":{"subscription":{"entity":{"id":"sub_123"}}}}`)

	// Exactly what an attacker computes, knowing only that the secret is empty.
	mac := hmac.New(sha256.New, []byte(""))
	mac.Write(body)
	forged := hex.EncodeToString(mac.Sum(nil))

	if VerifyWebhookSignature(body, forged, "") {
		t.Error("a signature computed with an empty key was accepted — anyone can mint one")
	}
	// And nothing else gets in either.
	if VerifyWebhookSignature(body, "", "") {
		t.Error("an empty signature was accepted against an empty secret")
	}
	if VerifyWebhookSignature(body, "deadbeef", "") {
		t.Error("an arbitrary signature was accepted against an empty secret")
	}
}

// A missing X-Razorpay-Signature header must not pass, whatever the secret.
func TestVerifyWebhookSignature_EmptySignatureRejected(t *testing.T) {
	if VerifyWebhookSignature([]byte(`{}`), "", "a-real-secret") {
		t.Error("an empty signature was accepted against a configured secret")
	}
}

// The real path still works — a correct signature over the real secret.
func TestVerifyWebhookSignature_ValidSignatureAccepted(t *testing.T) {
	const secret = "whsec_a_real_razorpay_secret"
	body := []byte(`{"event":"subscription.charged"}`)

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	good := hex.EncodeToString(mac.Sum(nil))

	if !VerifyWebhookSignature(body, good, secret) {
		t.Error("a correctly signed webhook was rejected")
	}
	if VerifyWebhookSignature(append(body, '!'), good, secret) {
		t.Error("a tampered body was accepted")
	}
	if VerifyWebhookSignature(body, good, "different-secret") {
		t.Error("a signature from a different secret was accepted")
	}
}
