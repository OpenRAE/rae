package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
)

func TestPortableFormalControlsKeepRecordedFingerprints(t *testing.T) {
	t.Parallel()
	const root = "../../../.."
	release := readFormalTestObject(t, root, "docs/research/formal-semantic-validation/captures/capture-279ef293f098fc7ca2b45a4bc4774d1e82e75df77964a3643b682e4e939d0dc1/manifest.json")
	corpus := readFormalTestObject(t, root, formalStringField(release, "corpus_path"))
	snapshot := readFormalTestObject(t, root, formalStringField(release, "snapshot_path"))
	observed := map[string]map[string]any{}
	for _, raw := range formalArray(snapshot["observations"]) {
		row := formalObject(raw)
		observed[formalStringField(row, "case_id")] = row
	}
	count := 0
	for _, raw := range formalArray(corpus["cases"]) {
		row := formalObject(raw)
		mode, id := formalStringField(row, "replay_mode"), formalStringField(row, "case_id")
		if mode != "parse" && mode != "compile-stability" && mode != "compile-distinguish" {
			continue
		}
		count++
		t.Run(id, func(t *testing.T) {
			if mode == "parse" {
				checkPortableFormalParse(t, root, row, observed[id])
			} else {
				checkPortableFormalCompilation(t, root, row, observed[id])
			}
		})
	}
	if count != 10 {
		t.Fatalf("portable controls = %d, want the retained ten", count)
	}
}

func portableFormalTestObservation(t *testing.T, root, entry, kind, id string) observationOutput {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, entry)) // #nosec G304 -- The immutable retained corpus selects this local test fixture.
	if err != nil {
		t.Fatal(err)
	}
	got, err := observePortableSDL(t.Context(), observationInput{operation: portableSDLOp, entry: entry, kind: kind, caseID: id, sources: map[string][]byte{entry: raw}})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func portableFormalTestDigest(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = canonjson.Sorted(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func checkPortableFormalParse(t *testing.T, root string, declared, observed map[string]any) {
	t.Helper()
	got := portableFormalTestObservation(t, root, formalStringField(declared, "fixture_path"), "parse", formalStringField(declared, "case_id"))
	if declared["expected_outcome"] == "rejected" {
		if got.Refusal == nil || got.Refusal.Code != observed["diagnostic_kind"] || portableFormalTestDigest(t, got.Refusal.Message) != observed["result_digest"] {
			t.Fatalf("refusal lost its native verdict or retained fingerprint: %+v", got.Refusal)
		}
		return
	}
	if got.Refusal != nil || portableFormalTestDigest(t, formalObject(got.Result)["authored"]) != observed["result_digest"] {
		t.Fatalf("accepted control lost its retained fingerprint: %+v", got)
	}
}

func checkPortableFormalCompilation(t *testing.T, root string, declared, observed map[string]any) {
	t.Helper()
	entry := formalStringField(declared, "fixture_path")
	comparison := entry
	if declared["replay_mode"] == "compile-distinguish" {
		comparison = formalStringField(declared, "comparison_fixture_path")
	}
	var digests []string
	for _, file := range []string{entry, comparison} {
		got := portableFormalTestObservation(t, root, file, "compile", formalStringField(declared, "case_id"))
		if got.Refusal != nil {
			t.Fatalf("compilation was refused: %+v", got.Refusal)
		}
		digests = append(digests, portableFormalTestDigest(t, formalObject(got.Result)["compiled"]))
	}
	if (digests[0] == digests[1]) != (declared["replay_mode"] == "compile-stability") || portableFormalTestDigest(t, digests) != observed["result_digest"] {
		t.Fatal("compilation lost its stable or distinguishable retained fingerprint")
	}
}
