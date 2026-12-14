package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestFormalAnalysisReplaysProductionControls(t *testing.T) {
	root := "../../../.."
	release := readFormalTestObject(t, root, "docs/research/formal-semantic-validation/captures/capture-279ef293f098fc7ca2b45a4bc4774d1e82e75df77964a3643b682e4e939d0dc1/manifest.json")
	snapshot := readFormalTestObject(t, root, formalStringField(release, "snapshot_path"))
	corpus := readFormalTestObject(t, root, formalStringField(release, "corpus_path"))
	observations := map[string]map[string]any{}
	for _, raw := range formalArray(snapshot["observations"]) {
		row := formalObject(raw)
		observations[formalStringField(row, "case_id")] = row
	}
	for _, raw := range formalArray(corpus["cases"]) {
		row := formalObject(raw)
		kind := formalStringField(row, "replay_mode")
		if kind != "satisfiability" && kind != "exploit-path" {
			continue
		}
		t.Run(formalStringField(row, "case_id"), func(t *testing.T) { checkFormalAnalysisControl(t, root, kind, row, observations) })
	}
}
func readFormalTestObject(t *testing.T, root, name string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, name)) // #nosec G304 -- Callers select fixed repository reference records.
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err = decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func checkFormalAnalysisControl(t *testing.T, root, kind string, row map[string]any, observations map[string]map[string]any) {
	t.Helper()
	if kind == "satisfiability" && os.Getenv("RAES_TEST_Z3") == "" {
		t.Skip("explicit admitted solver required")
	}
	observation := observations[formalStringField(row, "case_id")]
	entry := formalStringField(row, "fixture_path")
	fixture, err := os.ReadFile(filepath.Join(root, entry)) // #nosec G304 -- The fixed retained capture selects this repository test input.
	if err != nil {
		t.Fatal(err)
	}
	// #nosec G304 -- The retained fixture path is admitted from the pinned observation index.
	evidence, err := os.ReadFile(filepath.Join(root, formalStringField(observation, "evidence_artifact_path")))
	if err != nil {
		t.Fatal(err)
	}
	input := &formalAnalysisInput{Entry: entry, Kind: kind, Sources: map[string][]byte{entry: fixture}, Evidence: evidence, Solver: os.Getenv("RAES_TEST_Z3"), SolverSHA: "e583c4186a45e72411fa2cb2048401eed03f0f8e5f24694676a8f6271a50b765"}
	wire, err := json.Marshal(map[string]any{"version": 1, "operation": formalAnalysisOp, "input": input})
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := readObservation(bytes.NewReader(wire))
	if err != nil {
		t.Fatal(err)
	}
	got, err := observe(t.Context(), admitted)
	if err != nil {
		t.Fatal(err)
	}
	result := formalObject(got.Result)
	for _, name := range []string{"replay", "cli"} {
		a, err := formalCanonicalDigest(result["direct"])
		if err != nil {
			t.Fatal(err)
		}
		b, err := formalCanonicalDigest(result[name])
		if err != nil || a != b {
			t.Fatalf("%s evidence differs from direct analysis", name)
		}
	}
}
