package crypto

import (
	"strings"
	"testing"
)

// Restoring §5's dump and then generating a FRESH ENCRYPTION_MASTER_KEY — as
// the DR runbook instructed — leaves every partner_accounts row in place and
// permanently undecryptable. There is no rotation or re-encryption path; the
// only recovery is the user re-pasting their Shopify Partner token.
//
// GCM authenticates, so a wrong key and a corrupt ciphertext are
// indistinguishable by construction. The error therefore has to name the
// likely cause, because the symptom — every sync failing — points nowhere
// near the key (F87).
func TestDecrypt_WrongKeyErrorNamesTheKey(t *testing.T) {
	const plaintext = "shppa_partner_api_token"

	original, err := NewAESEncryptor([]byte(strings.Repeat("a", 32)))
	if err != nil {
		t.Fatalf("NewAESEncryptor: %v", err)
	}
	ciphertext, err := original.Encrypt([]byte(plaintext))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	// Same shape, different value — exactly what "generate a fresh key" produces.
	fresh, err := NewAESEncryptor([]byte(strings.Repeat("b", 32)))
	if err != nil {
		t.Fatalf("NewAESEncryptor: %v", err)
	}

	if _, err := fresh.Decrypt(ciphertext); err == nil {
		t.Fatal("a different key decrypted the ciphertext")
	} else {
		msg := strings.ToLower(err.Error())
		if !strings.Contains(msg, "encryption_master_key") {
			t.Errorf("error = %q; it must name ENCRYPTION_MASTER_KEY — the operator's symptom is that every sync fails, which points nowhere near the key", err)
		}
		if !strings.Contains(msg, "restor") {
			t.Errorf("error = %q; it should mention the restore case, which is the only way this happens in practice", err)
		}
	}

	// The right key still works, and still returns the plaintext.
	got, err := original.Decrypt(ciphertext)
	if err != nil {
		t.Fatalf("the original key failed: %v", err)
	}
	if string(got) != plaintext {
		t.Errorf("round-trip = %q, want %q", got, plaintext)
	}
}
