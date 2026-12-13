package control

import (
	"context"
	"encoding/json"
	"math"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	episodeHistory = "participant_episode_history"
	episodeResults = "participant_episode_results"

	// admissionUnverified is the reference code for a participant control
	// request or result that its authority or episode policy does not admit.
	admissionUnverified        = "runtime.participant-control.admission-unverified"
	admissionUnverifiedMessage = "Participant control authority or native effect knowledge could not be established at the admitted cut."
)

func (p *runtimeOwner) TransitionParticipant(ctx context.Context, identity Identity, request ParticipantTransition) (binding.OperationReceiptV1, error) {
	return valueFree(p.doTransitionParticipant(ctx, identity, request))
}

func (p *runtimeOwner) doTransitionParticipant(ctx context.Context, identity Identity, request ParticipantTransition) (binding.OperationReceiptV1, error) {
	if governed, ok := request.Command.(governedParticipantActionCommand); ok {
		input, err := runtimecontract.ParticipantActionInputFor(governed.action)
		if err != nil || input.ParticipantAddress != request.ParticipantAddress {
			return binding.OperationReceiptV1{}, invalidCommand()
		}
		return p.submitGovernedParticipantAction(ctx, identity, governed, "", nil, request.ExpectedHistoryHeads)
	}
	return p.transitionParticipant(ctx, identity, request, "", nil)
}

func (p *runtimeOwner) transitionParticipant(ctx context.Context, identity Identity, request ParticipantTransition,
	key string, requestedBase *binding.RuntimeSnapshotV1) (binding.OperationReceiptV1, error) {
	if p.mixedRuntime != nil {
		return p.transitionMixedParticipant(ctx, identity, request, key, requestedBase)
	}
	command, ok := request.Command.(participantCommand)
	if !ok || participantAddress(command.input) != request.ParticipantAddress ||
		!componentPresent(p.target.components.Participant) {
		return binding.OperationReceiptV1{}, invalidCommand()
	}
	if err := p.authorize(ctx, identity, participantActionKind); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	address := request.ParticipantAddress
	heads, err := participantHistoryHeads(baseline.Snapshot, address)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if request.ExpectedHistoryHeads != nil && !sameWire(heads, request.ExpectedHistoryHeads) {
		return binding.OperationReceiptV1{}, provider.ErrConflict
	}
	kind, history, arguments, callback, err := p.bindParticipantTransition(identity, address, command.input)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	claim, intent, err := p.participantTransitionClaim(identity, kind, arguments, key, requestedBase, history == episodeHistory)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	candidate, err := p.newClaim(claim, stateRunning)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	data := provider.OperationData(candidate)
	data.DecisionHistoryHeads = heads
	candidate, err = provider.NewOperationRecord(data)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	// The predecessor revision includes every collection in the history cut.
	effect := effectRequest{kind: participantActionKind, revision: &baseline.Revision, base: requestedBase, key: key, commitment: intent, apply: callback}
	if command.input.Initialize != nil {
		effect.checkAdmission = func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) error {
			return p.checkInitialParticipantRelease(ctx, snapshot, address)
		}
	}
	// An authored episode policy bounds each lifecycle request before its effect.
	admitted := history != episodeHistory || p.episodes.requireRequest(command.input) == nil
	write := participantWrite{address: address, history: history, location: participantOperationAddress(address, kind, history), admitted: admitted}
	return p.submitParticipantTransition(ctx, baseline, candidate, write, effect)
}

// participantWrite names the participant history of one transition, the
// runtime location that reports its admission findings and whether its
// authored episode policy admits the request.
type participantWrite struct {
	address, history, location string
	admitted                   bool
}

// participantOperationAddress gives the reference runtime location of one
// participant operation: the participant and its backend method.
func participantOperationAddress(participant, kind, history string) string {
	method := kind
	if history == behaviorHistory {
		method = "admit-action"
	}
	return "runtime.control-plane.participant." + participant + "." + method
}

func (p *runtimeOwner) submitParticipantTransition(ctx context.Context, baseline provider.SnapshotState, candidate provider.OperationRecord,
	write participantWrite, effect effectRequest) (binding.OperationReceiptV1, error) {
	record, _, replay, err := p.claimEffect(ctx, candidate, &effect)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if replay {
		return record.Receipt(), nil
	}
	return p.applyParticipantTransition(ctx, baseline, record, write, effect)
}

func (p *runtimeOwner) applyParticipantTransition(ctx context.Context, baseline provider.SnapshotState, record provider.OperationRecord,
	write participantWrite, effect effectRequest) (binding.OperationReceiptV1, error) {
	address, history := write.address, write.history
	// A refused request has no effect. The operation fails without a dispatch.
	outcome := unverifiedAdmission(stateFailed, write.location)
	if write.admitted {
		outcome = p.executeEffect(ctx, baseline.Snapshot, effect)
	}
	var proof json.RawMessage
	if outcome.applied != nil && outcome.applied.Success && p.episodes.requireSnapshot(outcome.applied.Snapshot) != nil {
		// The effect ran, but the installed policy does not admit its history.
		outcome = unverifiedAdmission(stateIndeterminate, write.location)
	}
	if history == episodeHistory && outcome.applied != nil && outcome.applied.Success && scopedEpisodeChange(baseline.Snapshot, outcome.applied.Snapshot, address, outcome.applied.ChangedAddresses) {
		var err error
		proof, err = p.episodeControlProof(ctx, baseline.Snapshot, outcome.applied.Snapshot, address)
		if err != nil {
			outcome = unverifiedAdmission(stateIndeterminate, write.location)
		}
	}
	p.mutation.Lock()
	defer p.mutation.Unlock()
	defer func() { p.inFlight = false }()
	if err := p.finishParticipantTransition(ctx, baseline, record, address, history, outcome, proof); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return record.Receipt(), nil
}

func (p *runtimeOwner) bindParticipantTransition(identity Identity, participant string, input ParticipantCommandInput) (string, string, any, applyEffect, error) {
	kind, arguments, callback := episodeCommand(p.target.components.Participant, input)
	history := episodeHistory
	if input.Action != nil {
		if componentPresent(p.crossing) || !hasParticipantScope(identityScopes(identity), participant) {
			return "", "", nil, nil, fault.New(fault.Authorization, "runtime-participant-action-crossing-required", nil)
		}
		action, values, apply, err := p.participantAction(input.Action)
		if err != nil {
			return "", "", nil, nil, err
		}
		kind, arguments, callback, history = action, values, apply, behaviorHistory
	}
	if callback == nil {
		return "", "", nil, nil, invalidCommand()
	}
	return kind, history, arguments, callback, nil
}

func (p *runtimeOwner) participantTransitionClaim(identity Identity, action string, arguments any, key string,
	base *binding.RuntimeSnapshotV1, episode bool) (operationClaim, requestCommitment, error) {
	request := arguments
	if !episode {
		request = map[string]any{keyParticipantCommand: action, keyArguments: arguments}
	}
	intent, err := p.requestCommitment(participantActionKind, request, base)
	if err != nil {
		return operationClaim{}, requestCommitment{}, err
	}
	claim, err := p.bindClaim(identity, participantActionKind, key, intent)
	if err != nil {
		return operationClaim{}, requestCommitment{}, err
	}
	claim.domain = participantDomain
	if episode {
		// The reference receipt commits to the episode arguments. The retained
		// fingerprint also binds the action because reset and restart share a shape.
		claim.fingerprint, err = commitmentOf(map[string]any{
			keyDomain: "raes.runtime.control-plane.participant-episode.retry-proof/v1",
			keyAction: action, keyRequestCommitment: intent.valueFree,
		})
	}
	return claim, intent, err
}

func episodeCommand(runtime backend.ParticipantRuntime, input ParticipantCommandInput) (string, any, applyEffect) {
	switch {
	case input.Initialize != nil:
		request := *input.Initialize
		arguments := map[string]any{keyParticipantAddress: request.ParticipantAddress, keyEpisodeID: request.EpisodeID}
		return schedulingInitialize, arguments, func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			request.EpisodeID = copyEpisodeID(request.EpisodeID)
			return runtime.Initialize(ctx, request, snapshot)
		}
	case input.Reset != nil:
		request := *input.Reset
		arguments := episodeArguments(request.ParticipantAddress, request.EpisodeID, request.Reason)
		return resetAction, arguments, func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			request.EpisodeID = copyEpisodeID(request.EpisodeID)
			return runtime.Reset(ctx, request, snapshot)
		}
	case input.Restart != nil:
		request := *input.Restart
		arguments := episodeArguments(request.ParticipantAddress, request.EpisodeID, request.Reason)
		return "restart", arguments, func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			request.EpisodeID = copyEpisodeID(request.EpisodeID)
			return runtime.Restart(ctx, request, snapshot)
		}
	case input.Terminate != nil:
		request := *input.Terminate
		arguments := map[string]any{keyParticipantAddress: request.ParticipantAddress, "terminal_reason": request.TerminalReason, "detail": request.Detail}
		return terminateAction, arguments, func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			return runtime.Terminate(ctx, request, snapshot)
		}
	default:
		return "", nil, nil
	}
}

func episodeArguments(address string, episode *string, reason string) map[string]any {
	arguments := map[string]any{keyParticipantAddress: address, keyEpisodeID: nil, keyReason: reason}
	if episode != nil {
		arguments[keyEpisodeID] = *episode
	}
	return arguments
}

func copyEpisodeID(id *string) *string {
	if id == nil {
		return nil
	}
	return new(*id)
}

func participantHistoryHeads(snapshot binding.RuntimeSnapshotV1, address string) (map[string]*string, error) {
	heads := make(map[string]*string, 5)
	for _, name := range []string{episodeHistory, behaviorHistory, "participant_control_history",
		"participant_control_evaluation_history", "participant_crossing_history"} {
		head, err := provider.HistoryHead(snapshot, name, address)
		if err != nil {
			return nil, err
		}
		heads[name+":"+address] = head
	}
	return heads, nil
}

func scopedEpisodeChange(before, after binding.RuntimeSnapshotV1, address string, changed []string) bool {
	if len(changed) != 1 || changed[0] != address {
		return false
	}
	previous, err := transportObject(before)
	next, nextErr := transportObject(after)
	if err != nil || nextErr != nil {
		return false
	}
	for _, path := range []string{episodeResults, episodeHistory} {
		original, _ := previous[path].(map[string]any)
		proposal, _ := next[path].(map[string]any)
		if proposal[address] == nil || sameWire(original[address], proposal[address]) {
			return false
		}
		delete(original, address)
		delete(proposal, address)
		if len(original) == 0 && len(proposal) == 0 {
			delete(previous, path)
			delete(next, path)
		}
	}
	return sameWire(previous, next)
}

func (p *runtimeOwner) finishParticipantTransition(ctx context.Context, baseline provider.SnapshotState, original provider.OperationRecord,
	address, history string, outcome settlement, proof json.RawMessage) error {
	if outcome.applied == nil {
		_, err := p.commit(ctx, baseline, original, outcome)
		return err
	}
	result := outcome.applied
	if !result.Success && sameWire(result.Snapshot, baseline.Snapshot) {
		_, err := p.commit(ctx, baseline, original, outcome)
		return err
	}
	valid := false
	switch history {
	case episodeHistory:
		valid = scopedEpisodeChange(baseline.Snapshot, result.Snapshot, address, result.ChangedAddresses)
	case behaviorHistory:
		valid = scopedParticipantActionChange(baseline.Snapshot, result.Snapshot, address, result.ChangedAddresses)
	}
	if !result.Success || !valid {
		refused := effectRefusal(stateIndeterminate, "participant-result-invalid", "The runtime refused the participant transition result.")
		_, err := p.commit(ctx, baseline, original, refused)
		return err
	}
	record, audit, err := p.terminalRecord(original, outcome)
	if err != nil {
		return err
	}
	data := provider.OperationData(record)
	data.ParticipantResult = proof
	data.ResultHistoryHeads, err = participantHistoryHeads(result.Snapshot, address)
	if err != nil {
		return err
	}
	record, err = provider.NewOperationRecord(data)
	if err != nil {
		return err
	}
	if baseline.Revision == math.MaxInt64 {
		p.poisoned.Store(true)
		return provider.ErrConflict
	}
	prior, err := participantHistoryHeads(baseline.Snapshot, address)
	if err != nil {
		return err
	}
	transition := provider.Transition{ParticipantAddress: address, ExpectedHead: prior[history+":"+address],
		ExpectedHistoryHeads: prior, ExpectedRevision: baseline.Revision, Snapshot: result.Snapshot, Record: record, Audit: audit}
	return p.publishParticipantWrite(ctx, transition)
}

// A pure control decision uses a running claim and atomically publishes its history and terminal record.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) commitParticipantWrite(ctx context.Context, baseline provider.SnapshotState, transition provider.Transition) (provider.OperationRecord, error) {
	p.directory.gate.Lock()
	defer p.directory.gate.Unlock()
	p.mutation.Lock()
	defer p.mutation.Unlock()
	if err := p.lifecycleReady(); err != nil {
		return nil, err
	}
	current, err := p.loadSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	stopped, err := p.directory.effectAdmissionStopped(ctx, p)
	if err != nil {
		return nil, err
	}
	options, err := p.participantClaimOptions(ctx, transition.Record, baseline, current, stopped)
	if err != nil {
		return nil, err
	}
	claim, err := participantWriteClaim(transition.Record)
	if err != nil {
		return nil, err
	}
	claimed, err := storeCall(ctx, p, func(ctx context.Context) (provider.OperationRecord, error) {
		return p.store.ClaimRecord(ctx, claim, options)
	})
	if err != nil {
		return nil, err
	}
	replay, err := p.validateEffectClaim(claim, claimed, options, effectRequest{key: claim.ClaimIdentity().IdempotencyKey})
	if err != nil {
		return nil, err
	}
	if replay {
		return claimed, nil
	}
	if err := p.publishParticipantWrite(ctx, transition); err != nil {
		return nil, err
	}
	return transition.Record, nil
}

func (p *runtimeOwner) participantClaimOptions(ctx context.Context, record provider.OperationRecord, baseline, current provider.SnapshotState,
	stopped bool) (provider.ClaimOptions, error) {
	if stopped || !p.directory.permits(p) {
		return provider.ClaimOptions{NewClaimBlocked: provider.BlockCurrentState}, nil
	}
	if p.inFlight {
		cancellation, err := p.activeParticipantCancellation(ctx, record)
		if err != nil {
			return provider.ClaimOptions{}, err
		}
		if !cancellation {
			return provider.ClaimOptions{NewClaimBlocked: provider.BlockCurrentState}, nil
		}
	}
	if !sameWire(baseline, current) || baseline.Revision == math.MaxInt64 {
		return provider.ClaimOptions{NewClaimBlocked: provider.BlockStaleBaseSnapshot}, nil
	}
	return provider.ClaimOptions{}, nil
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func participantWriteClaim(record provider.OperationRecord) (provider.OperationRecord, error) {
	data := provider.OperationData(record)
	if !boundCancellationClaim(data.ParticipantResult) {
		data.ParticipantResult = nil
	}
	data.ResultHistoryHeads = nil
	if updateErr := setField(&data.Status.State, stateRunning); updateErr != nil {
		return nil, updateErr
	}
	if updateErr := setField(&data.Status.Diagnostics, []portableDiagnostic{}); updateErr != nil {
		return nil, updateErr
	}
	if updateErr := setField(&data.Status.ChangedAddresses, []string{}); updateErr != nil {
		return nil, updateErr
	}
	return provider.NewOperationRecord(data)
}

func (p *runtimeOwner) publishParticipantWrite(ctx context.Context, transition provider.Transition) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), p.supervision.Commit)
	defer cancel()
	next, err := storeCall(ctx, p, func(ctx context.Context) (provider.SnapshotState, error) {
		return p.store.CommitParticipantTransition(ctx, transition)
	})
	expected := provider.SnapshotState{Snapshot: transition.Snapshot, Revision: transition.ExpectedRevision + 1}
	if err == nil && sameWire(next, expected) && ctx.Err() == nil {
		return nil
	}
	if _, confirmed := p.confirmCommit(ctx, expected, transition.Record, transition.Audit); confirmed {
		return nil
	}
	p.poisoned.Store(true)
	return fault.New(fault.EvidenceIntegrity, "runtime-participant-commit-unverified", nil)
}

// unverifiedAdmission settles a participant control operation whose request
// or result the runtime could not admit at the committed cut. The location
// is a dotted runtime address; the finding carries it as one pointer token.
func unverifiedAdmission(state, location string) settlement {
	return settlement{state: state, diagnostics: []portableDiagnostic{{
		Code: admissionUnverified, Domain: runtimeDomain, Address: pointerAddress(location), Message: admissionUnverifiedMessage, Severity: severityError,
	}}}
}
