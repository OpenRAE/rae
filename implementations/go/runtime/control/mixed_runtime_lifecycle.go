package control

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// mixedLifecycle is one resolved lifecycle dispatch.
type mixedLifecycle struct {
	address, kind string
	allocation    map[string]any
	arguments     any
	apply         applyEffect
	input         ParticipantCommandInput
}

// transitionMixedParticipant commits the exact provider decision and attempt
// before one lifecycle effect on the allocated component. A mixed runtime
// admits participant actions only through the governed crossing path.
func (p *runtimeOwner) transitionMixedParticipant(ctx context.Context, identity Identity, request ParticipantTransition,
	key string, base *binding.RuntimeSnapshotV1) (binding.OperationReceiptV1, error) {
	command, ok := request.Command.(participantCommand)
	if !ok || participantAddress(command.input) != request.ParticipantAddress {
		return binding.OperationReceiptV1{}, invalidCommand()
	}
	if command.input.Action != nil {
		return binding.OperationReceiptV1{}, fault.New(fault.Authorization, "runtime-participant-action-crossing-required", nil)
	}
	if err := p.authorize(ctx, identity, participantActionKind); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	// The authored episode policy refuses an unadmitted request before any
	// claim, dispatch fact or effect.
	if err = p.episodes.requireRequest(command.input); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if err = expectedHistoryHeads(baseline.Snapshot, request); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	dispatch, err := p.mixedRuntime.lifecycleDispatch(baseline.Snapshot, identity, request.ParticipantAddress, command.input)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	candidate, intent, prior, err := p.mixedLifecycleClaim(identity, dispatch, key, base, &baseline.Snapshot)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	effect := effectRequest{kind: participantActionKind, revision: &baseline.Revision, base: base, key: key, commitment: intent, apply: dispatch.apply}
	effect.checkAdmission = func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) error {
		return p.admitMixedLifecycle(ctx, snapshot, prior, command.input)
	}
	record, current, replay, err := p.claimEffect(ctx, candidate, &effect)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if replay {
		return record.Receipt(), nil
	}
	defer func() { p.mutation.Lock(); p.inFlight = false; p.mutation.Unlock() }()
	return record.Receipt(), p.runMixedLifecycle(ctx, identity, current, record, dispatch, effect)
}

// expectedHistoryHeads refuses a request whose expected participant history
// heads differ from the baseline.
func expectedHistoryHeads(snapshot binding.RuntimeSnapshotV1, request ParticipantTransition) error {
	if request.ExpectedHistoryHeads == nil {
		return nil
	}
	heads, err := participantHistoryHeads(snapshot, request.ParticipantAddress)
	if err != nil || !sameWire(heads, request.ExpectedHistoryHeads) {
		return provider.ErrConflict
	}
	return nil
}

// mixedLifecycleClaim binds the lifecycle dispatch to its claim and pins the
// decision history head of the composition run.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) mixedLifecycleClaim(identity Identity, dispatch mixedLifecycle, key string, base, baseline *binding.RuntimeSnapshotV1) (provider.OperationRecord, requestCommitment, map[string]*string, error) {
	claim, intent, err := p.participantTransitionClaim(identity, dispatch.kind, dispatch.arguments, key, base, true)
	if err != nil {
		return nil, requestCommitment{}, nil, err
	}
	candidate, err := p.newClaim(claim, stateRunning)
	if err != nil {
		return nil, requestCommitment{}, nil, err
	}
	prior, err := p.mixedRuntime.historyHead(*baseline)
	if err != nil {
		return nil, requestCommitment{}, nil, err
	}
	data := provider.OperationData(candidate)
	data.DecisionHistoryHeads = prior
	if candidate, err = provider.NewOperationRecord(data); err != nil {
		return nil, requestCommitment{}, nil, err
	}
	return candidate, intent, prior, nil
}

func (p *runtimeOwner) admitMixedLifecycle(ctx context.Context, snapshot binding.RuntimeSnapshotV1, prior map[string]*string, input ParticipantCommandInput) error {
	current, err := p.mixedRuntime.historyHead(snapshot)
	if err != nil || !sameWire(current, prior) {
		return provider.ErrConflict
	}
	if input.Initialize != nil {
		return p.checkInitialParticipantRelease(ctx, snapshot, input.Initialize.ParticipantAddress)
	}
	return nil
}

// lifecycleDispatch resolves the participant allocation and its provider.
func (installed *mixedRuntimeInstallation) lifecycleDispatch(snapshot binding.RuntimeSnapshotV1, identity Identity, address string,
	input ParticipantCommandInput) (mixedLifecycle, error) {
	state, err := installed.state(snapshot)
	if err != nil {
		return mixedLifecycle{}, mixedDispatchRefused()
	}
	allocation, err := installed.oneAllocation(state, participantDomain, address)
	if err != nil {
		return mixedLifecycle{}, err
	}
	if !controllerBound(identity, address, allocation) {
		return mixedLifecycle{}, mixedControllerForbidden()
	}
	component, _ := allocation["provider_component_id"].(string)
	target := installed.components[component]
	if _, admitted := allocationFeatures(allocation)[lifecycleFeature]; !admitted || target == nil ||
		!slices.Contains(textList(state[keyActiveComponentIDs]), component) || !componentPresent(target.components.Participant) {
		return mixedLifecycle{}, mixedDispatchRefused()
	}
	kind, arguments, apply := episodeCommand(target.components.Participant, input)
	if apply == nil {
		return mixedLifecycle{}, invalidCommand()
	}
	return mixedLifecycle{address: address, kind: kind, allocation: allocation, arguments: arguments, apply: apply, input: input}, nil
}

func (installed *mixedRuntimeInstallation) lifecycleEvents(snapshot binding.RuntimeSnapshotV1, dispatch mixedLifecycle, operation string) (binding.RuntimeSnapshotV1, error) {
	state, err := installed.state(snapshot)
	if err != nil {
		return snapshot, err
	}
	fields := map[string]any{
		keyAllocationID: dispatch.allocation[keyAllocationID], keyComponentID: dispatch.allocation["provider_component_id"],
		keyControlEventRef: dispatch.allocation["controller_ref"], keyOrderRef: "order:lifecycle:" + operation,
	}
	decision := mixedEvent(state, mixedEventID(operation, "lifecycle-decision"), "lifecycle-decision", "permitted", fields)
	attempt := mixedEvent(state, mixedEventID(operation, mixedLifecycleAttempt), mixedLifecycleAttempt, controlCommitted, maps.Clone(fields))
	return installed.appendEvents(snapshot, chain(decision, attempt))
}

// mixedLifecycleAddress is the reference location of an unverified mixed
// lifecycle result, as one pointer token.
const mixedLifecycleAddress = "/runtime.control-plane.participant"

// runMixedLifecycle publishes the pre-effect cut, runs the effect and
// settles the result. A failed cut commit stops before the effect.
func (p *runtimeOwner) runMixedLifecycle(ctx context.Context, identity Identity, current provider.SnapshotState, record provider.OperationRecord,
	dispatch mixedLifecycle, effect effectRequest) error {
	installed := p.mixedRuntime
	operation := operationOf(record)
	next, err := installed.lifecycleEvents(current.Snapshot, dispatch, operation)
	if err != nil {
		return err
	}
	prior, err := installed.historyHead(current.Snapshot)
	if err != nil {
		return err
	}
	committed, err := installed.historyHead(next)
	if err != nil {
		return err
	}
	if record, err = withHeads(record, committed); err != nil {
		return err
	}
	audit := invocationAudit(p, record, "authorize_participant_action", identity.ActorRef())
	audit.Timestamp, _ = record.Status().UpdatedAt.Value()
	audit.Allowed, audit.Reason = true, "authorized"
	p.mutation.Lock()
	err = p.publishParticipantWrite(ctx, provider.Transition{ParticipantAddress: dispatch.address, ExpectedHistoryHeads: prior,
		ExpectedRevision: current.Revision, Snapshot: next, Record: record, Audit: audit})
	p.mutation.Unlock()
	if err != nil {
		return err
	}
	authorized := provider.SnapshotState{Snapshot: next, Revision: current.Revision + 1}
	outcome := p.executeEffect(ctx, next, effect)
	if outcome.applied != nil && outcome.applied.Success {
		// A result whose episode history the installed policy does not admit
		// is unproved: the effect ran, so the operation is indeterminate.
		if verified := p.verifiedEpisodeResult(next, *outcome.applied, mixedLifecycleAddress); !verified.Success {
			unproved := verified.Diagnostics[0]
			outcome = settlement{state: stateIndeterminate, diagnostics: []portableDiagnostic{{
				Code: unproved.Code, Domain: unproved.Domain, Address: unproved.Address, Message: unproved.Message, Severity: unproved.Severity,
			}}}
		}
	}
	var proof json.RawMessage
	valid := func(after binding.RuntimeSnapshotV1, changed []string) bool {
		if !scopedEpisodeChange(next, after, dispatch.address, changed) {
			return false
		}
		proof, err = p.episodeControlProof(ctx, next, after, dispatch.address)
		return err == nil
	}
	final, outcome, err := installed.settleAttempt(next, operation, mixedLifecycleAttempt, outcome, valid)
	if err != nil {
		return err
	}
	p.mutation.Lock()
	defer p.mutation.Unlock()
	return p.publishMixedTerminal(ctx, authorized, record, outcome, provider.Transition{ParticipantAddress: dispatch.address, Snapshot: final}, nil, proof)
}
