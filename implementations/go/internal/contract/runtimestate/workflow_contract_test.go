package runtimestate

import (
	"math"
	"math/big"
	"slices"
	"testing"
)

// Attempt counts keep their exact value: a count above the int64 range
// does not satisfy a fixed count at its maximum.
func TestFixedAttemptsCompareExactly(t *testing.T) {
	fixed := big.NewInt(math.MaxInt64)
	contract := stepContract{fixed: fixed}
	above := new(big.Int).Add(fixed, big.NewInt(1))
	got := contract.violations(workflowStepState{Lifecycle: statusCompleted, Attempts: above})
	if !slices.Contains(got, "completed steps must report exactly "+fixed.String()+" attempts") {
		t.Errorf("violations() = %v, want the fixed-attempt violation", got)
	}
	if got := contract.violations(workflowStepState{Lifecycle: statusCompleted, Attempts: new(big.Int).Set(fixed)}); len(got) != 0 {
		t.Errorf("violations() = %v for the exact fixed count", got)
	}
}
