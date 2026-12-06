package admission

import (
	"encoding/json"
	"testing"
)

func TestStudyConditionMatchingAgainstIndependentPython(t *testing.T) {
	t.Parallel()
	var reference struct {
		Baselines map[string]json.RawMessage `json:"baselines"`
		Cases     []struct {
			Baseline   string          `json:"baseline"`
			Name       string          `json:"name"`
			Assignment json.RawMessage `json:"assignment"`
			Admitted   bool            `json:"admitted"`
		} `json:"cases"`
	}
	readFullReferenceJSON(t, "testdata/condition-verdicts.json", &reference)
	if len(reference.Cases) != 135 || len(reference.Baselines) != 3 {
		t.Fatal("independent study condition inventory changed")
	}
	for _, c := range reference.Cases {
		t.Run(c.Baseline+"/"+c.Name, func(t *testing.T) {
			run := decodeRuleObject(t, string(reference.Baselines[c.Baseline]))
			assignment := decodeRuleObject(t, string(c.Assignment))
			if admitted := runCondition(run, assignment); admitted != c.Admitted {
				t.Fatalf("condition match=%v, Python=%v", admitted, c.Admitted)
			}
		})
	}
}

func TestStudyConditionBindsRealizedParticipantConfiguration(t *testing.T) {
	descriptor := decodeRuleObject(t, `{
	  "binding_id": "selected",
	  "target": {
	    "plane": "participant-implementation",
	    "participant_address": "participant.fixture",
	    "implementation_name": "fixture",
	    "implementation_version": "2"
	  }
	}`)
	assignment := map[string]any{"required_bindings": []any{descriptor}}
	binding := map[string]any{"descriptor": descriptor, "configuration_digest": "expected"}
	selection := object(decodeRuleObject(t, `{
	  "participant_address": "participant.fixture",
	  "implementation_identity": {"name": "fixture", "version": "2"},
	  "configuration_digest": "expected"
	}`))
	run := map[string]any{
		"realized_bindings": []any{binding},
		"participant_implementation_provenance": map[string]any{
			"participant_implementations": []any{selection},
		},
	}
	if !runCondition(run, assignment) {
		t.Fatal("study refused a binding backed by the selected participant configuration")
	}
	for _, change := range []struct {
		name  string
		row   map[string]any
		field string
	}{
		{"participant", selection, "participant_address"},
		{"name", object(selection["implementation_identity"]), "name"},
		{"version", object(selection["implementation_identity"]), "version"},
		{"configuration", selection, "configuration_digest"},
	} {
		t.Run(change.name, func(t *testing.T) {
			original := change.row[change.field]
			change.row[change.field] = "foreign"
			defer func() { change.row[change.field] = original }()
			if runCondition(run, assignment) {
				t.Fatal("study accepted a binding for a different participant configuration")
			}
		})
	}
}
