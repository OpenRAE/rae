package control

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const acceptedHandoffFixture = "../../../../contracts/fixtures/participant-runtime/participant-control-occurrence-v2/valid/accepted-handoff.json"

func TestRuntimeDeliveryPinsAcceptedHandoffInMixedOccurrenceHistory(t *testing.T) {
	var accepted, rejected, legacyJSON json.RawMessage
	readMaterializationFixture(t, acceptedHandoffFixture, &accepted)
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-occurrence-v2/valid/rejected-stale-state.json", &rejected)
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-occurrence-v1/valid/proposal.json", &legacyJSON)
	var handoff binding.ParticipantControlOccurrenceV2
	if err := json.Unmarshal(accepted, &handoff); err != nil {
		t.Fatal(err)
	}
	legacy, err := transportObject(legacyJSON)
	if err != nil {
		t.Fatal(err)
	}
	participant, _ := handoff.ParticipantAddress.Value()
	legacy["participant_address"], legacy["episode_id"] = participant, "older-episode"
	history := []json.RawMessage{marshalControlWitness(legacy), accepted, rejected}
	snapshot, application := deliveryControlFixture(t, handoff, accepted)
	if setErr := setField(&snapshot.ParticipantControlHistory, map[string][]json.RawMessage{participant: history}); setErr != nil {
		t.Fatal(setErr)
	}
	_, retained, err := deliveryControlOccurrence(snapshot, application)
	if err != nil || !sameWire(retained, accepted) {
		t.Fatalf("the mixed history lost the exact accepted handoff: %v", err)
	}

	for _, candidate := range []struct {
		name, episode string
		row           json.RawMessage
		revision      int
	}{
		{"legacy episode", "older-episode", history[0], 1},
		{"rejected handoff", "episode-1", rejected, 2},
		{"incorrect revision", "episode-1", accepted, 2},
		{"incorrect episode", "older-episode", accepted, 1},
	} {
		t.Run(candidate.name, func(t *testing.T) {
			checkMixedOccurrenceRefusal(t, snapshot, application, candidate.row, candidate.episode, candidate.revision)
		})
	}
	t.Run("incorrect participant", func(t *testing.T) {
		const foreign = "participant.behavior.other"
		if setErr := setField(&snapshot.ParticipantControlHistory, map[string][]json.RawMessage{foreign: history}); setErr != nil {
			t.Fatal(setErr)
		}
		if setErr := setField(&application.ParticipantAddress, foreign); setErr != nil {
			t.Fatal(setErr)
		}
		checkMixedOccurrenceRefusal(t, snapshot, application, accepted, "episode-1", 1)
	})
}

func checkMixedOccurrenceRefusal(t *testing.T, snapshot binding.RuntimeSnapshotV1, request binding.ParticipantInjectApplicationV1,
	raw json.RawMessage, episode string, revision int) {
	t.Helper()
	fields, err := transportObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := commitmentOf(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := setField(&request.Control, map[string]any{"event_id": fields["event_id"], "occurrence_revision": revision, "digest": digest}); err != nil {
		t.Fatal(err)
	}
	if err := setField(&request.EpisodeId, episode); err != nil {
		t.Fatal(err)
	}
	if _, _, err := deliveryControlOccurrence(snapshot, request); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("delivery used an unauthorized control occurrence: %v", err)
	}
}

// The released final-sink relation admits v1 incumbent controls. A v2 row in
// the supplied history must never acquire authority through that v1 contract.
func TestRuntimeFinalSinkRefusesUnverifiedV2ControlHistory(t *testing.T) {
	owner, _ := emptyOwner(t)
	var golden flowSinkEvidenceFixture
	readMaterializationFixture(t, "../../contract/admission/testdata/flow-resolution.json", &golden)
	witness := flowSinkWitness(t, owner, golden)
	if _, err := owner.admitFlowSinkRelation(t.Context(), FlowSinkResolution{golden.Relation, witness}); err != nil {
		t.Fatalf("reference v1 flow relation was refused: %v", err)
	}
	var v2 json.RawMessage
	readMaterializationFixture(t, acceptedHandoffFixture, &v2)
	witness.records = append(witness.records, v2)
	if admitted, err := owner.admitFlowSinkRelation(t.Context(), FlowSinkResolution{golden.Relation, witness}); err == nil || admitted.DocumentId.Present() {
		t.Fatalf("final sink treated a v2 control record as v1 authority: %v", err)
	}
}
