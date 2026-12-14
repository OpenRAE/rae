package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestSpecificationArtifactsExecuteThroughNativeProductOwners(t *testing.T) {
	t.Parallel()
	const root = "../../../.."
	manifest := readFormalTestObject(t, root, "docs/research/specification-coverage/bundles/raes-standardized-specification-coverage-issue-1366-sync-v75.json")
	snapshot := readFormalTestObject(t, root, formalStringField(manifest, "snapshot_path"))
	count := 0
	for _, raw := range formalArray(snapshot["artifacts"]) {
		row := formalObject(raw)
		kind, entry := formalStringField(row, "kind"), formalStringField(row, "path")
		if kind == "documentation" {
			continue
		}
		count++
		t.Run(formalStringField(row, "artifact_id"), func(t *testing.T) {
			checkSpecificationProductArtifact(t, kind, entry)
		})
	}
	if count != 5 {
		t.Fatalf("executed artifacts = %d, want five native product inputs", count)
	}
}

func checkSpecificationProductArtifact(t *testing.T, kind, entry string) {
	t.Helper()
	data := formalBoundaryFile(t, entry)
	if kind == "sdl" {
		got, err := observePortableSDL(t.Context(), observationInput{operation: portableSDLOp, kind: "compile", entry: entry, sources: map[string][]byte{entry: data}})
		if err != nil || got.Refusal != nil || len(formalObject(got.Result)) != 4 {
			t.Fatalf("SDL stages = %+v, %v", got, err)
		}
		return
	}
	wire, err := json.Marshal(map[string]any{"version": 1, "operation": coverageContractOp, "input": map[string]any{"kind": kind, "document": data}})
	if err != nil {
		t.Fatal(err)
	}
	request, err := readObservation(bytes.NewReader(wire))
	if err != nil {
		t.Fatal(err)
	}
	got, err := observe(t.Context(), request)
	stages, ok := got.Result.(map[string]json.RawMessage)
	stage := "contract"
	if kind == "backend-profile" {
		stage = "profile-manifest"
	}
	if err != nil || got.Refusal != nil || !ok || !bytes.Equal(stages[stage], data) {
		t.Fatalf("portable contract lost its exact admitted document: %+v, %v", got, err)
	}
	request.data = []byte("{}")
	if rejected, rejectErr := observe(t.Context(), request); rejectErr != nil || rejected.Refusal == nil {
		t.Fatalf("invalid portable contract was not refused: %+v, %v", rejected, rejectErr)
	}
}
