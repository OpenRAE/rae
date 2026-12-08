package control

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeControlEvaluationHistoryStopsAtItsRecordLimit(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	evaluation := map[string]json.RawMessage{keyEvaluationID: json.RawMessage(`"prior-evaluation"`)}
	setup := make([]map[string]json.RawMessage, 0, 4097)
	for range 4095 {
		setup = append(setup, evaluation)
	}
	snapshot := &store.snapshot.Snapshot
	if err := setField(&snapshot.ParticipantControlEvaluationHistory, map[string][]map[string]json.RawMessage{participant: setup}); err != nil {
		t.Fatal(err)
	}
	if err := appendLiveControlEvaluation(snapshot, participant, evaluation); err != nil {
		t.Fatalf("the last permitted row did not fit: %v", err)
	}
	before := *snapshot
	if err := appendLiveControlEvaluation(snapshot, participant, evaluation); !errors.Is(err, provider.ErrConflict) || !sameWire(*snapshot, before) {
		t.Fatalf("an extra evaluation changed the bounded history: %v", err)
	}
	if liveControlAttemptAvailable(*snapshot, participant, map[string]any{"attempt": json.Number("1")}, true) {
		t.Fatal("live evaluation attempted to exceed its participant bound")
	}
	setup = append(setup, evaluation, evaluation)
	if err := setField(&snapshot.ParticipantControlEvaluationHistory, map[string][]map[string]json.RawMessage{participant: setup}); err != nil {
		t.Fatal(err)
	}
	resolver := &controlStageFixture{}
	owner.participantControl = &participantControlInstallation{input: ControlInstallation{ResolverV2: resolver}}
	owner.store = unavailableEffectsLedger{AtomicStore: store, outage: errors.New("over-limit drain called LoadRecords")}
	results, dispatchErr := owner.DispatchParticipantControlEffects(t.Context(), actor, participant)
	owner.store = store
	if !errors.Is(dispatchErr, provider.ErrConflict) || len(results) != 0 {
		t.Fatalf("effect dispatch processed an over-limit history: %v, %v", results, dispatchErr)
	}
	if err := owner.verifyControlHistories(t.Context(), *snapshot, store.records); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("startup reopened an over-limit history: %v", err)
	}
}
