package control

import (
	"testing"

	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

func TestScheduledOutcomeAcceptsPublishedNestedDefaultsAndRefusesChangedEvidence(t *testing.T) {
	_, fixture, _ := temporalOwner(t, "deadline-met")
	input, err := runtimecontract.ParticipantActionInputFor(fixture.request)
	if err != nil {
		t.Fatal(err)
	}
	doc := passDocument(t, fixture.reference.Native)
	history := schedulingObjects(asObject(doc["participant_behavior_history"])[input.ParticipantAddress])
	event := history[len(history)-1]
	outcome, err := transportObject(fixture.outcome.Document())
	if err != nil {
		t.Fatal(err)
	}
	proofs := schedulingObjects(outcome["temporal_evidence"])
	if len(proofs) != 1 {
		t.Fatal("independent deadline evidence is missing")
	}
	proof := proofs[0]
	proof["evidence_mode"] = "event"
	proof["coverage"] = []any{}
	coordinate := asObject(proof["coordinate"])
	coordinate["segment"], coordinate["microstep"] = 0, 0
	asObject(asObject(proof["context"])["binding"])["profile"] = "participant-shared-time/v1"
	if !observedOutcomeMatches(event, input, outcome) {
		t.Fatal("published nested defaults changed the admitted outcome")
	}
	coordinate["tick"] = 100
	if observedOutcomeMatches(event, input, outcome) {
		t.Fatal("changed native temporal evidence matched the committed history")
	}
}
