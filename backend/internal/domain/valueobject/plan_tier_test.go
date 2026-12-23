package valueobject

import "testing"

func TestPlanTier_IsValid(t *testing.T) {
	tests := []struct {
		tier  PlanTier
		valid bool
	}{
		{PlanTierFree, true},
		{PlanTierStarter, true},
		{PlanTierPro, true},
		{PlanTier("INVALID"), false},
		{PlanTier(""), false},
	}
	for _, tt := range tests {
		t.Run(tt.tier.String(), func(t *testing.T) {
			if got := tt.tier.IsValid(); got != tt.valid {
				t.Errorf("PlanTier(%q).IsValid() = %v, want %v", tt.tier, got, tt.valid)
			}
		})
	}
}

// The tier set is exactly FREE, STARTER, PRO.
//
// ADR-017 and ADR-018 both name an ENTERPRISE tier that exists in neither this
// enum nor either CHECK constraint (F109). Those ADRs are corrected to say so;
// this guard is what stops the correction from quietly becoming wrong again —
// if someone adds ENTERPRISE in code, this fails and the ADRs get revisited
// deliberately.
func TestPlanTier_SetIsExactlyThreeTiers(t *testing.T) {
	valid := []PlanTier{PlanTierFree, PlanTierStarter, PlanTierPro}
	for _, p := range valid {
		if !p.IsValid() {
			t.Errorf("%s is not valid", p)
		}
	}

	for _, absent := range []PlanTier{"ENTERPRISE", "EXPIRED", "TRIAL", ""} {
		if absent.IsValid() {
			t.Errorf("%q is valid; the ADRs that name it would then be describing real code, and they are marked as not doing so", absent)
		}
	}
}
