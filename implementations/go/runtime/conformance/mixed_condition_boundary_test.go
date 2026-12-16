package conformance

import (
	"context"
	"errors"
	"testing"
)

func TestMixedBoundaryConditionHooksRequireObservedRealization(t *testing.T) {
	for _, variant := range []string{"unattempted", "missing", "refused", "error", "panic", "realized"} {
		t.Run(variant, func(t *testing.T) { checkBoundaryMixedCondition(t, variant) })
	}
}

func boundaryMixedConditionConfiguration(variant string) MixedConfiguration {
	configuration := MixedConfiguration{}
	if variant != "missing" {
		configuration.ApplyCondition = func(context.Context, string) (bool, error) {
			if variant == "error" {
				return false, errors.New("synthetic condition failure")
			}
			if variant == "panic" {
				panic("synthetic condition failure")
			}
			return variant == "realized", nil
		}
	}
	return configuration
}

func checkBoundaryMixedCondition(t *testing.T, variant string) {
	t.Helper()
	definition := mixedCaseDef{conditionPoint: conditionAfterGrant, condition: "withdraw"}
	condition := new(mixedConditionState)
	configuration := boundaryMixedConditionConfiguration(variant)
	if variant != "unattempted" {
		condition.hook(t.Context(), definition, configuration)()
	}
	measured := newMixedMeasurement()
	condition.judge(definition, measured)
	if variant == "missing" || variant == "error" || variant == "panic" {
		if len(measured.failures) == 0 {
			t.Fatal("a failed condition hook supplied passing evidence")
		}
		return
	}
	if len(measured.failures) != 0 || measured.unrealized != (variant != "realized") {
		t.Fatal("condition evidence did not distinguish an observed realization")
	}
}

func TestMixedBoundaryRepeatedHandoffRequiresConditionEvidence(t *testing.T) {
	for _, variant := range []string{"missing", "refused", "error", "realized"} {
		configuration := MixedConfiguration{}
		sentinel := errors.New("synthetic handoff condition failure")
		if variant != "missing" {
			configuration.ApplyCondition = func(context.Context, string) (bool, error) {
				if variant == "error" {
					return false, sentinel
				}
				return variant == "realized", nil
			}
		}
		measured := newMixedMeasurement()
		err := prepareMixedRepeatedHandoff(t.Context(), configuration, measured)
		if variant == "error" {
			if !errors.Is(err, sentinel) {
				t.Fatal("the failed handoff condition was hidden")
			}
			continue
		}
		if err != nil || measured.unrealized != (variant != "realized") {
			t.Fatal("repeated handoff acquired unobserved condition evidence")
		}
	}
}
