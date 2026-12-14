package binding_test

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestSatisfiabilityV1VariableTransportRemainsString(t *testing.T) {
	var evidence binding.ScenarioSatisfiabilityEvidenceV1
	if err := json.Unmarshal([]byte(`{"normalized_model":{"symbols":[{"variable":"1n"}]}}`), &evidence); err != nil {
		t.Fatal(err)
	}
	model, _ := evidence.NormalizedModel.Value()
	symbols, _ := model.Symbols.Value()
	name, _ := symbols[0].Variable.Value()
	checkVariableString(t, name)
}

func TestSatisfiabilityV2VariableTransportRemainsString(t *testing.T) {
	var evidence binding.ScenarioSatisfiabilityEvidenceV2
	if err := json.Unmarshal([]byte(`{"normalized_model":{"symbols":[{"variable":"1n"}]}}`), &evidence); err != nil {
		t.Fatal(err)
	}
	model, _ := evidence.NormalizedModel.Value()
	symbols, _ := model.Symbols.Value()
	name, _ := symbols[0].Variable.Value()
	checkVariableString(t, name)
}

func checkVariableString(t *testing.T, name string) {
	t.Helper()
	if name != "1n" {
		t.Errorf("variable name = %q, want 1n", name)
	}
}
