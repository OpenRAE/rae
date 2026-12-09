package control

import (
	"context"
	"slices"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type providerAttempt struct {
	command   providerCommand
	request   binding.BackendOperationRequestV1
	baseline  provider.SnapshotState
	remaining func() time.Duration
}

func (p *runtimeOwner) submitProviderEffect(ctx context.Context, identity Identity, effect effectRequest) (binding.OperationReceiptV1, error) {
	claim, err := p.bindClaim(identity, effect.kind, effect.key, effect.commitment)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if effect.parentOperationID != nil {
		claim.scope.ParentOperationID = effect.parentOperationID
	}
	if bindErr := bindProviderOperationPlan(&effect); bindErr != nil {
		return binding.OperationReceiptV1{}, bindErr
	}
	command, err := p.providerCommand(effect)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	id := command.artifact
	if effect.inject != nil {
		id, _ = effect.inject.OperationId.Value()
	}
	if id == "" || command.workflow != nil {
		id = operationID()
	}
	candidate, err := makeClaim(claim, id, referenceTimestamp(clock.Read(p.clock)), stateAccepted)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if prior, replayErr := p.providerReplay(ctx, candidate, effect.commitment.exact); replayErr != nil || prior != nil {
		if replayErr != nil {
			return binding.OperationReceiptV1{}, replayErr
		}
		return prior.Receipt(), nil
	}
	return p.admitProviderEffect(ctx, identity, effect, command, candidate)
}

func bindProviderOperationPlan(effect *effectRequest) error {
	if effect.materialization == nil && effect.preparation == nil && effect.provisioningProof == nil {
		return nil
	}
	phase := effect.materialization
	if phase == nil {
		phase = &materializationPhase{}
	}
	var err error
	effect.plan, err = phase.planForOperation(effect.plan, operationID(), "attempt:"+operationID())
	return err
}

func (p *runtimeOwner) admitProviderEffect(ctx context.Context, identity Identity, effect effectRequest,
	command providerCommand, candidate provider.OperationRecord) (binding.OperationReceiptV1, error) {
	if !componentPresent(p.evidence) || p.generation < 1 {
		return binding.OperationReceiptV1{}, fault.New(fault.Conflict, "runtime-local-provider-authority-unavailable", nil)
	}
	baseline, err := p.providerPredecessor(ctx, &effect)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	command, err = p.prepareProviderCommand(ctx, &effect, command, baseline.Snapshot)
	if err != nil {
		return p.refusedProviderReceipt(candidate)
	}
	request, err := p.newProviderRequest(candidate, command, baseline, effect.inject)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	attempt := providerAttempt{command, request, baseline, beginProviderBudget(command.budget)}
	willing, err := p.providerWillingness(ctx, request, command, attempt.remaining)
	if err != nil {
		return p.refusedProviderReceipt(candidate)
	}
	data := provider.OperationData(candidate)
	data.Inject = effect.inject
	data.Invocation = &provider.InvocationState{Request: request, Reserved: true,
		Responses: []binding.BackendOperationResponseV1{willing.response}}
	if componentPresent(p.distributed) {
		delivery, deliveryErr := p.bindDelivery(ctx, attempt)
		if deliveryErr != nil {
			return p.refusedProviderReceipt(candidate)
		}
		data.Invocation.Delivery = &delivery
	}
	sealed, err := provider.NewOperationRecord(data)
	switch {
	case err != nil && data.Invocation.Delivery != nil:
		return p.refusedProviderReceipt(candidate)
	case err != nil:
		return binding.OperationReceiptV1{}, err
	}
	effect.revision = &baseline.Revision
	claimed, _, replay, err := p.claimEffect(ctx, sealed, &effect)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	receipt := claimed.Receipt()
	if replay {
		return receipt, nil
	}
	if effect.parentOperationID == nil {
		defer func() {
			p.mutation.Lock()
			p.inFlight = false
			p.mutation.Unlock()
		}()
	}
	if data.Invocation.Delivery != nil {
		bound := providerDelivery{attempt: attempt, effect: effect, claim: claimed, initially: willing.capabilityDigest}
		return receipt, p.dispatchProviderDelivery(ctx, bound, *data.Invocation.Delivery)
	}
	return receipt, p.executeProviderClaim(ctx, identity, effect, attempt, claimed, willing)
}

func (p *runtimeOwner) prepareProviderCommand(ctx context.Context, effect *effectRequest, command providerCommand,
	baseline binding.RuntimeSnapshotV1) (providerCommand, error) {
	if effect.preparation != nil {
		if err := p.selectPreparedProvisioning(ctx, effect, baseline); err != nil {
			return providerCommand{}, err
		}
		var err error
		command, err = p.providerCommand(*effect)
		if err != nil {
			return providerCommand{}, err
		}
	}
	return command, p.prepareMaterializationAugmentation(ctx, *effect, baseline)
}

func (p *runtimeOwner) providerPredecessor(ctx context.Context, effect *effectRequest) (provider.SnapshotState, error) {
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return provider.SnapshotState{}, err
	}
	if effect.revision != nil && *effect.revision != baseline.Revision || effect.base != nil && !sameWire(*effect.base, baseline.Snapshot) {
		return provider.SnapshotState{}, provider.ErrStaleBaseSnapshot
	}
	if effect.checkAdmission != nil {
		if err := effect.checkAdmission(ctx, baseline.Snapshot); err != nil {
			return provider.SnapshotState{}, err
		}
	}
	return baseline, prepareEffectObservations(ctx, effect)
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) providerReplay(ctx context.Context, candidate provider.OperationRecord, exact string) (provider.OperationRecord, error) {
	return p.replayProviderClaim(ctx, candidate, exact, false)
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) replayProviderClaim(ctx context.Context, candidate provider.OperationRecord, exact string, retainedHeads bool) (provider.OperationRecord, error) {
	key := candidate.ClaimIdentity()
	if key.IdempotencyKey == "" {
		return nil, nil //nolint:nilnil // A request without a key cannot replay a retained receipt.
	}
	p.mutation.Lock()
	defer p.mutation.Unlock()
	scope := candidate.AdmissionContext()
	existing, err := storeCall(ctx, p, func(ctx context.Context) (provider.OperationRecord, error) {
		return p.store.FindByIdempotency(ctx, key.IdempotencyKey, &scope)
	})
	if err != nil || existing == nil {
		return nil, err
	}
	if retainedHeads {
		// Explicit control applications commit to their declared cut in the request.
		// A receipt retry checks that intent without applying it at the current cut.
		data := provider.OperationData(candidate)
		data.DecisionHistoryHeads = existing.DecisionHistoryHeads()
		candidate, err = provider.NewOperationRecord(data)
		if err != nil {
			return nil, err
		}
	}
	if err := provider.ValidateIdempotencyReplay(existing, candidate, ""); err != nil {
		return nil, err
	}
	id, _ := existing.Receipt().OperationId.Value()
	if exact != p.retryProof[id] {
		return nil, provider.ErrIdempotencyConflict
	}
	return existing, nil
}

func (p *runtimeOwner) refusedProviderReceipt(candidate provider.OperationRecord) (binding.OperationReceiptV1, error) {
	receipt := candidate.Receipt()
	outcome := effectRefusal(stateFailed, "backend-admission-refused", "Backend operation admission could not be established.")
	if err := setField(&receipt.Accepted, false); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if err := setField(&receipt.Diagnostics, outcome.diagnostics); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return receipt, nil
}

func (p *runtimeOwner) executeProviderClaim(ctx context.Context, identity Identity, effect effectRequest, attempt providerAttempt,
	claimed provider.OperationRecord, admitted providerWillingness) error {
	confirmed, err := p.providerWillingness(ctx, attempt.request, attempt.command, attempt.remaining)
	if err != nil || admitted.capabilityDigest != confirmed.capabilityDigest || attempt.remaining() <= 0 {
		return p.finishProviderClaim(ctx, effect, attempt, claimed, effectRefusal(stateCancelled, "backend-admission-withdrawn", "Backend operation admission could not be re-established."))
	}
	if effect.inject != nil && p.revalidateInject(ctx, *effect.inject, attempt) != nil {
		return p.settleProvider(ctx, attempt, claimed, effectRefusal(stateCancelled, "inject-admission-withdrawn", "Inject admission could not be re-established."))
	}
	running, err := p.consumeProviderClaim(ctx, attempt, claimed, confirmed.response)
	if err != nil {
		return err
	}
	if !running {
		return p.finishProviderClaim(ctx, effect, attempt, claimed, settlement{state: stateCancelled})
	}
	outcome := p.dispatchLocalProvider(ctx, identity, effect, attempt, claimed)
	return p.finishProviderClaim(ctx, effect, attempt, claimed, outcome)
}

func (p *runtimeOwner) finishProviderClaim(ctx context.Context, effect effectRequest, attempt providerAttempt,
	claimed provider.OperationRecord, outcome settlement) error {
	terminal := outcome
	if effect.parentOperationID != nil {
		terminal.applied = nil
	}
	if err := p.settleProvider(ctx, attempt, claimed, terminal); err != nil {
		return err
	}
	if effect.nativeOutcome != nil {
		*effect.nativeOutcome = outcome
	}
	return nil
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) currentProviderClaim(ctx context.Context, original provider.OperationRecord) (provider.OperationRecord, error) {
	id, _ := original.Receipt().OperationId.Value()
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return nil, err
	}
	current := records[id]
	if current == nil || !sameWire(current.Receipt(), original.Receipt()) {
		return nil, provider.ErrConflict
	}
	return current, nil
}

func (p *runtimeOwner) consumeProviderClaim(ctx context.Context, attempt providerAttempt, original provider.OperationRecord, willingness binding.BackendOperationResponseV1) (bool, error) {
	p.directory.gate.Lock()
	defer p.directory.gate.Unlock()
	p.mutation.Lock()
	defer p.mutation.Unlock()
	current, err := p.currentProviderClaim(ctx, original)
	if err != nil {
		return false, err
	}
	data := provider.OperationData(current)
	state, _ := data.Status.State.Value()
	if state != stateAccepted || attempt.remaining() <= 0 {
		return false, nil
	}
	snapshot, err := p.loadSnapshot(ctx)
	if err != nil || !sameWire(snapshot, attempt.baseline) {
		return false, err
	}
	stopped, err := storeCall(ctx, p, p.store.EffectAdmissionStopped)
	if err != nil || stopped {
		return false, err
	}
	stopped, err = p.directory.effectAdmissionStopped(ctx, p)
	if err != nil || stopped {
		return false, err
	}
	if !appendProviderResponse(data.Invocation, willingness) {
		return false, nil
	}
	data.Invocation.Consumed = true
	if err := setField(&data.Status.State, stateRunning); err != nil {
		return false, err
	}
	if err := p.updateProviderRecord(ctx, attempt.baseline, current, data); err != nil {
		return false, err
	}
	return true, nil
}

func appendProviderResponse(invocation *provider.InvocationState, response binding.BackendOperationResponseV1) bool {
	sequence, _ := response.Sequence.Value()
	for _, item := range invocation.Responses {
		prior, _ := item.Sequence.Value()
		if prior == sequence {
			return sameWire(item, response)
		}
	}
	invocation.Responses = append(invocation.Responses, response)
	return true
}

func (p *runtimeOwner) updateProviderRecord(ctx context.Context, baseline provider.SnapshotState, current provider.OperationRecord, data provider.OperationRecordData) error {
	if current.AdmissionContext().ParentOperationID != nil {
		var err error
		baseline, err = p.loadSnapshot(ctx)
		if err != nil {
			return err
		}
	}
	updated := referenceTimestamp(clock.Read(p.clock))
	if err := setField(&data.Status.UpdatedAt, updated); err != nil {
		return err
	}
	next, err := provider.NewOperationRecord(data)
	if err != nil {
		return err
	}
	id, _ := next.Receipt().OperationId.Value()
	event := provider.AuditEvent{Timestamp: updated, Action: "operation_invocation", Identity: next.AdmissionContext().ActorID,
		Target: p.targetRef(), OperationID: id, Allowed: true, Details: map[string]any{"count": 1}}
	_, err = p.persistInvocation(ctx, baseline, current, next, event)
	return err
}

func (p *runtimeOwner) dispatchLocalProvider(ctx context.Context, identity Identity, effect effectRequest, attempt providerAttempt, original provider.OperationRecord) settlement {
	unknown := effectRefusal(stateIndeterminate, "backend-effect-unobservable", "The runtime could not establish the backend effect.")
	var detached binding.BackendOperationRequestV1
	if err := encodeTo(attempt.request, &detached); err != nil {
		return unknown
	}
	acknowledgement, err := boundedCall(ctx, p, execution.Effect, attempt.remaining(), func(ctx context.Context) (binding.BackendOperationResponseV1, error) {
		return p.target.components.Operations.StartOperation(ctx, detached)
	})
	if err != nil || !p.retainProviderAcknowledgement(context.WithoutCancel(ctx), original, acknowledgement) {
		return unknown
	}
	outcome, err := p.observeProviderOutcome(ctx, identity, attempt, original)
	if err != nil {
		return unknown
	}
	if effect.inject != nil {
		return p.admitInjectOutcome(ctx, effect, attempt, outcome)
	}
	return p.admitProviderOutcome(ctx, effect, attempt, outcome)
}

func (p *runtimeOwner) retainProviderAcknowledgement(ctx context.Context, original provider.OperationRecord, response binding.BackendOperationResponseV1) bool {
	if admission.CheckTransport(response, snapshotLimits()) != nil {
		return false
	}
	message, ok := supervisionResponseMessage(response)
	if !ok || message.Kind != responseAcknowledgement {
		return false
	}
	p.mutation.Lock()
	defer p.mutation.Unlock()
	current, err := p.currentProviderClaim(ctx, original)
	if err != nil {
		return false
	}
	data := provider.OperationData(current)
	// An authorized workflow cancellation may commit while StartOperation runs.
	baseline, err := p.loadSnapshot(ctx)
	if err != nil || !appendProviderResponse(data.Invocation, response) || p.updateProviderRecord(ctx, baseline, current, data) != nil {
		return false
	}
	return message.Disposition == stateAccepted
}

func (p *runtimeOwner) observeProviderOutcome(ctx context.Context, identity Identity, attempt providerAttempt, original provider.OperationRecord) (binding.BackendOperationResponseV1, error) {
	id, _ := original.Receipt().OperationId.Value()
	for attempt.remaining() > 0 {
		response, err := p.pollProviderOutcome(ctx, identity, attempt, original, id)
		if err != nil {
			return binding.BackendOperationResponseV1{}, err
		}
		message, ok := supervisionResponseMessage(response)
		if ok && message.Kind == responseOutcome {
			return response, nil
		}
		if !ok || message.Kind != stateProgress {
			return binding.BackendOperationResponseV1{}, provider.ErrConflict
		}
		pause := max(250*time.Millisecond, time.Duration((attempt.command.budget.Milliseconds()+127)/128)*time.Millisecond)
		timer := time.NewTimer(min(pause, attempt.remaining()))
		select {
		case <-ctx.Done():
			timer.Stop()
			return binding.BackendOperationResponseV1{}, ctx.Err()
		case <-timer.C:
		}
	}
	return binding.BackendOperationResponseV1{}, provider.ErrConflict
}

func (p *runtimeOwner) pollProviderOutcome(ctx context.Context, identity Identity, attempt providerAttempt, original provider.OperationRecord, id string) (binding.BackendOperationResponseV1, error) {
	previous, err := p.currentProviderClaim(ctx, original)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	cursor := len(provider.OperationData(previous).Invocation.Responses)
	limit := attempt.remaining()
	query, cancel := context.WithTimeout(ctx, limit)
	_, err = p.supervise(query, identity, supervisionProposal{operation: id, id: operationID(), action: Observe, automatic: true})
	cancel()
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	current, err := p.currentProviderClaim(ctx, original)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	responses := provider.OperationData(current).Invocation.Responses
	if len(responses) <= cursor {
		return binding.BackendOperationResponseV1{}, provider.ErrConflict
	}
	return responses[len(responses)-1], nil
}

func (p *runtimeOwner) settleProvider(ctx context.Context, attempt providerAttempt, original provider.OperationRecord, outcome settlement) error {
	p.mutation.Lock()
	defer p.mutation.Unlock()
	ctx = context.WithoutCancel(ctx)
	current, err := p.currentProviderClaim(ctx, original)
	if err != nil {
		return err
	}
	state, _ := current.Status().State.Value()
	if state != stateAccepted && state != stateRunning {
		return nil
	}
	if outcome.injectOutcome != nil {
		if _, _, terminalErr := p.terminalRecord(current, outcome); terminalErr != nil {
			outcome = effectRefusal(stateIndeterminate, "inject-result-invalid", "The runtime refused the inject result evidence.")
		}
	}
	baseline := attempt.baseline
	if participantCancellationSupervised(current) {
		baseline, outcome, err = p.settleAtParticipantCancellationCut(ctx, baseline, outcome)
		if err != nil {
			return err
		}
	} else if original.AdmissionContext().ParentOperationID != nil {
		baseline, err = p.loadSnapshot(ctx)
		if err != nil {
			return err
		}
	}
	_, err = p.commit(ctx, baseline, current, outcome)
	return err
}

func participantCancellationSupervised(record provider.OperationRecord) bool {
	if record.AdmissionContext().OperationKind != participantActionKind {
		return false
	}
	invocation := provider.OperationData(record).Invocation
	return invocation != nil && slices.ContainsFunc(invocation.Controls, func(control binding.BackendOperationControlV1) bool {
		action, _ := control.Action.Value()
		return action == string(Cancel)
	})
}

func (p *runtimeOwner) settleAtParticipantCancellationCut(ctx context.Context, before provider.SnapshotState,
	outcome settlement) (provider.SnapshotState, settlement, error) {
	current, err := p.loadSnapshot(ctx)
	if err != nil || current.Revision == before.Revision {
		return current, outcome, err
	}
	unchanged := current.Snapshot
	copyParticipantControlHistories(&unchanged, before.Snapshot)
	if !sameWire(unchanged, before.Snapshot) {
		return current, effectRefusal(stateIndeterminate, "participant-cancellation-cut-changed",
			"The state changed outside participant control while the action was active."), nil
	}
	if outcome.applied != nil {
		applied := *outcome.applied
		copyParticipantControlHistories(&applied.Snapshot, current.Snapshot)
		outcome.applied = &applied
	}
	return current, outcome, nil
}

func copyParticipantControlHistories(destination *binding.RuntimeSnapshotV1, source binding.RuntimeSnapshotV1) {
	destination.ParticipantControlHistory = source.ParticipantControlHistory
	destination.ParticipantCrossingHistory = source.ParticipantCrossingHistory
	destination.ParticipantControlEvaluationHistory = source.ParticipantControlEvaluationHistory
}
