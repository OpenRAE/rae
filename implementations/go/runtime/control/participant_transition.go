package control

import (
	"context"
	"encoding/json"
	"math"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	episodeHistory = "participant_episode_history"
	episodeResults = "participant_episode_results"
)

func (p *runtimeOwner) TransitionParticipant(ctx context.Context, identity Identity, request ParticipantTransition) (binding.OperationReceiptV1, error) {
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
	return p.submitParticipantTransition(ctx, baseline, candidate, address, history, effect)
}

func (p *runtimeOwner) submitParticipantTransition(ctx context.Context, baseline provider.SnapshotState, candidate provider.OperationRecord,
	address, history string, effect effectRequest) (binding.OperationReceiptV1, error) {
	record, _, replay, err := p.claimEffect(ctx, candidate, &effect)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if replay {
		return record.Receipt(), nil
	}
	return p.applyParticipantTransition(ctx, baseline, record, address, history, effect)
}

func (p *runtimeOwner) applyParticipantTransition(ctx context.Context, baseline provider.SnapshotState, record provider.OperationRecord,
	address, history string, effect effectRequest) (binding.OperationReceiptV1, error) {
	outcome := p.executeEffect(ctx, baseline.Snapshot, effect)
	var proof json.RawMessage
	if history == episodeHistory && outcome.applied != nil && outcome.applied.Success && scopedEpisodeChange(baseline.Snapshot, outcome.applied.Snapshot, address, outcome.applied.ChangedAddresses) {
		var err error
		proof, err = p.episodeControlProof(ctx, baseline.Snapshot, outcome.applied.Snapshot, address)
		if err != nil {
			outcome = effectRefusal(stateIndeterminate, "participant-policy-admission-failed", "The runtime could not admit the new episode control policy.")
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
	kind, arguments, callback := p.episodeCommand(input)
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
			keyAction: action, "request_commitment": intent.valueFree,
		})
	}
	return claim, intent, err
}

func (p *runtimeOwner) episodeCommand(input ParticipantCommandInput) (string, any, applyEffect) {
	runtime := p.target.components.Participant
	switch {
	case input.Initialize != nil:
		request := *input.Initialize
		arguments := map[string]any{keyParticipantAddress: request.ParticipantAddress, keyEpisodeID: request.EpisodeID}
		return "initialize", arguments, func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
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
	document, err := transportObject(snapshot)
	if err != nil {
		return nil, err
	}
	heads := make(map[string]*string, 5)
	for _, name := range []string{episodeHistory, behaviorHistory, "participant_control_history",
		"participant_control_evaluation_history", "participant_crossing_history"} {
		streams, _ := document[name].(map[string]any)
		stream, _ := streams[address].([]any)
		key := name + ":" + address
		heads[key] = nil
		if len(stream) == 0 {
			continue
		}
		last, _ := stream[len(stream)-1].(map[string]any)
		id, _ := last["event_id"].(string)
		if id == "" {
			id, _ = last["evaluation_id"].(string)
		}
		if id == "" {
			raw, err := json.Marshal(last)
			if err != nil {
				return nil, err
			}
			canonical, err := canonjson.Sorted(raw, true)
			if err != nil {
				return nil, err
			}
			id = digest.SHA256(canonical)
		}
		heads[key] = &id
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
