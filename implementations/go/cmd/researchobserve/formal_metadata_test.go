package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestFormalAdaptersPinTheirReferenceSources(t *testing.T) {
	root, err := os.OpenRoot("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	for name, raw := range map[string][]byte{"formatting": formalModelLayout, "participant-inputs": formalParticipantInputs} {
		t.Run(name, func(t *testing.T) { checkFormalMetadataPins(t, root, raw) })
	}
}
func checkFormalMetadataPins(t *testing.T, root *os.Root, raw []byte) {
	t.Helper()
	var metadata struct {
		Version int               `json:"version"`
		Sources map[string]string `json:"sources"`
	}
	if err := json.Unmarshal(raw, &metadata); err != nil {
		t.Fatal(err)
	}
	if metadata.Version != 1 || len(metadata.Sources) == 0 {
		t.Fatal("reference metadata lacks versioned source pins")
	}
	for name, want := range metadata.Sources {
		if !filepath.IsLocal(name) {
			t.Fatalf("unsafe reference source %q", name)
		}
		source, err := root.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(source)
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Fatalf("reference source %s drifted: got %s, pinned %s", name, got, want)
		}
	}
}
