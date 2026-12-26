package sdl

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

// ControlContextOwner checks participant configuration selections against the
// control-context assets of a scenario. It grants no disclosure authority.
type ControlContextOwner struct{}

type controlContextValidator struct{ scenario *scenario }

// ForScenario binds the check to one concrete scenario.
//
//nolint:ireturn // Trial compilation accepts the installed owner through this admission interface.
func (ControlContextOwner) ForScenario(_ context.Context, family Scenario) (admission.ParticipantControlContextValidator, error) {
	admitted, err := nativeScenario(family)
	if err != nil {
		return nil, err
	}
	if !admitted.document.Validated() {
		return nil, invalidScenario()
	}
	return controlContextValidator{admitted}, nil
}

// ValidateControlContextReference requires the canonical declaration address,
// the exact asset pin, the participant's scope and a free selection slot.
func (v controlContextValidator) ValidateControlContextReference(ctx context.Context, participant string, selection admission.ControlContextSelection) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	pin := selection.AssetRef
	if !v.scenario.document.ControlContextReferenceAdmitted(participant, selection.SlotID, selection.DeclarationRef, pin.AssetID, pin.AssetVersion, pin.AssetDigest) {
		return invalidScenario()
	}
	return nil
}
