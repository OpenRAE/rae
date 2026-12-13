package control

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	controlEffectApplied  = "applied"
	controlEffectWithheld = "withheld"
	controlEffectRecorded = "recorded"
)

type pendingControlEffect struct {
	request  controlEffectRequest
	document map[string]any
	key      string
}

type controlDrainPosition struct {
	cancellation bool
	position     int
}

func controlDrainPositions(evaluations []controlEvaluation, settled map[string]EffectRealization) (map[string]controlDrainPosition, error) {
	positions := map[string]controlDrainPosition{}
	for _, version := range []string{controlEvaluationV2Wire, controlEvaluationV1Wire} {
		for _, evaluation := range evaluations {
			if evaluation.Version != version {
				continue
			}
			if err := addControlDrainPositions(positions, settled, evaluation); err != nil {
				return nil, err
			}
		}
	}
	return positions, nil
}

func addControlDrainPositions(positions map[string]controlDrainPosition, settled map[string]EffectRealization, evaluation controlEvaluation) error {
	ordered, err := orderedControlEffects(controlDrainRequests(evaluation))
	if err != nil {
		return err
	}
	for _, effect := range ordered {
		if _, present := positions[effect.key]; !present {
			_, alreadySettled := settled[effect.key]
			cancel := evaluation.Version == controlEvaluationV2Wire && !alreadySettled && controlCancellationEffect(effect.document)
			positions[effect.key] = controlDrainPosition{cancel, len(positions)}
		}
	}
	return nil
}

func controlDrainRequests(evaluation controlEvaluation) []json.RawMessage {
	if evaluation.Version == controlEvaluationV1Wire {
		return controlEvaluationRequests(evaluation)
	}
	if evaluation.Commit.Status == controlCommitted && evaluation.Continuation == nil {
		return evaluation.Effects.Requests
	}
	return nil
}

func (p *runtimeOwner) dispatchRetainedControls(ctx context.Context, participant string, evaluations []controlEvaluation,
	completed map[string]EffectRealization, order *[]string) error {
	for _, evaluation := range evaluations {
		if evaluation.Version != controlEvaluationV2Wire {
			continue
		}
		requests := controlPriorityEffects(controlEvaluationRequests(evaluation))
		if err := p.dispatchControlRequests(ctx, participant, evaluation, requests, completed, order); err != nil {
			return err
		}
	}
	for _, evaluation := range evaluations {
		if err := p.dispatchControlEvaluation(ctx, participant, evaluation, completed, order); err != nil {
			return err
		}
	}
	return nil
}

func (p *runtimeOwner) dispatchControlEvaluation(ctx context.Context, participant string, evaluation controlEvaluation,
	completed map[string]EffectRealization, order *[]string) error {
	return p.dispatchControlRequests(ctx, participant, evaluation, controlEvaluationRequests(evaluation), completed, order)
}

func controlPriorityEffects(requests []json.RawMessage) []json.RawMessage {
	var priority []json.RawMessage
	for _, raw := range requests {
		effect, err := transportObject(raw)
		if err == nil && controlCancellationEffect(effect) {
			priority = append(priority, raw)
		}
	}
	return priority
}

func controlCancellationEffect(effect map[string]any) bool {
	target := controlChild(effect, "target")
	return target[keyKind] == string(InterruptEffect) && target["operation"] == string(Cancel)
}

func (p *runtimeOwner) dispatchControlRequests(ctx context.Context, participant string, evaluation controlEvaluation,
	raw []json.RawMessage, completed map[string]EffectRealization, order *[]string) error {
	requests, err := orderedControlEffects(raw)
	if err != nil {
		return err
	}
	applied := map[string]bool{}
	for _, effect := range requests {
		outcome, found := completed[effect.key]
		if !found {
			outcome, err = p.dispatchPendingControlEffect(ctx, participant, evaluation, effect, applied)
			if err != nil {
				return err
			}
			completed[effect.key] = outcome
			*order = append(*order, effect.key)
		}
		applied[effect.request.ID] = outcome.Disposition == controlEffectApplied
	}
	return nil
}

func orderedControlEffects(raw []json.RawMessage) ([]pendingControlEffect, error) {
	inputs := make([]pendingControlEffect, 0, len(raw))
	active := make(map[string]bool, len(raw))
	for _, entry := range raw {
		var request controlEffectRequest
		document, err := transportObject(entry)
		if err != nil || json.Unmarshal(entry, &request) != nil || active[request.ID] {
			return nil, invalidCommand()
		}
		key, err := commitmentOf(request.Key)
		if err != nil {
			return nil, err
		}
		inputs = append(inputs, pendingControlEffect{request, document, key})
		active[request.ID] = true
	}
	return orderPendingControlEffects(inputs, active)
}

func orderPendingControlEffects(inputs []pendingControlEffect, pending map[string]bool) ([]pendingControlEffect, error) {
	result := make([]pendingControlEffect, 0, len(inputs))
	for len(result) < len(inputs) {
		before := len(result)
		for _, item := range inputs {
			if pending[item.request.ID] && !slices.ContainsFunc(item.request.Predecessors, func(id string) bool { return pending[id] }) {
				delete(pending, item.request.ID)
				result = append(result, item)
			}
		}
		if len(result) == before {
			return nil, invalidCommand()
		}
	}
	return result, nil
}

func (p *runtimeOwner) dispatchPendingControlEffect(ctx context.Context, participant string, evaluation controlEvaluation,
	intent pendingControlEffect, applied map[string]bool) (EffectRealization, error) {
	if evaluation.Version == controlEvaluationV1Wire && slices.ContainsFunc(intent.request.Predecessors, func(id string) bool { return !applied[id] }) {
		return p.controlEffectRealization(intent, controlEffectWithheld, "predecessor-unresolved."+intent.request.ID)
	}
	if err := ctx.Err(); err != nil {
		return EffectRealization{}, err
	}
	if outcome, found, err := p.retainedControlEffectOutcome(ctx, evaluation.origin, intent); found || err != nil {
		return outcome, err
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return EffectRealization{}, err
	}
	if err = p.checkControlV1RealizationCapacity(baseline, participant, evaluation, intent); err != nil {
		return EffectRealization{}, err
	}
	operation, err := p.bindControlEffect(ctx, evaluation, participant, intent.document)
	if err != nil {
		return p.controlEffectRealization(intent, policyUnsupported, "unsupported."+intent.request.ID)
	}
	operation.cut = &baseline
	claim, _, err := p.claimControlEffect(ctx, evaluation.origin, intent, &operation)
	if errors.Is(err, provider.ErrStaleBaseSnapshot) {
		return p.controlEffectRealization(intent, policyUnsupported, "unsupported."+intent.request.ID)
	}
	if errors.Is(err, provider.ErrIdempotencyConflict) {
		return p.controlEffectRealization(intent, stateFailed, "claim-conflict."+intent.request.ID)
	}
	if err != nil {
		return EffectRealization{}, err
	}
	return p.completePendingControlEffect(ctx, participant, evaluation, intent, operation, claim)
}

func (p *runtimeOwner) completePendingControlEffect(ctx context.Context, participant string, evaluation controlEvaluation,
	intent pendingControlEffect, operation boundControlEffect, claim provider.OperationRecord) (EffectRealization, error) {
	id, _ := claim.Receipt().OperationId.Value()
	disposition, observed, err := p.observeControlEffect(ctx, participant, operation, claim)
	if err != nil {
		return EffectRealization{}, err
	}
	if operation.v2 && observed != "" {
		id = observed
	}
	outcome, err := p.controlEffectRealization(intent, disposition, id)
	if err != nil || disposition == stateIndeterminate {
		return outcome, err
	}
	return outcome, p.retainControlEffectOutcome(ctx, participant, evaluation, claim, outcome)
}

func (p *runtimeOwner) retainedControlEffectOutcome(ctx context.Context, origin provider.OperationRecord, intent pendingControlEffect) (EffectRealization, bool, error) {
	input, err := controlEffectClaimInput(origin, intent)
	if err != nil {
		return EffectRealization{}, false, err
	}
	retained, err := storeCall(ctx, p, func(ctx context.Context) (provider.OperationRecord, error) {
		return p.store.FindByIdempotency(ctx, input.key, &input.scope)
	})
	if err != nil || retained == nil {
		return EffectRealization{}, false, err
	}
	if retained.RequestFingerprint() != input.fingerprint ||
		!sameWire(operationWireContext(retained.AdmissionContext()), operationWireContext(input.scope)) {
		outcome, conflictErr := p.controlEffectRealization(intent, stateFailed, "claim-conflict."+intent.request.ID)
		return outcome, true, conflictErr
	}
	state, _ := retained.Status().State.Value()
	if state != stateSucceeded && state != stateFailed {
		return EffectRealization{}, false, nil
	}
	ref := retainedEffectOutcomeRef(retained)
	if ref == "" {
		ref, _ = retained.Receipt().OperationId.Value()
	}
	outcome, err := p.controlEffectRealization(intent, controlEffectDisposition(string(state)), ref)
	return outcome, true, err
}

//nolint:ireturn // Only the run store can mint a durable effect operation claim.
func (p *runtimeOwner) claimControlEffect(ctx context.Context, origin provider.OperationRecord, intent pendingControlEffect,
	operation *boundControlEffect) (provider.OperationRecord, bool, error) {
	input, err := controlEffectClaimInput(origin, intent)
	if err != nil {
		return nil, false, err
	}
	candidate, err := p.newClaim(input, stateRunning)
	if err != nil {
		return nil, false, err
	}
	p.directory.gate.Lock()
	defer p.directory.gate.Unlock()
	p.mutation.Lock()
	defer p.mutation.Unlock()
	candidate, cancellation, err := p.bindEffectCancellationClaim(ctx, candidate, operation)
	if err != nil {
		return nil, false, err
	}
	stopped, err := p.directory.effectAdmissionStopped(ctx, p)
	if err != nil {
		return nil, false, err
	}
	options, err := p.controlEffectClaimOptions(ctx, operation, stopped || p.inFlight && !cancellation || !p.directory.permits(p))
	if err != nil {
		return nil, false, err
	}
	retained, err := storeCall(ctx, p, func(ctx context.Context) (provider.OperationRecord, error) {
		return p.store.ClaimRecord(ctx, candidate, options)
	})
	if err != nil {
		return nil, false, err
	}
	if err := provider.ValidateIdempotencyReplay(retained, candidate, ""); err != nil {
		return nil, false, err
	}
	return retained, provider.RecordsEqual(retained, candidate), nil
}

func (p *runtimeOwner) controlEffectClaimOptions(ctx context.Context, operation *boundControlEffect, blocked bool) (provider.ClaimOptions, error) {
	if operation != nil && operation.cut != nil {
		current, err := p.loadSnapshot(ctx)
		if err != nil {
			return provider.ClaimOptions{}, err
		}
		if current.Revision != operation.cut.Revision || !sameWire(current.Snapshot, operation.cut.Snapshot) {
			return provider.ClaimOptions{}, provider.ErrStaleBaseSnapshot
		}
	}
	if blocked {
		return provider.ClaimOptions{NewClaimBlocked: provider.BlockCurrentState}, nil
	}
	return provider.ClaimOptions{}, nil
}

func controlEffectClaimInput(origin provider.OperationRecord, intent pendingControlEffect) (operationClaim, error) {
	fingerprint, err := controlEffectDispatchFingerprint(intent.document)
	if err != nil {
		return operationClaim{}, err
	}
	parent, _ := origin.Receipt().OperationId.Value()
	scope := origin.AdmissionContext()
	scope.OperationKind, scope.RequestCommitment, scope.ParentOperationID = participantControlKind, fingerprint, &parent
	return operationClaim{scope, participantDomain, controlEffectPrefix + intent.key, fingerprint}, nil
}

func controlEffectDispatchFingerprint(document map[string]any) (string, error) {
	return commitmentOf(map[string]any{keyDomain: "participant-control-effect/v1", "effect": controlEffectSerialization(document)})
}

func (p *runtimeOwner) observeControlEffect(ctx context.Context, participant string, operation boundControlEffect,
	claim provider.OperationRecord) (string, string, error) {
	if state, _ := claim.Status().State.Value(); state == stateSucceeded || state == stateFailed {
		return controlEffectDisposition(string(state)), retainedEffectOutcomeRef(claim), nil
	}
	claimID, _ := claim.Receipt().OperationId.Value()
	identity := controlEffectPrincipal(claim.AdmissionContext(), participant, claimID)
	if operation.v2 {
		identity.causal = &controlEffectCausalParent{controlText(controlChild(operation.scope, "run"), keyReference),
			controlText(operation.scope, "trigger_root"), controlInteger(operation.scope["depth"])}
	}
	kind, key := controlEffectOwnerClaim(operation, claimID)
	owner, err := p.loadControlEffectOwner(ctx, claim, kind, key)
	if err != nil {
		return "", "", err
	}
	if owner == nil {
		submission := p.submitControlEffect(ctx, identity, participant, key, operation)
		return p.observeSubmittedControlEffect(ctx, identity, operation, claim, kind, key, submission)
	} else if operation.v2 && operation.operation.Kind == InterruptEffect {
		id, _ := owner.Receipt().OperationId.Value()
		// The cancellation owner uses its own one-use supervision ledger.
		if _, err := p.DispatchParticipantCancellation(ctx, identity, id); err != nil && ctx.Err() != nil {
			return "", "", ctx.Err()
		}
	}
	return p.controlOwnerOutcome(ctx, identity, operation, claim, owner)
}

func (p *runtimeOwner) observeSubmittedControlEffect(ctx context.Context, identity controlEffectIdentity, operation boundControlEffect,
	claim provider.OperationRecord, kind, key string, submission error) (string, string, error) {
	// Each owner records its exact child claim before its effect can run.
	owner, err := p.loadControlEffectOwner(ctx, claim, kind, key)
	if err != nil {
		return "", "", err
	}
	if owner == nil {
		if !operation.v2 && operation.operation.View != nil && operation.operation.InjectApplication == nil && retryableControlViewFailure(submission) {
			return "", "", fault.New(fault.Operational, "runtime-control-effect-owner-unavailable", nil)
		}
		return controlEffectSubmissionRefusal(submission), "", nil
	}
	return p.controlOwnerOutcome(ctx, identity, operation, claim, owner)
}

func retryableControlViewFailure(err error) bool {
	if err == nil {
		return false
	}
	failure, known := errors.AsType[*fault.Error](err)
	return !known || failure.Category() == fault.Operational || failure.Code() == crossingPolicyUnavailable
}

func (p *runtimeOwner) controlOwnerOutcome(ctx context.Context, identity controlEffectIdentity, operation boundControlEffect,
	claim, owner provider.OperationRecord) (string, string, error) {
	ownerID, _ := owner.Receipt().OperationId.Value()
	state, _ := owner.Status().State.Value()
	if !operation.v2 || state == stateFailed {
		return controlEffectDisposition(string(state)), ownerID, nil
	}
	disposition := p.verifyControlV2Owner(ctx, identity, operation, owner)
	if disposition == controlEffectApplied && operation.operation.Kind == InjectEffect && operation.operation.InjectApplication != nil {
		return p.finishControlWorldDelivery(ctx, identity, claim, ownerID, *operation.operation.InjectApplication)
	}
	return disposition, ownerID, nil
}

func controlEffectSubmissionRefusal(submission error) string {
	category, _ := fault.CategoryOf(submission)
	if (category == fault.Authorization || category == fault.InvalidInput || category == fault.EvidenceIntegrity || category == fault.Conflict) &&
		!errors.Is(submission, provider.ErrAdmissionStopped) && !errors.Is(submission, provider.ErrIndeterminateBlocked) {
		return stateFailed
	}
	return stateIndeterminate
}

func (p *runtimeOwner) verifyControlV2Owner(ctx context.Context, identity controlEffectIdentity, operation boundControlEffect, owner provider.OperationRecord) string {
	switch operation.operation.Kind {
	case InjectEffect:
		data := provider.OperationData(owner)
		if data.InjectOutcome != nil && data.InjectEvidence != nil {
			effect, _ := data.InjectOutcome.Effect.Value()
			switch effect {
			case "effect-applied":
				return controlEffectApplied
			case "effect-absent", "known-partial":
				return stateFailed
			}
		}
	case InterruptEffect:
		id, _ := owner.Receipt().OperationId.Value()
		status, err := p.ParticipantCancellationStatus(ctx, identity, id)
		if err == nil && status.CancellationEffect != nil {
			switch *status.CancellationEffect {
			case cancellationPrevented:
				return controlEffectApplied
			case "too-late":
				return stateFailed
			}
		}
	case HandoffEffect:
		state, _ := owner.Status().State.Value()
		return controlEffectDisposition(string(state))
	}
	return stateIndeterminate
}

const controlEffectRealizationContract = "participant-control-effect-realization"

func retainedEffectOutcomeRef(claim provider.OperationRecord) string {
	var result participantProjection
	if json.Unmarshal(provider.OperationData(claim).ParticipantResult, &result) != nil || result.Contract != controlEffectRealizationContract {
		return ""
	}
	var body struct {
		Receipt controlEffectCommitReceipt `json:"receipt"`
	}
	if json.Unmarshal(result.Payload, &body) != nil {
		return ""
	}
	return body.Receipt.Reference
}

func controlEffectDisposition(state string) string {
	switch state {
	case stateSucceeded:
		return controlEffectApplied
	case stateFailed:
		return stateFailed
	default:
		return stateIndeterminate
	}
}

func controlEffectOwnerClaim(effect boundControlEffect, claimID string) (string, string) {
	key := controlEffectOwnerPrefix + claimID
	if effect.operation.Kind != InjectEffect {
		return participantControlKind, key
	}
	if effect.v2 {
		if ref, _ := effect.operation.InjectRequest.RequestKey.Value(); ref != "" {
			return orchestrationDomain, ref
		}
	}
	return participantCrossingKind, key
}

//nolint:ireturn // The incumbent owner's retained record proves which operation ran.
func (p *runtimeOwner) loadControlEffectOwner(ctx context.Context, claim provider.OperationRecord, kind, key string) (provider.OperationRecord, error) {
	claimID, _ := claim.Receipt().OperationId.Value()
	scope := claim.AdmissionContext()
	scope.OperationKind = kind
	scope.ParentOperationID = &claimID
	record, err := storeCall(ctx, p, func(ctx context.Context) (provider.OperationRecord, error) {
		return p.store.FindByIdempotency(ctx, key, &scope)
	})
	if err != nil || record == nil {
		return record, err
	}
	actual := record.AdmissionContext()
	if actual.ParentOperationID == nil || *actual.ParentOperationID != claimID || actual.ActorID != scope.ActorID ||
		actual.OperationKind != kind || actual.TargetScope != scope.TargetScope || actual.RunScope != scope.RunScope || record.ClaimIdentity().IdempotencyKey != key {
		return nil, provider.ErrIdempotencyConflict
	}
	return record, nil
}

func (p *runtimeOwner) submitControlEffect(ctx context.Context, identity controlEffectIdentity, participant, key string, effect boundControlEffect) error {
	op := effect.operation
	if op.Kind == InjectEffect {
		if effect.v2 {
			return p.submitControlWorldInject(ctx, identity, op)
		}
		if op.InjectApplication != nil {
			if err := setField(&op.InjectApplication.RequestKey, key); err != nil {
				return err
			}
			_, err := p.DeliverParticipantInject(ctx, identity, *op.InjectApplication)
			return err
		}
		_, err := p.DeliverParticipantDirectedView(ctx, identity, participant, *op.View, op.CrossingEvidence, key)
		return err
	}
	receipt, err := p.RecordParticipantControl(ctx, identity, participant, op.Intent, op.CrossingEvidence, key)
	if err == nil && op.Kind == InterruptEffect {
		id, _ := receipt.OperationId.Value()
		_, err = p.DispatchParticipantCancellation(ctx, identity, id)
	}
	return err
}

func (p *runtimeOwner) submitControlWorldInject(ctx context.Context, identity controlEffectIdentity, op EffectOperation) error {
	receipt, err := p.SubmitInject(ctx, identity, *op.InjectRequest)
	if err != nil {
		return err
	}
	if accepted, _ := receipt.Accepted.Value(); !accepted {
		return provider.ErrConflict
	}
	return nil
}

func (p *runtimeOwner) controlEffectRealization(effect pendingControlEffect, disposition, reference string) (EffectRealization, error) {
	evidence, _ := effect.document["evidence"].([]any)
	if len(evidence) == 0 || !validReference(reference) {
		return EffectRealization{}, invalidCommand()
	}
	body := map[string]any{keyEffectID: effect.request.ID, keyDisposition: disposition}
	digest, err := commitmentOf(body)
	if err != nil {
		return EffectRealization{}, err
	}
	body[keyReceipt], body["evidence"] = map[string]any{keyKind: keyReceipt, keyReference: reference, keyRevision: controlReferenceRevision, keyDigest: digest}, []any{evidence[0]}
	value, err := admission.AdmitFragment(p.validator, admission.ControlRealizationBinding, body, snapshotLimits())
	return EffectRealization{EffectID: effect.request.ID, Disposition: disposition, ReceiptRef: reference, Binding: value}, err
}

func (p *runtimeOwner) retainControlEffectOutcome(ctx context.Context, participant string, evaluation controlEvaluation,
	claim provider.OperationRecord, outcome EffectRealization) error {
	p.directory.gate.Lock()
	defer p.directory.gate.Unlock()
	p.mutation.Lock()
	defer p.mutation.Unlock()
	claim, err := p.currentControlEffectClaim(ctx, claim)
	if err != nil {
		return err
	}
	state, _ := claim.Status().State.Value()
	if state == stateSucceeded || state == stateFailed {
		if controlEffectDisposition(string(state)) == outcome.Disposition {
			return nil
		}
		return provider.ErrConflict
	}
	if state != stateRunning {
		return provider.ErrConflict
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return err
	}
	nextState := stateFailed
	if outcome.Disposition == controlEffectApplied {
		nextState = stateSucceeded
	}
	next := settlement{state: nextState}
	if evaluation.Version == controlEvaluationV2Wire {
		return p.commitControlEffectV2(ctx, participant, evaluation, claim, outcome, next, baseline)
	}
	return p.commitControlEffectV1(ctx, participant, evaluation, claim, outcome, next, baseline)
}

//nolint:ireturn // Only an exact retained run-store record can settle a claim.
func (p *runtimeOwner) currentControlEffectClaim(ctx context.Context, claim provider.OperationRecord) (provider.OperationRecord, error) {
	scope, key := claim.AdmissionContext(), claim.ClaimIdentity().IdempotencyKey
	current, err := storeCall(ctx, p, func(ctx context.Context) (provider.OperationRecord, error) {
		return p.store.FindByIdempotency(ctx, key, &scope)
	})
	if err != nil {
		return nil, err
	}
	if err := provider.ValidateIdempotencyReplay(current, claim, ""); err != nil {
		return nil, err
	}
	oldID, _ := claim.Receipt().OperationId.Value()
	newID, _ := current.Receipt().OperationId.Value()
	if oldID != newID {
		return nil, provider.ErrConflict
	}
	return current, nil
}

func (p *runtimeOwner) commitControlEffectV2(ctx context.Context, participant string, evaluation controlEvaluation, claim provider.OperationRecord,
	outcome EffectRealization, settlement settlement, baseline provider.SnapshotState) error {
	settled, err := controlEffectSettlementInput(claim)
	if err != nil {
		return err
	}
	record, audit, err := p.terminalRecord(settled, settlement)
	if err != nil {
		return err
	}
	data := provider.OperationData(record)
	payload, err := json.Marshal(outcome.Binding.Document())
	if err != nil {
		return err
	}
	data.ParticipantResult, err = json.Marshal(participantProjection{Contract: controlEffectRealizationContract, Payload: payload})
	if err != nil {
		return err
	}
	record, err = provider.NewOperationRecord(data)
	if err != nil {
		return err
	}
	return p.publishEffectResult(ctx, participant, baseline, baseline.Snapshot, record, controlRealizationAudit(audit, evaluation))
}

//nolint:ireturn // Only a sealed effect claim can become a realization.
func controlEffectSettlementInput(claim provider.OperationRecord) (provider.OperationRecord, error) {
	data := provider.OperationData(claim)
	if boundCancellationClaim(data.ParticipantResult) {
		data.ParticipantResult = nil
		return provider.NewOperationRecord(data)
	}
	return claim, nil
}

func (p *runtimeOwner) commitControlEffectV1(ctx context.Context, participant string, evaluation controlEvaluation,
	claim provider.OperationRecord, outcome EffectRealization, settlement settlement, baseline provider.SnapshotState) error {
	value := outcome.Binding.Document()
	row, id, err := controlV1RealizationRow(evaluation, value)
	if err != nil {
		return err
	}
	if verifyErr := p.admitControlV1Realization(ctx, evaluation, claim, row, value); verifyErr != nil {
		return verifyErr
	}
	next := baseline.Snapshot
	if appendErr := appendLiveControlEvaluation(&next, participant, row); appendErr != nil {
		return appendErr
	}
	if _, snapshotErr := p.checkedSnapshot(next); snapshotErr != nil {
		return snapshotErr
	}
	record, audit, err := p.terminalRecord(claim, settlement)
	if err != nil {
		return err
	}
	evaluation.ID = id
	return p.publishEffectResult(ctx, participant, baseline, next, record, controlRealizationAudit(audit, evaluation))
}

func controlV1RealizationRow(evaluation controlEvaluation, value any) (map[string]json.RawMessage, string, error) {
	row := maps.Clone(evaluation.row)
	commitment, err := commitmentOf([]any{value})
	if err != nil {
		return nil, "", err
	}
	id := evaluation.ID + ":realization:" + commitment[:16]
	row[keyEvaluationID], err = json.Marshal(id)
	if err != nil {
		return nil, "", err
	}
	row["realizations"], err = json.Marshal([]any{value})
	return row, id, err
}

func (p *runtimeOwner) checkControlV1RealizationCapacity(baseline provider.SnapshotState, participant string,
	evaluation controlEvaluation, intent pendingControlEffect) error {
	if evaluation.Version != controlEvaluationV1Wire {
		return nil
	}
	// Legacy realizations name the operation claim. Its UUID and the longest
	// terminal disposition give the maximum size for the retained outcome.
	const claimID = "00000000-0000-4000-8000-000000000000"
	outcome, err := p.controlEffectRealization(intent, controlEffectApplied, claimID)
	if err != nil {
		return err
	}
	row, _, err := controlV1RealizationRow(evaluation, outcome.Binding.Document())
	if err != nil {
		return err
	}
	next := baseline.Snapshot
	if appendErr := appendLiveControlEvaluation(&next, participant, row); appendErr != nil {
		return appendErr
	}
	_, err = p.checkedSnapshot(next)
	return err
}

func controlRealizationAudit(audit provider.AuditEvent, evaluation controlEvaluation) provider.AuditEvent {
	audit.Action, audit.Reason, audit.Details = auditControlRealization, controlEffectRecorded, nil
	if evaluation.request != nil {
		request, _ := evaluation.request.Document().(map[string]any)
		selection := controlText(controlChild(request, "selection"), "selection_id")
		audit.Details = mergeControlAuditDetails(nil, liveControlEvaluation{
			id: evaluation.ID, selection: selection, disposition: evaluation.Composition.Disposition,
		})
	}
	return audit
}

func (p *runtimeOwner) publishEffectResult(ctx context.Context, participant string, baseline provider.SnapshotState, next binding.RuntimeSnapshotV1,
	record provider.OperationRecord, audit provider.AuditEvent) error {
	before, err := participantHistoryHeads(baseline.Snapshot, participant)
	if err != nil {
		return err
	}
	data := provider.OperationData(record)
	data.ResultHistoryHeads, err = participantHistoryHeads(next, participant)
	if err != nil {
		return err
	}
	maps.DeleteFunc(data.ResultHistoryHeads, func(history string, head *string) bool {
		previous := before[history]
		return head == nil || previous != nil && *previous == *head
	})
	record, err = provider.NewOperationRecord(data)
	if err != nil {
		return err
	}
	return p.publishParticipantWrite(ctx, provider.Transition{ParticipantAddress: participant, ExpectedRevision: baseline.Revision,
		ExpectedHistoryHeads: before, ExpectedHead: before[controlEvaluationHistory+":"+participant], Snapshot: next, Record: record, Audit: audit})
}
