package analysis

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func TestRegressionSatisfiabilityReaderVariableNames(t *testing.T) {
	for _, name := range []string{"n", "1n", "123", "kit.1n"} {
		for _, required := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/required=%t", name, required), func(t *testing.T) {
				checkRegressionVariableClauses(t, name, required)
			})
		}
	}
}

func checkRegressionVariableClauses(t *testing.T, name string, required bool) {
	t.Helper()
	scenario, source := regressionVariableScenario(t, name, "", required)
	model, findings, err := translateScenario(scenario, digest.SHA256(source.RootBytes))
	if err != nil || len(findings) != 0 {
		t.Fatalf("translation = %v, %v; want no error or findings", err, findings)
	}
	if len(model.Symbols) != 1 || model.Symbols[0].Variable != name {
		t.Fatalf("symbols = %v, want one symbol for %s", model.Symbols, name)
	}
	if len(model.Clauses) != 2 {
		t.Fatalf("clauses = %v, want one declared-domain and one target-domain", model.Clauses)
	}
	node := "box"
	if strings.Contains(name, ".") {
		node = "kit.box"
	}
	want := map[string]constraintClause{
		"declared-domain": {Kind: "declared-domain", ID: stableID("domain", name), Symbol: model.Symbols[0].ID, Address: "/variables/" + name, Allowed: []any{json.Number("0"), json.Number("1")}},
		"target-domain":   {Kind: "target-domain", ID: stableID("target", "/infrastructure/"+node+"/count"), Symbol: model.Symbols[0].ID, Address: "/infrastructure/" + node + "/count", Allowed: []any{json.Number("1")}},
	}
	for _, clause := range model.Clauses {
		if diff := cmp.Diff(want[clause.Kind], clause); diff != "" {
			t.Errorf("clause (-want +got):\n%s", diff)
		}
		delete(want, clause.Kind)
	}
	if len(want) != 0 {
		t.Errorf("missing clause kinds = %v, want none", want)
	}
}

func TestRegressionSatisfiabilityEmbeddedReaderVariableNames(t *testing.T) {
	for _, name := range []string{"n", "1n", "123", "kit.1n"} {
		for _, format := range []string{"text-${%s}", "${%[1]s}${%[1]s}", "${%s} "} {
			t.Run(name+"/"+format, func(t *testing.T) {
				scenario, source := regressionVariableScenario(t, name, fmt.Sprintf(format, name), true)
				_, findings, err := translateScenario(scenario, digest.SHA256(source.RootBytes))
				if err != nil {
					t.Fatal(err)
				}
				if len(findings) != 1 || findings[0].Code != unsupportedTarget || findings[0].Address != "/description" {
					t.Fatalf("findings = %v, want unsupported-target at /description", findings)
				}
			})
		}
	}
}

func TestRegressionSatisfiabilityVariableOccurrenceGrammar(t *testing.T) {
	input := map[string]any{
		"z": "${1n}",
		"a/b": []any{
			"${1n}${1n}",
			map[string]any{"b~c": "${kit.1n}-${1n}-${kit.1n}"},
		},
		"invalid": "${N} ${_n} ${kit.__private} ${bad..n} ${" + strings.Repeat("a", 65) + "}",
	}
	got := []variableOccurrence{}
	variableOccurrences(input, "", &got)
	want := []variableOccurrence{
		{address: "/a~1b/0", name: "1n", embedded: true},
		{address: "/a~1b/1/b~0c", name: "kit.1n", embedded: true},
		{address: "/a~1b/1/b~0c", name: "1n", embedded: true},
		{address: "/z", name: "1n"},
	}
	if diff := cmp.Diff(want, got, cmp.AllowUnexported(variableOccurrence{})); diff != "" {
		t.Errorf("occurrences (-want +got):\n%s", diff)
	}
}

func TestRegressionSatisfiabilityNodeTargetRejectsReaderTokens(t *testing.T) {
	for _, field := range []string{"os", "architecture"} {
		for _, name := range []string{"n", "1n", "123", "kit.1n"} {
			t.Run(field+"/"+name, func(t *testing.T) {
				valid, err := validNodeTarget(field, "${"+name+"}")
				if err != nil || valid {
					t.Fatalf("validNodeTarget = %t, %v; want false, nil", valid, err)
				}
			})
		}
	}
}

func TestSatisfiabilityCountTargetPreservesEmptyDomain(t *testing.T) {
	allowed, err := countTargetDomain([]any{json.Number("0")})
	if err != nil || allowed == nil || len(allowed) != 0 {
		t.Fatalf("count target = %v, %v; want an empty nonnil domain", allowed, err)
	}
}

//nolint:ireturn // The regression exercises the sealed public SDL scenario handle.
func regressionVariableScenario(t *testing.T, name, description string, required bool) (sdl.Scenario, sdl.SourceContext) {
	t.Helper()
	local := name
	qualified := strings.HasPrefix(name, "kit.")
	if qualified {
		local = strings.TrimPrefix(name, "kit.")
	}
	content := fmt.Sprintf("name: example\nvariables: {%q: {type: integer, allowed_values: [0, 1], required: %t}}\nnodes: {box: {type: compute}}\n", local, required)
	if description == "" {
		content += fmt.Sprintf("infrastructure: {box: {count: '${%s}'}}\n", local)
	} else {
		content += "infrastructure: {box: {}}\n"
	}
	root := content
	sources := map[string][]byte{}
	if qualified {
		content += "module: {id: example/count, version: 1.0.0, exports: {variables: [1n], nodes: [box], infrastructure: [box]}}\n"
		content += "variation_points: {choice: {kind: parameter, target: {variable: 1n}, domain: {kind: enum, values: [0, 1]}}}\n"
		sources["count.yaml"] = []byte(content)
		root = "name: example\nimports: [{path: count.yaml, namespace: kit}]\n"
	}
	if description != "" {
		root += fmt.Sprintf("description: %q\n", description)
	}
	sources["input.yaml"] = []byte(root)
	files := fstest.MapFS{}
	for path, data := range sources {
		files[path] = &fstest.MapFile{Data: data}
	}
	scenario, err := sdl.ParseFile(files, "input.yaml", sdl.DefaultParseOptions())
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return scenario, sdl.SourceContext{FS: files, Root: "input.yaml", RootBytes: []byte(root)}
}

func TestRegressionSatisfiabilityReaderNamesAdmitUnsupportedEvidence(t *testing.T) {
	for _, name := range []string{"n", "1n", "123", "kit.1n"} {
		t.Run(name, func(t *testing.T) {
			_, source := regressionVariableScenario(t, name, "text-${"+name+"}", true)
			request := Request{Kind: "satisfiability", Source: &SourceInput{Source: source, Options: sdl.DefaultParseOptions()}}
			result, err := Analyze(request)
			if err != nil {
				t.Fatal(err)
			}
			if result.Document["outcome"] != "unsupported" || len(result.Diagnostics) != 1 || result.Diagnostics[0].Address != "/description" {
				t.Fatalf("result = %+v, want unsupported description evidence", result)
			}
		})
	}
}

func TestSatisfiabilityReaderNamesWitnessAndReplay(t *testing.T) {
	executable := os.Getenv("RAES_TEST_Z3")
	if executable == "" {
		t.Skip("explicit admitted executable required")
	}
	solver, err := OpenSolver(executable)
	if err != nil {
		t.Fatal(err)
	}
	// The composed fixture retains a variation point and requires recorded selection.
	// These local controls can proceed directly through instantiation and replay.
	for _, name := range []string{"n", "1n", "123"} {
		t.Run(name, func(t *testing.T) {
			checkReaderNameWitness(t, solver, name)
		})
	}
}

func checkReaderNameWitness(t *testing.T, solver *Solver, name string) {
	t.Helper()
	_, source := regressionVariableScenario(t, name, "", true)
	request := Request{Kind: "satisfiability", Solver: solver, Source: &SourceInput{Source: source, Options: sdl.DefaultParseOptions()}}
	result, err := Analyze(request)
	if err != nil {
		t.Fatal(err)
	}
	if result.Document["outcome"] != "satisfiable" {
		t.Fatalf("outcome = %v, want satisfiable", result.Document["outcome"])
	}
	snapshot := object(object(result.Document["witness"])["snapshot"])
	instantiated := object(snapshot["scenario"])
	count := object(object(instantiated["infrastructure"])["box"])["count"]
	if count != json.Number("1") {
		t.Fatalf("witness count = %v, want 1", count)
	}
	raw, err := json.Marshal(result.Document)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReplayBytesContext(t.Context(), request, raw); err != nil {
		t.Fatal(err)
	}
}
