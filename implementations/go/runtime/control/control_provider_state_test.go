package control

import (
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const providerStateTestParticipant = "participants.student"

const providerStatePeer = "participant.behavior.blue-agent"

func TestRuntimeControlProviderStateSharingAcrossPublicIngress(t *testing.T) {
	for _, test := range []struct {
		sharing, peerState string
		backendCalls       int
	}{
		{"run", stateFailed, 1},
		{"participant", stateSucceeded, 2},
	} {
		t.Run(test.sharing, func(t *testing.T) {
			owner := governedProductionTestOwner(t)
			first, request, policy, backend := prepareGovernedTestAction(t, owner, "", nil)
			owner.crossing = &disjointCrossingPolicy{governedTestPolicy: policy}
			peer, peerRequest := prepareProviderStatePeer(t, owner, first, request)
			resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{
				retainMonitorResult: true,
				stateProposals:      map[string]string{"fact": "state-tentative"},
				configureStages: func(stage *controlStageCut, _ *controlStageFixture) {
					configureProviderSharing(stage, test.sharing)
				},
			})
			close(resolver.release)
			checkGovernedStateAdmission(t, owner, first, request, stateSucceeded)
			firstHistory := providerEvaluationHistory(t, owner)[governedTestParticipant]
			checkProposedProviderState(t, firstHistory)
			retained := marshalControlWitness(firstHistory)
			calls := len(resolver.calls)
			resolver.release = nil
			resolver.beforeRequestAdmission = func(request map[string]any) {
				cut := controlChild(request, keyContext)
				cut[keyParticipantAddress], cut["trigger_root"] = providerStatePeer, peerRequest.IdempotencyKey
			}
			checkGovernedStateAdmission(t, owner, peer, peerRequest, test.peerState)
			checkProviderSharingOutcome(t, owner, resolver, retained, calls, backend.calls, test.backendCalls)
		})
	}
}

func configureProviderSharing(stage *controlStageCut, sharing string) {
	for _, binding := range stage.bindings {
		controlChild(binding, "state_scope")["sharing"] = sharing
		rows := controlList(binding["applicability"])
		first, _ := rows[0].(map[string]any)
		peer := maps.Clone(first)
		peer[keyParticipantAddress] = providerStatePeer
		binding["applicability"] = append(rows, peer)
	}
}

func prepareProviderStatePeer(t *testing.T, owner *runtimeOwner, identity governedTestIdentity, request Request) (governedTestIdentity, Request) {
	t.Helper()
	owner.participantModel = compiledParticipantFixture(t, "compiled-participant-reference-2.json", "participant_behavior_runtime_carries_act607_authority_scope_metadata", func(source map[string]any) {
		agents := controlChild(source, "agents")
		agents["blue-agent"] = agents["red-agent"]
		spec := controlChild(controlChild(source, "behavior_specifications"), "red-scan-behavior")
		spec["participant_refs"] = []any{"red-agent", "blue-agent"}
	})
	identity.participant = providerStatePeer
	initialize, err := ParticipantCommand(ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{
		ParticipantAddress: providerStatePeer, EpisodeID: new("episode:governed"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, submitErr := owner.Submit(t.Context(), identity, Request{Command: initialize}); submitErr != nil {
		t.Fatal(submitErr)
	}
	action, ok := request.Command.(governedParticipantActionCommand)
	if !ok {
		t.Fatal("expected the governed action fixture")
	}
	input, err := runtimecontract.ParticipantActionInputFor(action.action)
	if err != nil {
		t.Fatal(err)
	}
	selection, _ := input.ImplementationSelection.Document().(map[string]any)
	selection[keyParticipantAddress] = providerStatePeer
	input.ImplementationSelection, err = admission.AdmitFragment(owner.validator, admission.ParticipantImplementationSelection, selection, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	input.ParticipantAddress = providerStatePeer
	bound, err := runtimecontract.BindParticipantAction(input)
	if err != nil {
		t.Fatal(err)
	}
	request.Command, err = GovernedParticipantActionCommand(bound, action.evidence)
	if err != nil {
		t.Fatal(err)
	}
	request.IdempotencyKey = "shared-state-peer"
	return identity, request
}

func checkGovernedStateAdmission(t *testing.T, owner *runtimeOwner, actor governedTestIdentity, request Request, expected string) {
	t.Helper()
	receipt, err := owner.Submit(t.Context(), actor, request)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	status, err := owner.Operation(t.Context(), actor, id)
	state, _ := status.State.Value()
	if err != nil || string(state) != expected {
		t.Fatalf("%s admission state = %q, want %q: %v", actor.participant, state, expected, err)
	}
}

func checkProviderSharingOutcome(t *testing.T, owner *runtimeOwner, resolver *liveAdviceFixture, retained json.RawMessage, firstCalls, calls, expected int) {
	t.Helper()
	history := providerEvaluationHistory(t, owner)
	current := json.RawMessage(marshalControlWitness(history[governedTestParticipant]))
	if calls != expected || len(history[providerStatePeer]) != expected-1 || !sameWire(retained, current) ||
		len(resolver.calls) != firstCalls*expected {
		t.Fatalf("sharing changed the retained first evaluation or produced the wrong counts: %d dispatches, %d peer records, %d provider calls",
			calls, len(history[providerStatePeer]), len(resolver.calls))
	}
	if expected == 2 {
		checkProposedProviderState(t, history[providerStatePeer])
	}
	resolved, err := transportObject(json.RawMessage(resolver.witness.snapshot.AdmittedRequest))
	if err != nil {
		t.Fatal(err)
	}
	cut := controlChild(resolved, keyContext)
	pinned := controlIndexedRows(cut["provider_states"], keyInstanceID)["influence"]
	if cut[keyParticipantAddress] != providerStatePeer || controlChild(pinned, "state")["ref"] != "state-1" {
		t.Fatal("the second participant did not present the original provider-state reference")
	}
}

func providerEvaluationHistory(t *testing.T, owner *runtimeOwner) map[string][]map[string]json.RawMessage {
	t.Helper()
	snapshot, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	history, _ := snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	return history
}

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
				t.Fatalf("commit state update got %v, want conflict %t", err, test.conflict)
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
			t.Errorf("%s state read by %s in %s got %v, want conflict %t", test.sharing, test.participant, test.episode, err, test.conflict)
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
