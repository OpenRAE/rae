package governance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCrossingModelExportMatchesReferenceArtifacts(t *testing.T) {
	root, _ := filepath.Abs("../../../..")
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.root.Close() }()
	for _, multi := range []bool{false, true} {
		t.Run(map[bool]string{false: "single", true: "multi"}[multi], func(t *testing.T) {
			checkCrossingReferenceExport(t, repo, root, multi)
		})
	}
}

func TestCrossingResearchDispatchUsesExistingReportBoundary(t *testing.T) {
	root, _ := filepath.Abs("../../../..")
	report, err := CheckResearch(context.Background(), ResearchRequest{Root: root, Tool: "participant-crossing-models"})
	if err != nil || report.ExitCode != 0 || report.Text != "participant-crossing model bundle verified; no equivalence result claimed" {
		t.Fatalf("native model dispatch failed: %+v %v", report, err)
	}
}

func TestCrossingModelArtifactsRespectCaptureBounds(t *testing.T) {
	root, _ := filepath.Abs("../../../..")
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.root.Close() }()
	for _, multi := range []bool{false, true} {
		bundle, err := buildCrossingModelBundle(t.Context(), repo, multi)
		if err != nil {
			t.Fatal(err)
		}
		total := 0
		for name, raw := range bundle {
			total += len(raw)
			if len(raw) > 2<<20 {
				t.Fatalf("artifact %s exceeds capture bound", name)
			}
		}
		if total > 64<<20 {
			t.Fatal("complete model exceeds capture transport budget")
		}
		t.Logf("multi=%t artifacts=%d bytes=%d", multi, len(bundle), total)
	}
}

func TestCrossingSourceInventoryPreservesTheCurrentGoBoundary(t *testing.T) {
	root, _ := filepath.Abs("../../../..")
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.root.Close() }()
	pins, err := crossingSourcePins(t.Context(), repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"implementations/go/runtime/control/crossing_egress.go", "implementations/go/runtime/control/participant_control.go", "implementations/go/runtime/control/participant_selection.go", "implementations/go/internal/runtime/cmd/crossingobserve/main_test.go", "contracts/schema-publication-manifest.json", crossingProfileFile, "implementations/tooling/schemas/artifact-lock.schema.json"} {
		if pins[name] == "" {
			t.Errorf("missing source pin %s", name)
		}
	}
	for name := range pins {
		if strings.HasPrefix(name, "contracts/schema-publication/tombstones/") || strings.HasPrefix(name, "implementations/python/") || strings.HasPrefix(name, "implementations/go/internal/parity/testdata/") {
			t.Fatalf("inactive reference became a live source: %s", name)
		}
	}
}
func TestCrossingSourceInventoryRejectsLinkedDirectoriesBeforeReading(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "implementations/go"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "implementations/go/linked")); err != nil {
		t.Fatal(err)
	}
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.root.Close() }()
	if _, err = crossingSourcePins(t.Context(), repo); err == nil || !strings.Contains(err.Error(), "unsafe crossing source") {
		t.Fatalf("linked source directory admitted: %v", err)
	}
}

func TestCrossingModelRefusalDoesNotHideAnImplementationDefect(t *testing.T) {
	for _, err := range []error{crossingInvalid("synthetic-private-value"), &os.PathError{Op: "open", Path: "synthetic-private-value", Err: os.ErrNotExist}} {
		report, returned := crossingModelReport(err)
		if returned != nil || report.ExitCode != 1 || report.Text != "participant-crossing model export failed validation" {
			t.Fatal("known refusal changed its fixed result")
		}
	}
	report, err := crossingModelReport(errors.New("synthetic-private-value"))
	if err == nil || report.Text != "" || strings.Contains(err.Error(), "synthetic-private-value") || strings.Contains(err.Error(), "failed validation") {
		t.Fatal("implementation defect became a validation refusal or disclosed its cause")
	}
}

func TestCrossingReadRejectsUnsafeNamesLinksAndOversizedInputs(t *testing.T) {
	root := t.TempDir()
	testWrite(t, root, "inputs/value.json", []byte(`{}`))
	if err := os.Symlink("value.json", filepath.Join(root, "inputs/linked.json")); err != nil {
		t.Fatal(err)
	}
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.root.Close() }()
	for _, name := range []string{"../outside", "/outside", "inputs/../inputs/value.json", "inputs/linked.json", "inputs\\value.json"} {
		if _, err = crossingRead(repo, name, 100); err == nil {
			t.Fatalf("unsafe source admitted: %s", name)
		}
	}
	if _, err = crossingRead(repo, "inputs/value.json", 1); err == nil {
		t.Fatal("oversized input admitted")
	}
	if _, err = crossingRead(repo, "inputs/value.json", 2); err != nil {
		t.Fatal(err)
	}
}

func checkCrossingReferenceExport(t *testing.T, repo *repository, root string, multi bool) {
	t.Helper()
	bundle, err := buildCrossingModelBundle(t.Context(), repo, multi)
	if err != nil {
		t.Fatal(err)
	}
	module := "export"
	if multi {
		module = "multi_export"
	}
	script := `import base64,json
from pathlib import Path
from implementations.formal.participant_crossing import ` + module + ` as export
print(json.dumps({k:base64.b64encode(v).decode() for k,v in export.build_bundle(Path.cwd()).items()}))`
	//nolint:gosec // G204: the interpreter and reference script are fixed repository test inputs.
	cmd := exec.CommandContext(t.Context(), filepath.Join(root, "implementations/python/.venv/bin/python"), "-c", script)
	cmd.Dir = root
	cmd.Env = []string{"PYTHONPATH=" + root + ":" + filepath.Join(root, "implementations/python/packages")}
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var want map[string][]byte
	if err = json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if len(bundle) != len(want) {
		t.Fatal("wrong artifact inventory")
	}
	for name, data := range want {
		if name == "manifest.json" {
			checkCrossingReferenceManifest(t, bundle[name], data)
			continue
		}
		if !bytes.Equal(bundle[name], data) {
			t.Fatalf("artifact %s differs", name)
		}
	}
}

func checkCrossingReferenceManifest(t *testing.T, actualRaw, referenceRaw []byte) {
	t.Helper()
	actual, err := crossingDecode(actualRaw, 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	reference, err := crossingDecode(referenceRaw, 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	// Source names and identities intentionally move from Python
	// to Go. Every scientific and artifact field remains exact.
	for _, field := range []string{"source_revision", "source_digests"} {
		delete(actual, field)
		delete(reference, field)
	}
	if !crossingMappingEqual(actual, reference) {
		for key, value := range reference {
			if !crossingMappingEqual(actual[key], value) {
				t.Errorf("manifest %s differs: Go=%v reference=%v", key, actual[key], value)
			}
		}
	}
}
