package control

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type controlApplication struct {
	Policy string `json:"policy_ref"`
	State  string `json:"prior_state_ref"`
	Head   int64  `json:"expected_history_head"`
	Order  int64  `json:"effective_order"`
	Step   string `json:"script_step_ref"`
}

type controlEpisode struct {
	State     string
	Revision  int64
	LastOrder *int64
	Cursor    int
}

func (p *runtimeOwner) recordControlApplication(ctx context.Context, identity Identity, participant string, intent admission.Fragment,
	evidence *CrossingEvidence, key string, baseline provider.SnapshotState, spec controlSpecification) (binding.OperationReceiptV1, error) {
	input, _ := intent.Document().(map[string]any)
	episode, _ := input[keyEpisodeID].(string)
	archived, err := p.archivedEpisodePolicies(ctx, participant)
	if err != nil || archived[episode] == nil {
		return binding.OperationReceiptV1{}, provider.ErrConflict
	}
	fragment, policy, err := p.compiledControlPolicy(spec, episode)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	edgeIndex := slices.IndexFunc(policy.Transitions, func(edge controlTransition) bool {
		return edge.Address == input["declaration_ref"] && edge.Kind == input[keyKind]
	})
	if edgeIndex < 0 {
		return binding.OperationReceiptV1{}, provider.ErrConflict
	}
	edge := policy.Transitions[edgeIndex]
	source, target, found := controlEdgeStates(spec, edge)
	if !found || !participantControllerAllowed(identity, participant, source.Controller) {
		return binding.OperationReceiptV1{}, fault.New(fault.Authorization, "runtime-participant-controller-forbidden", nil)
	}
	candidate, err := p.controlCandidate(identity, participant, input, evidence, key, baseline)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if previous, replayErr := p.providerReplay(ctx, candidate, ""); replayErr != nil || previous != nil {
		if replayErr != nil {
			return binding.OperationReceiptV1{}, replayErr
		}
		return previous.Receipt(), nil
	}
	var application controlApplication
	if encodeErr := encodeTo(input["application"], &application); encodeErr != nil {
		return binding.OperationReceiptV1{}, encodeErr
	}
	working, reason, err := p.controlIngress(ctx, identity, baseline, candidate,
		controlDeclaration(spec, source, edge, episode), input, evidence, application.Order)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if reason != "" {
		return p.publishControlDecision(ctx, baseline, working, candidate, participant, reason, nil)
	}
	return p.finishControlApplication(ctx, baseline, working, candidate, input, intent, spec, policy, source, target, edge, application, archived, fragment)
}

func (p *runtimeOwner) finishControlApplication(ctx context.Context, baseline provider.SnapshotState, working binding.RuntimeSnapshotV1,
	candidate provider.OperationRecord, input map[string]any, intent admission.Fragment, spec controlSpecification,
	policy controlPolicy, source, target controllerState, edge controlTransition, application controlApplication,
	archived map[string]admission.Fragment, fragment admission.Fragment) (binding.OperationReceiptV1, error) {
	working, reason, err := p.applyControlApplication(ctx, working, spec, policy, source, target, edge, application, archived, fragment, intent)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	var proof json.RawMessage
	if edge.Kind == cancellationAction {
		proof, err = p.sealCancellation(ctx, baseline, working, spec.Participant, input, reason == "")
		if err != nil {
			return binding.OperationReceiptV1{}, err
		}
	}
	return p.publishControlDecision(ctx, baseline, working, candidate, spec.Participant, reason, proof)
}

func controlEdgeStates(spec controlSpecification, edge controlTransition) (controllerState, controllerState, bool) {
	source := slices.IndexFunc(spec.States, func(state controllerState) bool { return state.Address == edge.Source })
	target := slices.IndexFunc(spec.States, func(state controllerState) bool { return state.Address == edge.Target })
	if source < 0 || target < 0 {
		return controllerState{}, controllerState{}, false
	}
	return spec.States[source], spec.States[target], true
}

func (p *runtimeOwner) applyControlApplication(ctx context.Context, snapshot binding.RuntimeSnapshotV1, spec controlSpecification, policy controlPolicy,
	source, destination controllerState, edge controlTransition, application controlApplication, archived map[string]admission.Fragment,
	currentPolicy, intent admission.Fragment) (binding.RuntimeSnapshotV1, string, error) {
	input, _ := intent.Document().(map[string]any)
	episode, _ := input[keyEpisodeID].(string)
	policyFragment := archived[episode]
	cut, err := p.resolveLiveControlCut(ctx, snapshot, policyFragment, intent)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, "", err
	}
	histories, _ := snapshot.ParticipantControlHistory.Value()
	history := histories[spec.Participant]
	if len(history) >= 4095 {
		return binding.RuntimeSnapshotV1{}, "", provider.ErrConflict
	}
	prior, err := readControlHistory(spec.Participant, history)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, "", err
	}
	live, err := foldControlEpisode(policy, episode, prior)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, "", err
	}
	stateRefs := preferredReferences(source.ScopeAddresses, source.ScopeRefs)
	if len(stateRefs) == 0 {
		return binding.RuntimeSnapshotV1{}, "", provider.ErrConflict
	}
	var evidence []string
	if encodeErr := encodeTo(input[keyEvidenceRefs], &evidence); encodeErr != nil {
		return binding.RuntimeSnapshotV1{}, "", encodeErr
	}
	episodes, _ := snapshot.ParticipantEpisodeResults.Value()
	state := episodes[spec.Participant]
	activeEpisode, _ := state.EpisodeId.Value()
	activeStatus, _ := state.Status.Value()
	expected, _ := input["expected_state_revision"].(json.Number)
	begin, end, scriptReason := applicationWindow(policy, live, edge, source, destination, application)
	reason := applicationRefusal(policy, live, source, destination, edge, application, cut, len(history), evidence,
		activeEpisode == episode && activeStatus == stateRunning, sameCarrier(currentPolicy.Document(), policyFragment.Document()), input)
	if reason == "" {
		reason = scriptReason
	}
	predecessor, targetFound := findControlTarget(prior, episode, input)
	if reason == "" && !targetFound && !p.externalControlTarget(ctx, spec.Participant, episode, len(history), input) {
		reason = "invalid-target"
	}
	detail := applicationDetail(application, input, edge, live, source, len(history), begin, end, expected, reason)
	newEvent := p.controlEvent(spec.Participant, episode, source.Controller, stateRefs[0], controlOccurrenceV2, decimal(application.Order), predecessor, input, detail)
	policyDocument, _ := policyFragment.Document().(map[string]any)
	newEvent["policy"], newEvent["semantics"] = policyDocument["pin"], reusableControlSemantics
	policies, err := controlPolicyDocuments(archived)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, "", err
	}
	next, err := p.verifyControlHistory(ctx, spec, prior, history, newEvent, policies)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, "", err
	}
	output, err := putControlHistory(snapshot, spec.Participant, next)
	return output, reason, err
}

func controlPolicyDocuments(archived map[string]admission.Fragment) ([][]byte, error) {
	policies := make([][]byte, 0, len(archived))
	for _, fragment := range archived {
		raw, err := json.Marshal(fragment.Document())
		if err != nil {
			return nil, err
		}
		policies = append(policies, raw)
	}
	return policies, nil
}

func foldControlEpisode(policy controlPolicy, episode string, records []retainedControl) (controlEpisode, error) {
	live := controlEpisode{State: policy.InitialState}
	for _, row := range records {
		if row.Episode != episode || row.Details[keyDisposition] != stateAccepted {
			continue
		}
		detail := row.Details
		previous, _ := detail["expected_state_revision"].(json.Number)
		value, _ := previous.Int64()
		order, _ := detail["effective_order"].(json.Number)
		tick, err := order.Int64()
		result, _ := detail["resulting_state_ref"].(string)
		if row.Revision != controlOccurrenceV2 || err != nil || detail["prior_state_ref"] != live.State || value != live.Revision ||
			!validReference(result) || live.LastOrder != nil && tick <= *live.LastOrder {
			return controlEpisode{}, fault.New(fault.EvidenceIntegrity, "runtime-participant-control-history-invalid", nil)
		}
		live.State, live.Revision, live.LastOrder = result, live.Revision+1, new(tick)
		live.Cursor++
	}
	return live, nil
}

func applicationWindow(policy controlPolicy, episode controlEpisode, edge controlTransition, source, target controllerState,
	request controlApplication) (int64, int64, string) {
	begin := max(edge.From, source.From, target.From)
	end := min(edge.Until, source.Until, target.Until)
	if policy.Form == "finite-script" {
		if episode.Cursor >= len(policy.Steps) {
			return begin, end, "script-exhausted"
		}
		step := policy.Steps[episode.Cursor]
		if request.Step != step.Address || edge.Address != step.Transition || step.Expected != nil && *step.Expected != episode.Revision {
			return begin, end, "script-step-mismatch"
		}
		if step.From != nil && step.Until != nil {
			begin, end = max(begin, *step.From), min(end, *step.Until)
		}
	} else if request.Step != "" {
		return begin, end, "script-step-mismatch"
	}
	if request.Order < begin || request.Order > end {
		return begin, end, "late-authority"
	}
	return begin, end, ""
}

func applicationRefusal(policy controlPolicy, live controlEpisode, source, target controllerState, edge controlTransition,
	application controlApplication, cut LiveCut, head int, evidence []string, running, currentPolicy bool, request map[string]any) string {
	expected, _ := request["expected_state_revision"].(json.Number)
	value, _ := expected.Int64()
	completion, _ := request["completion_evidence_ref"].(string)
	switch {
	case !running:
		return "episode-not-running"
	case !currentPolicy || application.Policy != policy.Address || request["policy_revision"] != policy.Revision:
		return "stale-policy"
	case application.Head != int64(head):
		return "stale-history-head"
	case application.State != live.State || edge.Source != live.State || value != live.Revision:
		return "stale-state"
	case policy.Order != "total-effective-order":
		return "unsupported-order-strategy"
	case cut.RequestRef != request["client_correlation_id"] || cut.EffectiveOrder != application.Order || live.LastOrder != nil && application.Order <= *live.LastOrder:
		return "non-increasing-order"
	case source.Status != stateActive || target.Status != stateActive ||
		!containsReferences(cut.ActiveAuthorityBasisRefs, preferredReferences(source.AuthorityAddresses, source.AuthorityRefs)) ||
		!containsReferences(cut.ActiveAuthorityBasisRefs, preferredReferences(target.AuthorityAddresses, target.AuthorityRefs)):
		return "revoked-authority"
	case !containsReferences(cut.AuthorizedScopeRefs, preferredReferences(source.ScopeAddresses, source.ScopeRefs)) ||
		!containsReferences(cut.AuthorizedScopeRefs, preferredReferences(target.ScopeAddresses, target.ScopeRefs)):
		return "scope-widened"
	case !containsReferences(cut.EvidenceRefs, evidence) || completion != "" && !slices.Contains(cut.EvidenceRefs, completion):
		return "missing-evidence"
	case value >= 1_000_000:
		return "coordinate-out-of-range"
	default:
		return ""
	}
}

func applicationDetail(request controlApplication, input map[string]any, edge controlTransition, current controlEpisode,
	source controllerState, count int, start, end int64, expected json.Number, reason string) map[string]any {
	authority := preferredReferences(source.AuthorityAddresses, source.AuthorityRefs)
	scopes := preferredReferences(source.ScopeAddresses, source.ScopeRefs)
	if reason != "" {
		return map[string]any{keyDisposition: stateRejected, "occurrence_revision": count + 1, "reason_code": reason,
			"attempted": map[string]any{"permitted_transition_ref": edge.Address, keyKind: edge.Kind, keyStateRef: request.State,
				"expected_state_revision": expected, "expected_history_head": request.Head, "effective_order": request.Order,
				keyControllerRef: source.Controller, keyAuthorityBasisRefs: authority, "controlled_scope_refs": scopes,
				"script_step_ref": optionalControlRef(request.Step)},
			stateObserved: map[string]any{keyStateRef: current.State, "state_revision": current.Revision,
				"last_accepted_order": current.LastOrder, "history_head": count},
			"state_change": noReference, "limitation_refs": input["limitation_refs"]}
	}
	detail := maps.Clone(input)
	for _, key := range []string{"application", "client_correlation_id", "declaration_ref", keyEpisodeID, "policy_revision", keyProvenanceRefs, keyEvidenceRefs, keyObjectMarkingRefs} {
		delete(detail, key)
	}
	maps.Copy(detail, map[string]any{keyDisposition: stateAccepted, "occurrence_revision": count + 1, "permitted_transition_ref": edge.Address,
		"prior_state_ref": current.State, "resulting_state_ref": edge.Target, "resulting_state_revision": current.Revision + 1,
		"expected_history_head": request.Head, keyControllerRef: source.Controller, keyAuthorityBasisRefs: authority,
		"controlled_scope_refs": scopes, "effective_order": request.Order, keyValidFromOrder: start, keyValidUntilOrder: end,
		"script_step_ref": optionalControlRef(request.Step)})
	if edge.Kind == proposalKind {
		detail["admission_status"] = "not-admitted"
	}
	return detail
}

func optionalControlRef(value string) any {
	if value == "" {
		return nil
	}
	return value
}
