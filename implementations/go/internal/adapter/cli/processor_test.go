package cli

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const credentialScenario = `name: example
nodes:
  server: {type: compute}
accounts:
  operator:
    node: server
    username: operator
    credential_bindings:
      - credential_id: login
        purpose: primary_authentication
        auth_method: password
        material: {classification: secret_fixture, value: fixture-password}
`

func keys(value map[string]any) []string {
	result := make([]string, 0, len(value))
	for key := range value {
		result = append(result, key)
	}
	slices.Sort(result)
	return result
}

// TestManifestPrintsTheReferenceManifest checks the release identity.
func TestManifestPrintsTheReferenceManifest(t *testing.T) {
	got := run(t, Host{Release: "12.0.0"}, []string{"processor", "manifest"}, "")
	if got.code != 0 || !strings.Contains(got.stdout, `"12.0.0"`) {
		t.Fatalf("manifest = %+v", got)
	}
	decode(t, got.stdout)
}

// TestPlanEmitsTheContractEnvelope covers the plan shape, determinism, the
// required format and the value-free account projection (issue #673).
func TestPlanEmitsTheContractEnvelope(t *testing.T) {
	host := newWorkspace(t, map[string]string{"scenario.yaml": credentialScenario, "bad.yaml": "name: [" + sentinel + "\n"})
	got := run(t, host, []string{"processor", "plan", "scenario.yaml", "--format", "json"}, "")
	if got.code > 1 || !cmp.Equal(keys(decode(t, got.stdout)), []string{"diagnostics", "evaluation", "orchestration", "provisioning", "scenario_name"}) {
		t.Fatalf("plan = %+v", got)
	}
	if strings.Contains(got.stdout, "fixture-password") || !strings.Contains(got.stdout, `"value_present": true`) {
		t.Fatal("plan output exposes credential material")
	}
	if again := run(t, host, []string{"processor", "plan", "scenario.yaml", "--format", "json"}, ""); again.stdout != got.stdout {
		t.Fatal("plan output is not deterministic")
	}
	if missing := run(t, host, []string{"processor", "plan", "scenario.yaml"}, ""); missing.code != 2 {
		t.Fatalf("plan without --format = %+v", missing)
	}
	refused := run(t, host, []string{"processor", "plan", "bad.yaml", "--format", "json"}, "")
	if refused.code != 1 || refused.stdout != "" || strings.Count(refused.stderr, "\n") != 1 || !strings.Contains(refused.stderr, "could not compile bad.yaml: SDL parse failed [") || strings.Contains(refused.stderr, sentinel) {
		t.Fatalf("refused plan = %+v", refused)
	}
}

// TestManifestInputRefusals keeps each manifest rule a usage error without
// the rejected value.
func TestManifestInputRefusals(t *testing.T) {
	envelope, err := os.ReadFile(repo + "contracts/fixtures/backend-manifest/backend-manifest-v2/valid/stub.json")
	if err != nil {
		t.Fatal(err)
	}
	withEnvelope := envelopeManifest(t, envelope)
	cases := map[string]struct{ content, message string }{
		"not-json": {"{not json", "manifest is not valid JSON"},
		"array":    {"[]", "manifest must be a JSON object"},
		"bom":      {"\xef\xbb\xbf{}", "manifest is not valid JSON"},
		"utf8":     {"{\"a\": \"\xff\"}", "manifest must be UTF-8 encoded JSON"},
		"digits":   {`{"a": ` + strings.Repeat("9", 5000) + `}`, "the document exceeds the decoder limits"},
		"depth":    {strings.Repeat("[", 200000) + strings.Repeat("]", 200000), "manifest"},
		"large":    {`{"a": "` + strings.Repeat("x", 1<<20) + `"}`, "1048576"},
		"schema":   {`{"name": "` + sentinel + `"}`, "backend-manifest-v2"},
		"envelope": {withEnvelope, "realization envelope"},
	}
	files := map[string]string{"scenario.yaml": minimal}
	for name, c := range cases {
		files[name+".json"] = c.content
	}
	host := newWorkspace(t, files)
	for name, c := range cases {
		got := run(t, host, []string{"processor", "plan", "scenario.yaml", "--format", "json", "--manifest", name + ".json"}, "")
		if got.code != 2 || got.stdout != "" || !strings.Contains(got.stderr, c.message) || strings.Contains(got.stderr, sentinel) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := run(t, host, []string{"processor", "plan", "scenario.yaml", "--format", "json", "--manifest", "absent.json"}, ""); got.code != 2 {
		t.Errorf("absent manifest: %+v", got)
	}
	stub := newWorkspace(t, map[string]string{"scenario.yaml": minimal, "stub.json": string(envelope)})
	if got := run(t, stub, []string{"processor", "plan", "scenario.yaml", "--format", "json", "--manifest", "stub.json"}, ""); got.code != 0 {
		t.Errorf("supplied manifest: %+v", got)
	}
}

// TestReconcileReportsActionsAndAttributesRefusals covers the report shape,
// unchanged versions and the version named in a refusal.
func TestReconcileReportsActionsAndAttributesRefusals(t *testing.T) {
	first, err := os.ReadFile(repo + "examples/scenarios/reconciliation-demo-v1.sdl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(repo + "examples/scenarios/reconciliation-demo-v2.sdl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	host := newWorkspace(t, map[string]string{"v1.yaml": string(first), "v2.yaml": string(second), "bad.yaml": "name: [x\n"})
	got := run(t, host, []string{"processor", "reconcile", "v1.yaml", "v2.yaml", "--format", "json"}, "")
	report := decode(t, got.stdout)
	if got.code != 0 || !cmp.Equal(keys(report), []string{"actions", "baseline", "candidate", "operations", "snapshot_kind", "status"}) {
		t.Fatalf("reconcile = %+v", got)
	}
	same := decode(t, run(t, host, []string{"processor", "reconcile", "v1.yaml", "v1.yaml", "--format", "json"}, "").stdout)
	actions, _ := same["actions"].(map[string]any)
	if actions["create"] != float64(0) || actions["update"] != float64(0) || actions["delete"] != float64(0) {
		t.Fatalf("identical versions = %v", actions)
	}
	refused := run(t, host, []string{"processor", "reconcile", "v1.yaml", "bad.yaml", "--format", "json"}, "")
	if refused.code != 1 || refused.stdout != "" || !strings.Contains(refused.stderr, "could not compile bad.yaml") {
		t.Fatalf("refused candidate = %+v", refused)
	}
	if missing := run(t, host, []string{"processor", "reconcile", "v1.yaml", "v2.yaml"}, ""); missing.code != 2 {
		t.Fatalf("reconcile without --format = %+v", missing)
	}
}

// TestExploitPathRefusesMalformedInput keeps a value-free refusal.
func TestExploitPathRefusesMalformedInput(t *testing.T) {
	host := newWorkspace(t, map[string]string{"input.json": "{not-json " + sentinel})
	got := run(t, host, []string{"processor", "exploit-path", "input.json"}, "")
	if got.code != 1 || got.stdout != "" || strings.Contains(got.stderr, sentinel) || strings.Contains(got.stderr, "Traceback") {
		t.Fatalf("exploit-path = %+v", got)
	}
}

// TestConformanceFormatsAgree covers issue #222: JSON and text report the
// same result and exit status.
func TestConformanceFormatsAgree(t *testing.T) {
	host := Host{Release: "12.0.0"}
	report := run(t, host, []string{"conformance", "processor"}, "")
	if report.code != 0 || decode(t, report.stdout)["subject_kind"] != "processor" {
		t.Fatalf("json = %+v", report)
	}
	text := run(t, host, []string{"conformance", "processor", "--format", "text"}, "")
	if text.code != 0 || !strings.Contains(text.stdout, "processor conformance: passed") || !strings.Contains(text.stdout, "native conformance: false") {
		t.Fatalf("text = %+v", text)
	}
	gap := run(t, host, []string{"conformance", "processor", "--feature", "runtime-control-plane"}, "")
	gaps, _ := decode(t, gap.stdout)["unsupported_capability_gaps"].([]any)
	if gap.code != 1 || !cmp.Equal(gaps, []any{"runtime-control-plane"}) {
		t.Fatalf("gap = %+v", gap)
	}
	if textGap := run(t, host, []string{"conformance", "processor", "--feature", "runtime-control-plane", "--format", "text"}, ""); textGap.code != 1 {
		t.Fatalf("text gap = %+v", textGap)
	}
	if bad := run(t, host, []string{"conformance", "processor", "--format", "html"}, ""); bad.code != 2 {
		t.Fatalf("html = %+v", bad)
	}
}

// envelopeManifest adds a schema-valid realization envelope to a manifest.
func envelopeManifest(t *testing.T, raw []byte) string {
	t.Helper()
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["realization_envelope"] = map[string]any{"envelope_id": "envelope", "digest": "sha256:" + strings.Repeat("a", 64), "configuration_digest": "sha256:" + strings.Repeat("b", 64)}
	versions, _ := manifest["supported_contract_versions"].([]any)
	manifest["supported_contract_versions"] = append(versions, "realization-envelope-v1")
	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}
