package control

import (
	"context"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

const runtimeOpacityProfile = "participant-opacity-runtime-reference-v1"

func (p *runtimeOwner) crossingValidation(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string) (CrossingValidation, error) {
	detached, err := isolatedSnapshot(snapshot)
	if err != nil {
		return CrossingValidation{}, err
	}
	return boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (CrossingValidation, error) {
		return p.crossing.ValidationContext(ctx, detached, participant)
	})
}

func (p *runtimeOwner) bindCrossingOpacity(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string,
	resolution CrossingResolution) (CrossingResolution, error) {
	trusted, err := p.crossingValidation(ctx, snapshot, participant)
	if err != nil {
		return CrossingResolution{}, err
	}
	support := trusted.OpacityEnforcementSupports
	if len(support) == 0 && resolution.OpacityEnforcement == nil {
		return resolution, nil
	}
	binding, err := selectCrossingOpacity(support, resolution.OpacityEnforcement)
	if err != nil {
		return CrossingResolution{}, err
	}
	admitted, err := admission.AdmitFragment(p.validator, admission.OpacityEnforcement, binding, snapshotLimits())
	if err != nil {
		return CrossingResolution{}, opacityUnavailable()
	}
	resolution.OpacityEnforcement = admitted
	resolution.Gates = CrossingGates{ParticipantAuthority: policyDeny, ActionAdmission: policyDeny, Visibility: policyDeny,
		MarkingAuthorization: policyDeny, Declassification: policyDeny, TransformationValidity: policyDeny}
	resolution.ReasonCode = "participant-opacity-contained"
	resolution.RequiredOperation, resolution.Transformation, resolution.AllowedDowngrades = nil, nil, nil
	resolution.DowngradePolicyRef, resolution.DowngradeProvenanceRef = nil, nil
	return resolution, nil
}

func selectCrossingOpacity(support []admission.Fragment, explicit admission.Fragment) (map[string]any, error) {
	if len(support) > 64 || explicit == nil && len(support) != 1 ||
		explicit != nil && admission.CheckFragment(explicit, admission.OpacityEnforcement) != nil {
		return nil, opacityUnavailable()
	}
	for _, candidate := range support {
		if admission.CheckFragment(candidate, admission.OpacitySupport) != nil {
			return nil, opacityUnavailable()
		}
		known, _ := candidate.Document().(map[string]any)
		binding, _ := known["binding"].(map[string]any)
		if binding["profile_id"] != runtimeOpacityProfile {
			continue
		}
		if explicit != nil && !sameWire(explicit.Document(), binding) {
			continue
		}
		return binding, nil
	}
	return nil, opacityUnavailable()
}

func newCrossingBindsOpacity(snapshot binding.RuntimeSnapshotV1, participant string, history []json.RawMessage) bool {
	retained, _ := snapshot.ParticipantCrossingHistory.Value()
	for _, row := range history[len(retained[participant]):] {
		var occurrence struct {
			Detail struct {
				Stage   string           `json:"stage"`
				Opacity *json.RawMessage `json:"opacity_enforcement"`
			} `json:"occurrence"`
		}
		if json.Unmarshal(row, &occurrence) != nil || occurrence.Detail.Stage == "decided" && occurrence.Detail.Opacity == nil {
			return false
		}
	}
	return true
}

func opacityUnavailable() error {
	return fault.New(fault.Conflict, "runtime-crossing-opacity-unavailable", nil)
}
