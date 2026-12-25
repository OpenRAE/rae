package processor

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"testing"
)

func TestParticipantEventReferencesMatchTheReference(t *testing.T) {
	file, err := os.Open("testdata/participant-event-references.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	reader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		Domain    string          `json:"domain"`
		Event     json.RawMessage `json:"event"`
		Reference string          `json:"reference"`
	}
	if err := json.NewDecoder(reader).Decode(&vectors); err != nil {
		t.Fatal(err)
	}
	domains := map[string]int{}
	for index, vector := range vectors {
		domains[vector.Domain]++
		if got, err := participantEventReference(vector.Domain, vector.Event); err != nil || got != vector.Reference {
			t.Errorf("event %d has reference %s, want %s: %v\n%s", index, got, vector.Reference, err, vector.Event)
		}
	}
	if domains["behavior"] < 100 || domains["episode"] < 50 {
		t.Fatalf("too few event vectors: %v", domains)
	}
}

func TestResolvedDecisionAnchorsMatchTheReference(t *testing.T) {
	for _, name := range []string{"direct", "later"} {
		t.Run(name, func(t *testing.T) {
			c := newAuthoredProjection(t, name)
			surface, err := decisionObject(c.reference.Surface)
			if err != nil {
				t.Fatal(err)
			}
			want := decisionChild(decisionChild(surface, "assurance"), "derivation_anchor")
			provenance := decisionStrings(want["provenance_refs"])
			request := DecisionAnchorRequest{ParticipantAddress: decisionFixtureParticipant, EpisodeID: "episode-1", DecisionEpoch: decisionInteger(want["decision_epoch"]),
				EvidenceRefs: decisionStrings(want["evidence_refs"]), ProvenanceRefs: provenance[:len(provenance)-1]}
			raw, err := ResolveParticipantDecisionAnchor(c.model, c.reference.Snapshot, request)
			if err != nil {
				t.Fatal(err)
			}
			got, err := decisionObject(raw)
			if err != nil || !sameDecisionObject(got, want) {
				t.Fatalf("anchor differs from the reference: %s", raw)
			}
			requireAnchorRefusals(t, c, request)
			if _, err := ResolveParticipantDecisionAnchor(nil, c.reference.Snapshot, request); err == nil {
				t.Error("resolved an anchor without a compiled model")
			}
		})
	}
}

func requireAnchorRefusals(t *testing.T, c authoredProjectionCase, request DecisionAnchorRequest) {
	t.Helper()
	for defect, change := range map[string]func(*DecisionAnchorRequest){
		"other participant": func(r *DecisionAnchorRequest) { r.ParticipantAddress = "participant.behavior.other" },
		"other episode":     func(r *DecisionAnchorRequest) { r.EpisodeID = "episode-2" },
		"other epoch":       func(r *DecisionAnchorRequest) { r.DecisionEpoch++ },
		"negative epoch":    func(r *DecisionAnchorRequest) { r.DecisionEpoch = -1 },
		"no evidence":       func(r *DecisionAnchorRequest) { r.EvidenceRefs = nil },
	} {
		changed := request
		change(&changed)
		if _, err := ResolveParticipantDecisionAnchor(c.model, c.reference.Snapshot, changed); err == nil {
			t.Errorf("%s: resolved an anchor", defect)
		}
	}
}
