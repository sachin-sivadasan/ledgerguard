package queue

import (
	"context"
	"fmt"
	"strings"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
)

// Decryptor interface for decrypting access tokens
type Decryptor interface {
	Decrypt(ciphertext []byte) ([]byte, error)
}

// ProcessorContext contains the shared context prepared for every processor
type ProcessorContext struct {
	App            *entity.App
	PartnerAccount *entity.PartnerAccount
	AccessToken    string
	OrganizationID string
}

// PrepareProcessorContext performs the common preamble for all non-orchestrator processors:
// app lookup → partner lookup → decrypt token
func PrepareProcessorContext(
	ctx context.Context,
	payload *SyncJobPayload,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
	decryptor Decryptor,
) (*ProcessorContext, error) {
	// Look up the app
	app, err := appRepo.FindByID(ctx, payload.AppID)
	if err != nil {
		return nil, fmt.Errorf("failed to find app %s: %w", payload.AppID, err)
	}

	// A seeded demo app has no Shopify app behind it. Refused here as well as at
	// the enqueue boundary, because a job already sitting in Redis when demo mode
	// was enabled would otherwise still run: it would rebuild the demo's ledger
	// against a stale seeding instant and republish its stores into the read model
	// the public Revenue API serves from. This preamble is shared by the
	// transaction, event and status processors, so one check covers all three.
	if app.IsDemo {
		return nil, fmt.Errorf("app %s is a demo app and cannot be synced", payload.AppID)
	}

	// Look up the partner account
	partnerAccount, err := partnerRepo.FindByID(ctx, payload.PartnerAccountID)
	if err != nil {
		return nil, fmt.Errorf("failed to find partner account %s: %w", payload.PartnerAccountID, err)
	}

	// Decrypt the access token
	tokenBytes, err := decryptor.Decrypt(partnerAccount.EncryptedAccessToken)
	if err != nil {
		return nil, fmt.Errorf("failed to decrypt token: %w", err)
	}

	// Normalize GID casing (Shopify requires "App" not "app"). Replace is a no-op when the
	// lowercase form is absent, so no guard is needed.
	app.PartnerAppID = strings.Replace(app.PartnerAppID, "gid://partners/app/", "gid://partners/App/", 1)

	return &ProcessorContext{
		App:            app,
		PartnerAccount: partnerAccount,
		AccessToken:    string(tokenBytes),
		OrganizationID: partnerAccount.PartnerID,
	}, nil
}
