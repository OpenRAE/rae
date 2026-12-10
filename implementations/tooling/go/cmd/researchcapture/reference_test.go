package main

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

const referencePython = "RAES_CAPTURE_REFERENCE_PYTHON"

func TestCaptureLiveReferenceParity(t *testing.T) {
	t.Parallel()

	python := os.Getenv(referencePython)
	if python == "" {
		t.Skip("the locked Python reference is available in the parity job")
	}
	for _, spec := range []struct {
		name, family, bundle, date string
		valid                      bool
	}{
		{"formal", testFormalFamily, testFormalBundle, "2026-03-01T00:00:00Z", true},
		{"coverage-hour-offset", testCoverageFamily, testCoverageBundle, "2026-02-28T24:00:00+00", true},
		{"coverage-out-of-range-offset", testCoverageFamily, testCoverageBundle, "2026-03-01T00:00:00+24:00", false},
	} {
		t.Run(spec.name, func(t *testing.T) {
			root := prepareReferenceCapture(t, python, spec.family, spec.bundle, spec.date)
			if spec.valid {
				comparePublicationReference(t, python, root, spec.family)
				checkReferenceFindings(t, python, root, spec.family)
				return
			}
			captureRefused(t, root, "publish", spec.family)
			if got := referenceCapture(t, python, "publish-refusal", root, spec.family); got != "capture date must be an offset-aware timestamp" {
				t.Fatalf("the Python reference did not refuse the invalid offset: %q", got)
			}
			if _, err := os.Stat(filepath.Join(root, testCoverageFolder, "publications", "v76.json")); !os.IsNotExist(err) {
				t.Fatalf("invalid offset allocated a publication receipt or failed to check it: %v", err)
			}
		})
	}
}

func checkReferenceFindings(t *testing.T, python, root, family string) {
	t.Helper()
	rows := referenceCapture(t, python, "findings", root, family)
	// Use the report boundary on the same findings the incumbent validators returned.
	raw := `{"version":1,"cases":{"fixture":{"verdict":"refused","measures":{},"claim_scope":"fixture-only"}},"findings":` + rows + "}"
	report, err := decodeDocument([]byte(raw), documentLimit)
	if err != nil || !validReplayReport(report) || len(values(report["findings"])) < 2 {
		t.Fatalf("Python findings did not pass the Go report boundary: %v: %s", err, raw)
	}
	got, err := canonical(report["findings"], false)
	if err != nil || string(got) != rows {
		t.Fatalf("finding IDs, paths, messages or order changed: %v\nGo: %s\nPython: %s", err, got, rows)
	}
}

func prepareReferenceCapture(t *testing.T, python, family, bundle, date string) string {
	t.Helper()
	root, _ := newCaptureTestRoot(t, family)
	writeCaptureFile(t, root, pythonRelease, []byte("__version__ = \"12.0.0\"  # x-release-please-version\n"))
	writeCaptureFile(t, root, "implementations/python/pyproject.toml", []byte("[project]\nname = \"fixture\"\n"))
	writeCaptureFile(t, root, "implementations/python/uv.lock", []byte("version = 1\n"))
	captureGit(t, root, "init", "--initial-branch=dev", "--quiet")
	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Record capture source fixture")
	base := captureGit(t, root, "rev-parse", "HEAD")
	template := path.Join("docs/research", family, bundle)
	manifest := readCaptureObject(t, root, template)
	snapshot := readCaptureObject(t, root, text(manifest["snapshot_path"]))
	snapshot["source_state"] = document{"profile": pythonProfile, "base_revision": base, "checkout_state": "clean",
		"implementation_digest": referenceCapture(t, python, "source", root, family)}
	snapshot["captured_at"] = date
	const preparedSnapshot = "prepared/snapshot.json"
	const preparedAnalysis = "prepared/analysis.json"
	writeCaptureFile(t, root, preparedSnapshot, mustFixtureJSON(t, snapshot))
	writeCaptureFile(t, root, preparedAnalysis, readCaptureFile(t, root, text(manifest["analysis_path"])))
	record := captureSuccess(t, root, "record", family, "--template", template, "--snapshot", preparedSnapshot, "--analysis", preparedAnalysis)
	if reference := referenceCapture(t, python, "record", root, family, template, preparedSnapshot, preparedAnalysis); record != reference {
		t.Fatalf("capture identity differs, Go %q, Python %q", record, reference)
	}
	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Record source-bound capture")
	return root
}

func comparePublicationReference(t *testing.T, python, root, family string) {
	t.Helper()
	pyReceipt := referenceCapture(t, python, "publish", root, family)
	checkout, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = checkout.Close() }()
	pyBytes := readCaptureFile(t, root, pyReceipt)
	if removeErr := checkout.Remove(pyReceipt); removeErr != nil {
		t.Fatal(removeErr)
	}
	goReceipt := captureSuccess(t, root, "publish", family)
	if goReceipt != pyReceipt || string(readCaptureFile(t, root, goReceipt)) != string(pyBytes) {
		t.Fatalf("Go publication %q differs from Python publication %q", goReceipt, pyReceipt)
	}
	if removeErr := checkout.Remove(goReceipt); removeErr != nil {
		t.Fatal(removeErr)
	}
	writeCaptureFile(t, root, pythonRelease, []byte("__version__ = \"12.1.0\"  # x-release-please-version\n"))
	captureGit(t, root, "add", ".")
	captureGit(t, root, "commit", "--quiet", "-m", "Advance managed version")
	if got := captureSuccess(t, root, "publish", family); got != pyReceipt {
		t.Fatalf("managed version changed publication %q, want %q", got, pyReceipt)
	}
}

func referenceCapture(t *testing.T, python, action, root, family string, args ...string) string {
	t.Helper()
	const driver = `
import json
import sys
from pathlib import Path
from tools.research_capture import publish_capture, record_capture
from tools.research_evidence import InvalidInputError, implementation_digest
action, location, family, *args = sys.argv[1:]
root = Path(location)
if action == 'source':
    result = implementation_digest(root)
elif action == 'record':
    result = record_capture(root, family, args[0], snapshot_path=args[1] or None, analysis_path=args[2] or None)
elif action == 'artifact-refusal':
    artifact_id, relative_path = args[3].split("=", 1)
    try:
        result = record_capture(root, family, args[0], snapshot_path=args[1], analysis_path=args[2],
                                artifact_paths={artifact_id: relative_path})
    except InvalidInputError as exc:
        result = str(exc)
elif action == 'publish-refusal':
    try:
        result = publish_capture(root, family)
    except InvalidInputError as exc:
        result = str(exc)
elif action == 'findings':
    failures = []
    malformed = {"unexpected": True}
    if family == "formal-semantic-validation":
        from tools.formal_semantic_validation._analysis import _AnalysisContext, _validate_analysis
        from tools.formal_semantic_validation._protocol import _validate_protocol
        _validate_protocol(root, malformed, failures, "fixture/protocol.json")
        _validate_analysis(_AnalysisContext(root, "fixture/analysis.json"), {}, {}, {}, malformed, failures)
    else:
        from tools.specification_coverage._analysis import _validate_analysis
        from tools.specification_coverage._protocol import _validate_protocol
        _validate_protocol(root, malformed, failures)
        _validate_analysis({}, {}, malformed, failures, "fixture/analysis.json")
    result = json.dumps([
        {"rule_id": failure.rule_id, "path": failure.path, "message": failure.message}
        for failure in failures
    ], sort_keys=True, separators=(",", ":"), ensure_ascii=True)
else:
    result = publish_capture(root, family)
print(result)
`
	command := exec.CommandContext(t.Context(), python, append([]string{"-c", driver, action, root, family}, args...)...) // #nosec G204 G702 -- The parity lane provides the locked reference interpreter and passes only test fixture arguments.
	command.Dir = proofRepositoryFixture(t)
	command.Env = []string{"PATH=/usr/bin", "PYTHONDONTWRITEBYTECODE=1"}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("Python %s: %v: %s", action, err, output)
	}
	return strings.TrimSpace(string(output))
}

func proofRepositoryFixture(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(testCaptureCheckout)
	if err != nil {
		t.Fatal(err)
	}
	return root
}
