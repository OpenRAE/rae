package conformance

import (
	"context"
	"errors"
	"testing"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

func TestMixedBoundaryReusableHooksCannotEstablishUnrealizedConditions(t *testing.T) {
	for _, variant := range []string{"no-model", "no-identity", "model-fallback", "no-condition", "condition-false", "condition-error", "intent-error", "closed-store", "invalid-participant"} {
		t.Run(variant, func(t *testing.T) {
			checkBoundaryReusableHook(t, variant)
		})
	}
}

func configureBoundaryMixedControl(t *testing.T, configuration *MixedControlConfiguration, variant string) {
	t.Helper()
	switch variant {
	case "no-model":
		configuration.Model = nil
	case "no-identity":
		configuration.Identity = nil
	case "model-fallback":
		configuration.Runtime.Participants.OutcomeModel = nil
	case "no-condition":
		configuration.ApplyCondition = nil
	case "condition-false":
		configuration.ApplyCondition = func(context.Context, string) (bool, error) { return false, nil }
	case "condition-error":
		configuration.ApplyCondition = func(context.Context, string) (bool, error) { return false, errors.New("synthetic condition failure") }
	case "intent-error":
		configuration.Intent = func(string, int64, *int64, int64, string) (admission.Fragment, error) {
			return nil, errors.New("synthetic intent failure")
		}
	case "closed-store":
		if err := configuration.Runtime.Store.Close(); err != nil {
			t.Fatal(err)
		}
	case "invalid-participant":
		configuration.Participant = ""
	}
}

func checkBoundaryReusableHook(t *testing.T, variant string) {
	t.Helper()
	h := new(reusableMixedHarness)
	h.test = t
	configuration, err := h.Control(t.Context(), MixedRequest{})
	if err != nil {
		t.Fatal(err)
	}
	configureBoundaryMixedControl(t, configuration, variant)
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	definition := mixedCaseDef{id: mixedControlRepeatedCycles, subject: mixedControlSubject, condition: conditionNominal}
	if variant == "no-condition" || variant == "condition-false" || variant == "condition-error" {
		definition.condition = "dispatch-refused"
	}
	result, callErr := runner.driveMixedControl(t.Context(), h, definition, MixedRequest{}, *configuration, portable.Case{Passed: true, Valid: true})
	if variant == "model-fallback" {
		if callErr != nil || !result.Passed {
			t.Fatal("authentic governing model was not used as the fallback")
		}
		return
	}
	if callErr == nil && (result.Passed || result.Outcome != portable.OutcomeUnsupported) {
		t.Fatal("unrealized or refused reusable condition supplied a passing claim")
	}
}
