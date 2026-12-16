package governance

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestCrossingMachineDecisionRequiresPositiveClaimOrCheckedNegativeWitness(t *testing.T) {
	root, _ := filepath.Abs("../../../..")
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.root.Close() }()
	model, err := buildCrossingModelBundle(t.Context(), repo, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = crossingMachineResult(repo, true, model, "sha256:witness"); err == nil {
		t.Fatal("positive result carried a negative witness")
	}
	if _, err = crossingMachineResult(repo, false, model, ""); err == nil {
		t.Fatal("negative result omitted checked witness")
	}
	result, err := crossingMachineResult(repo, true, model, "")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err = json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	claim, ok := got["claim"].(map[string]any)
	if !ok || claim["assurance_axis"] != "model-check" || claim["assurance_status"] != "model-checked" || claim["evidence_scope"] != "model-check" {
		t.Fatal("machine decision promoted or omitted its assurance boundary")
	}
}
