package researchcapture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplayInputPreparationPinsDataAndRefusesLinkedTrees(t *testing.T) {
	root := t.TempDir()
	store := openRetainedStore(t, root, testFormalFamily)
	writeCaptureFile(t, root, "docs/input.json", []byte(`{"value":1}`))
	writeCaptureFile(t, root, "docs/other.txt", []byte("reference"))
	result, err := store.prepareReplayInputs(t.Context(), captureOptions{inputRoots: []string{"docs"}, inputOutput: "prepared/inputs.json"})
	if err != nil {
		t.Fatal(err)
	}
	output, err := decodeDocument([]byte(result), documentLimit)
	if err != nil {
		t.Fatal(err)
	}
	if output["path"] != "prepared/inputs.json" || !digestPattern.MatchString(text(output["sha256"])) {
		t.Fatal("input inventory is unpinned")
	}
	pins, err := store.replayInputPins(captureOptions{replayInputs: "prepared/inputs.json", replayInputsSHA: text(output["sha256"])})
	if err != nil || len(pins) != 2 {
		t.Fatalf("pins=%v, error %v", pins, err)
	}
	writeCaptureFile(t, root, "docs/input.json", []byte(`{"value":2}`))
	if _, err = store.replayInputPins(captureOptions{replayInputs: "prepared/inputs.json", replayInputsSHA: text(output["sha256"])}); err == nil {
		t.Fatal("changed data admitted")
	}
	if err = os.Symlink(filepath.Join(root, "docs/input.json"), filepath.Join(root, "docs/linked.json")); err != nil {
		t.Fatal(err)
	}
	_, err = store.prepareReplayInputs(t.Context(), captureOptions{inputRoots: []string{"docs"}, inputOutput: "prepared/linked.json"})
	if err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatal("linked input tree admitted")
	}
	if _, err = store.prepareReplayInputs(t.Context(), captureOptions{inputRoots: []string{"implementations/go"}, inputOutput: "prepared/code.json"}); err == nil {
		t.Fatal("code root admitted as replay data")
	}
}
func TestNativeReplayUsesOnlyBoundedPrivateScratch(t *testing.T) {
	legacy := strings.Join(replaySandbox("/bundle-input", "/producer"), " ")
	native := strings.Join(replaySandbox("/bundle-input", "/producer", "--ro-bind", "/observer", "/tools/observer"), " ")
	if strings.Contains(legacy, "--tmpfs") || !strings.Contains(legacy, "--dir /tmp") {
		t.Fatal("version 1 isolation changed")
	}
	if !strings.Contains(native, "--size 134217728 --tmpfs /tmp") || !strings.Contains(native, "--remount-ro /") {
		t.Fatal("native scratch is unbounded or weakens root isolation")
	}
}

func TestReplayInputPreparationRejectsLinkedAndEscapingRoots(t *testing.T) {
	root := t.TempDir()
	store := openRetainedStore(t, root, testFormalFamily)
	writeCaptureFile(t, root, "docs/input.json", []byte(`{}`))
	if err := os.Symlink(filepath.Join(root, "docs"), filepath.Join(root, "docs-link")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"docs-link", "docs/../docs", "../docs", "/docs"} {
		if _, err := store.prepareReplayInputs(t.Context(), captureOptions{inputRoots: []string{name}, inputOutput: "prepared/refused.json"}); err == nil {
			t.Fatalf("unsafe root %q admitted", name)
		}
	}
	// An allowed path can itself name a linked directory.
	if err := os.Symlink(filepath.Join(root, "docs"), filepath.Join(root, "docs/linked")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.prepareReplayInputs(t.Context(), captureOptions{inputRoots: []string{"docs/linked"}, inputOutput: "prepared/refused.json"}); err == nil {
		t.Fatal("linked allowed root admitted")
	}
}

func TestReplayInputDefaultsPreserveArchivedImplementationSurfaces(t *testing.T) {
	root := t.TempDir()
	store := openRetainedStore(t, root, testCoverageFamily)
	for _, directory := range []string{store.family.folder(), "contracts", "examples", "specs", "docs/explain", "docs/decisions", "docs/research/primary", "docs/research/inject-readback-first-sync-evidence", "implementations/python/tests", "implementations/python/packages"} {
		if err := store.ensureDir(directory); err != nil {
			t.Fatal(err)
		}
	}
	// The specification archive checks these inert source files for existence.
	const surface = "implementations/python/packages/raes_contracts/__init__.py"
	writeCaptureFile(t, root, surface, []byte("# Historical contract source\n"))
	writeCaptureFile(t, root, "implementations/go/outside.go", []byte("package outside\n"))
	result, err := store.prepareReplayInputs(t.Context(), captureOptions{inputOutput: "prepared/surfaces.json"})
	if err != nil {
		t.Fatal(err)
	}
	output, err := decodeDocument([]byte(result), documentLimit)
	if err != nil {
		t.Fatal(err)
	}
	pins, err := store.replayInputPins(captureOptions{replayInputs: "prepared/surfaces.json", replayInputsSHA: text(output["sha256"])})
	if err != nil {
		t.Fatal(err)
	}
	if len(pins) != 1 || pins[surface] == "" {
		t.Fatalf("archived implementation surface missing or code added to data closure: %v", pins)
	}
}
