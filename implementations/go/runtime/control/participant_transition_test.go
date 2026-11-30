package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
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
