package control

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	toolActionContract  = "participant-invocation-tool-action/v1"
	toolActionKeyPrefix = "invocation-tool-action:"
	toolRevisionRetries = 3
)

// Reasons why the enclosing authority refuses new tool effects.
const (
	toolAdmissionStopped    = "effect-admission-stopped"
	toolParentNotLive       = "parent-not-live"
	toolAdmissionUnresolved = "unresolved-indeterminate"
	toolAuthorityFailed     = "authority-check-failed"
)

// toolSettlementState returns the terminal record state of one tool settlement.
func toolSettlementState(outcome string) string {
	switch outcome {
	case toolCompleted:
		return stateSucceeded
	case toolWithheld:
		return stateCancelled
	case toolIndeterminate:
		return stateIndeterminate
	default:
		return ""
	}
}

// toolLedger writes the child records of one outer invocation claim. It uses
// only store calls, so a port can call it while the owner waits for the
// outer native call.
type toolLedger struct {
	owner  *runtimeOwner
	parent provider.OperationRecord
}

func (l *toolLedger) parentID() string {
	if l.parent == nil {
		return ""
	}
	id, _ := l.parent.Receipt().OperationId.Value()
	return id
}

// refusal returns why new tool effects are refused now, or "". It reads the
// store, not a cached cut.
func (l *toolLedger) refusal(ctx context.Context) string {
	p := l.owner
	if p.lifecycleReady() != nil {
		return toolAdmissionStopped
	}
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return toolAuthorityFailed
	}
	parent := retainedOperationAt(records, l.parentID())
	state := ""
	if parent != nil {
		value, _ := parent.Status().State.Value()
		state = string(value)
	}
	stopped, err := storeCall(ctx, p, p.store.EffectAdmissionStopped)
	switch {
	case err != nil:
		return toolAuthorityFailed
	case state != stateAccepted && state != stateRunning:
		return toolParentNotLive
	case stopped:
		return toolAdmissionStopped
	}
	for id := range records {
		record := retainedOperationAt(records, id)
		if record == nil {
			return toolAuthorityFailed
		}
		if value, _ := record.Status().State.Value(); value == stateIndeterminate && !retainedResolution(record, records) {
			return toolAdmissionUnresolved
		}
	}
	return ""
}

// toolClaimPayload returns the claim-time binding fields of one request.
func toolClaimPayload(request runtimecontract.ToolActionRequest) map[string]any {
	return map[string]any{
		"kind": toolActionContract, keyToolCallID: request.ToolCallID, "invocation_action_instance_id": request.InvocationActionInstanceID,
		keyParticipantAddress: request.ParticipantAddress, keyEpisodeID: request.EpisodeID, keyParticipantImplementationRef: request.ParticipantImplementationRef,
		keyToolAffordanceAddress: request.ToolAffordanceAddress, keyActionContractAddress: request.ActionContractAddress,
		keyObservationBoundaryAddress: request.ObservationBoundaryAddress, keyTargetAddresses: slices.Clone(request.TargetAddresses),
		keyExecutionScopeRef: request.ExecutionScopeRef, keyExecutionGeneration: request.ExecutionGeneration,
	}
}

// admit claims the accepted child record before the port returns its decision.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (l *toolLedger) admit(ctx context.Context, id string, request runtimecontract.ToolActionRequest, admittedAt string, extra map[string]any) (provider.OperationRecord, error) {
	candidate, err := l.admissionRecord(id, request, admittedAt, extra)
	if err != nil {
		return nil, err
	}
	return l.claim(ctx, candidate)
}

// claim claims one accepted child record.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (l *toolLedger) claim(ctx context.Context, candidate provider.OperationRecord) (provider.OperationRecord, error) {
	p := l.owner
	return storeCall(ctx, p, func(ctx context.Context) (provider.OperationRecord, error) {
		return p.store.ClaimRecord(ctx, candidate, provider.ClaimOptions{})
	})
}

// admissionRecord builds the immutable accepted child claim.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (l *toolLedger) admissionRecord(id string, request runtimecontract.ToolActionRequest, admittedAt string, extra map[string]any) (provider.OperationRecord, error) {
	if l.parent == nil {
		return nil, provider.ErrConflict
	}
	payload := toolClaimPayload(request)
	commitment, err := commitmentOf(payload)
	if err != nil {
		return nil, err
	}
	maps.Copy(payload, extra)
	scope := l.parent.AdmissionContext()
	scope.OperationKind, scope.RequestCommitment, scope.ParentOperationID = participantActionKind, commitment, new(l.parentID())
	claim := operationClaim{scope: scope, domain: participantDomain, key: toolActionKeyPrefix + id, fingerprint: commitment}
	candidate, err := makeClaim(claim, id, admittedAt, stateAccepted)
	if err != nil {
		return nil, err
	}
	data := provider.OperationData(candidate)
	if data.ParticipantResult, err = json.Marshal(map[string]any{keyContractID: toolActionContract, keyPayload: payload}); err != nil {
		return nil, err
	}
	return provider.NewOperationRecord(data)
}

// dispatch retains the consumed one-use grant before the port returns it.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (l *toolLedger) dispatch(ctx context.Context, record provider.OperationRecord) (provider.OperationRecord, error) {
	p := l.owner
	running, event, err := l.runningRecord(record, nil)
	if err != nil {
		return nil, err
	}
	_, err = storeCall(ctx, p, func(ctx context.Context) (provider.SnapshotState, error) {
		return p.store.CommitInvocationTransition(ctx, record, running, event)
	})
	return running, err
}

// runningRecord returns the dispatched child record and its audit. Extra
// members replace the retained payload members of the same name.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (l *toolLedger) runningRecord(record provider.OperationRecord, extra map[string]any) (provider.OperationRecord, provider.AuditEvent, error) {
	p := l.owner
	data := provider.OperationData(record)
	updated := referenceTimestamp(clock.Read(p.clock))
	if err := setField(&data.Status.State, stateRunning); err != nil {
		return nil, provider.AuditEvent{}, err
	}
	if err := setField(&data.Status.UpdatedAt, updated); err != nil {
		return nil, provider.AuditEvent{}, err
	}
	if len(extra) > 0 {
		payload, err := toolPayload(data.ParticipantResult)
		if err != nil {
			return nil, provider.AuditEvent{}, err
		}
		maps.Copy(payload, extra)
		if data.ParticipantResult, err = json.Marshal(map[string]any{keyContractID: toolActionContract, keyPayload: payload}); err != nil {
			return nil, provider.AuditEvent{}, err
		}
	}
	running, err := provider.NewOperationRecord(data)
	if err != nil {
		return nil, provider.AuditEvent{}, err
	}
	scope := running.AdmissionContext()
	id, _ := running.Receipt().OperationId.Value()
	event := provider.AuditEvent{Timestamp: updated, Action: participantActionKind + "_dispatch", Identity: scope.ActorID, Target: scope.TargetScope, OperationID: id, Reason: "tool-action-dispatched", Allowed: true}
	return running, event, nil
}

// toolPayload decodes the retained payload of a child record.
func toolPayload(result json.RawMessage) (map[string]any, error) {
	var envelope struct {
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(result, &envelope); err != nil || envelope.Payload == nil {
		return nil, invalidCommand()
	}
	return envelope.Payload, nil
}

// settle commits the terminal child record and its audit. The snapshot does
// not change. A changed revision is read again a bounded number of times.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (l *toolLedger) settle(ctx context.Context, record provider.OperationRecord, outcome string, result admission.Fragment) (provider.OperationRecord, error) {
	terminal, event, err := l.settlementRecord(record, outcome, result)
	if err != nil {
		return nil, err
	}
	return terminal, l.owner.commitOperationOnly(ctx, terminal, event)
}

// settlementRecord returns the terminal child record and its audit.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (l *toolLedger) settlementRecord(record provider.OperationRecord, outcome string, result admission.Fragment) (provider.OperationRecord, provider.AuditEvent, error) {
	terminal, event, err := l.owner.terminalRecord(record, settlement{state: toolSettlementState(outcome)})
	if err != nil {
		return nil, provider.AuditEvent{}, err
	}
	data := provider.OperationData(terminal)
	payload, err := toolPayload(data.ParticipantResult)
	if err != nil {
		return nil, provider.AuditEvent{}, err
	}
	payload["settlement"], payload[keyActionResult] = outcome, result.Document()
	if data.ParticipantResult, err = json.Marshal(map[string]any{keyContractID: toolActionContract, keyPayload: payload}); err != nil {
		return nil, provider.AuditEvent{}, err
	}
	terminal, err = provider.NewOperationRecord(data)
	return terminal, event, err
}
