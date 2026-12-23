package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
)

const testWebhookSecret = "whsec_billing_state_tests"

var errNotFoundBilling = errors.New("billing subscription not found")

// signFor produces the signature Razorpay would send for this body.
func signFor(body []byte) string {
	mac := hmac.New(sha256.New, []byte(testWebhookSecret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}
