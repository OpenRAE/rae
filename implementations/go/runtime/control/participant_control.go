package control

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/crossingtrace"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	controlHistory         = "participant_control_history"
	participantControlKind = "participant-control"
)

type controlSpecification struct {
	Address        string              `json:"address"`
	Participant    string              `json:"mixed_control_participant_address"`
	Revision       string              `json:"mixed_control_policy_revision"`
	Order          string              `json:"mixed_control_order_strategy"`
	InitialState   string              `json:"mixed_control_initial_state_address"`
	States         []controllerState   `json:"controller_states"`
	Transitions    []controlTransition `json:"control_transitions"`
	Policy         json.RawMessage     `json:"mixed_control_policy"`
	ScopeRefs      []string            `json:"authority_scope_refs"`
	ScopeAddresses []string            `json:"authority_scope_addresses"`
}

type controllerState struct {
	Address            string   `json:"address"`
	Controller         string   `json:"controller_address"`
	AuthorityRefs      []string `json:"authority_basis_refs"`
	AuthorityAddresses []string `json:"authority_basis_addresses"`
	ScopeRefs          []string `json:"scope_refs"`
	ScopeAddresses     []string `json:"scope_addresses"`
	Status             string   `json:"authority_status"`
	From               int64    `json:"valid_from_order"`
	Until              int64    `json:"valid_until_order"`
}

type controlTransition struct {
	Address     string   `json:"address"`
	Kind        string   `json:"transition_kind"`
	Source      string   `json:"from_state_address"`
	Target      string   `json:"to_state_address"`
	Revision    string   `json:"policy_revision"`
	Expected    int64    `json:"expected_state_revision"`
	Resulting   int64    `json:"resulting_state_revision"`
	Order       int64    `json:"effective_order"`
	From        int64    `json:"valid_from_order"`
	Until       int64    `json:"valid_until_order"`
	TargetKinds []string `json:"target_kinds"`
}

type retainedControl struct {
	EventID     string         `json:"event_id"`
	Participant string         `json:"participant_address"`
	Episode     string         `json:"episode_id"`
	Revision    string         `json:"schema_version"`
	Details     map[string]any `json:"occurrence"`
}

type controlRecordRequest struct {
	identity    Identity
	participant string
	evidence    *CrossingEvidence
	key         string
	baseline    provider.SnapshotState
}

func (p *runtimeOwner) RecordParticipantControl(ctx context.Context, identity Identity, participant string,
	intent admission.Fragment, evidence *CrossingEvidence, key string) (binding.OperationReceiptV1, error) {
	if err := p.authorize(ctx, identity, participantControlKind); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if !tryLockUntilCanceled(ctx, p.controlSubmissions.TryRLock) {
		return binding.OperationReceiptV1{}, ctx.Err()
	}
	defer p.controlSubmissions.RUnlock()
	return p.recordParticipantControl(ctx, identity, participant, intent, evidence, key)
}

func (p *runtimeOwner) recordParticipantControl(ctx context.Context, identity Identity, participant string,
	intent admission.Fragment, evidence *CrossingEvidence, key string) (binding.OperationReceiptV1, error) {
	if !address.Valid(participant) || admission.CheckFragment(intent, admission.ParticipantControlIntent) != nil {
		return binding.OperationReceiptV1{}, invalidCommand()
	}
	if p.mixed == nil {
		if !hasParticipantScope(identityScopes(identity), participant) {
			return binding.OperationReceiptV1{}, fault.New(fault.Authorization, "runtime-participant-controller-forbidden", nil)
		}
		return binding.OperationReceiptV1{}, invalidCommand()
	}
	if componentPresent(p.crossing) && evidence != nil {
		ctx = crossingtrace.Begin(ctx)
		crossingtrace.Record(ctx, crossingtrace.Event{Phase: crossingTraceTextCrossingRequest})
	}
	input, _ := intent.Document().(map[string]any)
	spec, transition, state, err := p.selectControlTransition(identity, participant, input)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	request := controlRecordRequest{identity: identity, participant: participant, evidence: evidence, key: key, baseline: baseline}
	if input[keyControlApplication] != nil {
		return p.recordControlApplication(ctx, request, intent, spec)
	}
	return p.recordLegacyControl(ctx, request, input, spec, transition, state)
}

func (p *runtimeOwner) selectControlTransition(identity Identity, participant string, input map[string]any) (controlSpecification, controlTransition, controllerState, error) {
	found, err := p.selectControlSpecification(identity, participant)
	if err != nil {
		return controlSpecification{}, controlTransition{}, controllerState{}, err
	}
	hasPolicy := len(found.Policy) != 0 && string(found.Policy) != jsonNull
	if input[keyControlApplication] != nil && hasPolicy {
		return found, controlTransition{}, controllerState{}, nil
	}
	if input[keyControlApplication] != nil || hasPolicy {
		return controlSpecification{}, controlTransition{}, controllerState{}, provider.ErrConflict
	}
	for _, transition := range found.Transitions {
		if transition.Address != input["declaration_ref"] || transition.Kind != input[keyKind] {
			continue
		}
		state := slices.IndexFunc(found.States, func(state controllerState) bool {
			return state.Address == transition.Source && participantControllerAllowed(identity, participant, state.Controller)
		})
		if state >= 0 {
			return found, transition, found.States[state], nil
		}
	}
	return controlSpecification{}, controlTransition{}, controllerState{}, provider.ErrConflict
}

func (p *runtimeOwner) selectControlSpecification(identity Identity, participant string) (controlSpecification, error) {
	document := p.mixed.model.Document()
	rows, _ := document["behavior_specifications"].(map[string]any)
	var found controlSpecification
	for _, row := range rows {
		fields, _ := row.(map[string]any)
		if fields["mixed_control_participant_address"] != participant {
			continue
		}
		var spec controlSpecification
		if err := encodeTo(row, &spec); err != nil {
			return controlSpecification{}, err
		}
		if !slices.ContainsFunc(spec.States, func(state controllerState) bool {
			return participantControllerAllowed(identity, participant, state.Controller)
		}) {
			continue
		}
		if found.Address != "" {
			return controlSpecification{}, provider.ErrConflict
		}
		found = spec
	}
	if found.Address == "" {
		return controlSpecification{}, fault.New(fault.Authorization, "runtime-participant-controller-forbidden", nil)
	}
	return found, nil
}

func participantControllerAllowed(identity Identity, participant, controller string) bool {
	scopes := identityScopes(identity)
	return (slices.Contains(scopes, operatorScope) || slices.Contains(scopes, backendScope)) &&
		slices.Contains(scopes, "participant-control:"+participant+":"+controller)
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) controlCandidate(identity Identity, participant string, input map[string]any,
	evidence *CrossingEvidence, key string, baseline provider.SnapshotState) (provider.OperationRecord, error) {
	request := map[string]any{keyParticipantAddress: participant, "intent": input}
	if evidence != nil {
		request["crossing_evidence"] = map[string]any{
			keyAudienceScopeRef: evidence.AudienceScopeRef, keyRequiredEvidenceRefs: evidence.RequiredEvidenceRefs,
			keyProvenanceRefs: evidence.ProvenanceRefs, keyEvidenceRefs: evidence.EvidenceRefs,
			keyObjectMarkingRefs: evidence.ObjectMarkingRefs, keyAuthorizationScope: evidence.AuthorizationScope,
			keyLossAndLimitations: evidence.LossAndLimitations,
		}
	}
	commitment, err := p.requestCommitment(participantControlKind, request, nil)
	if err != nil {
		return nil, err
	}
	claim, err := p.bindClaim(identity, participantControlKind, key, commitment)
	if err != nil {
		return nil, err
	}
	claim.domain = participantDomain
	return p.projectionCandidate(claim, baseline, participant)
}

//nolint:ireturn // The store returns the sealed operation record.
func (p *runtimeOwner) replayControl(ctx context.Context, request controlRecordRequest, candidate provider.OperationRecord) (provider.OperationRecord, error) {
	if request.evidence == nil {
		return p.providerReplay(ctx, candidate, "")
	}
	return p.crossingReplay(ctx, request.baseline.Snapshot, request.participant, candidate, "")
}

func (p *runtimeOwner) recordLegacyControl(ctx context.Context, request controlRecordRequest, input map[string]any,
	spec controlSpecification, transition controlTransition, controller controllerState) (binding.OperationReceiptV1, error) {
	candidate, err := p.controlCandidate(request.identity, request.participant, input, request.evidence, request.key, request.baseline)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if previous, replayErr := p.replayControl(ctx, request, candidate); replayErr != nil || previous != nil {
		if replayErr != nil {
			return binding.OperationReceiptV1{}, replayErr
		}
		return previous.Receipt(), nil
	}
	episode, _ := input[keyEpisodeID].(string)
	decl := controlDeclaration(spec, controller, transition, episode)
	cut, governed, reason, err := p.controlIngress(ctx, request, candidate, decl, input, transition.Order)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if reason == "" {
		cut.NextSnapshot, reason, err = p.applyLegacyControl(ctx, cut.NextSnapshot, spec, transition, controller, decl, governed)
		if err != nil {
			return binding.OperationReceiptV1{}, err
		}
	}
	return p.publishControlDecision(ctx, request.baseline, cut, candidate, request.participant, reason, nil)
}

func controlDeclaration(spec controlSpecification, state controllerState, transition controlTransition, episode string) admission.ControlDeclaration {
	return admission.ControlDeclaration{DeclarationRef: transition.Address, Kind: transition.Kind, ParticipantAddress: spec.Participant,
		EpisodeID: episode, ControllerRef: state.Controller, ControllerStateRef: state.Address,
		AuthorityBasisRefs:       preferredReferences(state.AuthorityAddresses, state.AuthorityRefs),
		ControlledScopeRefs:      preferredReferences(state.ScopeAddresses, state.ScopeRefs),
		BehaviorSpecificationRef: spec.Address, MixedControlPolicyRef: spec.Address, PolicyRevision: transition.Revision,
		ExpectedStateRevision: decimal(transition.Expected), EffectiveOrder: decimal(transition.Order),
		ValidFromOrder: decimal(transition.From), ValidUntilOrder: decimal(transition.Until)}
}

func preferredReferences(preferred, fallback []string) []string {
	if len(preferred) != 0 {
		return preferred
	}
	return fallback
}

func decimal(input int64) json.Number { return json.Number(strconv.FormatInt(input, 10)) }

func (p *runtimeOwner) controlIngress(ctx context.Context, request controlRecordRequest, candidate provider.OperationRecord,
	decl admission.ControlDeclaration, input map[string]any, order int64) (CrossingCut, map[string]any, string, error) {
	baseline, evidence := request.baseline, request.evidence
	if !componentPresent(p.crossing) && evidence == nil {
		return CrossingCut{NextSnapshot: baseline.Snapshot}, input, "", nil
	}
	if !componentPresent(p.crossing) || evidence == nil {
		return CrossingCut{}, nil, "", provider.ErrConflict
	}
	intent, err := p.controlCrossingIntent(request, decl, input, order)
	if err != nil {
		return CrossingCut{}, nil, "", err
	}
	crossingtrace.Record(ctx, crossingtrace.Event{Phase: crossingTraceTextInternalValidate, Revision: baseline.Revision})
	policy, err := p.resolveCrossing(ctx, baseline, intent)
	if err != nil {
		return CrossingCut{}, nil, "", err
	}
	stages, err := p.crossingStages(ctx, baseline, intent, policy, request.identity.ActorRef())
	if err != nil {
		return CrossingCut{}, nil, "", err
	}
	next, err := p.appendCrossing(ctx, baseline.Snapshot, decl.ParticipantAddress, stages.rows...)
	if err != nil {
		return CrossingCut{}, nil, "", err
	}
	crossingtrace.Record(ctx, crossingtrace.Event{Phase: crossingTraceTextInternalPrepareRecord, Revision: baseline.Revision})
	cut := CrossingCut{Intent: intent, Identity: request.identity, NextSnapshot: next, Record: candidate,
		ExpectedHistoryHeads: candidate.DecisionHistoryHeads(), Decision: &stages.decision, Disposition: &stages.disposition, GovernedSubject: stages.subject}
	if stages.disposition != policyPermit {
		return cut, nil, "crossing-refused", nil
	}
	if stages.transformed != nil {
		input, err = p.transformCrossingControl(ctx, cut, input)
		if err != nil {
			return CrossingCut{}, nil, "", err
		}
	}
	flow := p.resolveCrossingFlow(ctx, baseline, cut, participantCrossingKind)
	cut.Audit.Details = flow.details()
	if !flow.permitted {
		return cut, nil, "flow-sink-refused", nil
	}
	cut, reason, err := p.evaluateCrossingControl(ctx, baseline, cut, participantCrossingKind)
	return cut, input, reason, err
}

func (p *runtimeOwner) controlCrossingIntent(request controlRecordRequest, decl admission.ControlDeclaration, input map[string]any, order int64) (CrossingIntent, error) {
	digest, err := commitmentOf(input)
	if err != nil {
		return CrossingIntent{}, err
	}
	correlation, _ := input["client_correlation_id"].(string)
	ref := "participant-control-intent:" + decl.ParticipantAddress + ":" + correlation
	contract := "participant-control-intent-v1"
	if input[keyControlApplication] != nil {
		contract = "participant-control-intent-v2"
	}
	subject, err := admission.AdmitFragment(p.validator, admission.CrossingSubject, map[string]any{
		keySubjectKind: controlOccurrenceKind, keyContractID: contract, keySubjectRef: ref, keySubjectDigest: digest,
		keyParticipantAddress: decl.ParticipantAddress, keyEpisodeID: decl.EpisodeID,
	}, snapshotLimits())
	if err != nil {
		return CrossingIntent{}, err
	}
	intent, err := projectionIntent(request.baseline.Snapshot, decl.ParticipantAddress, decl.EpisodeID, ref, subject, *request.evidence)
	if err != nil {
		return CrossingIntent{}, err
	}
	intent.Direction, intent.RequestedOperation, intent.InteractionKind = ingressDirection, admissionOperation, decl.Kind
	intent.ControllerRef, intent.AuthorityBasisRefs = decl.ControllerRef, slices.Clone(decl.AuthorityBasisRefs)
	if decl.Kind == proposalKind {
		intent.InteractionKind = "action-proposal"
		intent.ActionOrProjectionRef, _ = input["action_contract_ref"].(string)
	}
	if input[keyControlApplication] != nil {
		intent.EffectiveOrder = order
	}
	return intent, nil
}

func (p *runtimeOwner) publishControlDecision(ctx context.Context, baseline provider.SnapshotState, cut CrossingCut,
	candidate provider.OperationRecord, participant, reason string, proof json.RawMessage) (binding.OperationReceiptV1, error) {
	data := provider.OperationData(candidate)
	data.ParticipantResult = proof
	state := stateSucceeded
	if reason != "" {
		state = stateFailed
		findings := []portableDiagnostic{{"runtime.participant-control.rejected", participantDomain, "/" + controlHistory + "/" + participant,
			"The participant control request was refused.", severityError}}
		if err := setField(&data.Status.Diagnostics, terminalDiagnostics(settlement{state: state, diagnostics: findings})); err != nil {
			return binding.OperationReceiptV1{}, err
		}
	}
	if err := setField(&data.Status.State, state); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if err := setField(&data.Status.ChangedAddresses, []string{participant}); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	var err error
	data.ResultHistoryHeads, err = participantHistoryHeads(cut.NextSnapshot, participant)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	record, err := provider.NewOperationRecord(data)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	audit := invocationAudit(p, record, "record_participant_control", record.AdmissionContext().ActorID)
	audit.Details = maps.Clone(cut.Audit.Details)
	audit.Timestamp, _ = data.Status.UpdatedAt.Value()
	audit.Allowed, audit.Reason = reason == "", reason
	key := controlHistory + ":" + participant
	transition := provider.Transition{ParticipantAddress: participant, ExpectedHead: data.DecisionHistoryHeads[key],
		ExpectedHistoryHeads: data.DecisionHistoryHeads, ExpectedRevision: baseline.Revision, Snapshot: cut.NextSnapshot, Record: record, Audit: audit}
	retained, err := p.commitParticipantWrite(ctx, baseline, transition)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if cut.Decision != nil && !provider.RecordsEqual(retained, record) {
		if err = p.verifyLiveCrossingReplayOpacity(ctx, participant, retained); err != nil {
			return binding.OperationReceiptV1{}, err
		}
	}
	if cut.Decision != nil && provider.RecordsEqual(retained, record) {
		crossingtrace.Record(ctx, crossingtrace.Event{Phase: crossingTraceTextInternalAtomicCommit, Revision: baseline.Revision + 1})
	}
	return retained.Receipt(), nil
}

func (p *runtimeOwner) applyLegacyControl(ctx context.Context, snapshot binding.RuntimeSnapshotV1, spec controlSpecification,
	transition controlTransition, state controllerState, decl admission.ControlDeclaration, input map[string]any) (binding.RuntimeSnapshotV1, string, error) {
	histories, _ := snapshot.ParticipantControlHistory.Value()
	history := histories[decl.ParticipantAddress]
	if len(history) >= admission.MaxParticipantControlOccurrences || len(decl.ControlledScopeRefs) == 0 {
		return binding.RuntimeSnapshotV1{}, "", invalidCommand()
	}
	archived, err := readControlHistory(decl.ParticipantAddress, history)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, "", err
	}
	current, revision, err := foldLegacyControl(spec, decl.EpisodeID, archived)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, "", err
	}
	cut := legacyControlRejection(spec, transition, state, current, revision, input)
	predecessor, targetFound := findControlTarget(archived, decl.EpisodeID, input)
	if cut == "" && !targetFound && !p.externalControlTarget(ctx, decl.ParticipantAddress, decl.EpisodeID, len(history), input) {
		cut = "unresolved-target"
	}
	detail := maps.Clone(input)
	for _, key := range []string{keyControlApplication, "client_correlation_id", keyEpisodeID, keyProvenanceRefs, keyEvidenceRefs, keyObjectMarkingRefs} {
		delete(detail, key)
	}
	setLegacyControlDetails(detail, decl, transition, cut, len(history))
	newEvent := p.controlEvent(controlEventLocation{
		participant: decl.ParticipantAddress, episode: decl.EpisodeID, controller: decl.ControllerRef, scope: decl.ControlledScopeRefs[0],
		version: controlOccurrenceV1, order: decl.EffectiveOrder, predecessor: predecessor,
	}, input, detail)
	newHistory, err := p.verifyControlHistory(ctx, spec, archived, history, newEvent, nil)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, "", err
	}
	output, err := putControlHistory(snapshot, decl.ParticipantAddress, newHistory)
	return output, cut, err
}

func legacyControlRejection(spec controlSpecification, transition controlTransition, state controllerState, current string,
	revision int64, input map[string]any) string {
	expected, _ := input["expected_state_revision"].(json.Number)
	value, _ := expected.Int64()
	switch {
	case spec.Order != "total-effective-order":
		return "unsupported-order-strategy"
	case input["policy_revision"] != spec.Revision || transition.Revision != spec.Revision:
		return "stale-policy"
	case value != revision || transition.Expected != revision || transition.Source != current:
		return "stale-state"
	case state.Status != stateActive:
		return "revoked-authority"
	case transition.Order < state.From || transition.Order > state.Until || transition.Order < transition.From || transition.Order > transition.Until:
		return "late-authority"
	default:
		return ""
	}
}

func setLegacyControlDetails(detail map[string]any, decl admission.ControlDeclaration, transition controlTransition, reason string, count int) {
	detail[keyControllerRef], detail["controller_state_ref"] = decl.ControllerRef, decl.ControllerStateRef
	detail[keyAuthorityBasisRefs], detail["controlled_scope_refs"] = decl.AuthorityBasisRefs, decl.ControlledScopeRefs
	detail["behavior_specification_ref"], detail["mixed_control_policy_ref"] = decl.BehaviorSpecificationRef, decl.MixedControlPolicyRef
	detail["policy_revision"], detail["expected_state_revision"] = decl.PolicyRevision, decl.ExpectedStateRevision
	detail["effective_order"], detail[keyValidFromOrder], detail[keyValidUntilOrder] = decl.EffectiveOrder, decl.ValidFromOrder, decl.ValidUntilOrder
	detail["occurrence_revision"], detail[keyDisposition] = count+1, stateAccepted
	if reason != "" {
		detail[keyDisposition], detail["reason_code"] = stateRejected, reason
	}
	switch transition.Kind {
	case proposalKind:
		detail["admission_status"] = "not-admitted"
	case handoffKind:
		detail["prior_controller_state_ref"], detail["resulting_controller_state_ref"] = transition.Source, transition.Target
		detail["resulting_state_revision"] = transition.Resulting
	case cancellationAction:
		targetKind, _ := detail["target_kind"].(string)
		detail["cancellation_effect"] = map[string]string{proposalKind: "prevented", decisionKind: "prevented", admittedActionKind: "partial-limitation", attemptKind: "too-late"}[targetKind]
	}
}

type controlEventLocation struct {
	participant, episode, controller, scope, version, predecessor string
	order                                                         json.Number
}

func (p *runtimeOwner) controlEvent(location controlEventLocation, input, detail map[string]any) map[string]any {
	now := referenceTimestamp(clock.Read(p.clock))
	predecessors := []string{}
	if location.predecessor != "" {
		predecessors = append(predecessors, location.predecessor)
	}
	return map[string]any{keyEventID: "participant-control." + operationID(), "schema_name": controlOccurrenceKind,
		keySchemaVersion: location.version, keyEventType: controlOccurrenceKind, "extension_policy": "closed",
		keyParticipantAddress: location.participant, keyEpisodeID: location.episode, "occurred_at": now, "recorded_at": now, "ingested_at": now,
		keyClockAuthority: "runtime.control-plane.clock", "ordering_basis": "logical_clock", "logical_order_ref": "effective-order:" + string(location.order),
		"predecessor_event_refs": predecessors, "actor_ref": location.controller, "producer_ref": "runtime.control-plane." + p.target.name,
		keyProvenanceRefs: input[keyProvenanceRefs], keyEvidenceRefs: input[keyEvidenceRefs], keyObjectMarkingRefs: input[keyObjectMarkingRefs],
		keyAuthorizationScope: location.scope, "occurrence": detail}
}

func readControlHistory(participant string, raw []json.RawMessage) ([]retainedControl, error) {
	if len(raw) > admission.MaxParticipantControlOccurrences {
		return nil, provider.ErrConflict
	}
	next := make([]retainedControl, 0, min(len(raw), 4096))
	for _, row := range raw {
		var retained retainedControl
		decoder := json.NewDecoder(bytes.NewReader(row))
		decoder.UseNumber()
		if decoder.Decode(&retained) != nil || !validReference(retained.EventID) {
			return nil, fault.New(fault.EvidenceIntegrity, "runtime-participant-control-history-invalid", nil)
		}
		if retained.Participant != participant {
			return nil, provider.ErrConflict
		}
		next = append(next, retained)
	}
	return next, nil
}

func foldLegacyControl(spec controlSpecification, episode string, history []retainedControl) (string, int64, error) {
	current, revision := spec.InitialState, int64(0)
	for _, event := range history {
		if event.Episode != episode || event.Details[keyDisposition] != stateAccepted {
			continue
		}
		index := slices.IndexFunc(spec.Transitions, func(transition controlTransition) bool { return transition.Address == event.Details["declaration_ref"] })
		if event.Revision != controlOccurrenceV1 || index == -1 || spec.Transitions[index].Source != current || spec.Transitions[index].Expected != revision {
			return "", 0, fault.New(fault.EvidenceIntegrity, "runtime-participant-control-history-invalid", nil)
		}
		current, revision = spec.Transitions[index].Target, spec.Transitions[index].Resulting
	}
	return current, revision, nil
}

func findControlTarget(history []retainedControl, episode string, request map[string]any) (string, bool) {
	targetKind, ref, revision := controlTargetCoordinates(request)
	if targetKind == nil {
		return "", true
	}
	for _, event := range slices.Backward(history) {
		if event.Episode != episode || event.Details[keyDisposition] != stateAccepted {
			continue
		}
		if targetKind == controlPhase && ref == event.EventID && revision == event.Details["occurrence_revision"] ||
			targetKind == proposalKind && ref == event.Details["proposal_id"] && revision == event.Details["proposal_revision"] ||
			targetKind == decisionKind && ref == event.Details["decision_ref"] && revision == event.Details["decision_revision"] {
			return event.EventID, true
		}
	}
	return "", false
}

func controlTargetCoordinates(request map[string]any) (any, any, any) {
	kind, _ := request[keyKind].(string)
	switch kind {
	case "approval", "denial":
		return proposalKind, request["proposal_ref"], request["proposal_revision"]
	case "intervention":
		return request["affected_target_kind"], request["affected_occurrence_ref"], request["affected_revision"]
	case "override":
		return request["superseded_target_kind"], request["superseded_occurrence_ref"], request["superseded_revision"]
	case cancellationAction, "external-direction":
		return request["target_kind"], request["target_ref"], request["target_revision"]
	default:
		return nil, nil, nil
	}
}

func (p *runtimeOwner) externalControlTarget(ctx context.Context, participant, episode string, head int, request map[string]any) bool {
	kind, ref, revision := controlTargetCoordinates(request)
	if !componentPresent(p.controlContext) || kind != keyAction && kind != admittedActionKind && kind != attemptKind {
		return false
	}
	matches := func(target admission.ControlTarget) bool {
		return target.Kind == kind && target.Reference == ref && target.Revision == revision &&
			target.ParticipantAddress == participant && target.EpisodeID == episode
	}
	found, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(context.Context) (bool, error) {
		if request[keyControlApplication] == nil {
			targets := p.controlContext.ControlTargets()
			return len(targets) <= 4096 && slices.ContainsFunc(targets, matches), nil
		}
		owner, ok := p.controlContext.(admission.ControlOccurrenceHistoryContext)
		if !ok {
			return false, nil
		}
		targets := owner.ControlAvailableTargets()
		return len(targets) <= 4096 && slices.ContainsFunc(targets, func(target admission.AvailableControlTarget) bool {
			position, err := target.AvailableAt.Int64()
			return err == nil && position >= 0 && position <= int64(head+1) && matches(target.Target)
		}), nil
	})
	return err == nil && found
}

type controlHistoryAdmission struct {
	records      [][]byte
	declarations []admission.ControlDeclaration
	targets      []admission.ControlTarget
	policies     [][]byte
	available    []admission.AvailableControlTarget
}

func (c controlHistoryAdmission) ControlOccurrences() [][]byte { return c.records }
func (c controlHistoryAdmission) ControlDeclarations() []admission.ControlDeclaration {
	return c.declarations
}
func (c controlHistoryAdmission) ControlTargets() []admission.ControlTarget { return c.targets }
func (c controlHistoryAdmission) ControlOccurrencePolicies() [][]byte       { return c.policies }
func (c controlHistoryAdmission) ControlAvailableTargets() []admission.AvailableControlTarget {
	return c.available
}

func (p *runtimeOwner) verifyControlHistory(ctx context.Context, spec controlSpecification, archived []retainedControl,
	history []json.RawMessage, event map[string]any, policies [][]byte) ([]json.RawMessage, error) {
	raw, err := json.Marshal(event)
	if err != nil {
		return nil, err
	}
	var latest retainedControl
	if encodeErr := encodeTo(event, &latest); encodeErr != nil {
		return nil, encodeErr
	}
	_, err = boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(context.Context) (struct{}, error) {
		context := controlHistoryAdmission{policies: policies}
		for _, row := range history {
			context.records = append(context.records, row)
		}
		context.records = append(context.records, raw)
		if contextErr := p.addControlContext(&context); contextErr != nil {
			return struct{}{}, contextErr
		}
		declarations, declarationErr := legacyControlDeclarations(spec, append(slices.Clone(archived), latest))
		if declarationErr != nil {
			return struct{}{}, declarationErr
		}
		context.declarations = append(context.declarations, declarations...)
		contract := "participant-control-occurrence-v1"
		if latest.Revision == controlOccurrenceV2 {
			contract = "participant-control-occurrence-v2"
		}
		_, validateErr := p.validator.Validate(contract, raw, snapshotLimits(), context)
		return struct{}{}, validateErr
	})
	if err != nil {
		return nil, err
	}
	return append(slices.Clone(history), raw), nil
}

func (p *runtimeOwner) addControlContext(history *controlHistoryAdmission) error {
	if componentPresent(p.controlContext) {
		history.declarations = append(history.declarations, p.controlContext.ControlDeclarations()...)
		history.targets = p.controlContext.ControlTargets()
		if owner, ok := p.controlContext.(admission.ControlOccurrenceHistoryContext); ok {
			history.available = owner.ControlAvailableTargets()
		}
	}
	for _, fragment := range p.mixed.legacy {
		var declaration admission.ControlDeclaration
		if encodeErr := encodeTo(fragment.Document(), &declaration); encodeErr != nil {
			return encodeErr
		}
		history.declarations = append(history.declarations, declaration)
	}
	return nil
}

func legacyControlDeclarations(spec controlSpecification, rows []retainedControl) ([]admission.ControlDeclaration, error) {
	var declarations []admission.ControlDeclaration
	for _, row := range rows {
		if row.Revision != controlOccurrenceV1 {
			continue
		}
		index := slices.IndexFunc(spec.Transitions, func(edge controlTransition) bool { return edge.Address == row.Details["declaration_ref"] })
		if index < 0 {
			continue
		}
		edge := spec.Transitions[index]
		index = slices.IndexFunc(spec.States, func(state controllerState) bool { return state.Address == edge.Source })
		if index < 0 {
			return nil, invalidCommand()
		}
		declarations = append(declarations, controlDeclaration(spec, spec.States[index], edge, row.Episode))
	}
	return declarations, nil
}

func putControlHistory(snapshot binding.RuntimeSnapshotV1, participant string, history []json.RawMessage) (binding.RuntimeSnapshotV1, error) {
	output, err := isolatedSnapshot(snapshot)
	if err != nil {
		return output, err
	}
	histories, _ := output.ParticipantControlHistory.Value()
	if histories == nil {
		histories = make(map[string][]json.RawMessage)
	}
	histories[participant] = history
	err = setField(&output.ParticipantControlHistory, histories)
	return output, err
}
