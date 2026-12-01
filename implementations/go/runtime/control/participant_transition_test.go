package control

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func (s *startupStore) CommitParticipantTransition(ctx context.Context, transition provider.Transition) (provider.SnapshotState, error) {
	heads, err := participantHistoryHeads(s.snapshot.Snapshot, transition.ParticipantAddress)
	if err != nil || !sameWire(heads, transition.ExpectedHistoryHeads) {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	return s.CommitTerminalOperation(ctx, provider.TerminalCommit{
		ExpectedRevision: transition.ExpectedRevision, Record: transition.Record,
		Audit: &transition.Audit, Snapshot: transition.Snapshot, Mode: provider.SnapshotBearing,
	})
}

func TestRuntimeParticipantTransitionChecksTheHistoryCut(t *testing.T) {
	owner, store := emptyOwner(t)
	runtime, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = runtime
	const address = "participant.behavior.agent"
	before, err := participantHistoryHeads(store.snapshot.Snapshot, address)
	if err != nil {
		t.Fatal(err)
	}
	actor := startupIdentity("operator")
	command, err := ParticipantCommand(ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{ParticipantAddress: address}})
	if err != nil {
		t.Fatal(err)
	}
	request := ParticipantTransition{ParticipantAddress: address, Command: command, ExpectedHistoryHeads: before}
	receipt, err := owner.TransitionParticipant(t.Context(), actor, request)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	terminal := store.records[id]
	state, _ := terminal.Status().State.Value()
	after := terminal.ResultHistoryHeads()
	if state != "succeeded" || store.snapshot.Revision != 13 || after[episodeHistory+":"+address] == nil {
		t.Fatalf("terminal episode: %q at revision %d, heads %v", state, store.snapshot.Revision, after)
	}
	request.Command, err = ParticipantCommand(ParticipantCommandInput{Reset: &runtimecontract.EpisodeResetRequest{ParticipantAddress: address, Reason: "requested"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.TransitionParticipant(t.Context(), actor, request); !errors.Is(err, provider.ErrConflict) || store.snapshot.Revision != 13 {
		t.Fatalf("stale history admitted a reset: %v", err)
	}
}

func TestRuntimeParticipantEpisodeReplayBindsAction(t *testing.T) {
	owner, store := emptyOwner(t)
	runtime, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = runtime
	const address, reason = "participant.behavior.agent", "maintenance"
	actor := startupIdentity("operator")
	initialize := ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{ParticipantAddress: address}}
	reset := ParticipantCommandInput{Reset: &runtimecontract.EpisodeResetRequest{ParticipantAddress: address, Reason: reason}}
	restart := ParticipantCommandInput{Restart: &runtimecontract.EpisodeRestartRequest{ParticipantAddress: address, Reason: reason}}
	for _, input := range []ParticipantCommandInput{initialize, reset} {
		command, commandErr := ParticipantCommand(input)
		if commandErr != nil {
			t.Fatal(commandErr)
		}
		key := ""
		if input.Reset != nil {
			key = "maintenance"
		}
		if _, submitErr := owner.Submit(t.Context(), actor, Request{Command: command, IdempotencyKey: key}); submitErr != nil {
			t.Fatal(submitErr)
		}
	}
	revision := store.snapshot.Revision
	command, err := ParticipantCommand(restart)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = owner.Submit(t.Context(), actor, Request{Command: command, IdempotencyKey: "maintenance"}); !errors.Is(err, provider.ErrIdempotencyConflict) || store.snapshot.Revision != revision {
		t.Fatalf("restart reused a reset receipt or changed the snapshot: %v", err)
	}
}

func TestRuntimeParticipantEpisodeRefusalsPreserveTheSnapshot(t *testing.T) {
	owner, store := emptyOwner(t)
	runtime, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = runtime
	const participant = "participant.alice"
	initialize := ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{ParticipantAddress: participant}}
	reset := ParticipantCommandInput{Reset: &runtimecontract.EpisodeResetRequest{ParticipantAddress: participant}}
	terminate := ParticipantCommandInput{Terminate: &runtimecontract.EpisodeTerminateRequest{ParticipantAddress: participant, TerminalReason: "completed"}}
	restart := ParticipantCommandInput{Restart: &runtimecontract.EpisodeRestartRequest{ParticipantAddress: participant}}
	for _, stage := range []struct {
		name, refusal string
		input         ParticipantCommandInput
	}{
		{"initialize", "", initialize},
		{"second initialize", "already has a live episode", initialize},
		{"restart running episode", "cannot restart non-terminated participant", restart},
		{"terminate", "", terminate},
		{"reset terminated episode", "use restart", reset},
		{"second termination", "already terminated", terminate},
		{"restart", "", restart},
	} {
		t.Run(stage.name, func(t *testing.T) {
			checkEpisodeControlOutcome(t, owner, store, stage.input, stage.refusal)
		})
	}
}

func checkEpisodeControlOutcome(t *testing.T, owner *runtimeOwner, store *startupStore, input ParticipantCommandInput, refusal string) {
	t.Helper()
	command, err := ParticipantCommand(input)
	if err != nil {
		t.Fatal(err)
	}
	before, auditCount := store.snapshot, len(store.events)
	actor := startupIdentity("operator")
	receipt, err := owner.Submit(t.Context(), actor, Request{Command: command})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	status, err := owner.Operation(t.Context(), actor, id)
	if err != nil || len(store.events) != auditCount+1 {
		t.Fatalf("operation did not record exactly one settlement: %v", err)
	}
	state, _ := status.State.Value()
	if refusal == "" {
		if state != stateSucceeded || store.snapshot.Revision != before.Revision+1 {
			t.Fatalf("lifecycle transition ended as %q at revision %d", state, store.snapshot.Revision)
		}
		return
	}
	diagnostics, _ := status.Diagnostics.Value()
	matched := false
	for _, row := range diagnostics {
		message, _ := row.Message.Value()
		matched = matched || strings.Contains(message, refusal)
	}
	if state != stateFailed || !sameWire(store.snapshot, before) || !matched {
		t.Fatalf("refusal was not committed without a snapshot change: state %q, diagnostics %v", state, diagnostics)
	}
}

type missingParticipantAuditStore struct {
	*startupStore
}

func (store missingParticipantAuditStore) ReadAudit(context.Context) ([]provider.AuditEvent, error) {
	return nil, nil
}

func TestRuntimeParticipantWriteRequiresCommitEvidence(t *testing.T) {
	t.Run("complete readback", func(t *testing.T) {
		owner, store := emptyOwner(t)
		command := participantInitializationForTest(t, owner)
		store.acknowledge = false
		actor := startupIdentity("operator")
		request := Request{Command: command, IdempotencyKey: "initialize-without-ack"}
		receipt, err := owner.Submit(t.Context(), actor, request)
		if err != nil {
			t.Fatal(err)
		}
		replay, err := owner.Submit(t.Context(), actor, request)
		id, _ := receipt.OperationId.Value()
		state, _ := store.records[id].Status().State.Value()
		if err != nil || !sameCarrier(replay, receipt) || store.snapshot.Revision != 13 || state != stateSucceeded || len(store.events) != 1 {
			t.Fatalf("verified write did not retain one completed transition: %q, %v", state, err)
		}
	})
	t.Run("missing audit", func(t *testing.T) {
		owner, store := emptyOwner(t)
		command := participantInitializationForTest(t, owner)
		store.acknowledge = false
		owner.store = missingParticipantAuditStore{store}
		_, err := owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command})
		category, _ := fault.CategoryOf(err)
		if category != fault.EvidenceIntegrity || !owner.poisoned.Load() {
			t.Fatalf("commit without verifiable audit yielded %v", err)
		}
	})
}

const transitionTestParticipant = "participant.behavior.agent"

//nolint:ireturn // Only the native constructor mints the runtime command.
func participantInitializationForTest(t *testing.T, owner *runtimeOwner) Command {
	t.Helper()
	component, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	command, err := ParticipantCommand(ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{
		ParticipantAddress: transitionTestParticipant,
	}})
	if err != nil {
		t.Fatal(err)
	}
	return command
}

type unrelatedEpisodeOutput struct {
	backend.ParticipantRuntime
}

func (component unrelatedEpisodeOutput) Initialize(ctx context.Context, request runtimecontract.EpisodeInitializeRequest,
	snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	result, err := component.ParticipantRuntime.Initialize(ctx, request, snapshot)
	if err != nil {
		return result, err
	}
	histories, _ := result.Snapshot.ParticipantEpisodeHistory.Value()
	foreign := maps.Clone(histories)
	foreign["participant.behavior.other"] = histories[request.ParticipantAddress]
	return result, setField(&result.Snapshot.ParticipantEpisodeHistory, foreign)
}

func TestRuntimeParticipantEpisodeCannotPublishUnrelatedHistory(t *testing.T) {
	owner, store := emptyOwner(t)
	command := participantInitializationForTest(t, owner)
	owner.target.components.Participant = unrelatedEpisodeOutput{owner.target.components.Participant}
	receipt, err := owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	state, _ := store.records[id].Status().State.Value()
	histories, _ := store.snapshot.Snapshot.ParticipantEpisodeHistory.Value()
	if state != stateIndeterminate || store.snapshot.Revision != 12 || len(histories) != 0 {
		t.Fatalf("out-of-scope episode change yielded state %q and revision %d", state, store.snapshot.Revision)
	}
}

type failedEpisodeProposal struct {
	backend.ParticipantRuntime

	changed bool
}

func (component failedEpisodeProposal) Initialize(ctx context.Context, request runtimecontract.EpisodeInitializeRequest,
	snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	if !component.changed {
		return runtimecontract.ApplyResult{Snapshot: snapshot}, nil
	}
	proposal, err := component.ParticipantRuntime.Initialize(ctx, request, snapshot)
	proposal.Success = false
	return proposal, err
}

func TestRuntimeParticipantFailureDistinguishesUnchangedAndUncertainState(t *testing.T) {
	for _, row := range []struct {
		name, state string
		changed     bool
	}{
		{"unchanged failure", stateFailed, false},
		{"partial transition", stateIndeterminate, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner, store := emptyOwner(t)
			before := store.snapshot
			command := participantInitializationForTest(t, owner)
			owner.target.components.Participant = failedEpisodeProposal{ParticipantRuntime: owner.target.components.Participant, changed: row.changed}
			receipt, err := owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command, IdempotencyKey: "failed-episode"})
			if err != nil {
				t.Fatal(err)
			}
			id, _ := receipt.OperationId.Value()
			record := store.records[id]
			if record == nil {
				t.Fatal("participant failure lost its receipt")
			}
			state, _ := record.Status().State.Value()
			if string(state) != row.state || !sameWire(store.snapshot, before) {
				t.Fatalf("participant failure settled as %q at revision %d", state, store.snapshot.Revision)
			}
		})
	}
}
