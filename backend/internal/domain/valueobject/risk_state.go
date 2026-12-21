package valueobject

type RiskState string

const (
	RiskStateSafe            RiskState = "SAFE"
	RiskStateOneCycleMissed  RiskState = "ONE_CYCLE_MISSED"
	RiskStateTwoCyclesMissed RiskState = "TWO_CYCLES_MISSED"
	RiskStateChurned         RiskState = "CHURNED"
)

func (r RiskState) String() string {
	return string(r)
}

func (r RiskState) IsValid() bool {
	switch r {
	case RiskStateSafe, RiskStateOneCycleMissed, RiskStateTwoCyclesMissed, RiskStateChurned:
		return true
	}
	return false
}

// Severity orders the states from healthiest to worst, so a rule can say "at
// least this bad" without masking something worse. Risk states are otherwise
// unordered strings, which is why the frozen short-circuit originally
// overwrote a worse timing verdict.
func (r RiskState) Severity() int {
	switch r {
	case RiskStateSafe:
		return 0
	case RiskStateOneCycleMissed:
		return 1
	case RiskStateTwoCyclesMissed:
		return 2
	case RiskStateChurned:
		return 3
	}
	return 0
}

// AtLeast returns whichever of the two states is worse.
func (r RiskState) AtLeast(other RiskState) RiskState {
	if other.Severity() > r.Severity() {
		return other
	}
	return r
}

// IsAtRisk returns true if the subscription is at risk of churning
func (r RiskState) IsAtRisk() bool {
	return r == RiskStateOneCycleMissed || r == RiskStateTwoCyclesMissed
}

// IsChurned returns true if the subscription has churned
func (r RiskState) IsChurned() bool {
	return r == RiskStateChurned
}

// ParseRiskState parses a string into a RiskState
func ParseRiskState(s string) RiskState {
	switch s {
	case "SAFE":
		return RiskStateSafe
	case "ONE_CYCLE_MISSED":
		return RiskStateOneCycleMissed
	case "TWO_CYCLES_MISSED":
		return RiskStateTwoCyclesMissed
	case "CHURNED":
		return RiskStateChurned
	default:
		return RiskStateSafe // Default to safe if unknown
	}
}
