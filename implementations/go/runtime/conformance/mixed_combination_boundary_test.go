package conformance

import (
	"context"
	"errors"
	"testing"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type boundaryCombinationHarness struct {
	emptyMixedHarness

	configuration              *MixedConfiguration
	control                    *MixedControlConfiguration
	compositionErr, controlErr error
}

func (h boundaryCombinationHarness) Composition(context.Context, MixedRequest) (*MixedConfiguration, error) {
	return h.configuration, h.compositionErr
}
func (h boundaryCombinationHarness) Control(context.Context, MixedRequest) (*MixedControlConfiguration, error) {
	return h.control, h.controlErr
}

func TestMixedBoundaryCombinationRefusalsCannotBecomeNativeClaims(t *testing.T) {
	for _, variant := range []string{"composition-error", "invalid-installation", "no-distributed", "no-control", "control-error", "control-present"} {
		t.Run(variant, func(t *testing.T) {
			checkBoundaryCombination(t, variant)
		})
	}
}

func boundaryCombinationInput(t *testing.T, variant string) boundaryCombinationHarness {
	t.Helper()
	h := boundaryCombinationHarness{}
	if variant == "composition-error" {
		h.compositionErr = errors.New("synthetic composition refusal")
		return h
	}
	live := &liveMixedHarness{test: t}
	configuration, err := live.Composition(t.Context(), MixedRequest{Subject: mixedEdgeSubject, CaseID: "edge-executes", CollectionID: nonce()})
	if err != nil {
		t.Fatal(err)
	}
	h.configuration = configuration
	t.Cleanup(func() {
		if closeErr := configuration.Runtime.Store.Close(); closeErr != nil {
			t.Error(closeErr)
		}
		if closeErr := configuration.Runtime.Lease.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	switch variant {
	case "invalid-installation":
		configuration.Installation = control.MixedRuntimeInstallation{}
	case "control-error":
		h.controlErr = errors.New("synthetic control refusal")
	case "control-present":
		controls := new(reusableMixedHarness)
		controls.test = t
		h.control, err = controls.Control(t.Context(), MixedRequest{})
		if err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func TestMixedBoundaryUnsupportedCombinationClosesAnOpenedOwner(t *testing.T) {
	target, options := boundaryWholeTargetFixture(t)
	owner, err := openProbe(t.Context(), target, options.Runtime, nil)
	if err != nil {
		t.Fatal(err)
	}
	result := closeMixedCombination(t.Context(), owner, mixedCaseDef{id: "combination"}, portable.Case{Passed: true, Valid: true})
	if result.Passed || result.Outcome != portable.OutcomeUnsupported || result.CleanupVerified == nil || !*result.CleanupVerified {
		t.Fatal("unsupported combination retained an opened runtime owner")
	}
	if err = closeProbe(t.Context(), owner.plane); err != nil {
		t.Fatal("closure did not retain idempotent ownership")
	}
	configuration := MixedControlConfiguration{Target: target, Model: referenceParticipantModel(t), Runtime: options.Runtime}
	selected, combined := mixedCombinedControlOptions(configuration, control.Options{RunScope: "run:combined"})
	if selected.Name != target.Name || combined.RunScope != "run:combined" || combined.Participants.OutcomeModel != configuration.Model {
		t.Fatal("combined options lost the target, run scope or governing model")
	}
	configuration.Runtime.Participants.OutcomeModel = configuration.Model
	_, combined = mixedCombinedControlOptions(configuration, control.Options{})
	if combined.Participants.OutcomeModel != configuration.Model {
		t.Fatal("explicit governing model was replaced")
	}
}

func checkBoundaryCombination(t *testing.T, variant string) {
	t.Helper()
	h := boundaryCombinationInput(t, variant)
	id := "combination-reusable-control-with-mixed-runtime"
	if variant == "no-distributed" {
		id = "combination-distributed-portable-mixed"
	}
	definition := mixedCaseDef{id: id}
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	result, err := runner.mixedCombination(t.Context(), &h, definition, MixedRequest{}, portable.Case{Passed: true, Valid: true})
	if variant == "composition-error" || variant == "control-error" {
		if err == nil {
			t.Fatal("configuration failure disappeared")
		}
		return
	}
	if err != nil || result.Passed || result.Outcome != portable.OutcomeUnsupported {
		t.Fatal("unsupported composition acquired a successful claim")
	}
}
