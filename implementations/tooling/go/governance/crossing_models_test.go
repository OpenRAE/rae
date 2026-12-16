package governance

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestCrossingGraphsMatchIndependentPythonEnumeration(t *testing.T) {
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	python := filepath.Join(root, "implementations/python/.venv/bin/python")
	for _, multi := range []bool{false, true} {
		for _, concrete := range []bool{false, true} {
			name := "abstract"
			if concrete {
				name = "concrete"
			}
			if multi {
				name = "multi_" + name
			}
			t.Run(name, func(t *testing.T) { checkCrossingGraphReference(t, root, python, name, multi, concrete) })
		}
	}
}

func TestCrossingGraphLimitsNeverReturnAPartialCarrier(t *testing.T) {
	for _, multi := range []bool{false, true} {
		for _, concrete := range []bool{false, true} {
			for _, limit := range []int{0, 1, 100001} {
				graph, err := buildCrossingGraph(multi, concrete, limit)
				if err == nil || len(graph.states) != 0 || len(graph.edges) != 0 {
					t.Fatal("resource bound returned an apparent complete carrier")
				}
			}
		}
	}
}
func checkCrossingGraphReference(t *testing.T, root,
	python, name string, multi,

	concrete bool) {
	t.Helper()

	graph, err := buildCrossingGraph(multi, concrete, 100000)
	if err != nil {
		t.Fatal(err)
	}
	script := `import json,importlib
from dataclasses import asdict
m=importlib.import_module("implementations.formal.participant_crossing.` + name + `")
g=m.build()
print(json.dumps({"initial":g.initial,"states":[asdict(s) for s in g.states],"semantic_edges":g.edges}))`
	//nolint:gosec // G204: the interpreter and reference module are selected by the fixed test matrix.
	cmd := exec.CommandContext(t.Context(), python, "-c", script)
	cmd.Dir = root
	cmd.Env = []string{"PYTHONPATH=" + filepath.Join(root, "implementations/python/packages") + ":" + root}
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var want any
	if err = json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	gotRaw, err := json.Marshal(graph.document(multi, concrete))
	if err != nil {
		t.Fatal(err)
	}
	var got any
	if err = json.Unmarshal(gotRaw, &got); err != nil {
		t.Fatal(err)
	}
	if !cmp.Equal(got, want) {
		t.Fatalf("complete %s graph differs from reference: %d states, %d edges", name, len(graph.states), len(graph.edges))
	}
	if _, err = buildCrossingGraph(multi, concrete, len(graph.states)-1); err == nil {
		t.Fatal("resource bound returned an admitted prefix")
	}
}
