package entity

import (
	"testing"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// CanUseSSO has ZERO call sites, and organizations.sso_provider / sso_config
// are carried through the repository and assigned by nothing — no handler, no
// service, no request body. ADR-034 point 9 is unshipped (F104).
//
// SSO is planned, so the predicate stays. This pins its behaviour now, so that
// whoever ships SSO inherits a gate whose semantics are already decided and
// tested rather than re-deriving them — and so that a tier change cannot
// silently alter who would be entitled.
//
// It is NOT evidence that SSO is enforced. Nothing calls this.
func TestCanUseSSO_IsPROOnly(t *testing.T) {
	for tier, want := range map[valueobject.PlanTier]bool{
		valueobject.PlanTierPro:     true,
		valueobject.PlanTierStarter: false,
		valueobject.PlanTierFree:    false,
	} {
		org := &Organization{PlanTier: tier}
		if got := org.CanUseSSO(); got != want {
			t.Errorf("CanUseSSO() for %s = %v, want %v", tier, got, want)
		}
	}
}

// Webhooks are gated for real — ConfigureWebhook calls this — so the two
// predicates must not be confused: STARTER has webhooks and not SSO.
func TestCanUseWebhooks_IncludesStarterUnlikeSSO(t *testing.T) {
	starter := &Organization{PlanTier: valueobject.PlanTierStarter}
	if !starter.CanUseWebhooks() {
		t.Error("STARTER lost webhook access")
	}
	if starter.CanUseSSO() {
		t.Error("STARTER gained SSO access; the two gates are not the same")
	}
}
