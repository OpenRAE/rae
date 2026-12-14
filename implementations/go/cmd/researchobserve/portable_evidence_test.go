package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPortableSDLMigrationRequiresExactRetainedControl(t *testing.T) {
	t.Parallel()
	const retained = "docs/research/formal-semantic-validation/corpus/determinism-a.sdl.yaml"
	data, err := os.ReadFile(filepath.Join("../../../..", retained))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, caseID, path string
		modified           bool
		want               bool
	}{
		{name: "retained-control", caseID: "compile-repeatability-control", path: retained, want: true},
		{name: "wrong-case", caseID: "new-control", path: retained},
		{name: "wrong-path", caseID: "compile-repeatability-control", path: "other.sdl.yaml"},
		{name: "changed-bytes", caseID: "compile-repeatability-control", path: retained, modified: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := data
			if tc.modified {
				fixture = append(append([]byte(nil), data...), '\n')
			}
			input := observationInput{entry: tc.path, caseID: tc.caseID, sources: map[string][]byte{tc.path: fixture}}
			if got := historicalPortableSDL(input); got != tc.want {
				t.Errorf("historicalPortableSDL() = %t, want %t", got, tc.want)
			}
		})
	}
}
