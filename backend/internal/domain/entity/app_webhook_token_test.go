package entity

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// The webhook URL token is both the app's identity and its credential (F74),
// so the two properties that matter are: the plaintext is never stored, and a
// token resolves to exactly one app.
func TestMintWebhookToken_StoresOnlyTheHash(t *testing.T) {
	app := &App{ID: uuid.New(), Name: "Test"}

	plaintext, err := app.MintWebhookToken()
	if err != nil {
		t.Fatalf("MintWebhookToken: %v", err)
	}

	if plaintext == "" {
		t.Fatal("no plaintext returned; the caller has nothing to show the developer and the token is unrecoverable")
	}
	if app.WebhookTokenHash == "" {
		t.Fatal("no hash stored; the endpoint would have nothing to resolve against")
	}
	if strings.Contains(app.WebhookTokenHash, plaintext) {
		t.Error("the stored hash contains the plaintext. The token travels in a URL that " +
			"response_logger.go writes to the log store, so a recoverable token in the " +
			"database plus a logged path is the whole credential, twice over")
	}
	if app.WebhookTokenHash == plaintext {
		t.Error("hash == plaintext: the column is holding the credential itself")
	}
	if len(app.WebhookTokenHash) != 64 {
		t.Errorf("hash is %d chars, want 64 (hex SHA-256) — the column is VARCHAR(64) "+
			"and a longer value would be silently truncated or rejected by Postgres",
			len(app.WebhookTokenHash))
	}
}

func TestMintWebhookToken_IsUnguessable(t *testing.T) {
	seen := map[string]bool{}
	const n = 200
	for i := 0; i < n; i++ {
		app := &App{ID: uuid.New()}
		tok, err := app.MintWebhookToken()
		if err != nil {
			t.Fatalf("MintWebhookToken: %v", err)
		}
		if len(tok) < 32 {
			t.Fatalf("token is %d chars; too short to resist guessing when it is the only "+
				"thing standing between a delivery and a write", len(tok))
		}
		if seen[tok] {
			t.Fatalf("token collision after %d mints — not random", i+1)
		}
		seen[tok] = true
	}
	if len(seen) != n {
		t.Fatalf("only %d distinct tokens from %d mints", len(seen), n)
	}
}

// Re-minting must invalidate the old token, or revocation is impossible: the
// only way to stop a leaked URL is to replace it.
func TestMintWebhookToken_ReplacesThePreviousToken(t *testing.T) {
	app := &App{ID: uuid.New()}

	first, _ := app.MintWebhookToken()
	firstHash := app.WebhookTokenHash

	second, _ := app.MintWebhookToken()

	if first == second {
		t.Error("re-mint returned the same token; a leaked URL could never be revoked")
	}
	if app.WebhookTokenHash == firstHash {
		t.Error("re-mint left the old hash in place, so the OLD url still works — " +
			"revocation that does not revoke")
	}
}

// Hashing must be deterministic, or the lookup can never match what was minted.
func TestHashWebhookToken_MatchesWhatMintStored(t *testing.T) {
	app := &App{ID: uuid.New()}
	plaintext, _ := app.MintWebhookToken()

	if got := HashWebhookToken(plaintext); got != app.WebhookTokenHash {
		t.Errorf("HashWebhookToken(plaintext) = %s, stored = %s — the resolver would never "+
			"find the app that minted the token", got, app.WebhookTokenHash)
	}
	if HashWebhookToken("") != "" {
		t.Error("an empty token must hash to empty, not to the SHA-256 of the empty string — " +
			"otherwise a request with no token resolves to whichever app happens to hold that hash")
	}
}

// WebhooksEnabled is the per-app switch: there is no separate flag, and a NULL
// hash means the endpoint cannot resolve an app at all.
func TestWebhooksEnabled_FollowsTheToken(t *testing.T) {
	app := &App{ID: uuid.New()}
	if app.WebhooksEnabled() {
		t.Error("a freshly created app reports webhooks enabled; the default must be off")
	}
	if _, err := app.MintWebhookToken(); err != nil {
		t.Fatal(err)
	}
	if !app.WebhooksEnabled() {
		t.Error("minting a token did not enable webhooks, so nothing turns the feature on")
	}
}
