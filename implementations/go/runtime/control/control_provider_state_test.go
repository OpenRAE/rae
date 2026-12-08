package control

import (
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const providerStateTestParticipant = "participants.student"

func TestRuntimeControlProviderStateRetainsOneTip(t *testing.T) {
	owner, store := emptyOwner(t)
	stage, _, _ := controlReferenceStages(t, owner)
	context := controlChild(stage.document, keyContext)
	state := controlIndexedRows(context["provider_states"], keyInstanceID)["influence"]
	scope := controlChild(stage.bindings["influence"], "state_scope")
	initial := state["state"]
	next := witnessReference("provider-state", "state-next", controlWitnessDigest)
	final := witnessReference("provider-state", "state-final", controlWitnessDigest)
	base := store.snapshot.Snapshot
	retainProviderStateProposal(t, &base, stage.document, "state-change-1", scope, initial, next)

	if err := checkRetainedControlStates(base, stage.document); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("read at an old state after a committed update: %v", err)
	}
	state["state"] = next
	if err := checkRetainedControlStates(base, stage.document); err != nil {
		t.Fatalf("read at the current state: %v", err)
	}
	for _, test := range []struct {
		name          string
		before, after any
		conflict      bool
	}{
		{"next state", next, final, false},
		{"exact replay", initial, next, false},
		{"different result from committed predecessor", initial, final, true},
		{"returns to a consumed state", next, initial, true},
		{"joins a committed result", final, next, true},
		{"starts a second chain", final, witnessReference("provider-state", "state-fork", controlWitnessDigest), true},
	} {
		t.Run(test.name, func(t *testing.T) {
			proposals := []any{providerStateTestProposal(scope, test.before, test.after)}
			next := controlV2Record{document: map[string]any{"state_proposals": proposals}}
			err := checkControlStateExtension(base, stage.document, next)
			if errors.Is(err, provider.ErrConflict) != test.conflict || !test.conflict && err != nil {
				t.Fatalf("commit state update, want conflict %t, got %v", test.conflict, err)
			}
		})
	}
}

func TestRuntimeControlProviderStateFollowsSharingScope(t *testing.T) {
	owner, store := emptyOwner(t)
	stage, _, _ := controlReferenceStages(t, owner)
	context := controlChild(stage.document, keyContext)
	state := controlIndexedRows(context["provider_states"], keyInstanceID)["influence"]
	scope := controlChild(stage.bindings["influence"], "state_scope")
	peer := maps.Clone(stage.document)
	peerContext := maps.Clone(context)
	peer[keyContext] = peerContext
	for _, test := range []struct {
		sharing, participant, episode string
		conflict                      bool
	}{
		{"episode", providerStateTestParticipant, "episode-next", false},
		{"episode", "participants.other", "episode-1", false},
		{"participant", providerStateTestParticipant, "episode-next", true},
		{"participant", "participants.other", "episode-1", false},
		{"run", "participants.other", "episode-next", true},
	} {
		scope["sharing"] = test.sharing
		peerContext[keyParticipantAddress], peerContext[keyEpisodeID] = test.participant, test.episode
		snapshot := store.snapshot.Snapshot
		retainProviderStateProposal(t, &snapshot, stage.document, "shared-state-change", scope, state["state"],
			witnessReference("provider-state", "state-shared", controlWitnessDigest))
		err := checkRetainedControlStates(snapshot, peer)
		if errors.Is(err, provider.ErrConflict) != test.conflict || !test.conflict && err != nil {
			t.Errorf("%s state read by %s in %s, want conflict %t, got %v", test.sharing, test.participant, test.episode, test.conflict, err)
		}
	}
}

func TestRuntimeControlProviderStateRefusesCorruptRetainedChanges(t *testing.T) {
	owner, store := emptyOwner(t)
	stage, _, _ := controlReferenceStages(t, owner)
	context := controlChild(stage.document, keyContext)
	state := controlIndexedRows(context["provider_states"], keyInstanceID)["influence"]
	scope := controlChild(stage.bindings["influence"], "state_scope")
	for _, test := range []struct {
		name, field string
		value       json.RawMessage
	}{
		{"malformed proposals", "state_proposals", json.RawMessage(`{"scope":"invalid"}`)},
		{"malformed request", keyRequest, json.RawMessage(`[]`)},
		{"unrecognized state scope", "state_proposals", marshalControlWitness([]any{providerStateTestProposal(map[string]any{"sharing": "arbitrary"}, state["state"], state["state"])})},
	} {
		t.Run(test.name, func(t *testing.T) {
			snapshot := store.snapshot.Snapshot
			retainProviderStateProposal(t, &snapshot, stage.document, "state-proposal", scope, state["state"], witnessReference("provider-state", "state-next", controlWitnessDigest))
			histories, _ := snapshot.ParticipantControlEvaluationHistory.Value()
			histories[providerStateTestParticipant][0][test.field] = test.value
			if err := setField(&snapshot.ParticipantControlEvaluationHistory, histories); err != nil {
				t.Fatal(err)
			}
			if err := checkRetainedControlStates(snapshot, stage.document); err == nil {
				t.Fatal("an unreadable state change supplied a provider tip")
			}
		})
	}
}

func providerStateTestProposal(scope map[string]any, before, after any) map[string]any {
	return map[string]any{"scope": scope, "before": before, "after": after}
}

func retainProviderStateProposal(t *testing.T, snapshot *binding.RuntimeSnapshotV1, request map[string]any, id string, scope map[string]any, before, after any) {
	t.Helper()
	row := map[string]json.RawMessage{
		keyEvaluationID:   marshalControlWitness(id),
		keySchemaVersion:  marshalControlWitness(controlEvaluationV2Wire),
		keyRequest:        marshalControlWitness(request),
		"state_proposals": marshalControlWitness([]any{providerStateTestProposal(scope, before, after)}),
	}
	if err := appendLiveControlEvaluation(snapshot, providerStateTestParticipant, row); err != nil {
		t.Fatal(err)
	}
}
