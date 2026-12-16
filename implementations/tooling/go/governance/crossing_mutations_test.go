package governance

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestCrossingMutationsRetainExactReversibleReferenceDeltas(t *testing.T) {
	mutations, err := buildCrossingMutations()
	if err != nil {
		t.Fatal(err)
	}
	root, _ := filepath.Abs("../../../..")
	script := `import json
from implementations.formal.participant_crossing.counterexample_mutations import build_mutations
print(json.dumps([m.document() for m in build_mutations()]))`
	//nolint:gosec // G204: the interpreter and reference script are fixed repository test inputs.
	cmd := exec.CommandContext(t.Context(), filepath.Join(root, "implementations/python/.venv/bin/python"), "-c", script)
	cmd.Dir = root
	cmd.Env = []string{"PYTHONPATH=" + root + ":" + filepath.Join(root, "implementations/python/packages")}
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var want any
	if err = json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	docs := []any{}
	for _, m := range mutations {
		docs = append(docs, m.document())
	}
	encoded, err := json.Marshal(docs)
	if err != nil {
		t.Fatal(err)
	}
	var got any
	if err = json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	if !cmp.Equal(got, want) {
		t.Fatalf("mutation documents differ: %s", encoded)
	}
	baseline, err := buildCrossingGraph(false, true, 4096)
	if err != nil {
		t.Fatal(err)
	}
	for _, mutation := range mutations {
		if err = validateCrossingDelta(baseline, mutation); err != nil {
			t.Fatal(err)
		}
		wrong := mutation
		wrong.added = nil
		wrong.removed = nil
		if err = validateCrossingDelta(baseline, wrong); err == nil {
			t.Fatal("empty delta accepted")
		}
		wrong = mutation
		wrong.location = 0
		if err = validateCrossingDelta(baseline, wrong); err == nil {
			t.Fatal("unrelated selector accepted")
		}
	}
}
