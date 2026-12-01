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
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return binding.ParticipantStatusViewV1{}, err
	}
	subject, episode, projection, err := p.directedViewSubject(view, baseline, participant)
	if err != nil {
		return binding.ParticipantStatusViewV1{}, err
	}
	intent, err := projectionIntent(baseline.Snapshot, participant, episode, projection, subject, *evidence)
	if err != nil {
		return binding.ParticipantStatusViewV1{}, err
	}
	raw, err := json.Marshal(view)
	if err != nil {
		return binding.ParticipantStatusViewV1{}, err
	}
	claim, err := p.projectionClaim(identity, intent, key)
	if err != nil {
		return binding.ParticipantStatusViewV1{}, err
	}
	candidate, err := p.projectionCandidate(claim, baseline, participant)
	if err != nil {
		return binding.ParticipantStatusViewV1{}, err
	}
	retained, _, err := p.deliverCrossingProjection(ctx, identity, baseline, intent, candidate, participantProjection{"participant-status-view-v1", raw}, nil)
	if err != nil {
		return binding.ParticipantStatusViewV1{}, err
	}
	var output binding.ParticipantStatusViewV1
	if err := json.Unmarshal(retained, &output); err != nil {
		return binding.ParticipantStatusViewV1{}, invalidCommand()
	}
	return output, nil
}

//nolint:ireturn // Only the admission package mints the sealed fragment.
func (p *runtimeOwner) directedViewSubject(view binding.ParticipantStatusViewV1, baseline provider.SnapshotState,
	participant string) (admission.Fragment, string, string, error) {
	const contract = "participant-status-view-v1"
	doc, err := transportObject(view)
	if err != nil {
		return nil, "", "", err
	}
	raw, err := json.Marshal(doc)
	if err != nil || p.validator.CheckPortable(contract, raw, snapshotLimits()) != nil {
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
	subject, err := crossingSubject(p, contract, viewID, participant, episode, doc)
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
	if prior, err := p.providerReplay(ctx, candidate, ""); err != nil || prior != nil {
		if err != nil {
			return nil, binding.OperationReceiptV1{}, err
		}
		return projectionResult(prior, projection.Contract)
	}
	var carrier struct {
		SourceSnapshot string `json:"source_snapshot_ref"`
	}
	if json.Unmarshal(projection.Payload, &carrier) != nil || carrier.SourceSnapshot != "runtime.snapshot.revision."+strconv.FormatInt(baseline.Revision, 10) {
		return nil, binding.OperationReceiptV1{}, provider.ErrStaleBaseSnapshot
	}
	policy, err := p.resolveCrossing(ctx, baseline, intent)
	if err != nil {
		return nil, binding.OperationReceiptV1{}, err
	}
	if pin != nil {
		document, _ := policy.resolution.Policy.Document().(map[string]any)
		if document["policy_id"] != pin.Policy || document["policy_revision"] != pin.PolicyRevision {
			return nil, binding.OperationReceiptV1{}, provider.ErrConflict
		}
	}
	cut, err := p.prepareProjectionCut(ctx, identity, baseline, intent, candidate, policy, projection)
	if err != nil {
		return nil, binding.OperationReceiptV1{}, err
	}
	transition := provider.Transition{ParticipantAddress: intent.ParticipantAddress,
		ExpectedHead: cut.ExpectedHistoryHeads[crossingHistory+":"+intent.ParticipantAddress], ExpectedHistoryHeads: cut.ExpectedHistoryHeads,
		ExpectedRevision: baseline.Revision, Snapshot: cut.NextSnapshot, Record: cut.Record, Audit: cut.Audit}
	committed, err := p.commitParticipantWrite(ctx, baseline, transition)
	if err != nil {
		return nil, binding.OperationReceiptV1{}, err
	}
	return projectionResult(committed, projection.Contract)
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
	events, err := p.crossingEvents(intent, policy, identity.ActorRef())
	if err != nil {
		return CrossingCut{}, err
	}
	heads := record.DecisionHistoryHeads()
	next, err := p.appendCrossing(ctx, baseline.Snapshot, intent.ParticipantAddress, events[:]...)
	if err != nil {
		return CrossingCut{}, err
	}
	state := stateFailed
	if policy.disposition == policyPermit {
		state = stateSucceeded
	}
	disposition := policy.disposition
	cut := CrossingCut{Intent: intent, Identity: identity, NextSnapshot: next, ExpectedHistoryHeads: heads,
		Record: record, Decision: &events[1], Disposition: &disposition, GovernedSubject: intent.Subject}
	if state == stateSucceeded {
		if !p.crossingFlowPermits(ctx, baseline, cut, "participant-output") {
			state = stateFailed
		}
	}
	if projection.Contract == "participant-inject-delivery-v1" && (state == stateSucceeded || disposition == policyDeny) {
		following, err := crossingDeliveryEvents(events[1], state == stateSucceeded)
		if err != nil {
			return CrossingCut{}, err
		}
		cut.NextSnapshot, err = p.appendCrossing(ctx, baseline.Snapshot, intent.ParticipantAddress, append(events[:], following...)...)
		if err != nil {
			return CrossingCut{}, err
		}
	}
	return p.finalizeProjectionCut(cut, state, projection)
}

func (p *runtimeOwner) finalizeProjectionCut(cut CrossingCut, state string, projection participantProjection) (CrossingCut, error) {
	data := provider.OperationData(cut.Record)
	if err := setField(&data.Status.State, state); err != nil {
		return CrossingCut{}, err
	}
	if err := setField(&data.Status.ChangedAddresses, []string{cut.Intent.ParticipantAddress}); err != nil {
		return CrossingCut{}, err
	}
	if state == stateFailed {
		findings := []portableDiagnostic{{"runtime.participant-crossing-denied", participantDomain, "/" + crossingHistory + "/" + cut.Intent.ParticipantAddress,
			"Participant crossing was refused by the governed decision.", severityError}}
		if err := setField(&data.Status.Diagnostics, terminalDiagnostics(settlement{state: state, diagnostics: findings})); err != nil {
			return CrossingCut{}, err
		}
	}
	var err error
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
	cut.Audit.Timestamp, _ = data.Status.UpdatedAt.Value()
	cut.Audit.Allowed = state == stateSucceeded
	cut.Audit.Reason = *cut.Disposition
	if state == stateFailed && *cut.Disposition == policyPermit {
		cut.Audit.Reason = "flow-sink-refused"
	}
	return cut, nil
}

func (p *runtimeOwner) crossingFlowPermits(ctx context.Context, baseline provider.SnapshotState, cut CrossingCut, sink string) bool {
	if !p.requireFlow {
		return true
	}
	if !componentPresent(p.flow) {
		return false
	}
	keys := crossingHeadRefs(cut.ExpectedHistoryHeads)
	if cut.Decision == nil {
		return false
	}
	snapshot, err := isolatedSnapshot(baseline.Snapshot)
	if err != nil {
		return false
	}
	decisionBytes, err := json.Marshal(cut.Decision)
	if err != nil {
		return false
	}
	var decision struct {
		Occurrence struct {
			ID string `json:"decision_id"`
		} `json:"occurrence"`
	}
	if json.Unmarshal(decisionBytes, &decision) != nil || decision.Occurrence.ID == "" {
		return false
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
	if err != nil || !componentPresent(resolved.Context) || admission.CheckTransport(resolved.Relation, snapshotLimits()) != nil {
		return false
	}
	raw, err := json.Marshal(resolved.Relation)
	if err != nil {
		return false
	}
	if _, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(context.Context) (struct{}, error) {
		_, err := p.validator.Validate("participant-flow-control-relation-v1", raw, snapshotLimits(), resolved.Context)
		return struct{}{}, err
	}); err != nil {
		return false
	}
	return matchesFinalSinkDecision(resolved.Relation, cut.Intent, sink, decision.Occurrence.ID, keys)
}

func matchesFinalSinkDecision(relation binding.ParticipantFlowControlRelationV1, intent CrossingIntent, sink, decision string, heads []string) bool {
	sinks, _ := relation.SinkDecisions.Value()
	matched := false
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
		final, _ := row.FinalDisposition.Value()
		expectedHeads, _ := row.ExpectedHistoryHeadRefs.Value()
		if matched || final != policyPermit || string(kind) != sink || participant != intent.ParticipantAddress ||
			episode != intent.EpisodeID || audience != intent.AudienceScopeRef || !slices.Equal(expectedHeads, heads) {
			return false
		}
		matched = true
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
