package provider

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestRetainedInjectEvidenceContentLimits(t *testing.T) {
	const artifactID = "report"
	limited := make(map[string][]byte, 32)
	for i := range 32 {
		limited[artifactID+"-"+strconv.Itoa(i)] = []byte{}
	}
	if !boundedInjectContents(limited) {
		t.Fatal("the runtime refused exactly 32 bounded artifacts")
	}
	limited["one-more"] = []byte{}
	for _, row := range []struct {
		name     string
		contents map[string][]byte
		want     bool
	}{
		{"empty content", map[string][]byte{artifactID: {}}, true},
		{"maximum byte size", map[string][]byte{artifactID: make([]byte, 65_536)}, true},
		{"maximum identifier length", map[string][]byte{strings.Repeat("x", 64): {}}, true},
		{"no artifacts", map[string][]byte{}, false},
		{"too many artifacts", limited, false},
		{"missing bytes", map[string][]byte{artifactID: nil}, false},
		{"oversized content", map[string][]byte{artifactID: make([]byte, 65_537)}, false},
		{"oversized identifier", map[string][]byte{strings.Repeat("x", 65): {}}, false},
		{"invalid identifier", map[string][]byte{"Report": {}}, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			if accepted := boundedInjectContents(row.contents); accepted != row.want {
				t.Fatalf("artifact collection accepted=%t, want %t", accepted, row.want)
			}
		})
	}
}

func TestRetainedInjectEvidenceRequiresAtLeastOneExactReference(t *testing.T) {
	const fixture = "../../../../contracts/fixtures/associated-artifacts/associated-artifact-manifest-v1/valid/scenario.json"
	raw, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	var manifest binding.AssociatedArtifactManifestV1
	if err = json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	encoded, err := canonical(manifest)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := manifest.ManifestId.Value()
	exact := injectEvidenceReference{associatedManifestContract, id, digest.SHA256(encoded)}
	foreign := exact
	foreign.ID = "different-artifact"
	for _, row := range []struct {
		name               string
		result             *injectEvidenceReference
		effects, readbacks []injectEvidenceReference
		want               bool
	}{
		{name: "result only", result: &exact, want: true},
		{name: "outcome effect only", effects: []injectEvidenceReference{exact}, want: true},
		{name: "binding readback only", readbacks: []injectEvidenceReference{exact}, want: true},
		{name: "no references"},
		{name: "foreign outcome effect", result: &exact, effects: []injectEvidenceReference{foreign}},
		{name: "foreign binding readback", result: &exact, readbacks: []injectEvidenceReference{foreign}},
	} {
		t.Run(row.name, func(t *testing.T) {
			outcome := injectReferenceOutcome(t, row.result, row.effects, row.readbacks)
			if err := validateInjectEvidenceReferences(manifest, outcome, stateSucceeded); (err == nil) != row.want {
				t.Fatalf("outcome accepted=%t, want %t: %v", err == nil, row.want, err)
			}
		})
	}
}

func injectReferenceOutcome(t *testing.T, result *injectEvidenceReference, effects, readbacks []injectEvidenceReference) binding.InjectOccurrenceOutcomeV1 {
	t.Helper()
	rows := make([]map[string]any, 0, len(readbacks))
	for _, reference := range readbacks {
		rows = append(rows, map[string]any{"readback": reference})
	}
	message := map[string]any{"proposed_state": stateSucceeded, "result": result, "effects": map[string]any{"evidence_refs": effects}}
	encoded, err := json.Marshal(map[string]any{"bindings": rows, "response": map[string]any{"message": message}})
	if err != nil {
		t.Fatal(err)
	}
	var outcome binding.InjectOccurrenceOutcomeV1
	if err := json.Unmarshal(encoded, &outcome); err != nil {
		t.Fatal(err)
	}
	return outcome
}
