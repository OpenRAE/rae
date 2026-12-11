package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func formalAnalysisBoundaryInput(t *testing.T, kind string) formalAnalysisInput {
	t.Helper()
	const root = "../../../.."
	release := readFormalTestObject(t, root, "docs/research/formal-semantic-validation/captures/capture-279ef293f098fc7ca2b45a4bc4774d1e82e75df77964a3643b682e4e939d0dc1/manifest.json")
	snapshot := readFormalTestObject(t, root, formalStringField(release, "snapshot_path"))
	corpus := readFormalTestObject(t, root, formalStringField(release, "corpus_path"))
	for _, raw := range formalArray(corpus["cases"]) {
		row := formalObject(raw)
		if row["replay_mode"] != kind {
			continue
		}
		entry := formalStringField(row, "fixture_path")
		for _, observed := range formalArray(snapshot["observations"]) {
			observation := formalObject(observed)
			if observation["case_id"] == row["case_id"] {
				return formalAnalysisInput{Entry: entry, Kind: kind, Sources: map[string][]byte{entry: formalBoundaryFile(t, entry)},
					Evidence: formalBoundaryFile(t, formalStringField(observation, "evidence_artifact_path")),
					Solver:   os.Getenv("RAES_TEST_Z3"), SolverSHA: "e583c4186a45e72411fa2cb2048401eed03f0f8e5f24694676a8f6271a50b765"}
			}
		}
	}
	t.Fatal("retained analysis control is missing")
	return formalAnalysisInput{}
}

func formalBoundaryFile(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("../../../..", name)) // #nosec G304 -- The retained corpus supplies this repository fixture path.
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestFormalAnalysisInputRejectsUnboundAndOversizedData(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		edit func(map[string]any)
	}{
		{"unknown-field", func(m map[string]any) { m["unexpected"] = true }},
		{"missing-kind", func(m map[string]any) { delete(m, "kind") }},
		{"unknown-kind", func(m map[string]any) { m["kind"] = "other" }},
		{"traversal", func(m map[string]any) { m["entry"] = "../outside.json" }},
		{"hidden-source", func(m map[string]any) {
			m["entry"] = ".private/input.json"
			m["sources"] = map[string][]byte{".private/input.json": []byte("{}")}
		}},
		{"extra-source", func(m map[string]any) {
			m["sources"] = map[string][]byte{"a.json": []byte("{}"), "b.json": []byte("{}")}
		}},
		{"missing-source", func(m map[string]any) { m["sources"] = map[string][]byte{} }},
		{"empty-evidence", func(m map[string]any) { m["evidence"] = []byte{} }},
		{"large-evidence", func(m map[string]any) { m["evidence"] = bytes.Repeat([]byte("x"), 512<<10+1) }},
		{"large-source", func(m map[string]any) {
			m["entry"] = "large.json"
			m["sources"] = map[string][]byte{"large.json": bytes.Repeat([]byte("x"), 512<<10+1)}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := formalAnalysisBoundaryInput(t, "exploit-path")
			fields := map[string]any{"entry": input.Entry, "kind": input.Kind, "sources": input.Sources,
				"evidence": input.Evidence, "solver_path": input.Solver, "solver_sha256": input.SolverSHA}
			test.edit(fields)
			raw, err := json.Marshal(map[string]any{"version": 1, "operation": formalAnalysisOp, "input": fields})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = readObservation(bytes.NewReader(raw)); err == nil {
				t.Fatal("unbound formal analysis request was admitted")
			}
		})
	}
}

func TestFormalAnalysisProjectionAuthenticatesTheHistoricalSolverFirst(t *testing.T) {
	t.Parallel()
	for _, change := range []string{"retained", "missing-configuration", "stale-digest", "unknown-package", "unknown-profile"} {
		t.Run(change, func(t *testing.T) {
			input := formalAnalysisBoundaryInput(t, formalSatisfiability)
			historical, err := formalDecodeModel(input.Evidence)
			if err != nil {
				t.Fatal(err)
			}
			config := formalObject(historical["solver_configuration"])
			alterHistoricalSolver(t, historical, change)
			projected, err := formalAnalysisProjection(historical, formalSatisfiability)
			if change != "retained" {
				if err == nil {
					t.Fatal("unauthenticated solver identity was projected")
				}
				return
			}
			if err != nil || formalObject(projected["solver_configuration"])["profile"] != "raes-z3-finite-domain/v2" || config["profile"] != "raes-z3-finite-domain/v1" {
				t.Fatalf("projection changed the retained identity or omitted the native identity: %v", err)
			}
		})
	}
}

func TestFormalAnalysisRefusesInvalidEvidenceAndCancellation(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		edit func(*formalAnalysisInput)
	}{
		{"malformed-evidence", func(i *formalAnalysisInput) { i.Evidence = []byte("{") }},
		{"unadmitted-evidence", func(i *formalAnalysisInput) { i.Evidence = []byte("{}") }},
		{"source-mismatch", func(i *formalAnalysisInput) {
			i.Sources[i.Entry] = formalBoundaryFile(t, "docs/research/formal-semantic-validation/corpus/exploit-path-invalid-v3.json")
		}},
		{"untrusted-solver", func(i *formalAnalysisInput) { i.Kind = formalSatisfiability; i.Solver = "relative/z3" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := formalAnalysisBoundaryInput(t, "exploit-path")
			test.edit(&input)
			if got, err := observeFormalAnalysis(t.Context(), &input); err == nil || got.Result != nil {
				t.Fatalf("invalid analysis returned partial observations: %+v, %v", got, err)
			}
		})
	}
	input := formalAnalysisBoundaryInput(t, "exploit-path")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := observeFormalAnalysis(ctx, &input); err == nil || got.Result != nil {
		t.Fatalf("cancelled analysis returned partial observations: %+v, %v", got, err)
	}
}

func alterHistoricalSolver(t *testing.T, historical map[string]any, change string) {
	t.Helper()
	config := formalObject(historical["solver_configuration"])
	switch change {
	case "missing-configuration":
		delete(historical, "solver_configuration")
	case "stale-digest":
		historical["solver_configuration_digest"] = "unpinned"
	case "unknown-package", "unknown-profile":
		if change == "unknown-package" {
			config["package"] = "other"
		} else {
			config["profile"] = "other"
		}
		digest, err := formalCanonicalDigest(config)
		if err != nil {
			t.Fatal(err)
		}
		historical["solver_configuration_digest"] = digest
	}
}
