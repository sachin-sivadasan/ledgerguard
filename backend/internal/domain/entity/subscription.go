package entity

import (
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

type Subscription struct {
	ID                      uuid.UUID
	AppID                   uuid.UUID
	ShopifyGID              string // Shopify subscription GID (gid://shopify/AppSubscription/...)
	ShopifyShopGID          string // Shopify shop GID for events lookup
	StableDomainKey         string // Deterministic ID from domain (lg_sub_...), stable across reinstalls
	MyshopifyDomain         string
	ShopName                string // Human-readable shop name
	PlanName                string
	BasePriceCents          int64
	Currency                string
	BillingInterval         valueobject.BillingInterval
	Status                  string // ACTIVE, CANCELLED, FROZEN, PENDING, UNINSTALLED
	LastRecurringChargeDate *time.Time
	ExpectedNextChargeDate  *time.Time
	RiskState               valueobject.RiskState
	// ActivatedAt is the real business subscription-start date (the earliest charge
	// date, set at rebuild). Distinct from CreatedAt, which is the record-created /
	// ingestion timestamp (reset on every ledger rebuild). Nil when unknown.
	ActivatedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
	DeletedAt   *time.Time // Soft delete timestamp (nil = not deleted)
}

// StartDate returns the business subscription-start date: ActivatedAt when known,
// falling back to CreatedAt (the record-created timestamp) otherwise. Use this — NOT
// CreatedAt — for "new subscription" / signup-cohort / start-date logic in reports.
func (s *Subscription) StartDate() time.Time {
	if s.ActivatedAt != nil {
		return *s.ActivatedAt
	}
	return s.CreatedAt
}

func NewSubscription(
	appID uuid.UUID,
	shopifyGID string,
	myshopifyDomain string,
	shopName string,
	planName string,
	basePriceCents int64,
	currency string,
	billingInterval valueobject.BillingInterval,
) *Subscription {
	now := time.Now().UTC()
	return &Subscription{
		ID:              uuid.New(),
		AppID:           appID,
		ShopifyGID:      shopifyGID,
		MyshopifyDomain: myshopifyDomain,
		ShopName:        shopName,
		PlanName:        planName,
		BasePriceCents:  basePriceCents,
		Currency:        currency,
		BillingInterval: billingInterval,
		Status:          "ACTIVE",
		RiskState:       valueobject.RiskStateSafe,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

// UpdateFromRecurringCharge updates subscription state based on a recurring charge
func (s *Subscription) UpdateFromRecurringCharge(chargeDate time.Time, amountCents int64) {
	s.LastRecurringChargeDate = &chargeDate
	s.BasePriceCents = amountCents

	// Calculate next expected charge date
	nextCharge := s.BillingInterval.NextChargeDate(chargeDate)
	s.ExpectedNextChargeDate = &nextCharge

	s.UpdatedAt = time.Now().UTC()
}

// RiskFromStatusAndTiming is THE risk classification: status first, then timing.
//
// One implementation ACROSS THE SYNC PATH. There were two — this method's
// timing-only sibling and service.RiskEngine.ClassifyRisk — and they disagreed on
// every status short-circuit, with the rebuild calling one and the event pass
// calling the other (F118, F127). RiskEngine now delegates here.
//
// NOT repo-wide, and the difference matters: webhook_service.go holds three more
// hand-rolled policies that never call this, one of which maps FROZEN to
// TWO_CYCLES_MISSED and so contradicts the rule below outright. That divergence
// was already written down in docs/developer/14-webhook-integration.md before
// this method claimed to be the only one, and it is tracked as F135 rather than
// fixed here, because unifying it changes webhook-driven risk states.
//
// It lives on the entity because the entity cannot import the service package,
// and ApplyEventStatus needs it.
//
// The reachable statuses are exactly what GetLatestSubscriptionStatus emits:
// ACTIVE, FROZEN, CANCELLED, UNINSTALLED, PENDING. DECLINED is collapsed into
// FROZEN by that mapper and PAUSED is never produced, so nothing here invents a
// policy for them.
//
// PENDING gets no short-circuit, for the reason given at the default branch.
//
// FROZEN is "AT LEAST one cycle missed", not "exactly". Shopify freezes on a
// failed payment, which is the most actionable row Revenue at Risk can show — but
// a store frozen two hundred days ago is gone, not recoverable, and the earlier
// short-circuit form returned ONE_CYCLE_MISSED for it, masking the worse timing
// verdict. CLAUDE.md §13 documented that masking form; it is corrected there.
func (s *Subscription) RiskFromStatusAndTiming(now time.Time) valueobject.RiskState {
	timing := s.riskFromTiming(now)
	status := valueobject.ParseSubscriptionStatus(s.Status)

	switch {
	case status.IsTerminal():
		// CANCELLED, EXPIRED, UNINSTALLED. Already gone; timing cannot soften it.
		return valueobject.RiskStateChurned
	case status.IsFrozen():
		return valueobject.RiskStateOneCycleMissed.AtLeast(timing)
	default:
		// ACTIVE and PENDING both fall through to timing, and PENDING deliberately
		// has no short-circuit of its own.
		//
		// It had one — `return RiskStateSafe` — which was the identical masking bug
		// this function removes from FROZEN, and nothing asserted it. PENDING is
		// reachable with a badly stale charge date: GetLatestSubscriptionStatus
		// returns it for RELATIONSHIP_REACTIVATED with no later charge event, so a
		// store that churned, sat idle and reinstalled lands here carrying the
		// ExpectedNextChargeDate the rebuild derived from charges a year old. SAFE
		// would have counted its old BasePriceCents as Active MRR — a store that is
		// installed and not paying, reported as healthy renewing revenue.
		//
		// A subscription row only exists once a RECURRING charge has been seen
		// (the rebuild returns nil for a domain without one), so PENDING on an
		// existing row never means "brand new trial" — it means "was paying, is
		// not now". Timing is exactly the right signal for that, and a genuinely
		// dateless row still returns SAFE from riskFromTiming.
		return timing
	}
}

// ClassifyRiskFromTiming sets the risk state from charge TIMING ALONE — days
// past due, and nothing else. It does not look at Status.
//
// It is therefore only correct for a caller that has already resolved status
// itself. ApplyEventStatus is such a caller: it maps a terminal event to CHURNED
// before delegating here for everything else. The ledger rebuild was not, and
// called this method with no preamble, so a CANCELLED or FROZEN subscription was
// stored SAFE on the strength of a recent charge — the defect behind F118/F127.
// The ledger rebuild calls this one deliberately and permanently: it has no
// status to classify on, because AppSubscriptionSale carries no status field
// (F133). See the comment at ledger_service.go, which records why.
//
// Renamed from ClassifyRisk so that reading the call site tells you which of the
// two classifications you are getting. An earlier comment here claimed this was
// "the authoritative risk classification per CLAUDE.md", which was never true.
func (s *Subscription) ClassifyRiskFromTiming(now time.Time) {
	s.RiskState = s.riskFromTiming(now)
	s.UpdatedAt = now
}

// riskFromTiming maps days past due to a risk state and reads nothing else.
// Pure, so both public classifications share exactly one copy of the mapping.
func (s *Subscription) riskFromTiming(now time.Time) valueobject.RiskState {
	// No charge date means nothing to be late against.
	if s.ExpectedNextChargeDate == nil {
		return valueobject.RiskStateSafe
	}

	daysPastDue := int(now.Sub(*s.ExpectedNextChargeDate).Hours() / 24)

	switch {
	case daysPastDue <= 30:
		// Includes everything not yet due. A 30-day grace period absorbs
		// Shopify's own retry window.
		return valueobject.RiskStateSafe
	case daysPastDue <= 60:
		return valueobject.RiskStateOneCycleMissed
	case daysPastDue <= 90:
		return valueobject.RiskStateTwoCyclesMissed
	default:
		return valueobject.RiskStateChurned
	}
}

// ApplyEventStatus reconciles an event-derived status (from the Partner API app
// events) against billing reality and re-derives the risk state. Returns true if
// anything changed.
//
// The "cancel trap" defence: a terminal CANCELLED/UNINSTALLED event only churns
// the subscription when there has been NO recurring charge since that event. If a
// recurring charge is dated after the terminal event (eventAt), the cancel was a
// plan-change/stale event and the merchant is still being billed — treat as ACTIVE.
// The risk state is then recomputed for EVERY outcome, terminal included, by the
// single classifier (RiskFromStatusAndTiming) — status first, then timing — so a
// status refresh can never leave a stale ACTIVE/CHURNED mix. It used to resolve
// terminal by hand and hand the rest to timing alone, which is why FROZEN was
// stored SAFE (F130).
func (s *Subscription) ApplyEventStatus(newStatus string, eventAt, now time.Time) bool {
	if newStatus == "" {
		return false
	}

	// A terminal event is overridden only when the subscription shows *current*
	// billing that post-dates it — a stale/plan-change cancel that active billing
	// has outlived. See billedSince for the recency bound and the unknown-event-time
	// fallback.
	//
	// Rewriting newStatus is the whole effect: the classification below reads
	// status, so flipping this to ACTIVE is what makes the cancel trap work. A
	// `terminal` bool used to be carried past this point for the hand-resolved
	// branch that RiskFromStatusAndTiming replaced; it is gone, because keeping it
	// in sync with newStatus by hand is exactly how the two drift apart.
	if (newStatus == "UNINSTALLED" || newStatus == "CANCELLED") && s.billedSince(eventAt, now) {
		newStatus = "ACTIVE"
	}

	changed := false
	if s.Status != newStatus {
		s.Status = newStatus
		changed = true
	}

	oldRisk := s.RiskState
	// One classification for every status, including FROZEN and PENDING. This
	// used to resolve `terminal` by hand and hand everything else to the
	// timing-only path, which has no notion of frozen — so a store whose card had
	// just failed was stored SAFE, and this is the LAST writer of risk_state in a
	// sync, so that was the value every surface read (F130).
	s.RiskState = s.RiskFromStatusAndTiming(now)
	if s.RiskState != oldRisk {
		changed = true
	}

	if changed {
		s.UpdatedAt = now
	}
	return changed
}

// billedSince reports whether the subscription shows active billing that should
// override a terminal (CANCELLED/UNINSTALLED) app event — i.e. the "cancel trap"
// where Shopify emits an old-plan cancel but the merchant keeps being charged.
//
// It requires a recurring charge that is both (a) after the terminal event, so a
// genuine cancellation with no later billing still churns, and (b) recent — within
// one billing interval + a 30-day grace of now — so a single stale trailing charge
// can't resurrect a long-dead sub. When eventAt is unknown (unparseable OccurredAt,
// zero), it falls back to charge recency alone so a missing timestamp doesn't
// silently reinstate the cancel trap.
func (s *Subscription) billedSince(eventAt, now time.Time) bool {
	if s.LastRecurringChargeDate == nil {
		return false
	}
	last := *s.LastRecurringChargeDate

	cycleDays := 30
	if s.BillingInterval == valueobject.BillingIntervalAnnual {
		cycleDays = 365
	}
	window := time.Duration(cycleDays+30) * 24 * time.Hour
	recent := now.Sub(last) <= window

	if eventAt.IsZero() {
		return recent
	}
	return last.After(eventAt) && recent
}

// IsActive returns true if the subscription is active
func (s *Subscription) IsActive() bool {
	return s.Status == "ACTIVE"
}

// MRRCents returns the monthly recurring revenue in cents
// For annual subscriptions, divides by 12
func (s *Subscription) MRRCents() int64 {
	if s.BillingInterval == valueobject.BillingIntervalAnnual {
		return s.BasePriceCents / 12
	}
	return s.BasePriceCents
}

// SoftDelete marks the subscription as deleted without removing the record
func (s *Subscription) SoftDelete() {
	now := time.Now().UTC()
	s.DeletedAt = &now
	s.UpdatedAt = now
}

// IsDeleted returns true if the subscription has been soft-deleted
func (s *Subscription) IsDeleted() bool {
	return s.DeletedAt != nil
}

// Restore removes the soft-delete marker, making the subscription active again
func (s *Subscription) Restore() {
	s.DeletedAt = nil
	s.UpdatedAt = time.Now().UTC()
}
