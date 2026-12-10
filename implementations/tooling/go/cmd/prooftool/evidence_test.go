package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProofHandoffRejectsAShortenedSourceList(t *testing.T) {
	t.Parallel()

	const complete = `{"version":1,"build_sources":[{"path":"one.go"},{"path":"two.go"}]}`
	const shortened = `{"version":1,"build_sources":[{"path":"one.go"}]}`
	file := filepath.Join(t.TempDir(), "inputs.json")
	if err := os.WriteFile(file, []byte(shortened), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := validateBuildHandoff(t.Context(), "", nil, nil, file, bytesDigest([]byte(complete)))
	if err == nil || !strings.Contains(err.Error(), "differs from the approved digest") {
		t.Fatalf("shortened build source inventory was not refused at ingress: %v", err)
	}
}
