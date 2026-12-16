package control

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/crossingtrace"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func (p *runtimeOwner) DeliverParticipantDirectedView(ctx context.Context, identity Identity, participant string,
	view binding.ParticipantStatusViewV1, evidence *CrossingEvidence, key string) (binding.ParticipantStatusViewV1, error) {
	if err := p.authorize(ctx, identity, participantCrossingKind); err != nil {
		return binding.ParticipantStatusViewV1{}, err
	}
	if !address.Valid(participant) || evidence == nil {
		return binding.ParticipantStatusViewV1{}, invalidCommand()
	}
	if !participantAudienceAllows(identity, participant, evidence.AudienceScopeRef) {
		return binding.ParticipantStatusViewV1{}, fault.New(fault.Authorization, "runtime-participant-audience-forbidden", nil)
	}
	scopes := identityScopes(identity)
	if !slices.Contains(scopes, operatorScope) && !slices.Contains(scopes, backendScope) && !slices.Contains(scopes, auditorScope) {
		return binding.ParticipantStatusViewV1{}, fault.New(fault.Authorization, "runtime-participant-audience-forbidden", nil)
	}
	baseline, baselineErr := p.loadSnapshot(ctx)
	if baselineErr != nil {
		return binding.ParticipantStatusViewV1{}, baselineErr
	}
	subject, episode, projection, baselineErr := p.directedViewSubject(view, baseline, participant)
	if baselineErr != nil {
		return binding.ParticipantStatusViewV1{}, baselineErr
	}
	intent, baselineErr := projectionIntent(baseline.Snapshot, participant, episode, projection, subject, *evidence)
	if baselineErr != nil {
		return binding.ParticipantStatusViewV1{}, baselineErr
	}
	raw, baselineErr := json.Marshal(view)
	if baselineErr != nil {
		return binding.ParticipantStatusViewV1{}, baselineErr
	}
	claim, baselineErr := p.projectionClaim(identity, intent, key)
	if baselineErr != nil {
		return binding.ParticipantStatusViewV1{}, baselineErr
	}
	candidate, baselineErr := p.projectionCandidate(claim, baseline, participant)
	if baselineErr != nil {
		return binding.ParticipantStatusViewV1{}, baselineErr
	}
	intent.Subject, baselineErr = p.directedProjectionSubject(subject)
	if baselineErr != nil {
		return binding.ParticipantStatusViewV1{}, baselineErr
	}
	retained, _, baselineErr := p.deliverCrossingProjection(ctx, identity, baseline, intent, candidate, participantProjection{Contract: statusViewContract, Payload: raw}, nil)
	if baselineErr != nil {
		return binding.ParticipantStatusViewV1{}, baselineErr
	}
	var output binding.ParticipantStatusViewV1
	if checkErr := json.Unmarshal(retained, &output); checkErr != nil {
		return binding.ParticipantStatusViewV1{}, invalidCommand()
	}
	return output, nil
}

//nolint:ireturn // Only an admitted subject can identify evidence in crossing history.
func (p *runtimeOwner) directedProjectionSubject(subject admission.Fragment) (admission.Fragment, error) {
	document, _ := subject.Document().(map[string]any)
	contentDigest, _ := document[keySubjectDigest].(string)
	document[keySubjectRef] = participantViewSubjectRef(contentDigest)
	return admission.AdmitFragment(p.validator, admission.CrossingSubject, document, snapshotLimits())
}

//nolint:ireturn // Only the admission package mints the sealed fragment.
func (p *runtimeOwner) directedViewSubject(view binding.ParticipantStatusViewV1, baseline provider.SnapshotState,
	participant string) (admission.Fragment, string, string, error) {
	doc, err := transportObject(view)
	if err != nil {
		return nil, "", "", err
	}
	raw, err := json.Marshal(doc)
	if err != nil || p.validator.CheckPortable(statusViewContract, raw, snapshotLimits()) != nil {
		return nil, "", "", invalidCommand()
	}
	projection, _ := view.VisibilityProjectionRef.Value()
	ref, _ := view.SourceSnapshotRef.Value()
	viewID, _ := view.ViewId.Value()
	episodes, _ := baseline.Snapshot.ParticipantEpisodeResults.Value()
	state := episodes[participant]
	episode, _ := state.EpisodeId.Value()
	if doc[keyParticipantAddress] != participant || !validReference(episode) || doc[keyEpisodeID] != episode || !validReference(ref) {
		return nil, "", "", provider.ErrStaleBaseSnapshot
	}
	subject, err := crossingSubject(p, statusViewContract, viewID, participant, episode, doc)
	return subject, episode, projection, err
}

func participantAudienceAllows(identity Identity, participant, audience string) bool {
	scoped, ok := identity.(interface {
		ParticipantAudienceSubjects() []ParticipantAudienceBinding
	})
	if !ok || !validReference(audience) {
		return false
	}
	bindings := scoped.ParticipantAudienceSubjects()
	return len(bindings) <= 256 && slices.Contains(bindings, ParticipantAudienceBinding{participant, audience})
}

func projectionIntent(snapshot binding.RuntimeSnapshotV1, participant, episode, projection string, subject admission.Fragment, evidence CrossingEvidence) (CrossingIntent, error) {
	if !validReference(evidence.AudienceScopeRef) || !validReference(evidence.AuthorizationScope) {
		return CrossingIntent{}, invalidCommand()
	}
	crossing, _ := snapshot.ParticipantCrossingHistory.Value()
	behavior, _ := snapshot.ParticipantBehaviorHistory.Value()
	control, _ := snapshot.ParticipantControlHistory.Value()
	order := int64(len(crossing[participant])) + int64(len(behavior[participant])) + int64(len(control[participant])) + 1
	return copyCrossingIntent(CrossingIntent{
		ParticipantAddress: participant, EpisodeID: episode, Direction: "egress", InteractionKind: participantInjectDeliveryKind,
		AudienceScopeRef: evidence.AudienceScopeRef, Subject: subject, ControllerRef: "runtime.control-plane.participant-retrieval",
		AuthorityBasisRefs: []string{"runtime.authority:participant-projection"}, RequestedOperation: projectionOperation,
		ActionOrProjectionRef: projection, RequiredEvidenceRefs: evidence.RequiredEvidenceRefs, EffectiveOrder: order, OrderModel: "logical_clock",
		ProvenanceRefs: evidence.ProvenanceRefs, EvidenceRefs: evidence.EvidenceRefs, ObjectMarkingRefs: evidence.ObjectMarkingRefs,
		AuthorizationScope: evidence.AuthorizationScope, LossAndLimitations: evidence.LossAndLimitations,
	}), nil
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) projectionCandidate(claim operationClaim, baseline provider.SnapshotState, participant string) (provider.OperationRecord, error) {
	candidate, err := p.newClaim(claim, stateRunning)
	if err != nil {
		return nil, err
	}
	data := provider.OperationData(candidate)
	data.DecisionHistoryHeads, err = participantHistoryHeads(baseline.Snapshot, participant)
	if err != nil {
		return nil, err
	}
	return provider.NewOperationRecord(data)
}

func (p *runtimeOwner) deliverCrossingProjection(ctx context.Context, identity Identity, baseline provider.SnapshotState,
	intent CrossingIntent, candidate provider.OperationRecord, projection participantProjection, pin *injectDeliverySpec) ([]byte, binding.OperationReceiptV1, error) {
	ctx = crossingtrace.Begin(ctx)
	crossingtrace.Record(ctx, crossingtrace.Event{Phase: crossingTraceTextCrossingRequest, Revision: baseline.Revision})
	if prior, err := p.crossingReplay(ctx, baseline.Snapshot, intent.ParticipantAddress, candidate, ""); err != nil || prior != nil {
		if err != nil {
			return nil, binding.OperationReceiptV1{}, err
		}
		return projectionResult(prior, projection.Contract)
	}
	var carrier struct {
		SourceSnapshot string `json:"source_snapshot_ref"`
	}
	if json.Unmarshal(projection.Payload, &carrier) != nil || carrier.SourceSnapshot != snapshotRevisionPrefix+strconv.FormatInt(baseline.Revision, 10) {
		return nil, binding.OperationReceiptV1{}, provider.ErrStaleBaseSnapshot
	}
	crossingtrace.Record(ctx, crossingtrace.Event{Phase: crossingTraceTextInternalValidate, Revision: baseline.Revision})
	policy, policyErr := p.resolveCrossing(ctx, baseline, intent)
	if policyErr != nil {
		return nil, binding.OperationReceiptV1{}, policyErr
	}
	if pin != nil {
		document, _ := policy.resolution.Policy.Document().(map[string]any)
		if document["policy_id"] != pin.Policy || document[keyPolicyRevision] != pin.PolicyRevision {
			return nil, binding.OperationReceiptV1{}, provider.ErrConflict
		}
	}
	cut, policyErr := p.prepareProjectionCut(ctx, identity, baseline, intent, candidate, policy, projection)
	if policyErr != nil {
		return nil, binding.OperationReceiptV1{}, policyErr
	}
	crossingtrace.Record(ctx, crossingtrace.Event{Phase: crossingTraceTextInternalPrepareRecord, Revision: baseline.Revision})
	committed, policyErr := p.commitProjectionCut(ctx, baseline, cut)
	if policyErr != nil {
		return nil, binding.OperationReceiptV1{}, policyErr
	}
	return projectionResult(committed, projection.Contract)
}

//nolint:ireturn // Only the committed provider record can supply the disclosed projection.
func (p *runtimeOwner) commitProjectionCut(ctx context.Context, baseline provider.SnapshotState, cut CrossingCut) (provider.OperationRecord, error) {
	participant := cut.Intent.ParticipantAddress
	transition := provider.Transition{ParticipantAddress: participant,
		ExpectedHead: cut.ExpectedHistoryHeads[crossingHistory+":"+participant], ExpectedHistoryHeads: cut.ExpectedHistoryHeads,
		ExpectedRevision: baseline.Revision, Snapshot: cut.NextSnapshot, Record: cut.Record, Audit: cut.Audit}
	committed, err := p.commitParticipantWrite(ctx, baseline, transition)
	if err != nil {
		return nil, err
	}
	if !provider.RecordsEqual(committed, cut.Record) {
		if err = p.verifyLiveCrossingReplayOpacity(ctx, participant, committed); err != nil {
			return nil, err
		}
	}
	if provider.RecordsEqual(committed, cut.Record) {
		crossingtrace.Record(ctx, crossingtrace.Event{Phase: crossingTraceTextInternalAtomicCommit, Revision: baseline.Revision + 1})
		observeCommittedProjection(ctx, baseline, cut.NextSnapshot, participant)
	}
	return committed, nil
}

func (p *runtimeOwner) projectionClaim(identity Identity, intent CrossingIntent, key string) (operationClaim, error) {
	commitment, err := p.requestCommitment(participantCrossingKind, map[string]any{
		keySubject: intent.Subject.Document(), keyParticipantAddress: intent.ParticipantAddress, keyEpisodeID: intent.EpisodeID,
		keyDirection: intent.Direction, keyInteractionKind: intent.InteractionKind, keyAudienceScopeRef: intent.AudienceScopeRef,
		keyControllerRef: intent.ControllerRef, keyAuthorityBasisRefs: intent.AuthorityBasisRefs,
		"requested_operation": intent.RequestedOperation, "action_or_projection_ref": intent.ActionOrProjectionRef,
		keyRequiredEvidenceRefs: intent.RequiredEvidenceRefs, keyOrderModel: intent.OrderModel,
		keyProvenanceRefs: intent.ProvenanceRefs, keyEvidenceRefs: intent.EvidenceRefs, keyObjectMarkingRefs: intent.ObjectMarkingRefs,
		keyAuthorizationScope: intent.AuthorizationScope, keyLossAndLimitations: intent.LossAndLimitations,
	}, nil)
	if err != nil {
		return operationClaim{}, err
	}
	claim, err := p.bindClaim(identity, participantCrossingKind, key, commitment)
	claim.domain = participantDomain
	return claim, err
}

func (p *runtimeOwner) prepareProjectionCut(ctx context.Context, identity Identity, baseline provider.SnapshotState, intent CrossingIntent,
	record provider.OperationRecord, policy crossingPolicyCut, projection participantProjection) (CrossingCut, error) {
	stages, err := p.crossingStages(ctx, baseline, intent, policy, identity.ActorRef())
	if err != nil {
		return CrossingCut{}, err
	}
	heads := record.DecisionHistoryHeads()
	next, err := p.appendCrossing(ctx, baseline.Snapshot, intent.ParticipantAddress, stages.rows...)
	if err != nil {
		return CrossingCut{}, err
	}
	state := stateFailed
	if stages.disposition == policyPermit || stages.disposition == crossingTransform {
		state = stateSucceeded
	}
	disposition := stages.disposition
	cut := CrossingCut{Intent: intent, Identity: identity, NextSnapshot: next, ExpectedHistoryHeads: heads,
		Record: record, Decision: &stages.decision, Disposition: &disposition, GovernedSubject: stages.subject}
	if disposition == crossingTransform {
		projection, err = p.transformCrossingView(ctx, cut, projection)
		if err != nil {
			return CrossingCut{}, err
		}
	}
	if state == stateSucceeded {
		cut, state, err = p.evaluateProjectionControl(ctx, baseline, cut)
		if err != nil {
			return CrossingCut{}, err
		}
	}
	if projection.Contract == injectDeliveryContract || policy.resolution.OpacityEnforcement != nil {
		cut, err = p.appendProjectionDelivery(ctx, baseline.Snapshot, cut, stages, state)
		if err != nil {
			return CrossingCut{}, err
		}
	}
	return p.finalizeProjectionCut(cut, state, projection)
}

func (p *runtimeOwner) evaluateProjectionControl(ctx context.Context, baseline provider.SnapshotState, cut CrossingCut) (CrossingCut, string, error) {
	const sink = "participant-output"
	flow := p.resolveCrossingFlow(ctx, baseline, cut, sink)
	cut.Audit.Details = flow.details()
	if !flow.permitted {
		return cut, stateFailed, nil
	}
	evaluated, reason, err := p.evaluateCrossingControl(ctx, baseline, cut, sink)
	if err != nil {
		return CrossingCut{}, "", err
	}
	if reason != "" {
		evaluated.Audit.Reason = reason
		return evaluated, stateFailed, nil
	}
	return evaluated, stateSucceeded, nil
}

func (p *runtimeOwner) appendProjectionDelivery(ctx context.Context, baseline binding.RuntimeSnapshotV1, cut CrossingCut,
	stages crossingSequence, state string) (CrossingCut, error) {
	if state != stateSucceeded && stages.disposition != policyDeny {
		return cut, nil
	}
	next, err := p.appendCrossingDelivery(ctx, baseline, cut.Intent.ParticipantAddress, stages, state == stateSucceeded)
	if err != nil {
		return CrossingCut{}, err
	}
	next.ParticipantControlEvaluationHistory = cut.NextSnapshot.ParticipantControlEvaluationHistory
	cut.NextSnapshot = next
	return cut, nil
}

func (p *runtimeOwner) appendCrossingDelivery(ctx context.Context, baseline binding.RuntimeSnapshotV1, participant string,
	stages crossingSequence, delivered bool) (binding.RuntimeSnapshotV1, error) {
	following, err := crossingDeliveryEvents(stages.decision, stages.transformed, delivered)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	return p.appendCrossing(ctx, baseline, participant, append(stages.rows, following...)...)
}

func (p *runtimeOwner) finalizeProjectionCut(cut CrossingCut, state string, projection participantProjection) (CrossingCut, error) {
	data := provider.OperationData(cut.Record)
	controlReason := cut.Audit.Reason
	controlDetails, err := crossingAuditDetails(cut)
	if err != nil {
		return CrossingCut{}, err
	}
	reason := projectionAuditReason(*cut.Disposition, state, controlReason)
	if stateErr := setField(&data.Status.State, state); stateErr != nil {
		return CrossingCut{}, stateErr
	}
	if changedErr := setField(&data.Status.ChangedAddresses, []string{cut.Intent.ParticipantAddress}); changedErr != nil {
		return CrossingCut{}, changedErr
	}
	if state == stateFailed {
		findings := []portableDiagnostic{crossingDenialDiagnostic(cut.Intent.ParticipantAddress, reason, controlReason)}
		if diagnosticsErr := setField(&data.Status.Diagnostics, terminalDiagnostics(settlement{state: state, diagnostics: findings})); diagnosticsErr != nil {
			return CrossingCut{}, diagnosticsErr
		}
	}
	data.DecisionHistoryHeads = cut.ExpectedHistoryHeads
	data.ResultHistoryHeads, err = participantHistoryHeads(cut.NextSnapshot, cut.Intent.ParticipantAddress)
	if err != nil {
		return CrossingCut{}, err
	}
	if state == stateSucceeded {
		data.ParticipantResult, err = json.Marshal(projection)
		if err != nil {
			return CrossingCut{}, err
		}
	}
	cut.Record, err = provider.NewOperationRecord(data)
	if err != nil {
		return CrossingCut{}, err
	}
	cut.Audit = invocationAudit(p, cut.Record, "record_participant_crossing", cut.Identity.ActorRef())
	cut.Audit.Details = maps.Clone(controlDetails)
	cut.Audit.Timestamp, _ = data.Status.UpdatedAt.Value()
	cut.Audit.Allowed = state == stateSucceeded
	cut.Audit.Reason = reason
	return cut, nil
}

const flowSinkDeniedReason = "flow-sink-denied"

func projectionAuditReason(disposition, state, controlReason string) string {
	if controlReason != "" {
		return controlReason
	}
	if state == stateFailed && (disposition == policyPermit || disposition == crossingTransform) {
		return flowSinkDeniedReason
	}
	return disposition
}

func crossingDenialDiagnostic(participant, reason, controlReason string) portableDiagnostic {
	if reason == flowSinkDeniedReason {
		return portableDiagnostic{"runtime.participant-flow-sink-denied", participantDomain, "/" + participant,
			"Participant flow-control final sink was not permitted.", severityError}
	}
	if controlReason != "" {
		return portableDiagnostic{"runtime.participant-control-not-eligible", participantDomain, "/" + controlEvaluationHistory + "/" + participant,
			"Participant control composition did not admit this operation.", severityError}
	}
	return portableDiagnostic{"runtime.participant-crossing-denied", participantDomain, "/" + crossingHistory + "/" + participant,
		"Participant crossing was refused by the governed decision.", severityError}
}

type crossingFlowDecision struct {
	permitted                                 bool
	decision, document, revision, disposition string
}

func (d crossingFlowDecision) details() map[string]any {
	if d.disposition == "" {
		return nil
	}
	return map[string]any{"flow_sink_decision_id": d.decision, "flow_relation_document_id": d.document,
		"flow_relation_document_revision": d.revision, "flow_final_disposition": d.disposition}
}

func (p *runtimeOwner) resolveCrossingFlow(ctx context.Context, baseline provider.SnapshotState, cut CrossingCut, sink string) crossingFlowDecision {
	if !p.requireFlow {
		return crossingFlowDecision{permitted: true}
	}
	unresolved := crossingFlowDecision{disposition: policyUnresolved}
	if !componentPresent(p.flow) {
		return unresolved
	}
	keys := crossingHeadRefs(cut.ExpectedHistoryHeads)
	if cut.Decision == nil || cut.Disposition == nil ||
		admission.CheckFragment(cut.Intent.Subject, admission.CrossingSubject) != nil ||
		admission.CheckFragment(cut.GovernedSubject, admission.CrossingSubject) != nil {
		return unresolved
	}
	snapshot, err := isolatedSnapshot(baseline.Snapshot)
	if err != nil {
		return unresolved
	}
	decisionBytes, err := json.Marshal(cut.Decision)
	if err != nil {
		return unresolved
	}
	var decision struct {
		Occurrence struct {
			ID string `json:"decision_id"`
		} `json:"occurrence"`
	}
	if json.Unmarshal(decisionBytes, &decision) != nil || decision.Occurrence.ID == "" {
		return unresolved
	}
	resolved, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (FlowSinkResolution, error) {
		isolated, copyErr := isolateFlowCrossing(cut, decisionBytes)
		if copyErr != nil {
			return FlowSinkResolution{}, copyErr
		}
		return p.flow.ResolveFlowSinkDecision(ctx, FlowSinkRequest{
			Snapshot: snapshot, Intent: copyCrossingIntent(cut.Intent), Crossing: isolated, SinkKind: sink, ExpectedHistoryHeadRefs: slices.Clone(keys),
		})
	})
	if err != nil {
		return unresolved
	}
	relation, err := p.admitFlowSinkRelation(ctx, resolved)
	if err != nil {
		return unresolved
	}
	governed, _ := cut.GovernedSubject.Document().(map[string]any)
	var governedRef string
	if !sameWire(cut.Intent.Subject.Document(), governed) {
		governedRef, _ = governed[keySubjectRef].(string)
	}
	return boundCrossingFlowDecision(relation, cut.Intent, sink, decision.Occurrence.ID, governedRef, keys)
}

func (p *runtimeOwner) admitFlowSinkRelation(ctx context.Context, resolved FlowSinkResolution) (binding.ParticipantFlowControlRelationV1, error) {
	var relation binding.ParticipantFlowControlRelationV1
	if !componentPresent(resolved.Context) || admission.CheckTransport(resolved.Relation, snapshotLimits()) != nil {
		return relation, invalidCommand()
	}
	raw, err := json.Marshal(resolved.Relation)
	if err != nil {
		return relation, err
	}
	if _, callErr := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(context.Context) (struct{}, error) {
		_, validationErr := p.validator.Validate("participant-flow-control-relation-v1", raw, snapshotLimits(), resolved.Context)
		return struct{}{}, validationErr
	}); callErr != nil {
		return relation, callErr
	}
	if decodeErr := json.Unmarshal(raw, &relation); decodeErr != nil {
		return relation, decodeErr
	}
	return relation, nil
}

func boundCrossingFlowDecision(relation binding.ParticipantFlowControlRelationV1, intent CrossingIntent, sink, decision, governedRef string, heads []string) crossingFlowDecision {
	sinks, _ := relation.SinkDecisions.Value()
	unresolved := crossingFlowDecision{disposition: policyUnresolved}
	matched := unresolved
	found := false
	for _, row := range sinks {
		crossingID, _ := row.Api423DecisionRef.Value()
		if crossingID != decision {
			continue
		}
		destination, _ := row.Sink.Value()
		kind, _ := destination.SinkKind.Value()
		audience, _ := destination.AudienceScopeRef.Value()
		subject, _ := row.Subject.Value()
		participant, _ := subject.ParticipantAddress.Value()
		episode, _ := subject.EpisodeId.Value()
		subjectRef, _ := subject.SubjectRef.Value()
		final, _ := row.FinalDisposition.Value()
		expectedHeads, _ := row.ExpectedHistoryHeadRefs.Value()
		if found || string(kind) != sink || participant != intent.ParticipantAddress ||
			episode != intent.EpisodeID || audience != intent.AudienceScopeRef || governedRef != "" && subjectRef != governedRef || !slices.Equal(expectedHeads, heads) {
			return unresolved
		}
		id, _ := row.DecisionId.Value()
		document, _ := relation.DocumentId.Value()
		revision, _ := relation.DocumentRevision.Value()
		matched = crossingFlowDecision{permitted: final == policyPermit, decision: id, document: document, revision: revision, disposition: string(final)}
		found = true
	}
	return matched
}

func projectionResult(record provider.OperationRecord, contract string) ([]byte, binding.OperationReceiptV1, error) {
	state, _ := record.Status().State.Value()
	if state != stateSucceeded {
		return nil, record.Receipt(), fault.New(fault.Authorization, "runtime-participant-projection-refused", nil)
	}
	var stored participantProjection
	if json.Unmarshal(provider.OperationData(record).ParticipantResult, &stored) != nil || stored.Contract != contract {
		return nil, record.Receipt(), fault.New(fault.EvidenceIntegrity, "runtime-participant-projection-invalid", nil)
	}
	return stored.Payload, record.Receipt(), nil
}

func crossingHeadRefs(heads map[string]*string) []string {
	keys := make([]string, 0, len(heads))
	for key, head := range heads {
		ref := noReference
		if head != nil {
			ref = *head
		}
		keys = append(keys, key+"="+ref)
	}
	slices.Sort(keys)
	return keys
}

func isolateFlowCrossing(cut CrossingCut, decisionBytes []byte) (CrossingCut, error) {
	isolated := cut
	isolated.Intent = copyCrossingIntent(cut.Intent)
	isolated.ExpectedHistoryHeads = maps.Clone(cut.ExpectedHistoryHeads)
	for stream, head := range isolated.ExpectedHistoryHeads {
		if head != nil {
			isolated.ExpectedHistoryHeads[stream] = new(*head)
		}
	}
	var copyErr error
	isolated.NextSnapshot, copyErr = isolatedSnapshot(cut.NextSnapshot)
	if copyErr != nil {
		return CrossingCut{}, copyErr
	}
	var decision binding.ParticipantCrossingOccurrenceV1
	if decodeErr := json.Unmarshal(decisionBytes, &decision); decodeErr != nil {
		return CrossingCut{}, decodeErr
	}
	isolated.Decision = &decision
	isolated.Disposition = new(*cut.Disposition)
	return isolated, nil
}

// crossingAuditDetails binds the store audit to its actual admitted decision.
func crossingAuditDetails(cut CrossingCut) (map[string]any, error) {
	if cut.Decision == nil {
		return nil, invalidCommand()
	}
	raw, ok := cut.Decision.Occurrence.Value()
	var decision struct {
		ID string `json:"decision_id"`
	}
	if !ok || json.Unmarshal(raw, &decision) != nil || decision.ID == "" {
		return nil, invalidCommand()
	}
	details := maps.Clone(cut.Audit.Details)
	if details == nil {
		details = map[string]any{}
	}
	details["crossing_decision_id"] = decision.ID
	return details, nil
}

// observeCommittedProjection records only occurrence rows whose publication the
// owner has confirmed. It never completes a path from model transitions.
func observeCommittedProjection(ctx context.Context, before provider.SnapshotState, after binding.RuntimeSnapshotV1, participant string) {
	if !crossingtrace.Enabled(ctx) {
		return
	}
	previous, _ := before.Snapshot.ParticipantCrossingHistory.Value()
	current, _ := after.ParticipantCrossingHistory.Value()
	rows := current[participant]
	if len(rows) < len(previous[participant]) {
		crossingtrace.Invalidate(ctx)
		return
	}
	for _, row := range rows[len(previous[participant]):] {
		raw, ok := row.Occurrence.Value()
		var occurrence struct {
			Stage string `json:"stage"`
		}
		if !ok || json.Unmarshal(raw, &occurrence) != nil {
			crossingtrace.Invalidate(ctx)
			return
		}
		phase := ""
		switch occurrence.Stage {
		case crossingTraceTextDelivered:
			phase = "crossing.delivery"
		case "observed":
			phase = "crossing.observation"
		}
		if phase != "" {
			crossingtrace.Record(ctx, crossingtrace.Event{Phase: phase, Revision: before.Revision + 1})
		}
	}
}
