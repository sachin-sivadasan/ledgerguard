package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	domainservice "github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/external"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"go.uber.org/zap"
)

// BillingService handles B2B subscription billing via Razorpay.
type BillingService struct {
	razorpayClient *external.RazorpayClient
	billingRepo    repository.BillingSubscriptionRepository
	userRepo       repository.UserRepository
	webhookSecret  string
	starterPlanID  string
	proPlanID      string
	tracker        domainservice.EventTracker
	auditSvc       *AuditService

	// memberRepo/orgRepo: see SetOrgEntitlementSync.
	memberRepo repository.MemberRepository
	orgRepo    repository.OrganizationRepository
}

// SetTracker sets the event tracker for billing lifecycle events.
func (s *BillingService) SetTracker(t domainservice.EventTracker) {
	s.tracker = t
}

// SetAuditService wires the audit log so a Razorpay-driven plan tier change
// gets recorded. Optional and nil-checked, same pattern as SetTracker above —
// every existing construction site keeps compiling without wiring this up.
func (s *BillingService) SetAuditService(a *AuditService) {
	s.auditSvc = a
}

// SetOrgEntitlementSync wires the org repositories so a plan-tier write also
// updates the organization(s) this user OWNS (F29).
//
// ADR-034 is explicit: "Plan tier moves from `users` to `organizations` table
// (after backfill)". Every org-scoped gate already reads organization.PlanTier
// (handler/app.go's app-limit check, handler/metrics.go's portfolio-view
// gate) — organizations is the authoritative column for entitlements that are
// shared across an org's members (apps, webhooks, SSO). users.PlanTier is the
// leftover write from before that migration: updateUserPlanTier kept writing
// it, nothing was ever added to also write organizations, and the one
// remaining reader of users.PlanTier is the single-user AI-insights gate
// (ai_insight_service.go). A paid upgrade therefore flipped the AI-insights
// gate and nothing else — every org-scoped entitlement stayed on whatever
// tier the org was created with.
//
// The checkout/webhook path carries only a userID, never an org — CreateCheckout
// has no org parameter and RequireOrg is not applied to /billing/* routes — so
// there is no single "the org this payment is for" to read off the request.
// What IS unambiguous: auth.go auto-provisions exactly one organization per
// new user, with that user as OWNER, at signup (CreateOrganization in the
// new-user branch) — so "the org(s) this user owns" is a real, bounded set
// derived from org membership, not a guess. Updating ONLY orgs where this
// user holds OrgRoleOwner is the safe direction: it can only grant
// entitlement to organizations this paying user controls, never to an org
// they merely belong to (ADMIN/VIEWER) that someone else owns — which is the
// "could grant entitlements nobody paid for" failure mode this fix must not
// reintroduce from the other side.
//
// Optional and nil-checked, same pattern as SetTracker/SetAuditService above:
// every existing construction site keeps compiling without wiring this up,
// and in that unwired state the defect is merely unchanged, not worsened.
func (s *BillingService) SetOrgEntitlementSync(memberRepo repository.MemberRepository, orgRepo repository.OrganizationRepository) {
	s.memberRepo = memberRepo
	s.orgRepo = orgRepo
}

// NewBillingService creates a new BillingService.
func NewBillingService(
	razorpayClient *external.RazorpayClient,
	billingRepo repository.BillingSubscriptionRepository,
	userRepo repository.UserRepository,
	webhookSecret string,
	starterPlanID string,
	proPlanID string,
) *BillingService {
	return &BillingService{
		razorpayClient: razorpayClient,
		billingRepo:    billingRepo,
		userRepo:       userRepo,
		webhookSecret:  webhookSecret,
		starterPlanID:  starterPlanID,
		proPlanID:      proPlanID,
	}
}

// CheckoutResult contains the result of creating a checkout session.
type CheckoutResult struct {
	SubscriptionID string `json:"subscription_id"`
	ShortURL       string `json:"short_url"`
}

// BillingStatus contains the current billing status for a user.
type BillingStatus struct {
	Plan               string     `json:"plan"`
	Status             string     `json:"status"`
	AmountCents        int        `json:"amount_cents"`
	Currency           string     `json:"currency"`
	CurrentPeriodStart *time.Time `json:"current_period_start,omitempty"`
	CurrentPeriodEnd   *time.Time `json:"current_period_end,omitempty"`
	ShortURL           string     `json:"short_url,omitempty"`
}

// CreateCheckout creates a Razorpay subscription and returns the hosted checkout URL.
func (s *BillingService) CreateCheckout(ctx context.Context, userID uuid.UUID, plan valueobject.BillingPlan) (*CheckoutResult, error) {
	if !plan.IsValid() {
		return nil, fmt.Errorf("invalid billing plan: %s", plan)
	}

	// Look up user for email
	user, err := s.userRepo.FindByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("find user: %w", err)
	}

	// Reuse existing Razorpay customer ID if available, otherwise create one
	var customerID string
	existingSubs, _ := s.billingRepo.FindByUserID(ctx, userID)
	if len(existingSubs) > 0 {
		customerID = existingSubs[0].RazorpayCustomerID
	}
	if customerID == "" {
		cust, err := s.razorpayClient.CreateCustomer(ctx, external.CreateCustomerRequest{
			Name:  user.Email,
			Email: user.Email,
		})
		if err != nil {
			return nil, fmt.Errorf("create razorpay customer: %w", err)
		}
		customerID = cust.ID
	}

	// Map plan to Razorpay plan ID
	razorpayPlanID := s.planIDForPlan(plan)
	if razorpayPlanID == "" {
		return nil, fmt.Errorf("no razorpay plan ID configured for plan: %s", plan)
	}

	// Create Razorpay subscription
	sub, err := s.razorpayClient.CreateSubscription(ctx, external.CreateSubscriptionRequest{
		PlanID:         razorpayPlanID,
		CustomerID:     customerID,
		TotalCount:     120, // 10 years of monthly billing
		CustomerNotify: 1,   // required for hosted checkout page
	})
	if err != nil {
		return nil, fmt.Errorf("create razorpay subscription: %w", err)
	}

	// Persist billing subscription
	bs := entity.NewBillingSubscription(
		userID,
		sub.ID,
		razorpayPlanID,
		customerID,
		plan,
		sub.ShortURL,
	)
	if err := s.billingRepo.Create(ctx, bs); err != nil {
		return nil, fmt.Errorf("save billing subscription: %w", err)
	}

	if s.tracker != nil {
		s.tracker.Track(ctx, userID.String(), "billing_subscription_created", domainservice.EventProperties{
			"plan":   string(plan),
			"amount": bs.AmountCents,
		})
	}

	return &CheckoutResult{
		SubscriptionID: sub.ID,
		ShortURL:       sub.ShortURL,
	}, nil
}

// GetBillingStatus returns the current billing status for a user.
func (s *BillingService) GetBillingStatus(ctx context.Context, userID uuid.UUID) (*BillingStatus, error) {
	bs, err := s.billingRepo.FindActiveByUserID(ctx, userID)
	if err != nil {
		// No ACTIVE subscription. That is not the same as no subscription:
		// FindActiveByUserID filters status = 'ACTIVE', so a HALTED or PENDING
		// payer fell through here and was told they had never subscribed — no
		// status, no amount, and nothing to retry from — while /api/v1/me
		// still reported their paid tier (F105).
		if subs, listErr := s.billingRepo.FindByUserID(ctx, userID); listErr == nil && len(subs) > 0 {
			// Newest first (ORDER BY created_at DESC).
			latest := subs[0]
			return &BillingStatus{
				Plan:               latest.Plan.String(),
				Status:             latest.Status.String(),
				AmountCents:        latest.AmountCents,
				Currency:           latest.Currency,
				CurrentPeriodStart: latest.CurrentPeriodStart,
				CurrentPeriodEnd:   latest.CurrentPeriodEnd,
				ShortURL:           latest.ShortURL,
			}, nil
		}

		// Genuinely no subscription.
		return &BillingStatus{
			Plan:   "FREE",
			Status: "NONE",
		}, nil
	}

	return &BillingStatus{
		Plan:               bs.Plan.String(),
		Status:             bs.Status.String(),
		AmountCents:        bs.AmountCents,
		Currency:           bs.Currency,
		CurrentPeriodStart: bs.CurrentPeriodStart,
		CurrentPeriodEnd:   bs.CurrentPeriodEnd,
		ShortURL:           bs.ShortURL,
	}, nil
}

// RazorpayWebhookPayload represents the top-level Razorpay webhook event.
type RazorpayWebhookPayload struct {
	Event   string          `json:"event"`
	Payload json.RawMessage `json:"payload"`
}

// RazorpaySubscriptionPayload is the subscription entity nested in the webhook payload.
type RazorpaySubscriptionPayload struct {
	Subscription struct {
		Entity external.RazorpaySubscription `json:"entity"`
	} `json:"subscription"`
}

// subscriptionEvents are the Razorpay events whose payload carries a
// `subscription` entity. Anything else — payment- and refund-level events —
// has no subscription to look up.
//
// Kept beside the switch in HandleWebhookEvent deliberately: the two must
// agree, and the switch's default branch exists to make a disagreement
// visible.
var subscriptionEvents = map[string]bool{
	"subscription.activated": true,
	"subscription.charged":   true,
	"subscription.pending":   true,
	"subscription.halted":    true,
	"subscription.cancelled": true,
	"subscription.completed": true,
}

func isSubscriptionEvent(event string) bool { return subscriptionEvents[event] }

// VerifySignature checks the raw HMAC-SHA256 signature of a Razorpay webhook
// body against the configured secret.
//
// Exposed so BillingHandler can gate ClaimDelivery on it: the service is the
// one holding webhookSecret, but ENFORCING the order — verify, then claim —
// is the handler's job, because the claim lives at the HTTP layer
// (processed_webhooks has no notion of a webhook body). POST
// /webhooks/razorpay is unauthenticated and unrate-limited; without this
// check running before ClaimDelivery, any caller who guesses or learns a
// real delivery id could pre-claim it — a denial-of-service against the
// genuine delivery, not merely an unauthenticated write to a table with no
// bound but its pruner.
func (s *BillingService) VerifySignature(body []byte, signature string) bool {
	return external.VerifyWebhookSignature(body, signature, s.webhookSecret)
}

// HandleWebhookEvent verifies the webhook signature and routes to the appropriate handler.
//
// A returned error means THIS DELIVERY WAS NOT APPLIED and must be retried:
// every write the routed handler performs (the billing_subscriptions row,
// the user's plan_tier) propagates its repository failure up through here.
// It used to swallow them — a logged-and-ignored UpdatePlanTier failure on
// subscription.activated left a paying user on plan_tier=free permanently,
// with no audit row (the audit write is downstream of the failed update) and
// one log line, because the handler had already committed the dedupe claim
// and answered 200 (F-PR183-C1).
//
// Errors that are NOT retryable stay nil on purpose: an unparseable body, an
// event type we do not route, and a subscription id we have never heard of
// will all fail identically on every retry.
//
// deliveryID is the provider's own id for this delivery (X-Razorpay-Event-Id
// at the HTTP layer). It is threaded all the way down to updateUserPlanTier
// purely so the audit entry it writes can name which delivery caused the
// change — deduping is already decided before this function is ever called
// (the handler claims the delivery first), so deliveryID here is for the
// record, not for a second dedupe check.
func (s *BillingService) HandleWebhookEvent(ctx context.Context, body []byte, signature string, deliveryID string) error {
	if !s.VerifySignature(body, signature) {
		return fmt.Errorf("invalid webhook signature")
	}

	var event RazorpayWebhookPayload
	if err := json.Unmarshal(body, &event); err != nil {
		logging.FromContext(ctx).Error("Failed to parse billing webhook event", zap.Error(err))
		return nil
	}

	// Decide on the event type BEFORE unmarshalling a subscription.
	//
	// This used to unmarshal first, so a payment-level payload — which has no
	// `subscription` key at all (refund.created, payment.captured,
	// payment.failed) — produced an empty id, missed the lookup, and exited at
	// "Billing subscription not found". Every such event stopped there,
	// indistinguishable from a webhook naming a subscription we do not have
	// (F108).
	//
	// Refunds and chargebacks are still not RECORDED: there is no column, no
	// table and no entity field for them. That needs a migration and is
	// recorded in future.md. What this fixes is the silence.
	if !isSubscriptionEvent(event.Event) {
		logging.FromContext(ctx).Warn("billing webhook event type is not handled",
			zap.String("event", event.Event),
			zap.String("note", "no handler for this event type; this is NOT a missing subscription"))
		return nil
	}

	var subPayload RazorpaySubscriptionPayload
	if err := json.Unmarshal(event.Payload, &subPayload); err != nil {
		logging.FromContext(ctx).Error("Failed to parse billing webhook subscription payload", zap.String("event", event.Event), zap.Error(err))
		return nil
	}

	razorpaySub := subPayload.Subscription.Entity
	logging.FromContext(ctx).Info("Processing billing webhook", zap.String("event", event.Event), zap.String("razorpay_subscription_id", razorpaySub.ID))

	bs, err := s.billingRepo.FindByRazorpaySubscriptionID(ctx, razorpaySub.ID)
	if err != nil {
		logging.FromContext(ctx).Warn("Billing subscription not found", zap.String("razorpay_subscription_id", razorpaySub.ID), zap.Error(err))
		return nil
	}

	switch event.Event {
	case "subscription.activated":
		return s.handleActivated(ctx, bs, razorpaySub, deliveryID)
	case "subscription.charged":
		return s.handleCharged(ctx, bs, razorpaySub, deliveryID)
	case "subscription.pending":
		return s.handlePending(ctx, bs)
	case "subscription.halted":
		return s.handleHalted(ctx, bs)
	case "subscription.cancelled":
		return s.handleCancelled(ctx, bs, deliveryID)
	case "subscription.completed":
		return s.handleCompleted(ctx, bs, deliveryID)
	default:
		// Unreachable while isSubscriptionEvent and this switch agree; kept so
		// that adding one without the other is visible rather than silent.
		logging.FromContext(ctx).Warn("Unhandled billing webhook event type", zap.String("event", event.Event))
	}

	return nil
}

func (s *BillingService) handleActivated(ctx context.Context, bs *entity.BillingSubscription, rzpSub external.RazorpaySubscription, deliveryID string) error {
	periodStart, periodEnd := extractPeriod(rzpSub)
	bs.Activate(periodStart, periodEnd)

	if err := s.billingRepo.Update(ctx, bs); err != nil {
		logging.FromContext(ctx).Error("Failed to update billing subscription on activation", zap.String("subscription_id", bs.ID.String()), zap.Error(err))
		return fmt.Errorf("activate billing subscription %s: %w", bs.ID, err)
	}

	if s.tracker != nil {
		s.tracker.Track(ctx, bs.UserID.String(), "billing_activated", domainservice.EventProperties{
			"plan": string(bs.Plan),
		})
	}

	// Update user's plan tier
	return s.updateUserPlanTier(ctx, bs.UserID, bs.MapToPlanTier(), deliveryID)
}

func (s *BillingService) handleCharged(ctx context.Context, bs *entity.BillingSubscription, rzpSub external.RazorpaySubscription, deliveryID string) error {
	periodStart, periodEnd := extractPeriod(rzpSub)
	wasHalted := bs.Status == valueobject.BillingSubscriptionStatusHalted

	// A successful charge is proof the subscription is live, so this ACTIVATES
	// rather than only moving the period.
	//
	// It used to call UpdatePeriod alone, and ACTIVE was assigned in exactly
	// one place tree-wide — reachable only from subscription.activated. So a
	// payer whose card failed and then recovered stayed HALTED forever, and
	// GetBillingStatus (which filtered status = 'ACTIVE') told them they had
	// never subscribed, while /api/v1/me still reported their paid tier and
	// /admin/billing reported HALTED: three surfaces, three answers (F105).
	bs.Activate(periodStart, periodEnd)

	if err := s.billingRepo.Update(ctx, bs); err != nil {
		logging.FromContext(ctx).Error("Failed to update billing subscription on charge", zap.String("subscription_id", bs.ID.String()), zap.Error(err))
		return fmt.Errorf("charge billing subscription %s: %w", bs.ID, err)
	}

	if wasHalted {
		logging.FromContext(ctx).Info("billing subscription recovered from HALTED on a successful charge",
			zap.String("subscription_id", bs.ID.String()), zap.String("plan", string(bs.Plan)))
		if s.tracker != nil {
			s.tracker.Track(ctx, bs.UserID.String(), "billing_recovered", domainservice.EventProperties{
				"plan": string(bs.Plan),
			})
		}
	}

	// Re-assert entitlement. Harmless when it never lapsed, and necessary when
	// a future change makes HALTED downgrade.
	return s.updateUserPlanTier(ctx, bs.UserID, bs.MapToPlanTier(), deliveryID)
}

func (s *BillingService) handleCompleted(ctx context.Context, bs *entity.BillingSubscription, deliveryID string) error {
	// subscription.completed was not among the routed events and nothing
	// assigned COMPLETED anywhere, so a subscription that ran its course hit
	// the "unhandled" branch and the row stayed ACTIVE and entitled. Razorpay
	// subscriptions are created with TotalCount: 120, so this arrives
	// eventually for any subscription that is never cancelled (F106).
	bs.Complete()
	if err := s.billingRepo.Update(ctx, bs); err != nil {
		logging.FromContext(ctx).Error("Failed to update billing subscription to completed", zap.String("subscription_id", bs.ID.String()), zap.Error(err))
		return fmt.Errorf("complete billing subscription %s: %w", bs.ID, err)
	}

	if s.tracker != nil {
		s.tracker.Track(ctx, bs.UserID.String(), "billing_completed", domainservice.EventProperties{
			"plan": string(bs.Plan),
		})
	}

	// A completed subscription entitles nothing further — same as cancelled.
	return s.updateUserPlanTier(ctx, bs.UserID, valueobject.PlanTierFree, deliveryID)
}

func (s *BillingService) handlePending(ctx context.Context, bs *entity.BillingSubscription) error {
	bs.MarkPending()
	if err := s.billingRepo.Update(ctx, bs); err != nil {
		logging.FromContext(ctx).Error("Failed to update billing subscription to pending", zap.String("subscription_id", bs.ID.String()), zap.Error(err))
		return fmt.Errorf("mark billing subscription %s pending: %w", bs.ID, err)
	}
	return nil
}

func (s *BillingService) handleHalted(ctx context.Context, bs *entity.BillingSubscription) error {
	bs.Halt()
	if err := s.billingRepo.Update(ctx, bs); err != nil {
		logging.FromContext(ctx).Error("Failed to update billing subscription to halted", zap.String("subscription_id", bs.ID.String()), zap.Error(err))
		return fmt.Errorf("halt billing subscription %s: %w", bs.ID, err)
	}

	if s.tracker != nil {
		s.tracker.Track(ctx, bs.UserID.String(), "billing_payment_failed", domainservice.EventProperties{
			"plan": string(bs.Plan),
		})
	}
	return nil
}

func (s *BillingService) handleCancelled(ctx context.Context, bs *entity.BillingSubscription, deliveryID string) error {
	bs.Cancel()
	if err := s.billingRepo.Update(ctx, bs); err != nil {
		logging.FromContext(ctx).Error("Failed to update billing subscription to cancelled", zap.String("subscription_id", bs.ID.String()), zap.Error(err))
		return fmt.Errorf("cancel billing subscription %s: %w", bs.ID, err)
	}

	if s.tracker != nil {
		s.tracker.Track(ctx, bs.UserID.String(), "billing_cancelled", domainservice.EventProperties{
			"plan": string(bs.Plan),
		})
	}

	// Downgrade user to free tier
	return s.updateUserPlanTier(ctx, bs.UserID, valueobject.PlanTierFree, deliveryID)
}

// updateUserPlanTier writes plan_tier with a single targeted UPDATE
// (repository.UserRepository.UpdatePlanTier), not a FindByID-then-Update.
//
// The old shape read the user, mutated one field in memory, and wrote the
// whole row back through Update — which also rewrites email, role and
// onboarding_completed_at. Two Razorpay deliveries for the same user,
// processed close together, raced across all four columns: whichever
// Update() landed last won, including on the three columns neither delivery
// meant to touch. UpdatePlanTier does the read-and-write as one SQL
// statement instead, so there is no gap between them for a second delivery
// to land in, and it is scoped to the one column this call is allowed to
// change. (A duplicate of the SAME delivery never reaches here at all — the
// handler's ClaimDelivery dedupe is what makes this merely "not racing"
// rather than "not needed.")
func (s *BillingService) updateUserPlanTier(ctx context.Context, userID uuid.UUID, tier valueobject.PlanTier, deliveryID string) error {
	oldTier, err := s.userRepo.UpdatePlanTier(ctx, userID, tier)
	if err != nil {
		logging.FromContext(ctx).Error("Failed to update user plan tier", zap.String("user_id", userID.String()), zap.String("tier", tier.String()), zap.Error(err))
		return fmt.Errorf("update plan tier for user %s: %w", userID, err)
	}

	// handleCharged re-asserts entitlement on every successful charge, even
	// when the tier never lapsed — so a normal monthly renewal lands here
	// with oldTier == tier. Auditing that would write a BILLING_PLAN_CHANGED
	// row recording no change every month, diluting the record this step
	// exists to create. Only an actual change is audited.
	if s.auditSvc != nil && oldTier != tier {
		// Actor is nil: Razorpay made this change, not a person, and
		// assigning one of the handful of user ids in scope here would be a
		// fabrication. Details carry the shape of the change (delivery id,
		// old tier, new tier) and never the webhook body.
		s.auditSvc.Log(ctx, nil, entity.AuditActionBillingPlanChanged, entity.AuditResourceUser, &userID, map[string]any{
			"delivery_id": deliveryID,
			"old_tier":    oldTier.String(),
			"new_tier":    tier.String(),
		}, "", "")
	}

	return s.syncOwnedOrgsPlanTier(ctx, userID, tier, deliveryID)
}

// syncOwnedOrgsPlanTier is the F29 fix: a billing event must also flip the
// entitlement every org-scoped gate actually reads (organization.PlanTier),
// not just users.PlanTier. See SetOrgEntitlementSync for why "orgs this user
// OWNS" is the correct, non-guessing target.
//
// A no-op (nil, nil) when the sync is not wired — see SetOrgEntitlementSync.
// Returns an error so the webhook handler releases the delivery claim and lets
// Razorpay's retry pick it back up (same as a failed users.PlanTier write);
// UpdatePlanTier is idempotent, so a retry after a partial failure here is safe.
func (s *BillingService) syncOwnedOrgsPlanTier(ctx context.Context, userID uuid.UUID, tier valueobject.PlanTier, deliveryID string) error {
	if s.memberRepo == nil || s.orgRepo == nil {
		return nil
	}

	memberships, err := s.memberRepo.FindByUserID(ctx, userID)
	if err != nil {
		logging.FromContext(ctx).Error("failed to look up org memberships for plan-tier sync", zap.String("user_id", userID.String()), zap.Error(err))
		return fmt.Errorf("find org memberships for user %s: %w", userID, err)
	}

	for _, m := range memberships {
		if m.Role != valueobject.OrgRoleOwner {
			continue
		}
		oldOrgTier, err := s.orgRepo.UpdatePlanTier(ctx, m.OrgID, tier)
		if err != nil {
			logging.FromContext(ctx).Error("failed to update org plan tier", zap.String("user_id", userID.String()), zap.String("org_id", m.OrgID.String()), zap.String("tier", tier.String()), zap.Error(err))
			return fmt.Errorf("update plan tier for org %s: %w", m.OrgID, err)
		}
		if s.auditSvc != nil && oldOrgTier != tier {
			orgID := m.OrgID
			s.auditSvc.Log(ctx, nil, entity.AuditActionBillingPlanChanged, entity.AuditResourceOrganization, &orgID, map[string]any{
				"delivery_id": deliveryID,
				"old_tier":    oldOrgTier.String(),
				"new_tier":    tier.String(),
			}, "", "")
		}
	}
	return nil
}

func (s *BillingService) planIDForPlan(plan valueobject.BillingPlan) string {
	switch plan {
	case valueobject.BillingPlanStarter:
		return s.starterPlanID
	case valueobject.BillingPlanPro:
		return s.proPlanID
	default:
		return ""
	}
}

func extractPeriod(sub external.RazorpaySubscription) (time.Time, time.Time) {
	var start, end time.Time
	if sub.CurrentStart != nil {
		start = time.Unix(*sub.CurrentStart, 0).UTC()
	}
	if sub.CurrentEnd != nil {
		end = time.Unix(*sub.CurrentEnd, 0).UTC()
	}
	return start, end
}
