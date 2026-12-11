package governance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/tooling/go/internal/researchcapture"
)

const formalValidationTestDir = "docs/research/formal-semantic-validation/"

const (
	formalValidationTestManifest = formalValidationTestDir + "bundles/base-v1.json"
	formalValidationTestIndex    = formalValidationTestDir + "bundle-manifest.json"
	formalValidationTestProtocol = formalValidationTestDir + "protocol-v1.json"
	formalValidationTestCorpus   = formalValidationTestDir + "corpus/manifest-v1.json"
	formalValidationTestSnapshot = formalValidationTestDir + "execution-snapshot-v1.json"
	formalValidationTestAnalysis = formalValidationTestDir + "analysis-v1.json"
)

func TestFormalValidationMissingExplicitBundle(t *testing.T) {
	const missing = formalValidationTestDir + "bundles/missing.json"
	checkFormalValidationTestBundle(t, t.TempDir(), missing, formalValidationTestFinding(
		formalValidationTestIndex, "formal-validation-bundle-load", "cannot load evidence record '"+missing+"'",
	))
}

func TestFormalValidationRetainedBaseBundle(t *testing.T) {
	root := seedFormalValidationTestBundle(t)
	// The retained claim refers to the index as a file, and the private checker
	// is given a single manifest independently of the index's contents.
	testWrite(t, root, formalValidationTestIndex, []byte("{}"))
	checkFormalValidationTestBundle(t, root, formalValidationTestManifest)
}

func TestFormalValidationRetainedBundleDigestJoins(t *testing.T) {
	for _, artifact := range []struct{ label, path string }{
		{"protocol", formalValidationTestProtocol},
		{"corpus", formalValidationTestCorpus},
		{"snapshot", formalValidationTestSnapshot},
		{"analysis", formalValidationTestAnalysis},
	} {
		t.Run(artifact.label, func(t *testing.T) {
			root := seedFormalValidationTestBundle(t)
			data := append(readFormalValidationTestFile(t, root, artifact.path), '\n')
			testWrite(t, root, artifact.path, data)
			checkFormalValidationTestBundle(t, root, formalValidationTestManifest, formalValidationTestFinding(
				formalValidationTestManifest, "formal-validation-release-digest", "release "+artifact.label+" path or SHA-256 pin is stale",
			))
		})
	}
	t.Run("additional-artifact", func(t *testing.T) {
		root := seedFormalValidationTestBundle(t)
		manifest := formalValidationTestObject(t, root, formalValidationTestManifest)
		const fixture = formalValidationTestDir + "corpus/schema-valid.sdl.yaml"
		manifest["artifacts"] = []map[string]string{{
			"artifact_id": "schema-fixture",
			"kind":        "corpus-input",
			"path":        fixture,
			"sha256":      strings.Repeat("0", 64),
		}}
		writeFormalValidationTestObject(t, root, formalValidationTestManifest, manifest)
		checkFormalValidationTestBundle(t, root, formalValidationTestManifest, formalValidationTestFinding(
			formalValidationTestManifest, "formal-validation-release-digest", "release artifact 'schema-fixture' path or SHA-256 pin is stale",
		))
	})
}

func TestFormalValidationRetainedBundleClaimResults(t *testing.T) {
	analysisFinding := func(rule, message string) Finding {
		return formalValidationTestFinding(formalValidationTestAnalysis, rule, message)
	}
	for _, tc := range []struct {
		name   string
		mutate func(map[string]any)
		want   []Finding
	}{
		{
			name: "analysis-join",
			mutate: func(analysis map[string]any) {
				analysis["execution_id"] = "foreign-execution"
			},
			want: []Finding{analysisFinding("formal-validation-analysis-join", "analysis must bind the selected protocol, corpus, and execution")},
		},
		{
			name: "forged-measure",
			mutate: func(analysis map[string]any) {
				formalValidationTestRow(analysis, "claim_results", "claim_class_id", "semantic-consistency")["participant_obligation_count"] = 0
			},
			want: []Finding{analysisFinding("formal-validation-analysis-drift", "claim result 'semantic-consistency' field participant_obligation_count does not match frozen observations")},
		},
		{
			name: "unsupported-claim-promotion",
			mutate: func(analysis map[string]any) {
				formalValidationTestRow(analysis, "claim_results", "claim_class_id", "constraint-satisfiability")["evidence_status"] = "demonstrated"
			},
			want: []Finding{
				analysisFinding("formal-validation-analysis-drift", "claim result 'constraint-satisfiability' field evidence_status does not match frozen observations"),
				analysisFinding("formal-validation-unsupported-overclaim", "unproven or refuted class 'constraint-satisfiability' cannot be promoted"),
			},
		},
		{
			name: "unknown-claim",
			mutate: func(analysis map[string]any) {
				formalValidationTestRow(analysis, "claim_results", "claim_class_id", "schema-validity")["claim_class_id"] = "unknown"
			},
			want: []Finding{
				analysisFinding("formal-validation-analysis-result-join", "unknown claim result 'unknown'"),
				analysisFinding("formal-validation-analysis-result-coverage", "analysis must contain exactly one result per claim class"),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := seedFormalValidationTestBundle(t)
			analysis := formalValidationTestObject(t, root, formalValidationTestAnalysis)
			tc.mutate(analysis)
			writePinnedFormalValidationTestDocument(t, root, formalValidationTestAnalysis, "analysis_sha256", analysis)
			checkFormalValidationTestBundle(t, root, formalValidationTestManifest, tc.want...)
		})
	}
}

func TestFormalValidationRetainedBundleRejectsFabricatedUnsupportedObservation(t *testing.T) {
	for _, tc := range []struct{ field, value string }{
		{"diagnostic_kind", "invented"},
		{"result_digest", strings.Repeat("0", 64)},
	} {
		t.Run(tc.field, func(t *testing.T) {
			root := seedFormalValidationTestBundle(t)
			snapshot := formalValidationTestObject(t, root, formalValidationTestSnapshot)
			const id = "whole-scenario-satisfiable-request"
			formalValidationTestRow(snapshot, "observations", "case_id", id)[tc.field] = tc.value
			writePinnedFormalValidationTestDocument(t, root, formalValidationTestSnapshot, "snapshot_sha256", snapshot)
			checkFormalValidationTestBundle(t, root, formalValidationTestManifest, formalValidationTestFinding(
				formalValidationTestSnapshot, "formal-validation-unsupported-observation", "unsupported observation '"+id+"' must not synthesize diagnostics or results",
			))
		})
	}
}

func TestFormalValidationRetainedBundleRejectsUnsafeDocumentPath(t *testing.T) {
	root := seedFormalValidationTestBundle(t)
	manifest := formalValidationTestObject(t, root, formalValidationTestManifest)
	manifest["protocol_path"] = formalValidationTestDir + "../formal-semantic-validation/protocol-v1.json"
	writeFormalValidationTestObject(t, root, formalValidationTestManifest, manifest)
	checkFormalValidationTestBundle(t, root, formalValidationTestManifest, formalValidationTestFinding(
		formalValidationTestIndex, "formal-validation-bundle-load", "'"+formalValidationTestManifest+"' contains unsafe or missing protocol_path",
	))
}

func TestFormalValidationRetainedBundleDocumentBounds(t *testing.T) {
	const limit = 512 * 1024
	t.Run("exact-byte-limit", func(t *testing.T) {
		root := seedFormalValidationTestBundle(t)
		body := readFormalValidationTestFile(t, root, formalValidationTestAnalysis)
		testWrite(t, root, formalValidationTestAnalysis, append(body, strings.Repeat(" ", limit-len(body))...))
		checkFormalValidationTestBundle(t, root, formalValidationTestManifest, formalValidationTestFinding(
			formalValidationTestManifest, "formal-validation-release-digest", "release analysis path or SHA-256 pin is stale",
		))
	})
	for _, tc := range []struct {
		name, body, message string
	}{
		{"exceeds-byte-limit", "{}" + strings.Repeat(" ", limit-1), "'" + formalValidationTestAnalysis + "' exceeds the 524288-byte limit"},
		{"duplicate-key", `{"revision":1,"revision":1}`, "duplicate JSON key 'revision'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := seedFormalValidationTestBundle(t)
			testWrite(t, root, formalValidationTestAnalysis, []byte(tc.body))
			checkFormalValidationTestBundle(t, root, formalValidationTestManifest, formalValidationTestFinding(
				formalValidationTestIndex, "formal-validation-bundle-load", tc.message,
			))
		})
	}
}

func checkFormalValidationTestBundle(t *testing.T, root, manifest string, want ...Finding) {
	t.Helper()
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.root.Close() })
	result, err := checkFormalValidationBundle(t.Context(), repo, manifest)
	if err != nil {
		t.Fatal(err)
	}
	if len(want) != 0 || len(result.Findings) != 0 {
		if diff := cmp.Diff(want, result.Findings); diff != "" {
			t.Errorf("findings (-want +Go):\n%s", diff)
		}
	}
	wantExit := 0
	if len(want) != 0 {
		wantExit = 1
	}
	if result.ExitCode != wantExit || result.Text != "" {
		t.Errorf("exit %d and text %q, want exit %d and empty text", result.ExitCode, result.Text, wantExit)
	}
}

func formalValidationTestFinding(path, rule, message string) Finding {
	return Finding{RuleID: rule, Message: message, Path: &path}
}

func seedFormalValidationTestBundle(t *testing.T) string {
	t.Helper()
	const source = "../../../.."
	root := t.TempDir()
	fixtures := []string{
		formalValidationTestManifest, formalValidationTestIndex,
		formalValidationTestProtocol, formalValidationTestCorpus, formalValidationTestSnapshot, formalValidationTestAnalysis,
		formalValidationTestDir + "corpus/schema-valid.sdl.yaml",
		formalValidationTestDir + "corpus/schema-invalid-unknown-field.sdl.yaml",
		formalValidationTestDir + "corpus/semantic-valid.sdl.yaml",
		formalValidationTestDir + "corpus/semantic-invalid-dangling-ref.sdl.yaml",
		formalValidationTestDir + "corpus/semantic-invalid-ambiguous-ref.sdl.yaml",
		formalValidationTestDir + "corpus/semantic-invalid-feature-cycle.sdl.yaml",
		formalValidationTestDir + "corpus/workflow-reachable.sdl.yaml",
		formalValidationTestDir + "corpus/workflow-unreachable.sdl.yaml",
		formalValidationTestDir + "corpus/determinism-a.sdl.yaml",
		formalValidationTestDir + "corpus/determinism-b.sdl.yaml",
		"docs/decisions/issue-168-formal-semantic-validation-reachability-preflight.md",
		"implementations/python/tests/test_sem_208_participant_behavior.py",
		"implementations/python/tests/test_sem_211_participant_action_semantics.py",
		"implementations/python/tests/test_run_308_concurrent_participant_execution.py",
		"implementations/python/tests/test_participant_runtime_invariants.py",
		"implementations/python/tests/test_sem_212_participant_attribution_semantics.py",
		"implementations/python/tests/test_sem_215_participant_outcome_interpretation.py",
		"implementations/python/tests/test_realization_honesty_conformance.py",
		"implementations/python/tests/test_pipeline_determinism.py",
		"implementations/python/tests/test_semantics_planner.py",
		"specs/formal/workflows/state-machine.md",
	}
	for _, path := range fixtures {
		testWrite(t, root, path, readFormalValidationTestFile(t, source, path))
	}
	return root
}

func readFormalValidationTestFile(t *testing.T, root, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, path)) // #nosec G304 -- Test callers select fixed fixture paths.
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func formalValidationTestObject(t *testing.T, root, path string) map[string]any {
	t.Helper()
	var result map[string]any
	if err := json.Unmarshal(readFormalValidationTestFile(t, root, path), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func writeFormalValidationTestObject(t *testing.T, root, path string, value map[string]any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	testWrite(t, root, path, data)
	return data
}

func writePinnedFormalValidationTestDocument(t *testing.T, root, path, digestKey string, value map[string]any) {
	t.Helper()
	data := writeFormalValidationTestObject(t, root, path, value)
	manifest := formalValidationTestObject(t, root, formalValidationTestManifest)
	digest := sha256.Sum256(data)
	manifest[digestKey] = hex.EncodeToString(digest[:])
	writeFormalValidationTestObject(t, root, formalValidationTestManifest, manifest)
}

func formalValidationTestRow(document map[string]any, listKey, idKey, id string) map[string]any {
	for _, item := range document[listKey].([]any) { //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		result := item.(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
		if result[idKey] == id {
			return result
		}
	}
	panic("retained " + listKey + " is missing a row with " + idKey + " " + id)
}

func TestFormalValidationRetainedRetestBundles(t *testing.T) {
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, release := range []string{"satisfiability-v1", "retest-v2", "retest-v4", "retest-v16", "retest-v74"} {
		t.Run(release, func(t *testing.T) {
			checkFormalValidationTestBundle(t, root, formalValidationTestDir+"bundles/"+release+".json")
		})
	}
}

func TestFormalValidationPortableReplay(t *testing.T) {
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.root.Close() })
	request := catalogParityNativeRequest(t)
	observer, err := openResearchObserver(request.ObserverPath, request.ObserverSHA256)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = observer.file.Close() })
	inventory, err := researchcapture.Inspect(t.Context(), root, "formal-semantic-validation")
	if err != nil {
		t.Fatal(err)
	}
	release, err := loadFormalRelease(repo, inventory.Selected)
	if err != nil {
		t.Fatal(err)
	}
	corpus, err := readFormalBundleObject(repo, scientificString(release.manifest, "corpus_path"))
	if err != nil {
		t.Fatal(err)
	}
	recorded, err := readFormalBundleObject(repo, scientificString(release.manifest, "snapshot_path"))
	if err != nil {
		t.Fatal(err)
	}
	historical := dslByID(dslRows(recorded.get("observations")), "case_id")
	cases := dslByID(dslRows(corpus.get("cases")), "case_id")
	for _, id := range []string{"schema-valid-control", "schema-unknown-field", "semantic-resolved-objective", "semantic-dangling-assertion", "semantic-ambiguous-reference", "semantic-feature-cycle", "workflow-reachable-control", "workflow-unreachable-step", "compile-repeatability-control", "compile-non-vacuity-control"} {
		t.Run(id, func(t *testing.T) {
			checkFormalPortableReplayCase(t, repo, observer, cases[id], historical[id])
		})
	}
}

func checkFormalPortableReplayCase(t *testing.T, repo *repository, observer *researchObserver, declared, historical *mapping) {
	t.Helper()
	result, err := replayFormalPortableCase(t.Context(), repo, observer, declared)
	if err != nil {
		t.Fatal(err)
	}
	if !dslMatches(declared.get("expected_outcome"), result.outcome) {
		t.Errorf("outcome = %q, want %s", result.outcome, pythonRepr(declared.get("expected_outcome")))
	}
	if result.outcome == "rejected" && result.refusal == nil || result.outcome != "rejected" && !relatedWorkSHA.MatchString(result.digest) {
		t.Errorf("observation did not include its diagnostic or native digest for %q", result.outcome)
	}
	if !dslMatches(historical.get(formalResultDigestField), result.digest) {
		t.Errorf("formal fingerprint = %q, want %s", result.digest, pythonRepr(historical.get(formalResultDigestField)))
	}
	if result.refusal != nil && !dslMatches(historical.get("diagnostic_kind"), result.refusal.code) {
		t.Errorf("diagnostic kind = %q, want %s", result.refusal.code, pythonRepr(historical.get("diagnostic_kind")))
	}
}
