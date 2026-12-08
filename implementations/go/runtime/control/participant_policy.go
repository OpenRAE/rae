package control

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const episodeControlAdmission = "mixed-control-episode-admission-v1"

type controlPolicy struct {
	Address      string              `json:"address"`
	Form         string              `json:"form"`
	Revision     string              `json:"policy_revision"`
	Order        string              `json:"order_strategy"`
	InitialState string              `json:"initial_state_address"`
	Transitions  []controlTransition `json:"permitted_transitions"`
	Steps        []controlScriptStep `json:"script_steps"`
}

type controlScriptStep struct {
	Address    string `json:"address"`
	Transition string `json:"permitted_transition_address"`
	Expected   *int64 `json:"expected_state_revision"`
	From       *int64 `json:"valid_from_order"`
	Until      *int64 `json:"valid_until_order"`
	TargetKind string `json:"target_kind"`
	TargetStep string `json:"target_step_address"`
}

type episodePolicyAdmission struct {
	Policy json.RawMessage `json:"policy"`
	Cut    LiveCut         `json:"cut"`
}

//nolint:ireturn // Only the admission package mints the sealed fragment.
func (p *runtimeOwner) compiledControlPolicy(spec controlSpecification, episode string) (admission.Fragment, controlPolicy, error) {
	var policy controlPolicy
	if json.Unmarshal(spec.Policy, &policy) != nil || !validReference(policy.Address) {
		return nil, policy, invalidCommand()
	}
	states := make([]any, 0, len(spec.States))
	for _, state := range spec.States {
		states = append(states, map[string]any{keyStateRef: state.Address, keyControllerRef: state.Controller,
			keyAuthorityBasisRefs: preferredReferences(state.AuthorityAddresses, state.AuthorityRefs),
			"scope_refs":          preferredReferences(state.ScopeAddresses, state.ScopeRefs), "authority_status": state.Status,
			keyValidFromOrder: state.From, keyValidUntilOrder: state.Until})
	}
	transitions := make([]any, 0, len(policy.Transitions))
	for _, transition := range policy.Transitions {
		transitions = append(transitions, map[string]any{"transition_ref": transition.Address, keyKind: transition.Kind,
			"from_state_ref": transition.Source, "to_state_ref": transition.Target, keyValidFromOrder: transition.From,
			keyValidUntilOrder: transition.Until, "target_kinds": append([]string{}, transition.TargetKinds...)})
	}
	steps := make([]any, 0, len(policy.Steps))
	for _, step := range policy.Steps {
		row := map[string]any{"step_ref": step.Address, "transition_ref": step.Transition, "expected_state_revision": step.Expected,
			keyValidFromOrder: step.From, keyValidUntilOrder: step.Until}
		if step.TargetKind != "" {
			row["target_kind"] = step.TargetKind
		}
		if step.TargetStep != "" {
			row["target_step_ref"] = step.TargetStep
		}
		steps = append(steps, row)
	}
	doc := map[string]any{"semantics": reusableControlSemantics, keyParticipantAddress: spec.Participant,
		keyEpisodeID: episode, "pin": map[string]any{"behavior_specification_ref": spec.Address,
			"policy_ref": policy.Address, keyPolicyRevision: policy.Revision, "form": policy.Form},
		"order_strategy": policy.Order, "initial_state_ref": policy.InitialState,
		"behavior_scope_refs": preferredReferences(spec.ScopeAddresses, spec.ScopeRefs),
		"states":              states, "transitions": transitions, "script_steps": steps}
	carrier, err := transportObject(doc)
	if err != nil {
		return nil, policy, err
	}
	fragment, err := admission.AdmitFragment(p.validator, admission.ParticipantControlPolicy, carrier, snapshotLimits())
	return fragment, policy, err
}

func (p *runtimeOwner) resolveLiveControlCut(ctx context.Context, baseline binding.RuntimeSnapshotV1, policy, intent admission.Fragment) (LiveCut, error) {
	cut, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (LiveCut, error) {
		snapshot, err := isolatedSnapshot(baseline)
		if err != nil {
			return LiveCut{}, err
		}
		return p.mixed.resolver.ResolveCut(ctx, policy, intent, snapshot)
	})
	if err != nil || !validLiveControlCut(cut) {
		return LiveCut{}, fault.New(fault.Conflict, "runtime-participant-control-cut-unavailable", nil)
	}
	cut.ActiveAuthorityBasisRefs = slices.Clone(cut.ActiveAuthorityBasisRefs)
	cut.AuthorizedScopeRefs = slices.Clone(cut.AuthorizedScopeRefs)
	cut.EvidenceRefs = slices.Clone(cut.EvidenceRefs)
	return cut, nil
}

func validLiveControlCut(cut LiveCut) bool {
	if !validReference(cut.RequestRef) || cut.EffectiveOrder < 0 || cut.EffectiveOrder > 1_000_000 || len(cut.EvidenceRefs) == 0 {
		return false
	}
	for _, refs := range [][]string{cut.ActiveAuthorityBasisRefs, cut.AuthorizedScopeRefs, cut.EvidenceRefs} {
		if len(refs) > 256 {
			return false
		}
		seen := make(map[string]bool, len(refs))
		for _, ref := range refs {
			if !validReference(ref) || seen[ref] {
				return false
			}
			seen[ref] = true
		}
	}
	return true
}

func (p *runtimeOwner) episodeControlProof(ctx context.Context, baseline, candidate binding.RuntimeSnapshotV1, participant string) (json.RawMessage, error) {
	if p.mixed == nil {
		return nil, nil
	}
	oldResults, _ := baseline.ParticipantEpisodeResults.Value()
	newResults, _ := candidate.ParticipantEpisodeResults.Value()
	previous, current := oldResults[participant], newResults[participant]
	oldEpisode, _ := previous.EpisodeId.Value()
	episode, _ := current.EpisodeId.Value()
	if episode == oldEpisode {
		return nil, nil
	}
	spec, found, err := p.reusableControlSpecification(participant)
	if err != nil || !found {
		return nil, err
	}
	status, _ := current.Status.Value()
	if status != stateRunning {
		return nil, provider.ErrConflict
	}
	archived, err := p.archivedEpisodePolicies(ctx, participant)
	if err != nil || archived[episode] != nil {
		return nil, provider.ErrConflict
	}
	fragment, policy, err := p.compiledControlPolicy(spec, episode)
	if err != nil {
		return nil, err
	}
	index := slices.IndexFunc(spec.States, func(state controllerState) bool { return state.Address == policy.InitialState })
	if index < 0 {
		return nil, invalidCommand()
	}
	cut, err := p.resolveLiveControlCut(ctx, baseline, fragment, nil)
	state := spec.States[index]
	if err != nil || state.Status != stateActive || cut.EffectiveOrder < state.From || cut.EffectiveOrder > state.Until ||
		!containsReferences(cut.ActiveAuthorityBasisRefs, preferredReferences(state.AuthorityAddresses, state.AuthorityRefs)) ||
		!containsReferences(cut.AuthorizedScopeRefs, preferredReferences(state.ScopeAddresses, state.ScopeRefs)) {
		return nil, provider.ErrConflict
	}
	policyBytes, err := json.Marshal(fragment.Document())
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(episodePolicyAdmission{Policy: policyBytes, Cut: cut})
	if err != nil {
		return nil, err
	}
	return json.Marshal(participantProjection{Contract: episodeControlAdmission, Payload: payload})
}

func (p *runtimeOwner) reusableControlSpecification(participant string) (controlSpecification, bool, error) {
	document := p.mixed.model.Document()
	rows, _ := document["behavior_specifications"].(map[string]any)
	var spec controlSpecification
	for _, row := range rows {
		fields, _ := row.(map[string]any)
		if fields["mixed_control_participant_address"] != participant || fields["mixed_control_policy"] == nil {
			continue
		}
		if spec.Address != "" {
			return controlSpecification{}, false, provider.ErrConflict
		}
		if err := encodeTo(row, &spec); err != nil {
			return controlSpecification{}, false, err
		}
	}
	return spec, spec.Address != "", nil
}

func (p *runtimeOwner) archivedEpisodePolicies(ctx context.Context, participant string) (map[string]admission.Fragment, error) {
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return nil, err
	}
	policies := make(map[string]admission.Fragment)
	for _, record := range records {
		if record == nil {
			return nil, provider.ErrConflict
		}
		data := provider.OperationData(record)
		if data.ParticipantResult == nil || record.AdmissionContext().OperationKind != participantActionKind {
			continue
		}
		policy, owner, episode, err := retainedEpisodePolicy(data.ParticipantResult)
		if err != nil {
			return nil, err
		}
		if owner != participant {
			continue
		}
		if policies[episode] != nil {
			return nil, provider.ErrConflict
		}
		fragment, err := p.admitArchivedEpisodePolicy(policy)
		if err != nil {
			return nil, err
		}
		policies[episode] = fragment
	}
	return policies, nil
}

//nolint:ireturn // Admission fragments use the contract-owned sealed interface.
func (p *runtimeOwner) admitArchivedEpisodePolicy(policy []byte) (admission.Fragment, error) {
	parsed, err := ingress.Parse(policy, snapshotLimits(), ingress.Object)
	if err != nil {
		return nil, err
	}
	return admission.AdmitFragment(p.validator, admission.ParticipantControlPolicy, parsed, snapshotLimits())
}

func retainedEpisodePolicy(raw json.RawMessage) (json.RawMessage, string, string, error) {
	var result participantProjection
	var proof episodePolicyAdmission
	if json.Unmarshal(raw, &result) != nil || result.Contract != episodeControlAdmission ||
		json.Unmarshal(result.Payload, &proof) != nil || !validLiveControlCut(proof.Cut) {
		return nil, "", "", invalidCommand()
	}
	var document map[string]json.RawMessage
	if json.Unmarshal(proof.Policy, &document) != nil {
		return nil, "", "", invalidCommand()
	}
	var owner, episode string
	if json.Unmarshal(document[keyParticipantAddress], &owner) != nil || json.Unmarshal(document[keyEpisodeID], &episode) != nil {
		return nil, "", "", invalidCommand()
	}
	return proof.Policy, owner, episode, nil
}
