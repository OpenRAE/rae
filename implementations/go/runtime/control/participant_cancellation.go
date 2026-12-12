package control

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const controlCancellationContract = "participant-control-cancellation-v1"

type cancellationLink struct {
	Participant     string      `json:"participant_address"`
	Episode         string      `json:"episode_id"`
	Occurrence      string      `json:"occurrence_ref"`
	Disposition     string      `json:"disposition"`
	TargetKind      string      `json:"target_kind"`
	TargetRef       string      `json:"target_ref"`
	TargetRevision  json.Number `json:"target_revision"`
	TargetOperation *string     `json:"target_operation_id"`
	BindingDigest   *string     `json:"binding_digest"`
	Prevention      *int64      `json:"prevention_snapshot_revision"`
}

func boundCancellationClaim(raw []byte) bool {
	_, bound := decodeBoundCancellation(raw)
	return bound
}

func decodeBoundCancellation(raw []byte) (cancellationLink, bool) {
	var wrapped participantProjection
	var link cancellationLink
	bound := json.Unmarshal(raw, &wrapped) == nil && wrapped.Contract == controlCancellationContract &&
		json.Unmarshal(wrapped.Payload, &link) == nil && link.Disposition == stateAccepted && link.TargetOperation != nil
	return link, bound
}

func (p *runtimeOwner) activeParticipantCancellation(ctx context.Context, record provider.OperationRecord) (bool, error) {
	link, bound := decodeBoundCancellation(provider.OperationData(record).ParticipantResult)
	if !bound {
		return false, nil
	}
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return false, err
	}
	return activeCancellationTarget(records, link), nil
}

func activeCancellationTarget(records map[string]provider.OperationRecord, link cancellationLink) bool {
	if link.TargetOperation == nil {
		return false
	}
	target := retainedOperationAt(records, *link.TargetOperation)
	if target == nil {
		return false
	}
	invocation := provider.OperationData(target).Invocation
	state, _ := target.Status().State.Value()
	return invocation != nil && invocation.Reserved && (state == stateRunning || state == stateAccepted)
}

//nolint:ireturn // The cancellation claim stays bound to its exact invocation.
func (p *runtimeOwner) bindEffectCancellationClaim(ctx context.Context, candidate provider.OperationRecord,
	operation *boundControlEffect) (provider.OperationRecord, bool, error) {
	if operation == nil || !operation.v2 || operation.operation.Kind != InterruptEffect {
		return candidate, false, nil
	}
	link, bound, err := p.activeEffectCancellation(ctx, candidate, *operation)
	if err != nil || !bound {
		return candidate, bound, err
	}
	payload, err := json.Marshal(link)
	if err != nil {
		return nil, false, err
	}
	data := provider.OperationData(candidate)
	data.ParticipantResult, err = json.Marshal(participantProjection{Contract: controlCancellationContract, Payload: payload})
	if err != nil {
		return nil, false, err
	}
	candidate, err = provider.NewOperationRecord(data)
	return candidate, err == nil, err
}

func (p *runtimeOwner) activeEffectCancellation(ctx context.Context, candidate provider.OperationRecord, operation boundControlEffect) (cancellationLink, bool, error) {
	id, _ := candidate.Receipt().OperationId.Value()
	intent, _ := operation.operation.Intent.Document().(map[string]any)
	participant := controlText(operation.scope, keyParticipantAddress)
	if !controlCancellationMatches(operation, intent, participant) {
		return cancellationLink{}, false, provider.ErrConflict
	}
	link := cancellationLink{Participant: participant, Episode: controlText(intent, keyEpisodeID), Occurrence: id,
		Disposition: stateAccepted, TargetKind: attemptKind, TargetRef: controlText(intent, "target_ref"),
		TargetRevision: json.Number(controlText(operation.target, "expected_revision"))}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return cancellationLink{}, false, err
	}
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return cancellationLink{}, false, err
	}
	if err := p.bindCancellationTarget(baseline, records, &link); err != nil {
		return cancellationLink{}, false, err
	}
	return link, activeCancellationTarget(records, link), nil
}

func (p *runtimeOwner) sealCancellation(ctx context.Context, baseline provider.SnapshotState, next binding.RuntimeSnapshotV1,
	participant string, input map[string]any, accepted bool) (json.RawMessage, error) {
	nextHistory, _ := next.ParticipantControlHistory.Value()
	history := nextHistory[participant]
	if len(history) == 0 {
		return nil, provider.ErrConflict
	}
	var row retainedControl
	if json.Unmarshal(history[len(history)-1], &row) != nil || row.Revision != controlOccurrenceV2 || row.Participant != participant {
		return nil, provider.ErrConflict
	}
	link := cancellationLink{Participant: participant, Episode: row.Episode, Occurrence: row.EventID, Disposition: stateRejected}
	link.TargetKind, _ = input["target_kind"].(string)
	link.TargetRef, _ = input["target_ref"].(string)
	link.TargetRevision, _ = input["target_revision"].(json.Number)
	if accepted {
		link.Disposition = stateAccepted
		records, err := storeCall(ctx, p, p.store.LoadRecords)
		if err != nil {
			return nil, err
		}
		if err := p.bindCancellationTarget(baseline, records, &link); err != nil {
			return nil, err
		}
	}
	payload, err := json.Marshal(link)
	if err != nil {
		return nil, err
	}
	return json.Marshal(participantProjection{Contract: controlCancellationContract, Payload: payload})
}

func (p *runtimeOwner) bindCancellationTarget(baseline provider.SnapshotState, records map[string]provider.OperationRecord, link *cancellationLink) error {
	refs, attempt, err := cancellationAttempts(baseline.Snapshot, link)
	if err != nil {
		return err
	}
	if (link.TargetKind == proposalKind || link.TargetKind == decisionKind) && !attempt && !hasPendingParticipantWork(records, link.Participant) {
		link.Prevention = new(baseline.Revision)
	}
	if len(refs) != 1 {
		return nil
	}
	for id := range refs {
		return p.bindCancellationOperation(records[id], id, link)
	}
	return nil
}

func cancellationAttempts(snapshot binding.RuntimeSnapshotV1, link *cancellationLink) (map[string]bool, bool, error) {
	streams, _ := snapshot.ParticipantBehaviorHistory.Value()
	history := streams[link.Participant]
	refs := make(map[string]bool)
	attempt := false
	for _, event := range history {
		participant, _ := event.ParticipantAddress.Value()
		if participant != link.Participant {
			return nil, false, provider.ErrConflict
		}
		episode, _ := event.EpisodeId.Value()
		kind, _ := event.EventType.Value()
		if episode != link.Episode || string(kind) != eventActionAttempted {
			continue
		}
		attempt = true
		instance, _ := event.ActionInstanceId.Value()
		raw, _ := event.OperationRef.Value()
		var operation string
		if json.Unmarshal(raw, &operation) != nil || !validReference(operation) {
			continue
		}
		if link.TargetKind == admittedActionKind && instance == link.TargetRef || link.TargetKind == attemptKind && operation == link.TargetRef {
			refs[operation] = true
		}
	}
	return refs, attempt, nil
}

func (p *runtimeOwner) bindCancellationOperation(parent provider.OperationRecord, id string, link *cancellationLink) error {
	if parent == nil {
		return nil
	}
	actual, _ := parent.Receipt().OperationId.Value()
	if actual != id {
		return provider.ErrConflict
	}
	invocation := provider.OperationData(parent).Invocation
	if invocation == nil {
		return nil
	}
	scope := parent.AdmissionContext()
	if scope.OperationKind != participantActionKind || scope.RunScope != p.scope || scope.TargetScope != p.targetRef() ||
		!hasParticipantScope(scope.AuthorizationScope, link.Participant) {
		return provider.ErrConflict
	}
	binding, _ := invocation.Request.Binding.Value()
	commitment, err := commitmentOf(binding)
	if err != nil {
		return err
	}
	link.TargetOperation, link.BindingDigest = new(id), new(commitment)
	return nil
}

func hasParticipantScope(scopes []string, participant string) bool {
	prefix := "participant-control:" + participant + ":"
	return slices.ContainsFunc(scopes, func(scope string) bool {
		return strings.HasPrefix(scope, prefix) && len(scope) > len(prefix)
	})
}

func hasPendingParticipantWork(records map[string]provider.OperationRecord, participant string) bool {
	for id := range records {
		record := retainedOperationAt(records, id)
		if record == nil {
			return true
		}
		scope := record.AdmissionContext()
		state, _ := record.Status().State.Value()
		if (scope.OperationKind == participantActionKind || scope.OperationKind == participantCrossingKind) &&
			(state == stateAccepted || state == stateRunning || state == stateIndeterminate) &&
			(hasParticipantScope(scope.AuthorizationScope, participant) || !slices.ContainsFunc(scope.AuthorizationScope, func(scope string) bool {
				return strings.HasPrefix(scope, "participant-control:")
			})) {
			return true
		}
	}
	return false
}

func (p *runtimeOwner) DispatchParticipantCancellation(ctx context.Context, identity Identity, operation string) (ParticipantCancellationStatus, error) {
	return valueFree(p.dispatchParticipantCancellation(ctx, identity, operation))
}

func (p *runtimeOwner) dispatchParticipantCancellation(ctx context.Context, identity Identity, operation string) (ParticipantCancellationStatus, error) {
	link, err := p.loadCancellation(ctx, identity, operation)
	if err != nil {
		return ParticipantCancellationStatus{}, err
	}
	if link.Disposition == stateAccepted && link.TargetOperation != nil {
		if _, err := p.cancellationParent(ctx, identity, link); err != nil {
			return ParticipantCancellationStatus{}, err
		}
		if _, err := p.SuperviseOperation(ctx, identity, SupervisionRequest{OperationID: *link.TargetOperation, ControlID: link.Occurrence, Action: Cancel}); err != nil {
			return ParticipantCancellationStatus{}, err
		}
	}
	return p.participantCancellationStatus(ctx, identity, operation, link)
}

func (p *runtimeOwner) ParticipantCancellationStatus(ctx context.Context, identity Identity, operation string) (ParticipantCancellationStatus, error) {
	return valueFree(p.doParticipantCancellationStatus(ctx, identity, operation))
}

func (p *runtimeOwner) doParticipantCancellationStatus(ctx context.Context, identity Identity, operation string) (ParticipantCancellationStatus, error) {
	link, err := p.loadCancellation(ctx, identity, operation)
	if err != nil {
		return ParticipantCancellationStatus{}, err
	}
	return p.participantCancellationStatus(ctx, identity, operation, link)
}

func (p *runtimeOwner) loadCancellation(ctx context.Context, identity Identity, operation string) (cancellationLink, error) {
	record, err := p.operation(ctx, identity, operation)
	if err != nil {
		return cancellationLink{}, err
	}
	var wrapped participantProjection
	var link cancellationLink
	data := provider.OperationData(record)
	state, _ := data.Status.State.Value()
	if state != stateSucceeded && state != stateFailed || data.ParticipantResult == nil || json.Unmarshal(data.ParticipantResult, &wrapped) != nil || wrapped.Contract != controlCancellationContract ||
		json.Unmarshal(wrapped.Payload, &link) != nil || !hasParticipantScope(identityScopes(identity), link.Participant) {
		return cancellationLink{}, fault.New(fault.NotFound, "runtime-cancellation-not-found", nil)
	}
	head := record.ResultHistoryHeads()[controlHistory+":"+link.Participant]
	if head == nil || *head != link.Occurrence {
		return cancellationLink{}, provider.ErrConflict
	}
	snapshot, err := p.loadSnapshot(ctx)
	if err != nil {
		return cancellationLink{}, err
	}
	streams, _ := snapshot.Snapshot.ParticipantControlHistory.Value()
	rows, err := readControlHistory(link.Participant, streams[link.Participant])
	if err != nil {
		return cancellationLink{}, err
	}
	if !slices.ContainsFunc(rows, func(event retainedControl) bool { return matchesCancellationLink(event, link) }) {
		return cancellationLink{}, provider.ErrConflict
	}
	return link, nil
}

func matchesCancellationLink(event retainedControl, link cancellationLink) bool {
	if event.EventID != link.Occurrence || event.Participant != link.Participant || event.Episode != link.Episode ||
		event.Revision != controlOccurrenceV2 || event.Details[keyDisposition] != link.Disposition {
		return false
	}
	if link.Disposition == stateAccepted {
		return event.Details[keyKind] == cancellationAction && event.Details["target_kind"] == link.TargetKind &&
			event.Details["target_ref"] == link.TargetRef && event.Details["target_revision"] == link.TargetRevision
	}
	attempted, _ := event.Details["attempted"].(map[string]any)
	return attempted[keyKind] == cancellationAction
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) cancellationParent(ctx context.Context, identity Identity, link cancellationLink) (provider.OperationRecord, error) {
	parent, err := p.operation(ctx, identity, *link.TargetOperation)
	if err != nil {
		return nil, err
	}
	data := provider.OperationData(parent)
	if data.Invocation == nil || link.BindingDigest == nil || parent.AdmissionContext().OperationKind != participantActionKind ||
		!hasParticipantScope(parent.AdmissionContext().AuthorizationScope, link.Participant) {
		return nil, provider.ErrConflict
	}
	binding, _ := data.Invocation.Request.Binding.Value()
	digest, err := commitmentOf(binding)
	if err != nil || digest != *link.BindingDigest {
		return nil, provider.ErrConflict
	}
	return parent, nil
}

func (p *runtimeOwner) participantCancellationStatus(ctx context.Context, identity Identity, operation string, link cancellationLink) (ParticipantCancellationStatus, error) {
	status := ParticipantCancellationStatus{ControlOperationID: operation, OccurrenceRef: link.Occurrence,
		ControlDisposition: link.Disposition, TargetOperationID: link.TargetOperation, EvidenceRefs: []string{}}
	if link.Disposition != stateAccepted {
		return status, nil
	}
	if link.TargetOperation == nil {
		if link.Prevention != nil && (link.TargetKind == proposalKind || link.TargetKind == decisionKind) {
			status.CancellationEffect, status.EvidenceRefs = new("prevented"), []string{link.Occurrence}
		}
		return status, nil
	}
	status.BackendControlID = new(link.Occurrence)
	parent, err := p.cancellationParent(ctx, identity, link)
	if err != nil {
		return ParticipantCancellationStatus{}, err
	}
	applyCancellationEvidence(&status, parent)
	return status, nil
}

func applyCancellationEvidence(status *ParticipantCancellationStatus, parent provider.OperationRecord) {
	data := provider.OperationData(parent)
	invocation := data.Invocation
	if !slices.ContainsFunc(invocation.Controls, func(control binding.BackendOperationControlV1) bool {
		id, _ := control.ControlId.Value()
		action, _ := control.Action.Value()
		return id == *status.BackendControlID && action == "cancel"
	}) {
		return
	}
	status.BackendDisposition = cancellationBackendDisposition(invocation.Responses, *status.BackendControlID)
	state, _ := data.Status.State.Value()
	if state == stateCancelled && !invocation.Consumed {
		status.CancellationEffect = new("prevented")
		status.EvidenceRefs = []string{*status.TargetOperationID, *status.BackendControlID}
		return
	}
	if invocation.ReleaseCommitment == nil || invocation.Reserved {
		return
	}
	for _, response := range slices.Backward(invocation.Responses) {
		body, _ := response.Message.Value()
		var message struct {
			Kind                    string          `json:"kind"`
			State                   string          `json:"proposed_state"`
			CancellationEstablished bool            `json:"cancellation_established"`
			Effects                 json.RawMessage `json:"effects"`
		}
		if json.Unmarshal(body, &message) != nil || message.Kind != responseOutcome || message.State != string(state) {
			continue
		}
		commitment, err := commitmentOf(message.Effects)
		if err != nil || commitment != *invocation.ReleaseCommitment {
			continue
		}
		applyRetainedCessation(status, string(state), message.Effects, message.CancellationEstablished)
		return
	}
}

func cancellationBackendDisposition(responses []binding.BackendOperationResponseV1, id string) *string {
	for _, response := range slices.Backward(responses) {
		message, valid := supervisionResponseMessage(response)
		if valid && message.ControlID == id && message.Disposition != "" {
			return new(message.Disposition)
		}
	}
	return nil
}

func applyRetainedCessation(status *ParticipantCancellationStatus, state string, raw json.RawMessage, established bool) {
	var effects struct {
		Cessation bool            `json:"cessation_established"`
		Effect    string          `json:"effect"`
		Residual  *resultArtifact `json:"residual_state"`
		Scope     []string        `json:"residual_scope"`
		Evidence  []struct {
			ID string `json:"artifact_id"`
		} `json:"evidence_refs"`
	}
	if json.Unmarshal(raw, &effects) != nil || !effects.Cessation || len(effects.Evidence) == 0 {
		return
	}
	switch {
	case effects.Effect == "absent" && established:
		status.CancellationEffect = new("prevented")
	case effects.Effect == "partial" && effects.Residual != nil && len(effects.Scope) > 0:
		status.CancellationEffect = new("partial-limitation")
	case effects.Effect == stateComplete || state == stateSucceeded:
		status.CancellationEffect = new("too-late")
	}
	if status.CancellationEffect != nil {
		for _, evidence := range effects.Evidence {
			status.EvidenceRefs = append(status.EvidenceRefs, evidence.ID)
		}
	}
}
