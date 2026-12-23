package governance

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const (
	specificationCoverageTestRepository = "../../../.."
	specificationCoverageTestSource     = "docs/research/primary/literature/cyber-range-scenario-survey.md"
	specificationCoverageTestArchiveDir = specificationCoverageTestDir + "historical-artifacts/"
	specificationCoverageTestBound      = "analysis is not bound to the complete execution snapshot"
	specificationCoverageTestStale      = "analysis outcome fields do not match the protocol-derived snapshot result"
)

func TestSpecificationCoverageHistoricalBundle(t *testing.T) {
	root := seedSpecificationCoverageTestBundle(t)
	assertSpecificationCoverageTestBundle(t, root, specificationCoverageTestRelease)

	// The manifest's pin authenticates raw bytes. The analysis's snapshot digest
	// authenticates the canonical document, so whitespace does not change it.
	raw := readSpecificationCoverageTestFile(t, root, specificationCoverageTestSnapshot)
	writeSpecificationCoverageTestPinnedDocument(t, root, "snapshot", append([]byte("\n "), raw...))
	assertSpecificationCoverageTestBundle(t, root, specificationCoverageTestRelease)
}

func TestSpecificationCoverageHistoricalProtocol(t *testing.T) {
	t.Run("source-pin", func(t *testing.T) {
		root := seedSpecificationCoverageTestBundle(t)
		testWrite(t, root, specificationCoverageTestSource, []byte("Changed source text\n"))
		assertSpecificationCoverageTestBundle(t, root, specificationCoverageTestRelease,
			specificationCoverageTestFinding(specificationCoverageTestSource, "source-digest", "source digest is stale"))
	})

	t.Run("preregistered-rules", func(t *testing.T) {
		root := seedSpecificationCoverageTestBundle(t)
		editSpecificationCoverageTestDocument(t, root, "protocol", func(document map[string]any) {
			specificationCoverageTestRow(document, "sources")["locator"] = "https://example.invalid/research?%74oken=placeholder"
			specificationCoverageTestRow(document, "concepts")["atomic"] = false
		})
		assertSpecificationCoverageTestBundle(t, root, specificationCoverageTestRelease,
			specificationCoverageTestFinding(specificationCoverageTestProtocol, "source-locator", "source 'garg-cyber-range-survey' has an unsafe or secret-bearing locator"),
			specificationCoverageTestFinding(specificationCoverageTestProtocol, "concept-atomicity", "concept 'range-topology' must be explicitly atomic"),
			specificationCoverageTestFinding(specificationCoverageTestSnapshot, "snapshot-join", "snapshot protocol digest is stale"))
	})
}

func TestSpecificationCoverageHistoricalSnapshot(t *testing.T) {
	t.Run("rectangular-stage-coverage", func(t *testing.T) {
		root := seedSpecificationCoverageTestBundle(t)
		editSpecificationCoverageTestDocument(t, root, "snapshot", func(document map[string]any) {
			result := specificationCoverageTestRow(document, "concept_results")
			result["stage_results"] = result["stage_results"].([]any)[:3] //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		})
		assertSpecificationCoverageTestBundle(t, root, specificationCoverageTestRelease,
			specificationCoverageTestFinding(specificationCoverageTestSnapshot, "stage-coverage", "'range-topology' does not have rectangular preregistered stage coverage"),
			specificationCoverageTestFinding(specificationCoverageTestAnalysis, "analysis-join", specificationCoverageTestBound),
			specificationCoverageTestFinding(specificationCoverageTestAnalysis, "analysis-stale", specificationCoverageTestStale))
	})

	t.Run("historical-source-archive", func(t *testing.T) {
		root := seedSpecificationCoverageTestBundle(t)
		snapshot := readSpecificationCoverageTestObject(t, root, specificationCoverageTestSnapshot)
		artifact := specificationCoverageTestRow(snapshot, "artifacts")
		archivePath := specificationCoverageTestArchiveDir + artifact["sha256"].(string) + ".json" //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		archive := readSpecificationCoverageTestObject(t, root, archivePath)
		// Syntactically valid base64 still has to decode to the pinned bytes.
		archive["content_base64"] = "Y2hhbmdlZA=="
		writeSpecificationCoverageTestObject(t, root, archivePath, archive)
		assertSpecificationCoverageTestBundle(t, root, specificationCoverageTestRelease,
			specificationCoverageTestFinding(artifact["path"].(string), "artifact-digest", "historical source archive is missing or does not match its exact pin")) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
	})
}

func TestSpecificationCoverageHistoricalAnalysisRecomputed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		edit   func(map[string]any)
		joined bool
	}{
		{"classification-counts", func(analysis map[string]any) { analysis["classification_counts"].(map[string]any)["missing"] = 0 }, true}, //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		{"load-bearing-summary", func(analysis map[string]any) { analysis["load_bearing_results"].(map[string]any)["passed"] = 11 }, true},   //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		{"request-results", func(analysis map[string]any) {
			specificationCoverageTestRow(analysis, "request_results")["concept_count"] = 7
		}, true},
		{"backend-leakage", func(analysis map[string]any) { analysis["backend_leakage"] = []any{map[string]any{"allowed": false}} }, true},
		{"execution-status", func(analysis map[string]any) { analysis["execution_status"] = "incomplete" }, true},
		{"evidence-status", func(analysis map[string]any) { analysis["evidence_status"] = "demonstrated" }, true},
		{"snapshot-digest", func(analysis map[string]any) {
			analysis["snapshot_sha256"] = "0000000000000000000000000000000000000000000000000000000000000000"
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := seedSpecificationCoverageTestBundle(t)
			editSpecificationCoverageTestDocument(t, root, "analysis", tc.edit)
			var want []Finding
			if !tc.joined {
				want = append(want, specificationCoverageTestFinding(specificationCoverageTestAnalysis, "analysis-join", specificationCoverageTestBound))
			}
			want = append(want, specificationCoverageTestFinding(specificationCoverageTestAnalysis, "analysis-stale", specificationCoverageTestStale))
			assertSpecificationCoverageTestBundle(t, root, specificationCoverageTestRelease, want...)
		})
	}
}

func seedSpecificationCoverageTestBundle(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, path := range []string{specificationCoverageTestRelease, specificationCoverageTestProtocol, specificationCoverageTestSnapshot, specificationCoverageTestAnalysis, specificationCoverageTestSource} {
		copySpecificationCoverageTestFile(t, root, path)
	}
	snapshot := readSpecificationCoverageTestObject(t, root, specificationCoverageTestSnapshot)
	for _, record := range snapshot["artifacts"].([]any) { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		digest := record.(map[string]any)["sha256"].(string) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		copySpecificationCoverageTestFile(t, root, specificationCoverageTestArchiveDir+digest+".json")
	}
	for _, name := range []string{"raes", "raes_contracts", "raes_processor"} {
		if err := os.MkdirAll(filepath.Join(root, "implementations/python/packages", name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func editSpecificationCoverageTestDocument(t *testing.T, root, label string, edit func(map[string]any)) {
	t.Helper()
	manifest := readSpecificationCoverageTestObject(t, root, specificationCoverageTestRelease)
	doc := readSpecificationCoverageTestObject(t, root, manifest[label+"_path"].(string)) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
	edit(doc)
	writeSpecificationCoverageTestPinnedDocument(t, root, label, marshalSpecificationCoverageTestObject(t, doc))
}

func writeSpecificationCoverageTestPinnedDocument(t *testing.T, root, label string, data []byte) {
	t.Helper()
	manifest := readSpecificationCoverageTestObject(t, root, specificationCoverageTestRelease)
	testWrite(t, root, manifest[label+"_path"].(string), data) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
	manifest[label+"_sha256"] = specificationCoverageTestDigest(data)
	writeSpecificationCoverageTestObject(t, root, specificationCoverageTestRelease, manifest)
}

func specificationCoverageTestDigest(data []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func copySpecificationCoverageTestFile(t *testing.T, root, path string) {
	t.Helper()
	testWrite(t, root, path, readSpecificationCoverageTestFile(t, specificationCoverageTestRepository, path))
}

func readSpecificationCoverageTestFile(t *testing.T, root, path string) []byte {
	t.Helper()
	opened, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = opened.Close() }()
	data, err := opened.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func readSpecificationCoverageTestObject(t *testing.T, root, path string) map[string]any {
	t.Helper()
	var result map[string]any
	if err := json.Unmarshal(readSpecificationCoverageTestFile(t, root, path), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func writeSpecificationCoverageTestObject(t *testing.T, root, path string, document map[string]any) {
	t.Helper()
	testWrite(t, root, path, marshalSpecificationCoverageTestObject(t, document))
}

func marshalSpecificationCoverageTestObject(t *testing.T, document map[string]any) []byte {
	t.Helper()
	bytes, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	return bytes
}

func specificationCoverageTestRow(document map[string]any, key string) map[string]any {
	return document[key].([]any)[0].(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
}

//nolint:dupword // The Python reference fixture needs separate exception scopes.
const specificationCoverageTestPython = `import json
import sys
from pathlib import Path
from tools import check_specification_coverage as reference
from tools.policy.common import InvalidInputError, load_bounded_json_object
from tools.specification_coverage._keys import MANIFEST_PATH

root, path = Path(sys.argv[1]), sys.argv[2]
try:
    try:
        manifest = load_bounded_json_object(root, path, max_bytes=2 * 1024 * 1024)
    except (OSError, InvalidInputError) as exc:
        raise InvalidInputError(f"cannot load evidence record {path!r}") from exc
    documents = reference._load_bundle_record(root, path, manifest)
except (OSError, InvalidInputError) as exc:
    findings = [reference._failure("specification-coverage-bundle-invalid", str(exc), MANIFEST_PATH)]
else:
    findings = reference.validate_historical_bundle(root, *documents)
print(json.dumps([{"rule_id": f.rule_id, "message": f.message, "path": f.path} for f in findings]))
raise SystemExit(bool(findings))
`

func compareSpecificationCoverageTestPython(t *testing.T, root, path string, want []Finding) {
	t.Helper()
	interpreter := os.Getenv("GOVERNANCE_REFERENCE_PYTHON")
	if interpreter == "" {
		return
	}
	if !filepath.IsAbs(interpreter) {
		t.Fatal("reference interpreter must be an absolute frozen environment path")
	}
	command := exec.CommandContext(t.Context(), interpreter, "-B", "-c", specificationCoverageTestPython, root, path) // #nosec G204 G702 -- Explicit reference interpreter, fixed script and test fixture root.
	command.Dir = specificationCoverageTestRepository
	output, runErr := command.Output()
	var exit *exec.ExitError
	if runErr != nil && (!errors.As(runErr, &exit) || exit.ExitCode() != 1 || len(exit.Stderr) > 0 || len(want) == 0) {
		t.Fatalf("reference execution failed: %v", runErr)
	}
	if runErr == nil && len(want) != 0 {
		t.Error("reference exited successfully on rejected input")
	}
	var got []Finding
	if err := json.Unmarshal(output, &got); err != nil {
		t.Fatalf("reference output %q: %v", output, err)
	}
	if len(got) == 0 {
		got = nil
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("recorded reference findings differ from Python (-want +Python):\n%s", diff)
	}
}

func TestSpecificationCoveragePortableReplay(t *testing.T) {
	root, err := filepath.Abs(specificationCoverageTestRepository)
	if err != nil {
		t.Fatal(err)
	}
	request := catalogParityNativeRequest(t)
	observer, err := openResearchObserver(request.ObserverPath, request.ObserverSHA256)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = observer.file.Close() })
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.root.Close() })
	t.Run("retained-snapshot", func(t *testing.T) {
		const path = specificationCoverageTestDir + "captures/capture-ad1a2e0e41c59e3c499d52ae8adbf5dd59fa0430a1a7b010deb7366e9f21c413/snapshot.json"
		document, err := researchBundleObject(repo, path)
		if err != nil {
			t.Fatal(err)
		}
		bundle := &specificationBundle{repo: repo, snapshot: document, snapshotPath: path}
		if err := bundle.replaySpecificationArtifacts(t.Context(), observer); err != nil {
			t.Fatal(err)
		}
		if len(bundle.findings) != 0 {
			t.Errorf("retained portable stage findings: %+v", bundle.findings)
		}
	})
	t.Run("invalid-pin-and-pointer", func(t *testing.T) {
		assertSpecificationCoveragePortableRefusal(t, repo, observer)
	})
}

func assertSpecificationCoveragePortableRefusal(t *testing.T, repo *repository, observer *researchObserver) {
	t.Helper()
	bundle := &specificationBundle{repo: repo, snapshotPath: "snapshot.json"}
	document, err := researchBundleValue([]byte(`{
		"artifacts":[{
			"artifact_id":"task", "kind":"experiment-task",
			"path":"contracts/fixtures/experiment-core/experiment-task-v1/valid/reference.json",
			"sha256":"stale", "validator":"experiment-task"
		}],
		"concept_results":[{
			"concept_id":"task", "stage_results":[{
				"stage_id":"contract", "outcome":"passed",
				"artifact_path":"contracts/fixtures/experiment-core/experiment-task-v1/valid/reference.json",
				"pointer":"/task_id"
			},{
				"stage_id":"contract", "outcome":"passed",
				"artifact_path":"contracts/fixtures/experiment-core/experiment-task-v1/valid/reference.json",
				"pointer":"/missing"
			}]
		}]
	}`), bundle.snapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	bundle.snapshot = document
	if err := bundle.replaySpecificationArtifacts(t.Context(), observer); err != nil {
		t.Fatal(err)
	}
	const fixture = "contracts/fixtures/experiment-core/experiment-task-v1/valid/reference.json"
	want := []Finding{
		specificationCoverageTestFinding(bundle.snapshotPath, "baseline-drift", "current source deviations do not join the exact historical baseline"),
		finding("research-evidence-source-state", "capture source identity is invalid or differs from current code", bundle.snapshotPath),
		finding("research-evidence-source-state", "base revision must join source identity", bundle.snapshotPath),
		specificationCoverageTestFinding(fixture, "artifact-digest", "artifact digest is invalid"),
		specificationCoverageTestFinding(fixture, "typed-evidence", "'task' stage 'contract' does not resolve its declared pointer"),
	}
	if diff := cmp.Diff(want, bundle.findings); diff != "" {
		t.Errorf("portable stage findings (-want +got):\n%s", diff)
	}
}

func TestSpecificationCoverageSourceDeviationBaseline(t *testing.T) {
	repo, err := openRepository(specificationCoverageTestRepository)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.root.Close() })
	const snapshot = specificationCoverageTestDir + "execution-snapshot-v3.json"
	document, err := researchBundleObject(repo, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	bundle := &specificationBundle{repo: repo, snapshot: document, snapshotPath: snapshot}
	bundle.validateSourceDeviations()
	if len(bundle.findings) != 0 {
		t.Fatalf("retained current snapshot drift: %+v", bundle.findings)
	}
	document.set("deviations", []any{newMapping()})
	bundle.validateSourceDeviations()
	want := []Finding{specificationCoverageTestFinding(snapshot, "baseline-drift", "current source deviations do not join the exact historical baseline")}
	if diff := cmp.Diff(want, bundle.findings); diff != "" {
		t.Errorf("source deviation findings (-want +got):\n%s", diff)
	}
}
