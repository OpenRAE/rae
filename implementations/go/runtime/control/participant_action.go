package control

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

func (p *runtimeOwner) participantAction(request runtimecontract.ParticipantActionRequest) (string, any, applyEffect, error) {
	input, err := runtimecontract.ParticipantActionInputFor(request)
	if err != nil || componentPresent(p.target.components.NativeActions) || input.RequiresTerminalOutcome || input.ActionResult != nil {
		return "", nil, nil, invalidCommand()
	}
	return keyAction, participantActionArguments(input), func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
		episodes, _ := snapshot.ParticipantEpisodeResults.Value()
		state := episodes[input.ParticipantAddress]
		if status, _ := state.Status.Value(); status != stateRunning {
			return runtimecontract.ApplyResult{Snapshot: snapshot, Diagnostics: []diagnostic.Diagnostic{{
				Code: "runtime.participant-action.episode-not-running", Domain: participantDomain, Address: input.ParticipantAddress,
				Severity: severityError, Message: "The participant episode must be running to admit an action.",
			}}}, nil
		}
		working, err := isolatedSnapshot(snapshot)
		if err != nil {
			return runtimecontract.ApplyResult{}, err
		}
		out, err := p.target.components.Participant.AdmitAction(ctx, request, working)
		if err != nil || !out.Success {
			return out, err
		}
		if !preservesParticipantControlEvaluations(snapshot.ParticipantControlEvaluationHistory, out.Snapshot.ParticipantControlEvaluationHistory) {
			return runtimecontract.ApplyResult{Snapshot: snapshot, Diagnostics: []diagnostic.Diagnostic{{
				Code: "runtime.backend-contract-invalid", Domain: participantDomain, Address: input.ParticipantAddress,
				Severity: severityError, Message: "The participant action result changed runtime-owned control evaluation history.",
			}}}, nil
		}
		if !recordedActionAttempt(snapshot, out.Snapshot, input) {
			return runtimecontract.ApplyResult{}, fault.New(fault.EvidenceIntegrity, "runtime-participant-action-result-invalid", nil)
		}
		return out, nil
	}, nil
}

func preservesParticipantControlEvaluations(before, after binding.Field[map[string][]map[string]json.RawMessage]) bool {
	prior, priorPresent := before.Value()
	proposed, proposedPresent := after.Value()
	return priorPresent == proposedPresent && maps.EqualFunc(prior, proposed, func(left, right []map[string]json.RawMessage) bool {
		return slices.EqualFunc(left, right, func(left, right map[string]json.RawMessage) bool {
			return maps.EqualFunc(left, right, func(left, right json.RawMessage) bool {
				return bytes.Equal(left, right)
			})
		})
	})
}

func participantActionArguments(input runtimecontract.ParticipantActionInput) map[string]any {
	return map[string]any{keyParticipantAddress: input.ParticipantAddress, "action_contract_address": input.ActionContractAddress,
		"observation_boundary_address": input.ObservationBoundaryAddress, "action_instance_id": input.ActionInstanceID,
		"implementation_manifest": input.ImplementationManifest, "implementation_selection": participantFragmentDocument(input.ImplementationSelection),
		keyEvidenceRefs: input.EvidenceRefs, "visible_refs": input.VisibleRefs, "disclosed_refs": input.DisclosedRefs,
		"observation_boundary_evidence_refs": input.ObservationBoundaryEvidenceRefs, "temporal_contexts": participantFragments(input.TemporalContexts),
		"validated_selection": participantFragmentDocument(input.ValidatedSelection), "state_transition_kind": input.StateTransitionKind,
		"post_state_digest": input.PostStateDigest, "target_addresses": input.TargetAddresses,
		"execution_scope_ref": input.ExecutionScopeRef, "execution_generation": input.ExecutionGeneration,
		"resource_measurement_requirements": participantFragments(input.ResourceMeasurementRequirements), "temporal_evidence": participantFragments(input.TemporalEvidence),
	}
}

func participantFragmentDocument(fragment admission.Fragment) any {
	if fragment == nil {
		return nil
	}
	return fragment.Document()
}

func participantFragments(fragments []admission.Fragment) []any {
	items := make([]any, 0, len(fragments))
	for _, fragment := range fragments {
		items = append(items, participantFragmentDocument(fragment))
	}
	return items
}

func recordedActionAttempt(before, after binding.RuntimeSnapshotV1, input runtimecontract.ParticipantActionInput) bool {
	old, _ := before.ParticipantBehaviorHistory.Value()
	current, _ := after.ParticipantBehaviorHistory.Value()
	episodes, _ := before.ParticipantEpisodeResults.Value()
	state := episodes[input.ParticipantAddress]
	episode, _ := state.EpisodeId.Value()
	prior, next := old[input.ParticipantAddress], current[input.ParticipantAddress]
	if len(next) <= len(prior) || len(next)-len(prior) > 1024 || !sameWire(prior, next[:len(prior)]) && len(prior) > 0 {
		return false
	}
	attempts := 0
	for _, event := range next[len(prior):] {
		instance, _ := event.ActionInstanceId.Value()
		id, _ := event.EpisodeId.Value()
		participant, _ := event.ParticipantAddress.Value()
		if instance != input.ActionInstanceID || id != episode || participant != input.ParticipantAddress {
			return false
		}
		kind, _ := event.EventType.Value()
		if string(kind) == "action_attempted" {
			attempts++
		}
	}
	return attempts == 1
}

func scopedParticipantActionChange(before, after binding.RuntimeSnapshotV1, participant string, changed []string) bool {
	if len(changed) != 1 || changed[0] != participant {
		return false
	}
	previous, err := transportObject(before)
	next, nextErr := transportObject(after)
	if err != nil || nextErr != nil {
		return false
	}
	const history = "participant_behavior_history"
	old, _ := previous[history].(map[string]any)
	updated, _ := next[history].(map[string]any)
	if updated[participant] == nil || sameWire(old[participant], updated[participant]) {
		return false
	}
	delete(old, participant)
	delete(updated, participant)
	if len(old) == 0 && len(updated) == 0 {
		delete(previous, history)
		delete(next, history)
	}
	return sameWire(previous, next)
}
