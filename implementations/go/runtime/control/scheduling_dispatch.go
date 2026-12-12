package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type schedulingDispatchCut struct {
	baseline provider.SnapshotState
	record   provider.OperationRecord
}

// durableSchedulingLedger retains each native boundary of one scheduler pass
// as a child operation of the pass claim.
type durableSchedulingLedger struct {
	owner    *runtimeOwner
	identity Identity
	parent   string
	pass     provider.OperationRecord
	active   []schedulingDispatchCut
	// committed is the last state that this pass retained. Changes that the
	// pass made after it are retained with the next cut.
	committed binding.RuntimeSnapshotV1
}

// submitSchedulingDue keeps the pass claim while committing each native grant
// and each completed sibling through the existing atomic store owner.
func (p *runtimeOwner) submitSchedulingDue(ctx context.Context, identity Identity, request SchedulingRequest, baseline provider.SnapshotState, intent requestCommitment) (binding.OperationReceiptV1, error) {
	record, baseline, replay, err := p.claimSchedulingPass(ctx, identity, request, baseline, intent)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if replay {
		return record.Receipt(), nil
	}
	defer func() { p.mutation.Lock(); p.inFlight = false; p.mutation.Unlock() }()
	ledger := newDurableSchedulingLedger(p, identity, record, baseline)
	result, runErr := p.runSchedulingDue(ctx, baseline.Snapshot, ledger)
	return p.finishSchedulingPass(ctx, record, result, runErr)
}

// claimSchedulingPass retains the parent claim of one scheduler pass.
//
//nolint:ireturn // The operation record type is sealed.
func (p *runtimeOwner) claimSchedulingPass(ctx context.Context, identity Identity, request SchedulingRequest, baseline provider.SnapshotState, intent requestCommitment) (provider.OperationRecord, provider.SnapshotState, bool, error) {
	claim, err := p.bindClaim(identity, compositionPhaseKind, request.IdempotencyKey, intent)
	if err != nil {
		return nil, provider.SnapshotState{}, false, err
	}
	claim.domain = participantDomain
	candidate, err := p.newClaim(claim, stateRunning)
	if err == nil {
		data := provider.OperationData(candidate)
		data.ParticipantResult, err = json.Marshal(map[string]any{keyContractID: schedulingPassV1, keyPayload: map[string]any{keyRequestCommitment: claim.scope.RequestCommitment, keyParentOperationID: nil}})
		if err == nil {
			candidate, err = provider.NewOperationRecord(data)
		}
	}
	if err != nil {
		return nil, provider.SnapshotState{}, false, err
	}
	effect := effectRequest{kind: compositionPhaseKind, revision: &baseline.Revision, key: request.IdempotencyKey, commitment: intent}
	return p.claimEffect(ctx, candidate, &effect)
}

func newDurableSchedulingLedger(p *runtimeOwner, identity Identity, record provider.OperationRecord, baseline provider.SnapshotState) *durableSchedulingLedger {
	parent, _ := record.Receipt().OperationId.Value()
	return &durableSchedulingLedger{owner: p, identity: identity, parent: parent, pass: record, committed: baseline.Snapshot}
}

// finishSchedulingPass settles the parent claim and retains the changes
// that the pass made without a native dispatch.
func (p *runtimeOwner) finishSchedulingPass(ctx context.Context, record provider.OperationRecord, result runtimecontract.ApplyResult, runErr error) (binding.OperationReceiptV1, error) {
	if p.poisoned.Load() {
		return binding.OperationReceiptV1{}, executionEvidenceMismatch()
	}
	// A cancelled pass retains the state that it settled first.
	var cancelled *settledCancellationError
	if errors.As(runErr, &cancelled) {
		result = cancelled.result
	}
	latest, err := p.loadSnapshot(context.WithoutCancel(ctx))
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	// The installed episode policy must admit the episode history of the pass.
	// A refused action result fails the pass at the committed state.
	if isEpisodeResultRefusal(runErr) {
		result, runErr = unverifiedEpisodeResult(latest.Snapshot, schedulingDueAddress), nil
	} else if runErr == nil {
		result = p.verifiedEpisodeResult(latest.Snapshot, result, schedulingDueAddress)
	}
	outcome := settlement{state: stateSucceeded}
	switch {
	case runErr != nil:
		outcome.state = stateIndeterminate
	case !result.Success:
		outcome.state = stateFailed
	}
	if runErr == nil || cancelled != nil {
		outcome.changedAddresses = slices.Clone(result.ChangedAddresses)
		outcome.diagnostics, err = admitBackendFindings(nil, result.Diagnostics)
		if err != nil {
			return binding.OperationReceiptV1{}, err
		}
		// A pass without native dispatch may still retain state, such as a rejected attempt.
		if !sameWire(latest.Snapshot, result.Snapshot) {
			outcome.applied = &result
		}
	}
	p.mutation.Lock()
	_, err = p.commit(context.WithoutCancel(ctx), latest, record, outcome)
	p.mutation.Unlock()
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return record.Receipt(), runErr
}

// passClaim returns the running pass claim that parents hosted tool actions.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (l *durableSchedulingLedger) passClaim() provider.OperationRecord { return l.pass }

func (l *durableSchedulingLedger) dispatches() []provider.OperationRecord {
	records := make([]provider.OperationRecord, len(l.active))
	for i, cut := range l.active {
		records[i] = cut.record
	}
	return records
}

func (l *durableSchedulingLedger) authoritative(ctx context.Context) (binding.RuntimeSnapshotV1, error) {
	state, err := l.owner.loadSnapshot(context.WithoutCancel(ctx))
	return state.Snapshot, err
}

// release commits a release pass that can start a native episode as its own
// child operation. A pass that can only hold participants needs no claim.
func (l *durableSchedulingLedger) release(ctx context.Context, policy scheduledPolicy, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	p := l.owner
	pending, err := p.schedulingReleasePending(snapshot, policy)
	if err != nil || !pending {
		if err != nil {
			return runtimecontract.ApplyResult{}, err
		}
		return p.releaseSchedulingPolicy(ctx, policy, snapshot)
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if !sameWire(baseline.Snapshot, l.committed) {
		return runtimecontract.ApplyResult{}, provider.ErrConflict
	}
	intent, err := p.requestCommitment(compositionPhaseKind, map[string]any{"phase": "participant-scheduling-release", keyPolicyAddress: policy.Address, keyModel: p.scheduling.model.Document()}, nil)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	claim, err := p.bindClaim(l.identity, compositionPhaseKind, "scheduled-release:"+l.parent+":"+policy.Address, intent)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	claim.domain = participantDomain
	claim.scope.ParentOperationID = new(l.parent)
	candidate, err := p.newClaim(claim, stateRunning)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	data := provider.OperationData(candidate)
	data.ParticipantResult, err = json.Marshal(map[string]any{keyContractID: schedulingPassV1, keyPayload: map[string]any{keyRequestCommitment: claim.scope.RequestCommitment, keyParentOperationID: l.parent}})
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if candidate, err = provider.NewOperationRecord(data); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	var released runtimecontract.ApplyResult
	request := effectRequest{kind: compositionPhaseKind, revision: &baseline.Revision, key: claim.key, commitment: intent, parentOperationID: &l.parent, apply: func(ctx context.Context, _ binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
		// The pass state extends the retained state with the pass's own changes.
		var releaseErr error
		released, releaseErr = p.releaseSchedulingPolicy(ctx, policy, snapshot)
		return released, releaseErr
	}}
	retained, baseline, replay, err := p.claimEffect(ctx, candidate, &request)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if replay {
		return runtimecontract.ApplyResult{}, provider.ErrConflict
	}
	outcome := p.executeClaimedEffect(ctx, baseline.Snapshot, retained, request)
	p.mutation.Lock()
	next, err := p.commit(context.WithoutCancel(ctx), baseline, retained, outcome)
	p.mutation.Unlock()
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	l.committed = next.Snapshot
	if outcome.state == stateIndeterminate {
		return runtimecontract.ApplyResult{}, schedulingUnavailable()
	}
	released.Snapshot = next.Snapshot
	released.Success = outcome.state == stateSucceeded
	return released, nil
}

func (l *durableSchedulingLedger) claim(ctx context.Context, request runtimecontract.ParticipantActionRequest, reserved binding.RuntimeSnapshotV1) error {
	if len(l.active) != 0 {
		return resourceReservationConflict()
	}
	cut, err := l.owner.claimScheduledAction(ctx, l.identity, l.parent, request, l.committed, reserved)
	if err != nil {
		return err
	}
	l.active, l.committed = []schedulingDispatchCut{cut}, reserved
	return nil
}

func (l *durableSchedulingLedger) settle(ctx context.Context, settled *runtimecontract.ApplyResult) error {
	if len(l.active) != 1 {
		return resourceReservationConflict()
	}
	state := stateIndeterminate
	if settled != nil {
		state = stateFailed
		if settled.Success {
			state = stateSucceeded
		}
	}
	return l.retain(ctx, settled, []string{state})
}

func (l *durableSchedulingLedger) claimBatch(ctx context.Context, requests []runtimecontract.ParticipantActionRequest, reserved binding.RuntimeSnapshotV1) error {
	if len(l.active) != 0 || len(requests) == 0 {
		return resourceReservationConflict()
	}
	before := l.committed
	for _, request := range requests {
		cut, err := l.owner.claimScheduledAction(ctx, l.identity, l.parent, request, l.committed, reserved)
		if err != nil {
			return l.abandonBatch(ctx, before, err)
		}
		l.active, l.committed = append(l.active, cut), reserved
	}
	return nil
}

// abandonBatch fails the open claims of a batch that made no native call
// and restores the state before the batch.
func (l *durableSchedulingLedger) abandonBatch(ctx context.Context, before binding.RuntimeSnapshotV1, cause error) error {
	if len(l.active) == 0 {
		return cause
	}
	states := make([]string, len(l.active))
	for i := range states {
		states[i] = stateFailed
	}
	if err := l.retain(context.WithoutCancel(ctx), &runtimecontract.ApplyResult{Snapshot: before}, states); err != nil {
		return err
	}
	return cause
}

func (l *durableSchedulingLedger) settleBatch(ctx context.Context, settled runtimecontract.ApplyResult, states []string) error {
	if len(l.active) == 0 || len(states) != len(l.active) {
		return resourceReservationConflict()
	}
	return l.retain(ctx, &settled, states)
}

// retain commits each open claim in claim order. The first commit carries
// the settled state; a nil settlement keeps the retained state.
func (l *durableSchedulingLedger) retain(ctx context.Context, settled *runtimecontract.ApplyResult, states []string) error {
	cuts := l.active
	l.active = nil
	// A dispatched result whose episode history the installed policy does
	// not admit is not retained. Its claims keep the reservation as their
	// fence, and the pass stops.
	var refusal error
	if settled != nil && l.owner.episodes.requireSnapshot(settled.Snapshot) != nil {
		settled, refusal = nil, episodeResultRefusal()
		states = slices.Repeat([]string{stateIndeterminate}, len(cuts))
	}
	previous := cuts[len(cuts)-1].baseline
	l.owner.mutation.Lock()
	defer l.owner.mutation.Unlock()
	for i, cut := range cuts {
		outcome := settlement{state: states[i]}
		if i == 0 {
			outcome.applied = settled
		}
		next, err := l.owner.commit(ctx, previous, cut.record, outcome)
		if err != nil {
			return err
		}
		previous = next
	}
	l.committed = previous.Snapshot
	return refusal
}

// scheduledActionClaim binds the scheduled action to a child claim of the
// pass and links the dispatch and history heads of the predecessor.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) scheduledActionClaim(identity Identity, parent string, input runtimecontract.ParticipantActionInput, predecessor binding.RuntimeSnapshotV1) (requestCommitment, string, provider.OperationRecord, error) {
	intent, err := p.requestCommitment(participantActionKind, participantActionArguments(input), nil)
	if err != nil {
		return requestCommitment{}, "", nil, err
	}
	key := "scheduled:" + strings.TrimPrefix(intent.valueFree, "sha256:")
	claim, err := p.bindClaim(identity, participantActionKind, key, intent)
	if err != nil {
		return requestCommitment{}, "", nil, err
	}
	claim.domain = participantDomain
	claim.scope.ParentOperationID = new(parent)
	candidate, err := p.newClaim(claim, stateAccepted)
	if err != nil {
		return requestCommitment{}, "", nil, err
	}
	data := provider.OperationData(candidate)
	if data.ParticipantResult, err = schedulingDispatchLink(claim.scope, input, predecessor); err != nil {
		return requestCommitment{}, "", nil, err
	}
	if data.DecisionHistoryHeads, err = participantHistoryHeads(predecessor, input.ParticipantAddress); err != nil {
		return requestCommitment{}, "", nil, err
	}
	candidate, err = provider.NewOperationRecord(data)
	if err != nil {
		return requestCommitment{}, "", nil, err
	}
	return intent, key, candidate, nil
}

func (p *runtimeOwner) claimScheduledAction(ctx context.Context, identity Identity, parent string, request runtimecontract.ParticipantActionRequest, predecessor, reserved binding.RuntimeSnapshotV1) (schedulingDispatchCut, error) {
	input, err := runtimecontract.ParticipantActionInputFor(request)
	if err != nil || input.ExecutionScopeRef == nil || input.ExecutionGeneration == nil {
		return schedulingDispatchCut{}, invalidCommand()
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return schedulingDispatchCut{}, err
	}
	// The store must hold exactly the state that this pass last retained.
	if !sameWire(baseline.Snapshot, predecessor) {
		return schedulingDispatchCut{}, provider.ErrConflict
	}
	intent, key, candidate, err := p.scheduledActionClaim(identity, parent, input, predecessor)
	if err != nil {
		return schedulingDispatchCut{}, err
	}
	effect := effectRequest{kind: participantActionKind, revision: &baseline.Revision, key: key, commitment: intent, parentOperationID: &parent}
	retained, _, replay, err := p.claimEffect(ctx, candidate, &effect)
	if err != nil {
		return schedulingDispatchCut{}, err
	}
	if replay {
		return schedulingDispatchCut{}, provider.ErrConflict
	}
	if _, err = p.checkedSnapshot(reserved); err != nil {
		return schedulingDispatchCut{}, err
	}
	data := provider.OperationData(retained)
	if err = setField(&data.Status.State, stateRunning); err != nil {
		return schedulingDispatchCut{}, err
	}
	running, err := provider.NewOperationRecord(data)
	if err != nil {
		return schedulingDispatchCut{}, err
	}
	audit := invocationAudit(p, running, "operation_invocation", identity.ActorRef())
	audit.Timestamp, _ = running.Status().UpdatedAt.Value()
	transition := provider.Transition{ParticipantAddress: input.ParticipantAddress, ExpectedHistoryHeads: data.DecisionHistoryHeads, ExpectedRevision: baseline.Revision, Snapshot: reserved, Record: running, Audit: audit}
	p.mutation.Lock()
	err = p.publishParticipantWrite(ctx, transition)
	p.mutation.Unlock()
	if err != nil {
		return schedulingDispatchCut{}, err
	}
	return schedulingDispatchCut{baseline: provider.SnapshotState{Snapshot: reserved, Revision: baseline.Revision + 1}, record: running}, nil
}

func reserveSchedulingExecution(snapshot binding.RuntimeSnapshotV1, input runtimecontract.ParticipantActionInput) (binding.RuntimeSnapshotV1, error) {
	detached, err := isolatedSnapshot(snapshot)
	if err != nil {
		return snapshot, err
	}
	if input.ExecutionScopeRef == nil || input.ExecutionGeneration == nil {
		return snapshot, invalidCommand()
	}
	scope := *input.ExecutionScopeRef
	states, _ := detached.ParticipantAutonomousExecutionStates.Value()
	key := schedulingStateKey(scope, input.ParticipantAddress)
	state, found := states[key]
	if !found {
		return snapshot, resourceReservationConflict()
	}
	flight, err := resourceFieldNumber(state.InFlight)
	if err != nil || flight != 0 {
		return snapshot, resourceReservationConflict()
	}
	services, _ := detached.ParticipantExecutionServices.Value()
	service, found := services[scope]
	if !found {
		return snapshot, resourceReservationConflict()
	}
	g, e1 := resourceFieldNumber(service.Generation)
	observed, e2 := resourceFieldNumber(service.ObservedGeneration)
	inFlight, e3 := resourceFieldNumber(service.InFlight)
	reserved, e4 := resourceFieldNumber(service.Reserved)
	capacity, e5 := resourceFieldNumber(service.Capacity)
	accepting, _ := service.AcceptingNewWork.Value()
	draining, _ := service.Draining.Value()
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || e5 != nil || g != *input.ExecutionGeneration || observed != g || !accepting || draining || inFlight >= capacity || reserved >= capacity-inFlight {
		return snapshot, resourceReservationConflict()
	}
	if err = setField(&state.InFlight, 1); err != nil {
		return snapshot, err
	}
	states[key] = state
	if err = setField(&service.InFlight, inFlight+1); err != nil {
		return snapshot, err
	}
	if err = setField(&service.Quiescent, false); err != nil {
		return snapshot, err
	}
	services[scope] = service
	if err = setField(&detached.ParticipantAutonomousExecutionStates, states); err != nil {
		return snapshot, err
	}
	if err = setField(&detached.ParticipantExecutionServices, services); err != nil {
		return snapshot, err
	}
	return detached, nil
}

func releaseSchedulingExecution(snapshot *binding.RuntimeSnapshotV1, input runtimecontract.ParticipantActionInput) error {
	if input.ExecutionScopeRef == nil || input.ExecutionGeneration == nil {
		return resourceReservationConflict()
	}
	scope := *input.ExecutionScopeRef
	states := ensuredRows(&snapshot.ParticipantAutonomousExecutionStates)
	key := schedulingStateKey(scope, input.ParticipantAddress)
	state, found := states[key]
	if !found {
		return resourceReservationConflict()
	}
	flight, err := resourceFieldNumber(state.InFlight)
	if err != nil || flight != 1 {
		return resourceReservationConflict()
	}
	services := ensuredRows(&snapshot.ParticipantExecutionServices)
	service, found := services[scope]
	if !found {
		return resourceReservationConflict()
	}
	generation, e1 := resourceFieldNumber(service.Generation)
	observed, e2 := resourceFieldNumber(service.ObservedGeneration)
	inFlight, e3 := resourceFieldNumber(service.InFlight)
	reserved, e4 := resourceFieldNumber(service.Reserved)
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || generation != *input.ExecutionGeneration || observed != generation || inFlight < 1 {
		return resourceReservationConflict()
	}
	if err = setField(&state.InFlight, 0); err != nil {
		return err
	}
	states[key] = state
	if err = setField(&service.InFlight, inFlight-1); err != nil {
		return err
	}
	if err = setField(&service.Quiescent, inFlight == 1 && reserved == 0); err != nil {
		return err
	}
	services[scope] = service
	if err = setField(&snapshot.ParticipantAutonomousExecutionStates, states); err != nil {
		return err
	}
	return setField(&snapshot.ParticipantExecutionServices, services)
}

func schedulingDispatchLink(scope provider.OperationAdmissionContext, input runtimecontract.ParticipantActionInput, snapshot binding.RuntimeSnapshotV1) (json.RawMessage, error) {
	if input.ExecutionScopeRef == nil || input.ExecutionGeneration == nil || scope.ParentOperationID == nil {
		return nil, invalidCommand()
	}
	episodes, _ := snapshot.ParticipantEpisodeResults.Value()
	episode, _ := episodes[input.ParticipantAddress].EpisodeId.Value()
	return json.Marshal(map[string]any{keyContractID: "participant-scheduling-dispatch/v1", keyPayload: map[string]any{keyRequestCommitment: scope.RequestCommitment, keyPolicyAddress: *input.ExecutionScopeRef, keyParticipantAddress: input.ParticipantAddress, keyEpisodeID: episode, keyActionInstanceID: input.ActionInstanceID, keyExecutionGeneration: *input.ExecutionGeneration, keyParentOperationID: *scope.ParentOperationID}})
}

func schedulingRecoveryRequired(raw json.RawMessage) bool {
	var envelope struct {
		Contract string `json:"contract_id"`
	}
	return json.Unmarshal(raw, &envelope) == nil && (envelope.Contract == "participant-scheduling-dispatch/v1" || envelope.Contract == schedulingPassV1)
}
