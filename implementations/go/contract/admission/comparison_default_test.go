package admission

import (
	"encoding/json"
	"os"
	"testing"
)

// The published schema gives artifact_kind a default in a scenario coordinate.
// A document that omits the field is valid, as in the recorded reference.
func TestScenarioCoordinateUsesThePublishedKindDefault(t *testing.T) {
	t.Parallel()
	owner := boundTestOwner(t)
	raw, err := os.ReadFile("../../../../contracts/fixtures/authoring-adapters/authoring-adapter-comparison-v1/valid/reference.json")
	if err != nil {
		t.Fatal(err)
	}
	for kind, valid := range map[string]bool{"": true, "scenario": true, "module": false} {
		var document map[string]any
		if err := json.Unmarshal(raw, &document); err != nil {
			t.Fatal(err)
		}
		coordinate := object(at(document, "right", "artifact_coordinate"))
		coordinate["artifact_kind"] = kind
		if kind == "" {
			delete(coordinate, "artifact_kind")
		}
		data, err := json.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		if err := owner.CheckPortable("authoring-adapter-comparison-v1", data, difficultyLimits()); (err == nil) != valid {
			t.Errorf("kind %q: %v; want valid %t", kind, err, valid)
		}
	}
}
