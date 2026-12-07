package processing

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const (
	release  = "12.0.0"
	repo     = "../../../../../"
	sentinel = "do-not-disclose-42"
	minimal  = "name: example\nnodes:\n  server: {type: compute}\n"
)

func readFile(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(name) //nolint:gosec // Tests read named repository fixtures.
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func stubManifest(t *testing.T) []byte {
	t.Helper()
	return readFile(t, repo+"contracts/fixtures/backend-manifest/backend-manifest-v2/valid/stub.json")
}

func files(entries map[string]string) fstest.MapFS {
	result := fstest.MapFS{}
	for name, content := range entries {
		result[name] = &fstest.MapFile{Data: []byte(content)}
	}
	return result
}

// TestLoadManifestRules covers each refusal and its exact size boundary.
func TestLoadManifestRules(t *testing.T) {
	stub := stubManifest(t)
	if manifest, err := LoadManifest(stub); err != nil || field(manifest.SchemaVersion) != "backend-manifest/v2" {
		t.Fatalf("stub manifest: %v", err)
	}
	padded := append(bytes.Clone(stub), bytes.Repeat([]byte(" "), MaxManifestBytes-len(stub))...)
	if _, err := LoadManifest(padded); err != nil {
		t.Fatalf("a manifest of exactly the limit was refused: %v", err)
	}
	var withEnvelope map[string]any
	if err := json.Unmarshal(stub, &withEnvelope); err != nil {
		t.Fatal(err)
	}
	withEnvelope["realization_envelope"] = map[string]any{"envelope_id": "e", "digest": "sha256:" + strings.Repeat("a", 64), "configuration_digest": "sha256:" + strings.Repeat("b", 64)}
	versions, _ := withEnvelope["supported_contract_versions"].([]any)
	withEnvelope["supported_contract_versions"] = append(versions, "realization-envelope-v1")
	envelope, err := json.Marshal(withEnvelope)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		data   []byte
		reason string
	}{
		"large":    {append(padded, ' '), "manifest exceeds the 1048576-byte limit"},
		"utf8":     {[]byte("{\"a\": \"\xff\"}"), "manifest must be UTF-8 encoded JSON"},
		"bom":      {append([]byte("\xef\xbb\xbf"), stub...), "manifest is not valid JSON: unexpected byte order mark"},
		"syntax":   {[]byte("{not json"), "manifest is not valid JSON: invalid-json"},
		"array":    {[]byte("[]"), "manifest must be a JSON object"},
		"digits":   {[]byte(`{"a": ` + strings.Repeat("9", 5000) + `}`), "manifest is not valid JSON: the document exceeds the decoder limits"},
		"depth":    {[]byte(strings.Repeat(`{"a":`, 70000) + "1" + strings.Repeat("}", 70000)), "manifest is not valid JSON: the document exceeds the decoder limits"},
		"schema":   {[]byte(`{"name": "` + sentinel + `"}`), "manifest is not a valid backend-manifest-v2"},
		"envelope": {envelope, "manifest declares a realization envelope the plan CLI cannot resolve; supply an envelope-free manifest or omit --manifest"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := LoadManifest(c.data)
			refused, ok := errors.AsType[*ManifestError](err)
			if !ok || refused.Error() != c.reason {
				t.Fatalf("error = %v, want %q", err, c.reason)
			}
			if category, _ := fault.CategoryOf(err); category != fault.InvalidInput {
				t.Fatalf("category = %v", category)
			}
		})
	}
}

// TestReferenceManifestsCarryTheRelease checks the release inputs.
func TestReferenceManifestsCarryTheRelease(t *testing.T) {
	target, err := DefaultManifest(release)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(target)
	if err != nil || !strings.Contains(string(encoded), `"`+release+`"`) {
		t.Fatalf("backend manifest = %s, %v", encoded, err)
	}
	processor, err := Manifest(release)
	if err != nil {
		t.Fatal(err)
	}
	if encoded, err := json.Marshal(processor); err != nil || !strings.Contains(string(encoded), `"`+release+`"`) {
		t.Fatalf("processor manifest = %s, %v", encoded, err)
	}
}

func defaultTarget(t *testing.T) binding.BackendManifestV2 {
	t.Helper()
	target, err := DefaultManifest(release)
	if err != nil {
		t.Fatal(err)
	}
	return target
}

// TestPlanProjectsAccountsValueFree covers issue #673 and the report shape.
func TestPlanProjectsAccountsValueFree(t *testing.T) {
	source := minimal + "accounts:\n  operator:\n    node: server\n    username: operator\n    credential_bindings:\n      - credential_id: login\n        purpose: primary_authentication\n        auth_method: password\n        material: {classification: secret_fixture, value: fixture-password}\n"
	report, err := Plan(t.Context(), PlanRequest{Files: files(map[string]string{"s.yaml": source}), Root: "s.yaml", Cache: t.TempDir(), Manifest: defaultTarget(t)})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(report.Document)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "fixture-password") || !strings.Contains(string(encoded), `"value_present":true`) || report.Document["scenario_name"] != "example" {
		t.Fatalf("report = %s", encoded)
	}
	invalid, err := Plan(t.Context(), PlanRequest{Files: files(map[string]string{"s.yaml": string(readFile(t, "testdata/invalid-plan.sdl.yaml"))}), Root: "s.yaml", Cache: t.TempDir(), Manifest: defaultTarget(t)})
	if err != nil || invalid.Valid || invalid.Document["diagnostics"] == nil {
		t.Fatalf("invalid plan = %+v, %v", invalid, err)
	}
	findings, _ := invalid.Document["diagnostics"].([]any)
	for _, item := range findings {
		finding, _ := item.(map[string]any)
		if keys := slices.Sorted(maps.Keys(finding)); !slices.Equal(keys, []string{"address", "code", "domain", "message", "severity"}) {
			t.Fatalf("diagnostic members = %v", keys)
		}
	}
	if _, err = Plan(t.Context(), PlanRequest{Files: files(map[string]string{"s.yaml": "name: [x\n"}), Root: "s.yaml", Cache: t.TempDir(), Manifest: defaultTarget(t)}); !isInvalid(err) {
		t.Fatalf("refused source error = %v", err)
	}
}

// TestPlanNeedsNoWritableCache plans a local scenario when the module cache
// cannot be created.
func TestPlanNeedsNoWritableCache(t *testing.T) {
	locked := t.TempDir()
	if err := os.Chmod(locked, 0o500); err != nil { //nolint:gosec // The test needs a directory that it cannot write.
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // Restores the test directory for its removal.
	cache := filepath.Join(locked, "cache")
	if err := os.Mkdir(cache, 0o700); err == nil {
		t.Skip("the test process can write to a read-only directory")
	}
	if _, err := Plan(t.Context(), PlanRequest{Files: files(map[string]string{"s.yaml": minimal}), Root: "s.yaml", Cache: cache, Manifest: defaultTarget(t)}); err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if _, err := os.Lstat(cache); !os.IsNotExist(err) {
		t.Fatalf("a local plan created the cache: %v", err)
	}
}

func isInvalid(err error) bool {
	category, known := fault.CategoryOf(err)
	return known && category == fault.InvalidInput
}

// TestReconcileReportsEachState covers the four outcomes and the version
// that a refusal names.
func TestReconcileReportsEachState(t *testing.T) {
	first := string(readFile(t, repo+"examples/scenarios/reconciliation-demo-v1.sdl.yaml"))
	second := string(readFile(t, repo+"examples/scenarios/reconciliation-demo-v2.sdl.yaml"))
	sources := files(map[string]string{"v1.yaml": first, "v2.yaml": second, "invalid.yaml": string(readFile(t, "testdata/invalid-plan.sdl.yaml")), "bad.yaml": "name: [x\n"})
	reconcile := func(baseline, candidate string) (Report, error) {
		return Reconcile(t.Context(), ReconcileRequest{Baseline: Source{Files: sources, Root: baseline}, Candidate: Source{Files: sources, Root: candidate}, Cache: t.TempDir(), Manifest: defaultTarget(t)})
	}
	report, err := reconcile("v1.yaml", "v2.yaml")
	actions, _ := report.Document["actions"].(map[string]any)
	if err != nil || !report.Valid || report.Document["status"] != "reconciled" || actions["create"] == json.Number("0") {
		t.Fatalf("reconciled = %+v, %v", report.Document["status"], err)
	}
	same, err := reconcile("v1.yaml", "v1.yaml")
	counts, _ := same.Document["actions"].(map[string]any)
	if err != nil || counts["create"] != json.Number("0") || counts["update"] != json.Number("0") || counts["delete"] != json.Number("0") || counts["unchanged"] == json.Number("0") {
		t.Fatalf("unchanged = %v, %v", counts, err)
	}
	rejected, err := reconcile("invalid.yaml", "v2.yaml")
	if err != nil || rejected.Valid || rejected.Document["status"] != "baseline_rejected" || rejected.Document["actions"] != nil || rejected.Document["candidate"] != nil {
		t.Fatalf("baseline rejected = %+v, %v", rejected.Document, err)
	}
	candidate, err := reconcile("v1.yaml", "invalid.yaml")
	if err != nil || candidate.Valid || candidate.Document["status"] != "candidate_rejected" || candidate.Document["operations"] == nil {
		t.Fatalf("candidate rejected = %+v, %v", candidate.Document["status"], err)
	}
	for _, c := range []struct {
		baseline, candidate string
		version             Version
	}{{"bad.yaml", "v1.yaml", Baseline}, {"v1.yaml", "bad.yaml", Candidate}} {
		_, err := reconcile(c.baseline, c.candidate)
		refusal, ok := errors.AsType[*RefusalError](err)
		if !ok || refusal.Version != c.version || !isInvalid(err) || !strings.Contains(refusal.Error(), "scenario version refused") {
			t.Errorf("%s/%s: error = %v", c.baseline, c.candidate, err)
		}
	}
}

// TestAnalyzeExploitPath covers a completed analysis, a typed unsupported
// result, an unknown kind and a refused input.
func TestAnalyzeExploitPath(t *testing.T) {
	sources := files(map[string]string{
		"supported.json":   string(readFile(t, "testdata/exploit-path-supported.json")),
		"unsupported.json": string(readFile(t, "testdata/exploit-path-unsupported.json")),
		"bad.json":         "{not json",
	})
	evidence, err := Analyze(t.Context(), AnalysisRequest{Kind: ExploitPath, Files: sources, Name: "supported.json"})
	if err != nil || evidence.Unsupported || evidence.Document["outcome"] == nil {
		t.Fatalf("supported = %+v, %v", evidence.Document["outcome"], err)
	}
	evidence, err = Analyze(t.Context(), AnalysisRequest{Kind: ExploitPath, Files: sources, Name: "unsupported.json", Profile: "raes-exploit-path-analysis-v1"})
	if err != nil || !evidence.Unsupported {
		t.Fatalf("unsupported = %+v, %v", evidence.Document["outcome"], err)
	}
	if _, err = Analyze(t.Context(), AnalysisRequest{Kind: ExploitPath, Files: sources, Name: "bad.json"}); err == nil {
		t.Fatal("a malformed input was analyzed")
	}
	if _, err = Analyze(t.Context(), AnalysisRequest{Kind: ExploitPath, Files: sources, Name: "absent.json"}); err == nil {
		t.Fatal("an absent input was analyzed")
	}
	if _, err = Analyze(t.Context(), AnalysisRequest{Kind: "other", Files: sources, Name: "supported.json"}); !isInvalid(err) {
		t.Fatalf("unknown kind error = %v", err)
	}
	if _, err = Analyze(t.Context(), AnalysisRequest{Kind: Satisfiability, Files: files(map[string]string{"s.yaml": minimal}), Name: "s.yaml", SolverPath: "relative/z3"}); err == nil {
		t.Fatal("an unadmitted solver was used")
	}
}

// TestAnalyzeSatisfiability runs the admitted solver that CI supplies.
func TestAnalyzeSatisfiability(t *testing.T) {
	solver := os.Getenv("RAES_TEST_Z3")
	if solver == "" {
		t.Skip("CI supplies the admitted solver")
	}
	evidence, err := Analyze(t.Context(), AnalysisRequest{Kind: Satisfiability, Files: files(map[string]string{"s.yaml": minimal}), Name: "s.yaml", SolverPath: solver, Cache: t.TempDir()})
	if err != nil || evidence.Document["outcome"] == nil {
		t.Fatalf("satisfiability = %+v, %v", evidence.Document["outcome"], err)
	}
}

// TestReadBoundedRefusesALargerInput checks the exact read bound.
func TestReadBoundedRefusesALargerInput(t *testing.T) {
	sources := files(map[string]string{"four": "1234", "five": "12345"})
	if data, err := readBounded(sources, "four", 4); err != nil || string(data) != "1234" {
		t.Fatalf("readBounded(four) = %q, %v", data, err)
	}
	if _, err := readBounded(sources, "five", 4); err == nil {
		t.Fatal("a larger input was read")
	}
}

// TestCheckConformanceReportsBothForms covers the default suite, a feature
// gap, a supplied manifest and the shared checker.
func TestCheckConformanceReportsBothForms(t *testing.T) {
	report, err := CheckConformance(t.Context(), ConformanceRequest{Release: release})
	if err != nil || !report.Passed || !strings.Contains(report.Text, "processor conformance: passed") || !json.Valid(report.JSON) {
		t.Fatalf("default = %+v, %v", report.Passed, err)
	}
	gap, err := CheckConformance(t.Context(), ConformanceRequest{Release: release, Features: []string{"runtime-control-plane"}})
	if err != nil || gap.Passed || !strings.Contains(string(gap.JSON), "runtime-control-plane") {
		t.Fatalf("gap = %+v, %v", gap.Passed, err)
	}
	target := defaultTarget(t)
	supplied, err := CheckConformance(t.Context(), ConformanceRequest{Release: release, Manifest: &target})
	if err != nil || !supplied.Passed {
		t.Fatalf("supplied = %+v, %v", supplied.Passed, err)
	}
	first, err := checker(release)
	if err != nil {
		t.Fatal(err)
	}
	if second, _ := checker(release); first != second {
		t.Fatal("the checker was built twice")
	}
	if _, err = CheckConformance(t.Context(), ConformanceRequest{}); err == nil {
		t.Fatal("a report without a release was built")
	}
}
