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

const keyControlApplication = "application"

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

type controlApplicationTransition struct {
	policy         controlPolicy
	edge           controlTransition
	source, target controllerState
	request        controlApplication
}

type controlApplicationPlan struct {
	spec                  controlSpecification
	transition            controlApplicationTransition
	archived              map[string]admission.Fragment
	currentPolicy, intent admission.Fragment
}

type controlApplicationCut struct {
	live                   controlEpisode
	cut                    LiveCut
	head                   int
	evidence               []string
	running, currentPolicy bool
}

func (p *runtimeOwner) recordControlApplication(ctx context.Context, request controlRecordRequest, intent admission.Fragment,
	spec controlSpecification) (binding.OperationReceiptV1, error) {
	input, _ := intent.Document().(map[string]any)
	episode, _ := input[keyEpisodeID].(string)
	plan, err := p.loadControlApplicationPlan(ctx, request, spec, intent)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	candidate, err := p.controlCandidate(request.identity, request.participant, input, request.evidence, request.key, request.baseline)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if previous, replayErr := p.replayControlApplication(ctx, request, candidate); replayErr != nil || previous != nil {
		if replayErr != nil {
			return binding.OperationReceiptV1{}, replayErr
		}
		return previous.Receipt(), nil
	}
	transition := plan.transition
	cut, governed, reason, err := p.controlIngress(ctx, request, candidate,
		controlDeclaration(spec, transition.source, transition.edge, episode), input, transition.request.Order)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if reason != "" {
		return p.publishControlDecision(ctx, request.baseline, cut, candidate, request.participant, reason, nil)
	}
	if !sameWire(input, governed) {
		plan.intent, err = admission.AdmitFragment(p.validator, admission.ParticipantControlIntent, governed, snapshotLimits())
		if err != nil {
			return binding.OperationReceiptV1{}, err
		}
	}
	return p.finishControlApplication(ctx, request.baseline, cut, candidate, governed, plan)
}

//nolint:ireturn // The store returns the sealed operation record.
func (p *runtimeOwner) replayControlApplication(ctx context.Context, request controlRecordRequest, candidate provider.OperationRecord) (provider.OperationRecord, error) {
	if request.evidence == nil {
		return p.replayProviderClaim(ctx, candidate, "", true)
	}
	return p.replayControl(ctx, request, candidate)
}

func (p *runtimeOwner) loadControlApplicationPlan(ctx context.Context, request controlRecordRequest, spec controlSpecification,
	intent admission.Fragment) (controlApplicationPlan, error) {
	input, _ := intent.Document().(map[string]any)
	episode, _ := input[keyEpisodeID].(string)
	archived, err := p.archivedEpisodePolicies(ctx, request.participant)
	if err != nil || archived[episode] == nil {
		return controlApplicationPlan{}, provider.ErrConflict
	}
	fragment, policy, err := p.compiledControlPolicy(spec, episode)
	if err != nil {
		return controlApplicationPlan{}, err
	}
	edgeIndex := slices.IndexFunc(policy.Transitions, func(edge controlTransition) bool {
		return edge.Address == input[keyDeclarationRef] && edge.Kind == input[keyKind]
	})
	if edgeIndex < 0 {
		return controlApplicationPlan{}, provider.ErrConflict
	}
	edge := policy.Transitions[edgeIndex]
	source, target, found := controlEdgeStates(spec, edge)
	if !found || !participantControllerAllowed(request.identity, request.participant, source.Controller) {
		return controlApplicationPlan{}, fault.New(fault.Authorization, "runtime-participant-controller-forbidden", nil)
	}
	var application controlApplication
	if encodeErr := encodeTo(input[keyControlApplication], &application); encodeErr != nil {
		return controlApplicationPlan{}, encodeErr
	}
	return controlApplicationPlan{
		spec: spec, transition: controlApplicationTransition{policy: policy, edge: edge, source: source, target: target, request: application},
		archived: archived, currentPolicy: fragment, intent: intent,
	}, nil
}

func (p *runtimeOwner) finishControlApplication(ctx context.Context, baseline provider.SnapshotState, cut CrossingCut,
	candidate provider.OperationRecord, input map[string]any, plan controlApplicationPlan) (binding.OperationReceiptV1, error) {
	working, reason, err := p.applyControlApplication(ctx, cut.NextSnapshot, plan)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	var proof json.RawMessage
	if plan.transition.edge.Kind == cancellationAction {
		proof, err = p.sealCancellation(ctx, baseline, working, plan.spec.Participant, input, reason == "")
		if err != nil {
			return binding.OperationReceiptV1{}, err
		}
	}
	cut.NextSnapshot = working
	return p.publishControlDecision(ctx, baseline, cut, candidate, plan.spec.Participant, reason, proof)
}

func controlEdgeStates(spec controlSpecification, edge controlTransition) (controllerState, controllerState, bool) {
	source := slices.IndexFunc(spec.States, func(state controllerState) bool { return state.Address == edge.Source })
	target := slices.IndexFunc(spec.States, func(state controllerState) bool { return state.Address == edge.Target })
	if source < 0 || target < 0 {
		return controllerState{}, controllerState{}, false
	}
	return spec.States[source], spec.States[target], true
}

func (p *runtimeOwner) applyControlApplication(ctx context.Context, snapshot binding.RuntimeSnapshotV1,
	plan controlApplicationPlan) (binding.RuntimeSnapshotV1, string, error) {
	spec, transition := plan.spec, plan.transition
	histories, _ := snapshot.ParticipantControlHistory.Value()
	history := histories[spec.Participant]
	if len(history) >= admission.MaxParticipantControlOccurrences {
		return binding.RuntimeSnapshotV1{}, "", provider.ErrConflict
	}
	input, _ := plan.intent.Document().(map[string]any)
	episode, _ := input[keyEpisodeID].(string)
	policyFragment := plan.archived[episode]
	cut, err := p.resolveLiveControlCut(ctx, snapshot, policyFragment, plan.intent)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, "", err
	}
	prior, err := readControlHistory(spec.Participant, history)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, "", err
	}
	live, err := foldControlEpisode(transition.policy, episode, prior)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, "", err
	}
	stateRefs := preferredReferences(transition.source.ScopeAddresses, transition.source.ScopeRefs)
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
	observed := controlApplicationCut{
		live: live, cut: cut, head: len(history), evidence: evidence,
		running:       activeEpisode == episode && activeStatus == stateRunning,
		currentPolicy: sameCarrier(plan.currentPolicy.Document(), policyFragment.Document()),
	}
	begin, end, scriptReason := applicationWindow(transition.policy, live, transition.edge, transition.source, transition.target, transition.request)
	reason := applicationRefusal(transition, observed, input)
	if reason == "" {
		reason = scriptReason
	}
	predecessor, targetFound := findControlTarget(prior, episode, input)
	if reason == "" && !targetFound && !p.externalControlTarget(ctx, spec.Participant, episode, len(history), input) {
		reason = "invalid-target"
	}
	detail := applicationDetail(transition, observed, input, begin, end, reason)
	newEvent := p.controlEvent(controlEventLocation{
		participant: spec.Participant, episode: episode, controller: transition.source.Controller, scope: stateRefs[0],
		version: controlOccurrenceV2, order: decimal(transition.request.Order), predecessor: predecessor,
	}, input, detail)
	policyDocument, _ := policyFragment.Document().(map[string]any)
	newEvent["policy"], newEvent["semantics"] = policyDocument["pin"], reusableControlSemantics
	policies, err := controlPolicyDocuments(plan.archived)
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

func applicationRefusal(transition controlApplicationTransition, observed controlApplicationCut, request map[string]any) string {
	policy, application, live, cut := transition.policy, transition.request, observed.live, observed.cut
	source, target := transition.source, transition.target
	expected, _ := request["expected_state_revision"].(json.Number)
	value, _ := expected.Int64()
	completion, _ := request["completion_evidence_ref"].(string)
	switch {
	case !observed.running:
		return "episode-not-running"
	case !observed.currentPolicy || application.Policy != policy.Address || request[keyPolicyRevision] != policy.Revision:
		return "stale-policy"
	case application.Head != int64(observed.head):
		return "stale-history-head"
	case application.State != live.State || transition.edge.Source != live.State || value != live.Revision:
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
	case !containsReferences(cut.EvidenceRefs, observed.evidence) || completion != "" && !slices.Contains(cut.EvidenceRefs, completion):
		return "missing-evidence"
	case value >= 1_000_000:
		return "coordinate-out-of-range"
	default:
		return ""
	}
}

func applicationDetail(transition controlApplicationTransition, observed controlApplicationCut, input map[string]any,
	start, end int64, reason string) map[string]any {
	request, edge, source, current, count := transition.request, transition.edge, transition.source, observed.live, observed.head
	expected, _ := input["expected_state_revision"].(json.Number)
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
	for _, key := range []string{keyControlApplication, "client_correlation_id", keyDeclarationRef, keyEpisodeID, keyPolicyRevision, keyProvenanceRefs, keyEvidenceRefs, keyObjectMarkingRefs} {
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
