package conformance

import (
	"encoding/json"
	"os"
	"testing"
)

type crossingReference struct {
	records, subjects, policies [][]byte
	evidence, authority         []string
}

func (w crossingReference) CrossingOccurrences() [][]byte   { return w.records }
func (w crossingReference) CrossingSubjects() [][]byte      { return w.subjects }
func (w crossingReference) CrossingPolicies() [][]byte      { return w.policies }
func (w crossingReference) CrossingEvidenceRefs() []string  { return w.evidence }
func (w crossingReference) CrossingAuthorityRefs() []string { return w.authority }
func TestLiveCrossingValidationRequiresTrustedEvidence(t *testing.T) {
	raw, err := os.ReadFile("../../../../contracts/fixtures/participant-runtime/participant-crossing-occurrence-v1/valid/request.json")
	if err != nil {
		t.Fatal(err)
	}
	var record map[string]any
	if err = json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	occurrence := mapValue(record, "occurrence")
	subject, err := json.Marshal(occurrence["subject"])
	if err != nil {
		t.Fatal(err)
	}
	policy, err := json.Marshal(occurrence["policy"])
	if err != nil {
		t.Fatal(err)
	}
	witness := crossingReference{records: [][]byte{raw}, subjects: [][]byte{subject}, policies: [][]byte{policy}, evidence: []string{"evidence:crossing-1", "evidence-requirement:crossing-decision"}, authority: []string{"authority:red-team"}}
	if err = validateCrossings(witness.records, witness); err != nil {
		t.Fatal(err)
	}
	witness.evidence = nil
	if err = validateCrossings(witness.records, witness); err == nil {
		t.Fatal("a structurally valid crossing with no trusted evidence passed")
	}
	witness.evidence = []string{"evidence:crossing-1", "evidence-requirement:crossing-decision"}
	witness.authority = nil
	if err = validateCrossings(witness.records, witness); err == nil {
		t.Fatal("a crossing with no trusted authority passed")
	}
}
