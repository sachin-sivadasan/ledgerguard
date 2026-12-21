package entity

import (
	"testing"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// ApplyEventStatus is the LAST writer of risk_state in a sync, and it must
// resolve every status the event mapper can produce — not only the terminal
// ones.
//
// GetLatestSubscriptionStatus emits exactly five values: ACTIVE, FROZEN,
// CANCELLED, UNINSTALLED and PENDING. DECLINED is collapsed into FROZEN by that
// mapper and PAUSED is never produced at all, so this is the complete reachable
// set. ApplyEventStatus resolved UNINSTALLED and CANCELLED itself and handed
// FROZEN and PENDING to the timing-only path, which has no notion of either — so
// a frozen store charged last week was stored SAFE.
//
// FROZEN means Shopify could not take the payment. The event mapper's own
// comment calls it "a recoverable payment issue, not terminal churn", which is
// precisely ONE_CYCLE_MISSED. A store whose card just failed is the single most
// actionable row Revenue at Risk can show, and it was the one row that never
// appeared there (F130).
func TestApplyEventStatus_ResolvesEveryReachableStatus(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	for _, tc := range []struct {
		event string
		want  valueobject.RiskState
		why   string
	}{
		{"FROZEN", valueobject.RiskStateOneCycleMissed, "a failed payment is the most actionable row Revenue at Risk can show"},
		{"CANCELLED", valueobject.RiskStateChurned, "terminal, and no charge post-dates the event"},
		{"UNINSTALLED", valueobject.RiskStateChurned, "terminal"},
		{"PENDING", valueobject.RiskStateSafe, "installed, no charge yet — a trial, not a risk"},
		{"ACTIVE", valueobject.RiskStateSafe, "charged, next charge in the future"},
	} {
		t.Run(tc.event, func(t *testing.T) {
			// Charged three days ago, next charge in 27 days: the timing path alone
			// calls every one of these SAFE, so only the status resolution can
			// produce the right answer.
			last := now.AddDate(0, 0, -3)
			next := now.AddDate(0, 0, 27)
			s := &Subscription{
				Status:                  "ACTIVE",
				LastRecurringChargeDate: &last,
				ExpectedNextChargeDate:  &next,
				BasePriceCents:          4900,
				BillingInterval:         valueobject.BillingIntervalMonthly,
			}

			s.ApplyEventStatus(tc.event, now.AddDate(0, 0, -1), now)

			if s.RiskState != tc.want {
				t.Errorf("event %s → risk %s, want %s (%s)", tc.event, s.RiskState, tc.want, tc.why)
			}
		})
	}
}

// The cancel trap must survive the change. A terminal event that active billing
// has outlived is a stale plan-change cancel, not churn — the status is rewritten
// to ACTIVE before classification, so adding status short-circuits must not
// bypass that.
func TestApplyEventStatus_CancelTrapStillOverridesATerminalEvent(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	// The cancel is older than the most recent charge: the merchant is still being
	// billed, so the cancel was for a plan they left.
	last := now.AddDate(0, 0, -2)
	next := now.AddDate(0, 0, 28)
	s := &Subscription{
		Status:                  "ACTIVE",
		LastRecurringChargeDate: &last,
		ExpectedNextChargeDate:  &next,
		BasePriceCents:          4900,
		BillingInterval:         valueobject.BillingIntervalMonthly,
	}

	s.ApplyEventStatus("CANCELLED", now.AddDate(0, 0, -10), now)

	if s.Status != "ACTIVE" {
		t.Errorf("status = %q, want ACTIVE — a charge post-dates the cancel, so it was a plan change", s.Status)
	}
	if s.RiskState != valueobject.RiskStateSafe {
		t.Errorf("risk = %s, want SAFE — a paying merchant must not be churned by a stale cancel", s.RiskState)
	}
}

// A frozen store that has ALSO gone long past due is churned, not merely at
// risk: the status short-circuit must not mask worse timing.
func TestApplyEventStatus_FrozenAndLongPastDueIsStillChurned(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	last := now.AddDate(0, 0, -200)
	next := now.AddDate(0, 0, -170)
	s := &Subscription{
		Status:                  "ACTIVE",
		LastRecurringChargeDate: &last,
		ExpectedNextChargeDate:  &next,
		BasePriceCents:          4900,
		BillingInterval:         valueobject.BillingIntervalMonthly,
	}

	s.ApplyEventStatus("FROZEN", now.AddDate(0, 0, -170), now)

	if s.RiskState != valueobject.RiskStateChurned {
		t.Errorf("risk = %s, want CHURNED — frozen 170 days past due is gone, not recoverable", s.RiskState)
	}
}

// PENDING must not mask a stale charge date.
//
// It used to return SAFE regardless of timing — the identical masking bug this
// change removes from FROZEN, sitting two lines below it, and nothing asserted
// it: deleting the branch left the whole suite green.
//
// It is reachable. GetLatestSubscriptionStatus returns PENDING for
// RELATIONSHIP_REACTIVATED with no later charge event, so a store that churned,
// sat idle and reinstalled arrives here carrying the ExpectedNextChargeDate the
// rebuild derived from charges a year old. SAFE would have counted its old
// BasePriceCents as Active MRR — a store that is installed and not paying,
// reported as healthy renewing revenue.
func TestApplyEventStatus_PendingDoesNotMaskAStaleChargeDate(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	for _, tc := range []struct {
		name        string
		daysPastDue int
		want        valueobject.RiskState
	}{
		{"reinstalled after a year idle", 300, valueobject.RiskStateChurned},
		{"reinstalled, two cycles stale", 75, valueobject.RiskStateTwoCyclesMissed},
		{"charge still in the future", -20, valueobject.RiskStateSafe},
	} {
		t.Run(tc.name, func(t *testing.T) {
			last := now.AddDate(0, 0, -tc.daysPastDue-30)
			next := now.AddDate(0, 0, -tc.daysPastDue)
			s := &Subscription{
				Status:                  "ACTIVE",
				LastRecurringChargeDate: &last,
				ExpectedNextChargeDate:  &next,
				BasePriceCents:          4900,
				BillingInterval:         valueobject.BillingIntervalMonthly,
			}

			s.ApplyEventStatus("PENDING", now.AddDate(0, 0, -1), now)

			if s.RiskState != tc.want {
				t.Errorf("PENDING, %d days past due → %s, want %s", tc.daysPastDue, s.RiskState, tc.want)
			}
		})
	}

	// A row with no charge date at all is still SAFE — nothing to be late against.
	s := &Subscription{Status: "ACTIVE", BasePriceCents: 4900}
	s.ApplyEventStatus("PENDING", now.AddDate(0, 0, -1), now)
	if s.RiskState != valueobject.RiskStateSafe {
		t.Errorf("PENDING with no charge date → %s, want SAFE", s.RiskState)
	}
}
