package governance

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCrossingIndependenceRefusesSharedAndDynamicAuthorities(t *testing.T) {
	root, _ := filepath.Abs("../../../..")
	//nolint:gosec // G304: read the fixed authority file under the resolved repository root.
	original, err := os.ReadFile(filepath.Join(root, "implementations/tooling/go/governance/crossing_abstract.go"))
	if err != nil {
		t.Fatal(err)
	}
	if err = crossingIndependentSource(original, false); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{
		strings.Replace(string(original), `import "errors"`, `import "reflect"`, 1),
		strings.Replace(string(original), `out := []crossingStep{}`, `out, _ := crossingConcrete(s)`, 1),
		strings.Replace(string(original), `out := []crossingStep{}`, `oracle := crossingConcrete; out, _ := oracle(s)`, 1),
		strings.Replace(string(original), `out := []crossingStep{}`, `out := sharedRules(s)`, 1),
		string(original) + `\nvar oracle = crossingConcrete`,
	} {
		if crossingIndependentSource([]byte(source), false) == nil {
			t.Fatal("shared or dynamic transition authority accepted")
		}
	}
}
func TestCrossingGraphAdmissionRefusesInitialAndCarrierDrift(t *testing.T) {
	graph, err := buildCrossingGraph(false, true, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if err = validateCrossingGraph(graph, false, true, nil); err != nil {
		t.Fatal(err)
	}
	for _, edit := range []func(*crossingGraph){
		func(g *crossingGraph) { g.states[0].cut = "p1" },
		func(g *crossingGraph) { g.states[1].phase = "unknown" },
		func(g *crossingGraph) { g.states = append(g.states, g.states[0]) },
		func(g *crossingGraph) { g.edges = g.edges[:len(g.edges)-1] },
		func(g *crossingGraph) { g.edges = append(g.edges, g.edges[0]) },
	} {
		candidate := graph
		candidate.states = append([]crossingState{}, graph.states...)
		candidate.edges = append([]crossingEdge{}, graph.edges...)
		edit(&candidate)
		if validateCrossingGraph(candidate, false, true, nil) == nil {
			t.Fatal("invalid carrier admitted")
		}
	}
}

func TestCrossingCompiledSourceRefusesReboundChangedAndMissingOwners(t *testing.T) {
	original, err := crossingExecutingPins()
	if err != nil {
		t.Fatal(err)
	}
	if err = crossingExecutingSourcesMatch(original); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"changed", "missing", "added"} {
		current := map[string]string{}
		maps.Copy(current, original)
		switch mode {
		case "changed":
			current[crossingSourcePackage+"crossing_abstract.go"] = "sha256:changed"
		case "missing":
			delete(current, crossingSourcePackage+"crossing_concrete.go")
		case "added":
			current[crossingSourcePackage+"uncompiled.go"] = "sha256:added"
		}
		if err = crossingExecutingSourcesMatch(current); err == nil {
			t.Fatal("rebound executing source was accepted: " + mode)
		}
	}
}
