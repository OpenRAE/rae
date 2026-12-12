package control

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	controlEvaluationHistory = "participant_control_evaluation_history"
	dispatchControlEffects   = "dispatch_participant_control_effects"
	controlDrainAuthorized   = "authorized"
)

type controlEvaluation struct {
	origin            provider.OperationRecord
	request           admission.Fragment
	resolver          ControlResolver
	row               map[string]json.RawMessage
	continuationProof *controlContinuationEvidence
	priorEffects      *controlContinuationEvidence

	Version string          `json:"schema_version"`
	ID      string          `json:"evaluation_id"`
	Request json.RawMessage `json:"request"`
	Results []struct {
		Payload json.RawMessage `json:"payload"`
	} `json:"results"`
	Realizations []json.RawMessage `json:"realizations"`
	Composition  struct {
		Blockers    []string `json:"blockers"`
		Disposition string   `json:"disposition"`
	} `json:"composition"`
	Commit struct {
		Status       string                     `json:"status"`
		Receipt      controlEffectCommitReceipt `json:"receipt"`
		Dispatchable []string                   `json:"dispatchable_effect_ids"`
	} `json:"commit"`
	Effects struct {
		Requests []json.RawMessage `json:"effects"`
		Outcomes []json.RawMessage `json:"effect_outcomes"`
		Runnable []string          `json:"runnable_effect_ids"`
	} `json:"effect_plan"`
	Continuation *struct {
		SourceID string `json:"source_evaluation_id"`
	} `json:"continuation"`
}

type controlEffectCommitReceipt struct {
	Kind      string `json:"kind"`
	Reference string `json:"ref"`
	Revision  string `json:"revision"`
	Digest    string `json:"digest"`
}

type controlEffectRequest struct {
	ID           string          `json:"effect_id"`
	Kind         string          `json:"kind"`
	Phase        string          `json:"phase"`
	Key          json.RawMessage `json:"key"`
	Target       json.RawMessage `json:"target"`
	Predecessors []string        `json:"predecessor_effect_ids"`
}

func (p *runtimeOwner) DispatchParticipantControlEffects(ctx context.Context, identity Identity, participant string) ([]EffectRealization, error) {
	return valueFree(p.dispatchParticipantControlEffects(ctx, identity, participant))
}

func (p *runtimeOwner) dispatchParticipantControlEffects(ctx context.Context, identity Identity, participant string) ([]EffectRealization, error) {
	if err := p.authorizeControlDrain(ctx, identity, participant); err != nil {
		return nil, err
	}
	if p.participantControl == nil {
		return nil, fault.New(fault.Conflict, "runtime-participant-control-installation-required", nil)
	}
	// Serialize readback, owner dispatch, and settlement across drain requests.
	// Independently admitted controls and the stop gate use their own locks.
	if !tryLockUntilCanceled(ctx, p.controlDrains.TryLock) {
		return nil, ctx.Err()
	}
	defer p.controlDrains.Unlock()
	if outcomes, err := p.replaySettledControlDrain(ctx, participant); outcomes != nil || err != nil {
		return outcomes, err
	}
	return p.drainParticipantControlEffects(ctx, participant)
}

func (p *runtimeOwner) authorizeControlDrain(ctx context.Context, identity Identity, participant string) error {
	if err := p.authorize(ctx, identity, dispatchControlEffects); err != nil {
		return p.auditRejectedControlDrain(ctx, identity, participant, err)
	}
	scopes := identityScopes(identity)
	reason := controlDrainAuthorized
	switch {
	case !slices.Contains(scopes, operatorScope) && !slices.Contains(scopes, backendScope):
		reason = "caller-forbidden"
	case !address.Valid(participant) || !hasParticipantScope(scopes, participant) && !hasParticipantAudience(identity, participant):
		reason = "participant-forbidden"
	}
	if err := p.auditControlDrain(ctx, identity.ActorRef(), participant, reason); err != nil {
		return err
	}
	if reason != controlDrainAuthorized {
		return fault.New(fault.Authorization, "runtime-participant-effects-forbidden", nil)
	}
	return nil
}

func (p *runtimeOwner) auditRejectedControlDrain(ctx context.Context, identity Identity, participant string, denial error) error {
	failure, ok := errors.AsType[*fault.Error](denial)
	if !ok || failure.Code() != "runtime-identity-invalid" && failure.Code() != "runtime-action-forbidden" {
		return denial
	}
	actor, reason := "anonymous", "unauthenticated"
	if componentPresent(identity) && validReference(identity.ActorRef()) {
		actor, reason = identity.ActorRef(), "caller-forbidden"
		if identity.TargetRef() != p.targetRef() {
			reason = "target-forbidden"
		}
	}
	if err := p.auditControlDrain(ctx, actor, participant, reason); err != nil {
		return fault.New(fault.Authorization, failure.Code(), err)
	}
	return denial
}

func (p *runtimeOwner) drainParticipantControlEffects(ctx context.Context, participant string) ([]EffectRealization, error) {
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	histories, _ := baseline.Snapshot.ParticipantControlEvaluationHistory.Value()
	if len(histories[participant]) > 4096 {
		return nil, provider.ErrConflict
	}
	records, err := p.loadControlOperationRecords(ctx)
	if err != nil {
		return nil, err
	}
	outcomes, err := p.retainedControlEffects(ctx, participant, histories[participant], records)
	if err == nil {
		p.retainSettledControlDrain(ctx, participant, outcomes)
	}
	return outcomes, err
}

func (p *runtimeOwner) auditControlDrain(ctx context.Context, actor, participant, reason string) error {
	event := provider.AuditEvent{Timestamp: referenceTimestamp(clock.Read(p.clock)), Action: dispatchControlEffects,
		Identity: actor, Target: p.targetRef(), Allowed: reason == controlDrainAuthorized, Reason: reason}
	if address.Valid(participant) {
		event.Details = map[string]any{keyParticipantAddress: participant}
	}
	_, err := storeCall(ctx, p, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, p.store.AppendAudit(ctx, event)
	})
	return err
}

func (p *runtimeOwner) retainedControlEffects(ctx context.Context, participant string, history []map[string]json.RawMessage,
	records map[string]provider.OperationRecord) ([]EffectRealization, error) {
	evaluations, err := p.readControlDrainHistory(ctx, participant, history, records)
	if err != nil {
		return nil, err
	}
	verified, ordered, err := p.controlHistoryOutcomes(evaluations)
	if err != nil {
		return nil, err
	}
	positions, err := controlDrainPositions(evaluations, verified)
	if err != nil {
		return nil, err
	}
	if err := p.dispatchRetainedControls(ctx, participant, evaluations, verified, &ordered); err != nil {
		return nil, err
	}
	if err := p.continueRetainedControlEffects(ctx, participant, evaluations, verified, &ordered); err != nil {
		return nil, err
	}
	return orderedControlDrainOutcomes(positions, verified, ordered), nil
}

func (p *runtimeOwner) controlHistoryOutcomes(evaluations []controlEvaluation) (map[string]EffectRealization, []string, error) {
	verified := make(map[string]EffectRealization)
	var ordered []string
	for _, evaluation := range evaluations {
		if err := p.collectControlOutcomes(evaluation, verified, &ordered); err != nil {
			return nil, nil, err
		}
	}
	return verified, ordered, nil
}

func orderedControlDrainOutcomes(positions map[string]controlDrainPosition, verified map[string]EffectRealization, ordered []string) []EffectRealization {
	slices.SortStableFunc(ordered, func(left, right string) int {
		leftPosition, hasLeft := positions[left]
		rightPosition, hasRight := positions[right]
		switch {
		case leftPosition.cancellation != rightPosition.cancellation:
			if leftPosition.cancellation {
				return -1
			}
			return 1
		case hasLeft && hasRight:
			return cmp.Compare(leftPosition.position, rightPosition.position)
		case hasLeft:
			return -1
		case hasRight:
			return 1
		default:
			return 0
		}
	})
	outcomes := make([]EffectRealization, 0, len(ordered))
	for _, key := range ordered {
		outcomes = append(outcomes, verified[key])
	}
	return outcomes
}

func (p *runtimeOwner) readVerifiedControlHistory(ctx context.Context, participant string, history []map[string]json.RawMessage,
	records map[string]provider.OperationRecord) ([]controlEvaluation, map[string]controlEvaluation, error) {
	origins, known := evaluationOrigins(records, participant), make(map[string]controlEvaluation, len(history))
	evaluations := make([]controlEvaluation, 0, len(history))
	for _, row := range history {
		evaluation, err := p.admitRetainedControlEvaluation(ctx, participant, row, records, origins, known)
		if err != nil {
			return nil, nil, err
		}
		evaluations = append(evaluations, evaluation)
		known[evaluation.ID] = evaluation
	}
	return evaluations, known, nil
}

func (p *runtimeOwner) readControlDrainHistory(ctx context.Context, participant string, history []map[string]json.RawMessage,
	records map[string]provider.OperationRecord) ([]controlEvaluation, error) {
	evaluations, _, err := p.readVerifiedControlHistory(ctx, participant, history, records)
	// Historical evaluations still contribute to causal budgets. Without a
	// resolver for their version, they cannot schedule or resume effects.
	return slices.DeleteFunc(evaluations, func(evaluation controlEvaluation) bool {
		return !componentPresent(evaluation.resolver)
	}), err
}

func (p *runtimeOwner) verifyLiveControlHistory(ctx context.Context, snapshot binding.RuntimeSnapshotV1) error {
	histories, _ := snapshot.ParticipantControlEvaluationHistory.Value()
	if len(histories) == 0 {
		return nil
	}
	records, err := p.loadControlOperationRecords(ctx)
	if err != nil {
		return err
	}
	return p.verifyControlHistories(ctx, snapshot, records)
}

func (p *runtimeOwner) verifyControlHistories(ctx context.Context, snapshot binding.RuntimeSnapshotV1, records map[string]provider.OperationRecord) error {
	histories, _ := snapshot.ParticipantControlEvaluationHistory.Value()
	for participant, history := range histories {
		if len(history) == 0 {
			continue
		}
		if p.participantControl == nil || len(history) > 4096 {
			return provider.ErrConflict
		}
		if _, _, err := p.readVerifiedControlHistory(ctx, participant, history, records); err != nil {
			return err
		}
	}
	return nil
}
func hasParticipantAudience(identity Identity, participant string) bool {
	scoped, ok := identity.(interface {
		ParticipantAudienceSubjects() []ParticipantAudienceBinding
	})
	if !ok {
		return false
	}
	bindings := scoped.ParticipantAudienceSubjects()
	return len(bindings) <= 256 && slices.ContainsFunc(bindings, func(subject ParticipantAudienceBinding) bool {
		return subject.ParticipantAddress == participant && validReference(subject.AudienceScopeRef)
	})
}

func evaluationOrigins(records map[string]provider.OperationRecord, participant string) map[string]provider.OperationRecord {
	key := controlEvaluationHistory + ":" + participant
	origins := make(map[string]provider.OperationRecord)
	for id := range records {
		record := retainedOperationAt(records, id)
		if record == nil {
			continue
		}
		current := record.ResultHistoryHeads()[key]
		previous := record.DecisionHistoryHeads()[key]
		if current == nil || previous != nil && *previous == *current {
			continue
		}
		if _, found := origins[*current]; found {
			origins[*current] = nil
			continue
		}
		origins[*current] = record
	}
	return origins
}

func (p *runtimeOwner) admitRetainedControlEvaluation(ctx context.Context, participant string, row map[string]json.RawMessage,
	records, origins map[string]provider.OperationRecord, retained ...map[string]controlEvaluation) (controlEvaluation, error) {
	var evaluation controlEvaluation
	raw, err := json.Marshal(row)
	if err != nil || len(raw) > maxControlEvaluationBytes || json.Unmarshal(raw, &evaluation) != nil || !validReference(evaluation.ID) {
		return evaluation, invalidCommand()
	}
	contract, err := p.bindRetainedControlOrigin(&evaluation, records, origins[evaluation.ID], len(retained) != 0)
	if err != nil {
		return evaluation, err
	}
	document, err := transportObject(evaluation.Request)
	if err != nil {
		return evaluation, err
	}
	contextFields, _ := document[keyContext].(map[string]any)
	if contextFields[keyParticipantAddress] != participant {
		return evaluation, provider.ErrConflict
	}
	request, err := admission.AdmitFragment(p.validator, admission.ParticipantControlRequest, document, snapshotLimits())
	if err != nil {
		return evaluation, err
	}
	evaluation.request, evaluation.row = request, row
	if proofErr := p.bindRetainedControlProof(ctx, participant, &evaluation, retained, records); proofErr != nil {
		return evaluation, proofErr
	}
	return evaluation, p.validateStoredControlEvaluation(ctx, evaluation, contract, raw)
}

func (p *runtimeOwner) bindRetainedControlProof(ctx context.Context, participant string, evaluation *controlEvaluation,
	retained []map[string]controlEvaluation, records map[string]provider.OperationRecord) error {
	if evaluation.Continuation == nil && len(evaluation.Effects.Outcomes) == 0 {
		return nil
	}
	if len(retained) != 1 {
		return provider.ErrConflict
	}
	if evaluation.Continuation == nil {
		proof, err := readPriorControlEffectProof(*evaluation, retained[0], records)
		evaluation.priorEffects = proof
		return err
	}
	proof, err := p.readControlContinuationProof(ctx, participant, *evaluation, retained[0], records)
	evaluation.continuationProof = &proof
	return err
}

func (p *runtimeOwner) bindRetainedControlOrigin(evaluation *controlEvaluation, records map[string]provider.OperationRecord,
	origin provider.OperationRecord, verifyHistory bool) (string, error) {
	contract := controlEvaluationV1
	resolver := p.participantControl.input.Resolver
	switch evaluation.Version {
	case controlEvaluationV1Wire:
	case controlEvaluationV2Wire:
		contract, resolver = controlEvaluationV2, p.participantControl.input.ResolverV2
		if evaluation.Commit.Status == controlCommitted {
			committed := retainedControlOrigin(records, evaluation.Commit.Receipt)
			if verifyHistory && !provider.RecordsEqual(origin, committed) {
				return "", provider.ErrConflict
			}
			origin = committed
		}
	default:
		return "", invalidCommand()
	}
	if origin == nil {
		return "", provider.ErrConflict
	}
	owner := origin.AdmissionContext()
	if owner.TargetScope != p.targetRef() || owner.RunScope != p.scope {
		return "", provider.ErrConflict
	}
	evaluation.origin, evaluation.resolver = origin, resolver
	return contract, nil
}

func (p *runtimeOwner) validateStoredControlEvaluation(ctx context.Context, evaluation controlEvaluation, contract string, raw []byte) error {
	resolver := evaluation.resolver
	if !componentPresent(resolver) {
		// An installation may verify historical evidence in either wire form
		// through ValidationContext. Keep this resolver out of the effect path.
		if contract == controlEvaluationV2 {
			resolver = p.participantControl.input.Resolver
		} else {
			resolver = p.participantControl.input.ResolverV2
		}
	}
	if !componentPresent(resolver) {
		return provider.ErrConflict
	}
	_, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (struct{}, error) {
		witness, witnessErr := resolver.ValidationContext(ctx, evaluation.request)
		if witnessErr != nil || !componentPresent(witness) {
			return struct{}{}, provider.ErrConflict
		}
		witness, witnessErr = retainedControlWitness(witness, evaluation, contract)
		if witnessErr != nil {
			return struct{}{}, witnessErr
		}
		_, witnessErr = p.validator.Validate(contract, raw, snapshotLimits(), witness)
		return struct{}{}, witnessErr
	})
	return err
}

//nolint:ireturn // Reuses the installed owner's evidence, bound to runtime receipts.
func retainedControlWitness(witness admission.ControlResolutionContext, evaluation controlEvaluation, contract string) (admission.ControlResolutionContext, error) {
	if contract == controlEvaluationV2 && evaluation.Commit.Status == controlCommitted {
		receipt, err := json.Marshal(evaluation.Commit.Receipt)
		if err != nil {
			return nil, err
		}
		v2 := liveControlV2Witness{witness, receipt, evaluation.priorEffects}
		if evaluation.continuationProof != nil {
			return controlContinuationWitness{v2, *evaluation.continuationProof}, nil
		}
		return v2, nil
	}
	if contract == controlEvaluationV1 && len(evaluation.Realizations) == 1 &&
		strings.HasPrefix(evaluation.origin.ClaimIdentity().IdempotencyKey, controlEffectPrefix) {
		return controlV1RealizationAuthority(witness, evaluation.origin, evaluation.Realizations[0])
	}
	return witness, nil
}

func controlEvaluationRequests(evaluation controlEvaluation) []json.RawMessage {
	if evaluation.Version == controlEvaluationV2Wire {
		if evaluation.Commit.Status != controlCommitted {
			return nil
		}
		return slices.DeleteFunc(slices.Clone(evaluation.Effects.Requests), func(effect json.RawMessage) bool {
			var request controlEffectRequest
			return json.Unmarshal(effect, &request) != nil || !slices.Contains(evaluation.Commit.Dispatchable, request.ID)
		})
	}
	if len(evaluation.Realizations) != 0 {
		return nil
	}
	phase := "subsequent"
	if len(evaluation.Composition.Blockers) != 0 {
		for _, blocker := range evaluation.Composition.Blockers {
			if !strings.HasPrefix(blocker, "predecessor:") {
				return nil
			}
		}
		phase = controlRequiredPredecessor
	}
	return distinctLegacyControlRequests(evaluation, phase)
}

func distinctLegacyControlRequests(evaluation controlEvaluation, phase string) []json.RawMessage {
	var requests []json.RawMessage
	seen := map[string]struct{}{}
	for _, row := range evaluation.Results {
		var request controlEffectRequest
		if json.Unmarshal(row.Payload, &request) != nil || request.Kind != controlEffectKind || request.Phase != phase {
			continue
		}
		commitment, err := commitmentOf(row.Payload)
		if _, prior := seen[commitment]; prior {
			continue
		}
		if err == nil {
			seen[commitment] = struct{}{}
		}
		requests = append(requests, row.Payload)
	}
	return requests
}

//nolint:ireturn // Only an exact retained provider record carries the receipt's authority.
func retainedControlOrigin(records map[string]provider.OperationRecord, receipt controlEffectCommitReceipt) provider.OperationRecord {
	if receipt.Kind != keyReceipt || receipt.Revision != controlReferenceRevision {
		return nil
	}
	record := retainedOperationAt(records, receipt.Reference)
	if record == nil {
		return nil
	}
	commitment, err := commitmentOf(map[string]any{
		keyOperationID: receipt.Reference,
		keyContext:     operationWireContext(record.AdmissionContext()),
	})
	if err != nil || commitment != receipt.Digest {
		return nil
	}
	return record
}

func (p *runtimeOwner) collectControlOutcomes(evaluation controlEvaluation, completed map[string]EffectRealization, order *[]string) error {
	requests, err := retainedEffectRequests(evaluation)
	if err != nil {
		return err
	}
	for _, raw := range append(slices.Clone(evaluation.Realizations), evaluation.Effects.Outcomes...) {
		document, err := transportObject(raw)
		if err != nil {
			return err
		}
		id, _ := document["effect_id"].(string)
		disposition, _ := document[keyDisposition].(string)
		if disposition != "applied" && disposition != stateFailed {
			continue
		}
		request, present := requests[id]
		if !present {
			return provider.ErrConflict
		}
		key, err := commitmentOf(request.Key)
		if err != nil {
			return err
		}
		if err := p.recordControlOutcome(completed, order, document, key, id, disposition); err != nil {
			return err
		}
	}
	return nil
}

func (p *runtimeOwner) recordControlOutcome(completed map[string]EffectRealization, order *[]string, document map[string]any, key, id, disposition string) error {
	receipt, _ := document[keyReceipt].(map[string]any)
	ref, _ := receipt[keyReference].(string)
	binding, err := admission.AdmitFragment(p.validator, admission.ControlRealizationBinding, document, snapshotLimits())
	if err != nil {
		return err
	}
	if previous, found := completed[key]; found {
		if previous.Disposition != disposition || previous.ReceiptRef != ref {
			return provider.ErrConflict
		}
		return nil
	}
	completed[key] = EffectRealization{EffectID: id, Disposition: disposition, ReceiptRef: ref, Binding: binding}
	*order = append(*order, key)
	return nil
}

func retainedEffectRequests(evaluation controlEvaluation) (map[string]controlEffectRequest, error) {
	requests := make(map[string]controlEffectRequest)
	for _, result := range evaluation.Results {
		var request controlEffectRequest
		if json.Unmarshal(result.Payload, &request) == nil && request.Kind == controlEffectKind {
			requests[request.ID] = request
		}
	}
	for _, effect := range evaluation.Effects.Requests {
		var request controlEffectRequest
		if json.Unmarshal(effect, &request) != nil {
			return nil, invalidCommand()
		}
		requests[request.ID] = request
	}
	return requests, nil
}
