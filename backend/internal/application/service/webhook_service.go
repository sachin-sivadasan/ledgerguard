package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
	"go.uber.org/zap"
)

// WebhookEvent represents a parsed webhook event from Shopify
type WebhookEvent struct {
	Topic  string // e.g., "app_subscriptions/update", "app/uninstalled"
	ShopID string // Shopify shop GID
	// WebhookID is the delivery id (X-Shopify-Webhook-Id). It is NOT an app
	// identity and must never be used as one.
	//
	// This field was called AppID and documented "Shopify app GID", and no
	// caller ever put an app GID in it: four handlers set the delivery UUID
	// and the generic one set X-Shopify-API-Version. Both webhook handlers
	// then looked an app up by it, against a column holding
	// gid://partners/App/N, so neither could ever match — the uninstall
	// handler's soft delete, lifecycle event and churn notification were all
	// unreachable (F80). Renamed so the mistake cannot be made silently.
	WebhookID string
	// VerifiedAppID is the app the delivery's URL token resolved to (F74).
	//
	// It comes from the verified token and from nowhere else — not from the
	// payload, not from a header. That distinction is the whole of F80: the
	// field that used to sit here was called AppID, was documented "Shopify app
	// GID", and held a per-delivery UUID, so the handlers reading it matched
	// nothing. "Verified" is in the name so the next reader cannot mistake a
	// caller-supplied value for this one.
	//
	// Zero means unverified, and the handlers that consume it must then do
	// NOTHING — they soft-delete stores and fire churn alerts.
	VerifiedAppID uuid.UUID
	Payload       json.RawMessage // Raw event payload
	Timestamp     time.Time
}

// SubscriptionUpdatePayload represents the payload for subscription update webhooks
type SubscriptionUpdatePayload struct {
	ID               string  `json:"admin_graphql_api_id"`
	Name             string  `json:"name"`
	Status           string  `json:"status"` // ACTIVE, CANCELLED, FROZEN, EXPIRED
	CreatedAt        string  `json:"created_at"`
	BillingOn        *string `json:"billing_on"`
	TrialDays        int     `json:"trial_days"`
	Test             bool    `json:"test"`
	CappedAmount     string  `json:"capped_amount"`
	BalanceUsed      float64 `json:"balance_used"`
	BalanceRemaining float64 `json:"balance_remaining"`
	RiskLevel        float64 `json:"risk_level"`
	LineItems        []struct {
		Plan struct {
			PricingDetails struct {
				Interval string `json:"interval"`
			} `json:"pricingDetails"`
		} `json:"plan"`
	} `json:"line_items"`
}

// AppUninstalledPayload represents the payload for app uninstalled webhooks
type AppUninstalledPayload struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	Email           string `json:"email"`
	Domain          string `json:"domain"`
	MyshopifyDomain string `json:"myshopify_domain"`
}

// WebhookService handles webhook event processing
type WebhookService struct {
	subRepo            repository.SubscriptionRepository
	subEventRepo       repository.SubscriptionEventRepository
	appEventRepo       repository.AppEventRepository
	appRepo            repository.AppRepository
	partnerAccountRepo repository.PartnerAccountRepository
	notificationSvc    *NotificationService
	webhookSecrets     map[string]string // app_id -> webhook secret
}

// NewWebhookService creates a new webhook service
func NewWebhookService(
	subRepo repository.SubscriptionRepository,
	appRepo repository.AppRepository,
) *WebhookService {
	return &WebhookService{
		subRepo:        subRepo,
		appRepo:        appRepo,
		webhookSecrets: make(map[string]string),
	}
}

// WithSubscriptionEventRepo adds subscription event repository for lifecycle tracking
func (s *WebhookService) WithSubscriptionEventRepo(repo repository.SubscriptionEventRepository) *WebhookService {
	s.subEventRepo = repo
	return s
}

// WithAppEventRepo adds app event repository for recording install/uninstall events
func (s *WebhookService) WithAppEventRepo(repo repository.AppEventRepository) *WebhookService {
	s.appEventRepo = repo
	return s
}

// WithNotificationService adds notification support for risk state changes
func (s *WebhookService) WithNotificationService(
	partnerRepo repository.PartnerAccountRepository,
	notifSvc *NotificationService,
) *WebhookService {
	s.partnerAccountRepo = partnerRepo
	s.notificationSvc = notifSvc
	return s
}

// RegisterWebhookSecret registers a webhook secret for HMAC validation
func (s *WebhookService) RegisterWebhookSecret(appID, secret string) {
	s.webhookSecrets[appID] = secret
}

// ValidateHMAC validates the webhook HMAC signature
func (s *WebhookService) ValidateHMAC(appID string, body []byte, signature string) bool {
	secret, ok := s.webhookSecrets[appID]
	if !ok {
		zap.L().Warn("No webhook secret registered for app", zap.String("app_id", appID))
		return false
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expectedMAC := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	return hmac.Equal([]byte(expectedMAC), []byte(signature))
}

// ProcessAppInstalled handles app installation webhooks from Partner API.
// Logs the event and records a lifecycle event if a subscription already exists for this shop.
func (s *WebhookService) ProcessAppInstalled(ctx context.Context, event WebhookEvent) error {
	var payload AppUninstalledPayload // Same shop payload structure
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return fmt.Errorf("failed to parse app installed payload: %w", err)
	}

	domain := payload.MyshopifyDomain
	logging.FromContext(ctx).Info("Processing app installed", zap.String("shop", domain))

	apps, err := s.appsForVerifiedEvent(ctx, event)
	if err != nil || len(apps) == 0 {
		logging.FromContext(ctx).Warn("App installed webhook: no verified app", zap.String("shop", domain))
		return nil
	}

	for _, app := range apps {
		// Record install in app_events (always — for both new installs and reinstalls)
		if s.appEventRepo != nil {
			appEvent := entity.NewAppEvent(app.ID, event.ShopID, "RELATIONSHIP_INSTALLED", event.Timestamp, event.Payload)
			if err := s.appEventRepo.UpsertBatch(ctx, []*entity.AppEvent{appEvent}); err != nil {
				logging.FromContext(ctx).Warn("Failed to record app install event", zap.Error(err))
			}
		}

		// Check if a subscription already exists (reinstall case)
		sub, err := s.subRepo.FindByAppIDAndDomain(ctx, app.ID, domain)
		if err != nil {
			logging.FromContext(ctx).Info("App installed (new) — subscription will be created on first sync", zap.String("shop", domain), zap.String("app_id", app.ID.String()))
			continue
		}

		// Existing subscription found — this is a reinstall
		oldStatus := sub.Status
		oldRiskState := sub.RiskState

		// Reactivate if it was previously uninstalled/churned
		if sub.Status == "UNINSTALLED" || sub.Status == "CANCELLED" {
			sub.Status = "PENDING"
			sub.RiskState = valueobject.RiskStateSafe
			sub.UpdatedAt = time.Now().UTC()
			sub.Restore()

			if err := s.subRepo.Upsert(ctx, sub); err != nil {
				logging.FromContext(ctx).Error("Failed to reactivate subscription", zap.String("shop", domain), zap.Error(err))
				continue
			}
		}

		// Record lifecycle event on the subscription
		if s.subEventRepo != nil {
			subEvent := entity.NewSubscriptionEvent(
				sub.ID,
				oldStatus,
				sub.Status,
				oldRiskState,
				sub.RiskState,
				"app_installed",
				"Shop installed the app",
			)
			if err := s.subEventRepo.Create(ctx, subEvent); err != nil {
				logging.FromContext(ctx).Warn("Failed to record install event", zap.Error(err))
			}
		}

		logging.FromContext(ctx).Info("App installed (reinstall)", zap.String("shop", domain), zap.String("previous_status", oldStatus), zap.String("new_status", sub.Status))
	}

	return nil
}

// errWebhookLookupFailed marks a dependency failure, so the callers can tell it
// apart from the two legitimate "nothing to apply" cases.
var errWebhookLookupFailed = errors.New("webhook subscription lookup failed")

// subscriptionForEvent resolves the subscription a webhook names and confirms it
// is for the shop the webhook is about.
//
// FindByShopifyGID resolves by GID alone, and since migration 45 a subscription
// GID is unique only per app, so a GID shared across two apps let one tenant's
// webhook mutate the other's subscription.
//
// The scope is the SHOP DOMAIN, not the app, because a Shopify webhook as
// received here carries no app identity: X-Shopify-Webhook-Id is a per-delivery
// UUID and the generic handler reads X-Shopify-API-Version. An earlier version
// of this check matched event.AppID against apps.partner_app_id and therefore
// matched nothing, which would have silently dropped every subscription-update
// and billing-failure webhook — worse than the bug it fixed. See F74: these
// endpoints verify no HMAC and identify no app, so domain is the only scope
// actually available.
//
// Returns (nil, nil) when there is nothing to apply, and errWebhookLookupFailed
// when the lookup itself failed.
func (s *WebhookService) subscriptionForEvent(ctx context.Context, event WebhookEvent, subscriptionGID string) (*entity.Subscription, error) {
	sub, err := s.subRepo.FindByShopifyGID(ctx, subscriptionGID)
	if err != nil {
		if errors.Is(err, persistence.ErrSubscriptionNotFound) {
			// Ordinary: the subscription may not exist yet.
			return nil, nil
		}
		return nil, fmt.Errorf("%w: %w", errWebhookLookupFailed, err)
	}
	if sub == nil {
		return nil, nil
	}

	// No shop domain on the event means no scope to check against. Treat it as
	// unverifiable rather than silently applying: the generic handler path is
	// the one that omits it.
	if event.ShopID == "" {
		logging.FromContext(ctx).Warn("webhook carries no shop domain; cannot scope the subscription",
			zap.String("subscription_gid", subscriptionGID),
			zap.String("topic", event.Topic))
		return nil, nil
	}

	if !strings.EqualFold(strings.TrimSpace(sub.MyshopifyDomain), strings.TrimSpace(event.ShopID)) {
		logging.FromContext(ctx).Warn("webhook names a subscription for a different shop; ignoring",
			zap.String("subscription_gid", subscriptionGID),
			zap.String("webhook_shop", event.ShopID),
			zap.String("subscription_shop", sub.MyshopifyDomain),
			zap.String("subscription_app_id", sub.AppID.String()))
		return nil, nil
	}

	return sub, nil
}

// ProcessSubscriptionUpdate handles subscription status change webhooks
func (s *WebhookService) ProcessSubscriptionUpdate(ctx context.Context, event WebhookEvent) error {
	var payload SubscriptionUpdatePayload
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return fmt.Errorf("failed to parse subscription update payload: %w", err)
	}

	logging.FromContext(ctx).Info("Processing subscription update", zap.String("subscription_id", payload.ID), zap.String("status", payload.Status))

	// Find subscription by Shopify GID
	sub, err := s.subscriptionForEvent(ctx, event, payload.ID)
	if err != nil {
		// A dependency failed. Surface it rather than acking, so it is not
		// indistinguishable from an absent subscription in the logs.
		return fmt.Errorf("resolve subscription %s: %w", payload.ID, err)
	}
	if sub == nil {
		// Either it does not exist yet, or it is not for this shop. Both are
		// logged inside subscriptionForEvent.
		logging.FromContext(ctx).Warn("no subscription to update for this webhook", zap.String("subscription_id", payload.ID))
		return nil
	}

	oldStatus := sub.Status
	oldRiskState := sub.RiskState

	// payload.Status is an unvalidated external string, and it used to be
	// assigned straight to sub.Status. Shopify's AppSubscription enum is wider
	// than the set we model, so a DECLINED webhook — a payment failure — wrote
	// a status nothing recognised, which then parsed to ACTIVE and read as SAFE
	// (F131). Refusing the write is the safe direction: the subscription keeps
	// the last status we understood, and the next sync reconciles it from
	// events, rather than the column holding a value no classifier can read.
	normalized, ok := valueobject.NormalizeShopifyStatus(payload.Status)
	if !ok {
		logging.FromContext(ctx).Error("subscription webhook carried a status we do not model — refusing to persist it",
			zap.String("subscription_id", payload.ID),
			zap.String("received_status", payload.Status),
			zap.String("kept_status", sub.Status))
		return nil
	}

	sub.Status = string(normalized)
	sub.UpdatedAt = time.Now().UTC()

	// One classifier (ADR-058). This was a hand-rolled switch that mapped
	// FROZEN to TWO_CYCLES_MISSED while the canonical engine maps it to at
	// least ONE_CYCLE_MISSED, so a webhook and a sync disagreed about the same
	// store — and the switch had no default, leaving risk on its previous value
	// while the status changed underneath it (F135).
	sub.RiskState = sub.RiskFromStatusAndTiming(time.Now().UTC())

	// Save updated subscription
	if err := s.subRepo.Upsert(ctx, sub); err != nil {
		return fmt.Errorf("failed to update subscription: %w", err)
	}

	// Record lifecycle event if repository is configured
	if s.subEventRepo != nil && oldStatus != sub.Status {
		subEvent := entity.NewSubscriptionEvent(
			sub.ID,
			oldStatus,
			sub.Status,
			oldRiskState,
			sub.RiskState,
			"webhook",
			"",
		)
		if err := s.subEventRepo.Create(ctx, subEvent); err != nil {
			logging.FromContext(ctx).Warn("Failed to record subscription event", zap.Error(err))
			// Don't fail the webhook processing for event recording failures
		}
	}

	// Send notification if risk state changed
	if oldRiskState != sub.RiskState {
		app, err := s.appRepo.FindByID(ctx, sub.AppID)
		if err == nil && app != nil {
			s.sendRiskChangeNotification(ctx, sub, app, oldRiskState, sub.RiskState)
		}
	}

	logging.FromContext(ctx).Info("Subscription updated", zap.String("subscription_id", payload.ID), zap.String("previous_status", oldStatus), zap.String("new_status", payload.Status))
	return nil
}

// appGIDFromWebhook returns the Shopify app GID a webhook belongs to.
//
// There isn't one. Shopify's webhook headers carry the shop domain, the topic,
// the delivery id and the API version — no app identity — and the payload does
// not carry it either. Both callers below need it to scope their write to the
// right app, and both previously passed the DELIVERY ID, matching nothing
// (F80). They are therefore inert, and this function exists to say so in one
// place instead of leaving two lookups that look like they work.
//
// Resolving by shop domain alone is NOT a fix: one shop can have installed
// apps belonging to several partner accounts, so soft-deleting every
// subscription for a domain would be a cross-tenant write. Giving webhooks a
// real app identity is F74, and it needs a product decision (per-app webhook
// URL, or a registration that records which app a URL serves).
// appsForVerifiedEvent resolves the ONE app a verified delivery names.
//
// Replaces appGIDFromWebhook, which returned "" and logged that the handler
// could not act — the honest placeholder that kept the install and uninstall
// paths inert for the whole of F80's life. The app identity now travels in the
// delivery URL as a token (F74, ADR-063) and arrives here already verified.
//
// Returns a slice because both callers loop, and because the shape records
// something worth keeping: they used to call FindAllByPartnerAppID, which
// returns every app sharing a partner_app_id ACROSS ACCOUNTS. That was a
// tenant-isolation hazard which never fired only because the lookup never
// matched anything. One verified app is the correct answer and the loop now
// runs at most once.
//
// An unverified event resolves to nothing, loudly. These handlers soft-delete
// subscriptions and fire churn notifications, so "we could not tell which app"
// must never become "act on all of them".
func (s *WebhookService) appsForVerifiedEvent(ctx context.Context, event WebhookEvent) ([]*entity.App, error) {
	if event.VerifiedAppID == uuid.Nil {
		logging.FromContext(ctx).Warn("webhook delivery carries no verified app; this handler will not act",
			zap.String("topic", event.Topic),
			zap.String("shop", event.ShopID),
			zap.String("reason", "no app identity on the event — the URL token is the only source (F74)"))
		return nil, nil
	}

	app, err := s.appRepo.FindByID(ctx, event.VerifiedAppID)
	if err != nil || app == nil {
		logging.FromContext(ctx).Warn("verified app id does not resolve to an app",
			zap.String("app_id", event.VerifiedAppID.String()),
			zap.String("topic", event.Topic),
			zap.Error(err))
		return nil, nil
	}
	return []*entity.App{app}, nil
}

// ProcessAppUninstalled handles app uninstallation webhooks
func (s *WebhookService) ProcessAppUninstalled(ctx context.Context, event WebhookEvent) error {
	var payload AppUninstalledPayload
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return fmt.Errorf("failed to parse app uninstalled payload: %w", err)
	}

	logging.FromContext(ctx).Info("Processing app uninstalled", zap.String("shop", payload.MyshopifyDomain))

	apps, err := s.appsForVerifiedEvent(ctx, event)
	if err != nil {
		logging.FromContext(ctx).Error("Failed to resolve the verified app", zap.Error(err))
		return nil
	}

	// Find and soft-delete subscriptions for this shop across all apps
	for _, app := range apps {
		sub, err := s.subRepo.FindByAppIDAndDomain(ctx, app.ID, payload.MyshopifyDomain)
		if err != nil {
			continue // Subscription might not exist
		}

		oldStatus := sub.Status
		oldRiskState := sub.RiskState

		// Mark as uninstalled and churned
		sub.Status = "UNINSTALLED"
		sub.RiskState = valueobject.RiskStateChurned
		sub.UpdatedAt = time.Now().UTC()

		// Soft delete the subscription
		sub.SoftDelete()

		if err := s.subRepo.Upsert(ctx, sub); err != nil {
			logging.FromContext(ctx).Error("Failed to update subscription", zap.String("shop", payload.MyshopifyDomain), zap.Error(err))
			continue
		}

		// Record lifecycle event
		if s.subEventRepo != nil {
			subEvent := entity.NewSubscriptionEvent(
				sub.ID,
				oldStatus,
				"UNINSTALLED",
				oldRiskState,
				valueobject.RiskStateChurned,
				"app_uninstalled",
				"Shop uninstalled the app",
			)
			if err := s.subEventRepo.Create(ctx, subEvent); err != nil {
				logging.FromContext(ctx).Warn("Failed to record subscription event", zap.Error(err))
			}
		}

		// Send notification for app uninstall (risk changed to churned)
		if oldRiskState != valueobject.RiskStateChurned {
			s.sendRiskChangeNotification(ctx, sub, app, oldRiskState, valueobject.RiskStateChurned)
		}

		logging.FromContext(ctx).Info("Subscription soft-deleted", zap.String("shop", payload.MyshopifyDomain))
	}

	return nil
}

// ProcessBillingFailure handles billing attempt failure webhooks
func (s *WebhookService) ProcessBillingFailure(ctx context.Context, event WebhookEvent) error {
	// Parse billing failure payload
	var payload struct {
		ID             string `json:"admin_graphql_api_id"`
		SubscriptionID string `json:"subscription_contract_id"`
		ErrorCode      string `json:"error_code"`
		ErrorMessage   string `json:"error_message"`
		Ready          bool   `json:"ready"`
		CompletedAt    string `json:"completed_at"`
	}

	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return fmt.Errorf("failed to parse billing failure payload: %w", err)
	}

	logging.FromContext(ctx).Info("Processing billing failure", zap.String("subscription_id", payload.SubscriptionID), zap.String("error_code", payload.ErrorCode))

	// Find subscription
	sub, err := s.subscriptionForEvent(ctx, event, payload.SubscriptionID)
	if err != nil {
		return fmt.Errorf("resolve subscription %s: %w", payload.SubscriptionID, err)
	}
	if sub == nil {
		logging.FromContext(ctx).Warn("no subscription to escalate for this webhook", zap.String("subscription_id", payload.SubscriptionID))
		return nil
	}

	oldStatus := sub.Status
	oldRiskState := sub.RiskState

	// A billing failure IS what FROZEN means, so record it as a status and let
	// the one classifier decide the risk (ADR-058).
	//
	// This was a ladder over the CURRENT risk state — SAFE→ONE_CYCLE_MISSED→
	// TWO_CYCLES_MISSED→CHURNED, one rung per delivery. Shopify's dunning emits
	// several failure events for a single declined card, so three of them
	// churned a paying customer: 60 days before the canonical rule would, and
	// against the 30-day grace that exists to absorb exactly that retry window
	// (entity/subscription.go:178). It is the F135 defect surviving in the
	// sibling handler, and F146 is its number.
	//
	// The difference that matters is idempotence. A classifier gives the same
	// answer however many times it runs; a transition does not. Repetition is
	// not an edge case on an at-least-once channel with no dedup — it is the
	// normal case — and each state change fires a churn notification and writes
	// a subscription_events row, neither of which any sync retracts.
	//
	// Why the STATUS write and not the classifier alone: for an ACTIVE store
	// that is not yet due, the classifier answers SAFE on timing alone, so
	// without this line the handler would silently DOWNGRADE the risk it was
	// called to raise. The status column is what carries the payment-failure
	// fact, and FROZEN takes whichever of status and timing is worse — so a
	// store genuinely long overdue is still CHURNED.
	//
	// Asymmetry, recorded in future.md: there is no unfreeze handler here. A
	// recovered card is reconciled by ApplyEventStatus on the next sync, not by
	// a webhook. Mantle's Partner-API model handles FROZEN/UNFROZEN as a pair.
	sub.Status = string(valueobject.SubscriptionStatusFrozen)
	sub.RiskState = sub.RiskFromStatusAndTiming(time.Now().UTC())
	sub.UpdatedAt = time.Now().UTC()

	if err := s.subRepo.Upsert(ctx, sub); err != nil {
		return fmt.Errorf("failed to update subscription: %w", err)
	}

	// Record billing failure event.
	//
	// Gated on EITHER field changing. It used to be risk-only, and with the
	// classifier in place the common first delivery moves ACTIVE→FROZEN while
	// risk was already ONE_CYCLE_MISSED — a real transition the audit trail
	// would otherwise have dropped.
	if s.subEventRepo != nil && (oldRiskState != sub.RiskState || oldStatus != sub.Status) {
		reason := fmt.Sprintf("Billing failure: %s - %s", payload.ErrorCode, payload.ErrorMessage)
		subEvent := entity.NewSubscriptionEvent(
			sub.ID,
			oldStatus,
			sub.Status,
			oldRiskState,
			sub.RiskState,
			"billing_failure",
			reason,
		)
		if err := s.subEventRepo.Create(ctx, subEvent); err != nil {
			logging.FromContext(ctx).Warn("Failed to record billing failure event", zap.Error(err))
		}
	}

	// Send notification for billing failure risk escalation
	if oldRiskState != sub.RiskState {
		app, err := s.appRepo.FindByID(ctx, sub.AppID)
		if err == nil && app != nil {
			s.sendRiskChangeNotification(ctx, sub, app, oldRiskState, sub.RiskState)
		}
	}

	logging.FromContext(ctx).Info("Subscription risk escalated due to billing failure",
		zap.String("subscription_id", payload.SubscriptionID), zap.String("previous_risk", oldRiskState.String()), zap.String("new_risk", sub.RiskState.String()))
	return nil
}

// ProcessEvent routes webhook events to appropriate handlers
func (s *WebhookService) ProcessEvent(ctx context.Context, event WebhookEvent) error {
	switch event.Topic {
	case "app/installed":
		return s.ProcessAppInstalled(ctx, event)
	case "app_subscriptions/update":
		return s.ProcessSubscriptionUpdate(ctx, event)
	case "app/uninstalled":
		return s.ProcessAppUninstalled(ctx, event)
	case "subscription_billing_attempts/failure":
		return s.ProcessBillingFailure(ctx, event)
	default:
		logging.FromContext(ctx).Warn("Unhandled webhook topic", zap.String("topic", event.Topic))
		return nil
	}
}

// sendRiskChangeNotification sends a critical alert when risk state changes
func (s *WebhookService) sendRiskChangeNotification(
	ctx context.Context,
	sub *entity.Subscription,
	app *entity.App,
	oldRiskState valueobject.RiskState,
	newRiskState valueobject.RiskState,
) {
	// Skip if notification service not configured
	if s.notificationSvc == nil || s.partnerAccountRepo == nil {
		return
	}

	// Only notify on actual risk state changes
	if oldRiskState == newRiskState {
		return
	}

	// Resolve user ID: Subscription -> App -> PartnerAccount -> UserID
	partnerAccount, err := s.partnerAccountRepo.FindByID(ctx, app.PartnerAccountID)
	if err != nil {
		logging.FromContext(ctx).Error("Failed to find partner account for notification", zap.Error(err))
		return
	}

	// Send critical alert
	if err := s.notificationSvc.SendCriticalAlert(
		ctx,
		partnerAccount.UserID,
		app.ID,
		sub.ID,
		app.Name,
		sub.MyshopifyDomain,
		oldRiskState,
		newRiskState,
	); err != nil {
		logging.FromContext(ctx).Error("Failed to send risk change notification", zap.Error(err))
	}
}
