package control

import (
	"testing"

	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

func TestParticipantServiceScopesHistoryToTheRequestedEpisode(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participants.blue.rl"
	actor := policyTestIdentity{startupIdentity("operator"), participant, "controller"}
	initializeParticipantProjectionEpisode(t, owner, actor, participant, "ep-history-first")
	terminate, err := ParticipantCommand(ParticipantCommandInput{Terminate: &runtimecontract.EpisodeTerminateRequest{
		ParticipantAddress: participant, TerminalReason: "completed",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, transitionErr := owner.TransitionParticipant(t.Context(), actor, ParticipantTransition{ParticipantAddress: participant, Command: terminate}); transitionErr != nil {
		t.Fatal(transitionErr)
	}
	restart, err := ParticipantCommand(ParticipantCommandInput{Restart: &runtimecontract.EpisodeRestartRequest{
		ParticipantAddress: participant, EpisodeID: new("ep-history-current"), Reason: "next episode",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, transitionErr := owner.TransitionParticipant(t.Context(), actor, ParticipantTransition{ParticipantAddress: participant, Command: restart}); transitionErr != nil {
		t.Fatal(transitionErr)
	}
	service, err := ParticipantServiceFor(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkScopedEpisodeReads(t, service, actor, participant, store.snapshot.Revision)
}

func checkScopedEpisodeReads(t *testing.T, service ParticipantService, actor Identity, participant string, revision int64) {
	t.Helper()
	ctx := t.Context()
	first, observed, err := service.ReadHistory(ctx, actor, participant, "ep-history-first", ParticipantViewScope{})
	if err != nil || first == nil || observed != revision {
		t.Fatalf("read the archived episode at revision %d: %v", observed, err)
	}
	current, _, err := service.ReadHistory(ctx, actor, participant, "ep-history-current", ParticipantViewScope{})
	if err != nil || current == nil || sameWire(current.EpisodeHistory, first.EpisodeHistory) {
		t.Fatalf("episode reads did not use separate prefixes: %v", err)
	}
	if absent, missingRevision, readErr := service.ReadHistory(ctx, actor, participant, "ep-absent", ParticipantViewScope{}); readErr != nil || absent != nil || missingRevision != revision {
		t.Fatalf("unknown episode returned data or an erroneous revision: %d, %v", missingRevision, readErr)
	}
	if _, _, readErr := service.ReadHistory(ctx, actor, participant, "", ParticipantViewScope{}); readErr == nil {
		t.Fatal("missing history episode was accepted")
	}
	if _, _, readErr := service.ReadContext(ctx, actor, participant, ParticipantContextRequest{ViewRef: "context-read", DerivedFromRefs: []string{""}}, ParticipantViewScope{}); readErr == nil {
		t.Fatal("malformed derivation reference was accepted")
	}
	context, observed, err := service.ReadContext(ctx, actor, participant, ParticipantContextRequest{ViewRef: "context-read", EpisodeID: "ep-history-first",
		DerivedFromRefs: []string{"derived:source"}, DerivationBasisRef: "basis:read", PayloadRef: "payload:read"}, ParticipantViewScope{})
	if err != nil || context == nil || observed != revision {
		t.Fatalf("read context derived from an archived episode: %v", err)
	}
}
