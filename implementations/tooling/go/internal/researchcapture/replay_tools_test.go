package researchcapture

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestReplayToolsRequireIndependentExactPins(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	data := []byte("#!/bin/sh\nexit 0\n")
	writeCaptureFile(t, root, "observer", data)
	program := filepath.Join(root, "observer")
	if err := os.Chmod(program, 0o500); err != nil { // #nosec G302 -- An executable fixture in a private test directory.
		t.Fatal(err)
	}
	for _, spec := range []struct{ name, path, pin string }{
		{"missing-pin", program, ""},
		{"missing-path", "", testFileDigest(data)},
		{"wrong-pin", program, strings.Repeat("0", 64)},
		{"relative-path", "observer", testFileDigest(data)},
	} {
		t.Run(spec.name, func(t *testing.T) {
			_, _, err := stageReplayTools(t.TempDir(), captureOptions{observer: spec.path, observerSHA: spec.pin})
			if err == nil {
				t.Fatal("an unbound observer reached the replay handoff")
			}
		})
	}
	tools, mounts, err := stageReplayTools(t.TempDir(), captureOptions{observer: program, observerSHA: testFileDigest(data)})
	if err != nil {
		t.Fatal(err)
	}
	observer := tools["observer"]
	if observer["path"] != "/tools/observer" || observer["sha256"] != testFileDigest(data) {
		t.Fatalf("tool identity = %v", observer)
	}
	if !slices.Contains(mounts, "/tools/observer") || !slices.Contains(mounts, readOnlyBindFlag) {
		t.Fatalf("missing read-only tool mount: %v", mounts)
	}
	if _, _, err := stageReplayTools(t.TempDir(), captureOptions{solver: program, solverSHA: testFileDigest(data)}); err == nil {
		t.Fatal("a solver without an observer was admitted")
	}
}

func TestReplayWithoutToolsKeepsTheVersionOneHandoff(t *testing.T) {
	t.Parallel()
	tools, mounts, err := stageReplayTools(t.TempDir(), captureOptions{})
	if err != nil || len(tools) != 0 || len(mounts) != 0 {
		t.Fatalf("legacy handoff changed: tools %v, mounts %v, error %v", tools, mounts, err)
	}
}
