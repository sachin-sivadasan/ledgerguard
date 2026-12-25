package persistence

import (
	"strings"
	"testing"
)

// UpdatePlanTier must touch plan_tier ALONE. Update (used by every other
// caller) writes email, role, plan_tier and onboarding_completed_at
// together — a Razorpay webhook that goes through FindByID -> mutate ->
// Update races two deliveries across all four columns, not just the one it
// meant to change. This guards the single-column shape at the query-text
// level, since this package has no database harness to prove it by running
// concurrent writers.
func TestUpdatePlanTierOnlyTouchesPlanTierColumn(t *testing.T) {
	src := readRepoSource(t, "user_repository.go")
	body := funcBody(t, src, "UpdatePlanTier")

	if !strings.Contains(strings.ToUpper(body), "UPDATE USERS") {
		t.Fatal("UpdatePlanTier does not UPDATE users")
	}
	if !strings.Contains(body, "plan_tier = $2") {
		t.Error("UpdatePlanTier does not set plan_tier = $2")
	}
	for _, col := range []string{"email =", "role =", "onboarding_completed_at ="} {
		if strings.Contains(strings.ToLower(body), strings.ToLower(col)) {
			t.Errorf("UpdatePlanTier's query assigns %q — it must rewrite plan_tier ALONE, "+
				"not the other three columns Update() writes", col)
		}
	}
	if !strings.Contains(body, "WHERE") {
		t.Error("UpdatePlanTier has no WHERE clause")
	}
}
