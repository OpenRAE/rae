package control

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

const (
	controlSelectionV1  = "participant-control-selection-v1"
	controlSelectionV2  = "participant-control-selection-v2"
	controlEvaluationV2 = "participant-control-evaluation-v2"
)

// Canonical digests of the two published schemas supported by this installation.
const (
	controlSelectionV2Digest  = "sha256:3bd04daea14c39d82c87fe542ae733bf6383a39b274d44a27e5ff7722a46d606"
	controlEvaluationV2Digest = "sha256:4c2606116c2262f1c7360b84488c0d125f0e975c2aea94d459a0988df034c9bf"
)

type participantControlInstallation struct{ input ControlInstallation }

func (*participantControlInstallation) participantControlBinding() {
	// Seal installed participant-control bindings to this package.
}

type controlSelectionDocument struct {
	Bindings []struct {
		Instance string `json:"instance_id"`
		Revision string `json:"protocol_revision"`
	} `json:"bindings"`
	Slots []controlSelectionSlot `json:"slots"`
}

type controlSelectionSlot struct {
	ID           string `json:"slot_id"`
	Instance     string `json:"instance_id"`
	Dependencies []struct {
		Slot string `json:"slot_id"`
	} `json:"dependencies"`
}

// NewParticipantControlBinding joins each selected instance to its installed provider.
//
//nolint:ireturn // The approved runtime API exposes this interface.
func NewParticipantControlBinding(input ControlInstallation) (ParticipantControlBinding, error) {
	contract := input.Selection.ContractID()
	if contract != controlSelectionV1 && contract != controlSelectionV2 {
		return nil, invalidCommand()
	}
	owner, err := contractOwner()
	if err != nil {
		return nil, err
	}
	raw := input.Selection.JSON()
	if owner.CheckPortable(contract, raw, snapshotLimits()) != nil {
		return nil, invalidCommand()
	}
	var selection controlSelectionDocument
	if json.Unmarshal(raw, &selection) != nil {
		return nil, invalidCommand()
	}
	if contract == controlSelectionV1 {
		if err := checkControlInstallationV1(input, selection); err != nil {
			return nil, err
		}
	} else {
		if err := checkControlInstallationV2(input, selection); err != nil {
			return nil, err
		}
	}
	input.Providers, input.ProvidersV2 = maps.Clone(input.Providers), maps.Clone(input.ProvidersV2)
	input.ContractDigests = maps.Clone(input.ContractDigests)
	input.Stages = copyControlStages(input.Stages)
	return &participantControlInstallation{input}, nil
}

func checkControlInstallationV1(input ControlInstallation, selection controlSelectionDocument) error {
	if input.Stages != nil || input.ContractDigests != nil || input.ResolverV2 != nil || len(input.ProvidersV2) != 0 ||
		!componentPresent(input.Resolver) || len(input.Providers) != len(selection.Bindings) {
		return invalidCommand()
	}
	for _, bound := range selection.Bindings {
		if bound.Revision != "participant-control-provider/v1" || !componentPresent(input.Providers[bound.Instance]) {
			return invalidCommand()
		}
	}
	return nil
}

func checkControlInstallationV2(input ControlInstallation, selection controlSelectionDocument) error {
	if len(input.Providers) != 0 || !componentPresent(input.ResolverV2) || len(input.ProvidersV2) != len(selection.Bindings) ||
		len(input.Stages) != len(selection.Slots) || len(input.ContractDigests) != 2 ||
		input.ContractDigests[controlSelectionV2] != controlSelectionV2Digest ||
		input.ContractDigests[controlEvaluationV2] != controlEvaluationV2Digest {
		return invalidCommand()
	}
	for _, bound := range selection.Bindings {
		if bound.Revision != "participant-control-provider/v2" || !componentPresent(input.ProvidersV2[bound.Instance]) {
			return invalidCommand()
		}
	}
	slots := make(map[string]controlSelectionSlot, len(selection.Slots))
	for _, slot := range selection.Slots {
		slots[slot.ID] = slot
	}
	for _, slot := range selection.Slots {
		stage, present := input.Stages[slot.ID]
		if !present || !validControlStage(stage, slot, slots) {
			return invalidCommand()
		}
	}
	return nil
}

func validControlStage(stage ControlStageBinding, slot controlSelectionSlot, slots map[string]controlSelectionSlot) bool {
	if admission.CheckFragment(stage.UnavailableProjection, admission.ControlArtifactReference) != nil ||
		stage.CommitOn != nil && *stage.CommitOn != evaluationDomain && *stage.CommitOn != "parent-release" {
		return false
	}
	ref, _ := stage.UnavailableProjection.Document().(map[string]any)
	if ref[keyKind] != projectionOperation {
		return false
	}
	if stage.StatePredecessorSlotID == nil {
		return true
	}
	predecessor := *stage.StatePredecessorSlotID
	return slots[predecessor].Instance == slot.Instance &&
		slices.ContainsFunc(slot.Dependencies, func(input struct {
			Slot string `json:"slot_id"`
		}) bool {
			return input.Slot == predecessor
		})
}

func copyControlStages(stages map[string]ControlStageBinding) map[string]ControlStageBinding {
	out := maps.Clone(stages)
	for id, stage := range out {
		if stage.CommitOn != nil {
			stage.CommitOn = new(*stage.CommitOn)
		}
		if stage.StatePredecessorSlotID != nil {
			stage.StatePredecessorSlotID = new(*stage.StatePredecessorSlotID)
		}
		out[id] = stage
	}
	return out
}
