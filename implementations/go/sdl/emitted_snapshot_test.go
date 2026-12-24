package sdl_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// clockSnapshotSource binds a guest clock. An open concern selects the second
// snapshot version.
const clockSnapshotSource = `name: guest-clock
variables:
  guest_offset: {type: integer, default: -120}
nodes:
  workstation:
    type: compute
    guest_wall_clock: {clock_ref: guest, mapping_ref: real-to-guest}
time_domains:
  real: {kind: wall_clock, tick_period_seconds: {numerator: 1, denominator: 1}, epoch: unix, visibility: runtime_only, description: Real time}
  guest: {kind: wall_clock, tick_period_seconds: {numerator: 1, denominator: 1}, epoch: unix, visibility: participant_visible, description: Guest time}
clocks:
  guest: {time_domain_ref: guest, authority_kind: backend, authority_ref: apparatus.guest-clock, monotonicity: non_decreasing, description: Guest clock}
time_domain_mappings:
  real-to-guest: {source_domain_ref: real, target_domain_ref: guest, mapping_kind: affine_rational, scale: {numerator: 1, denominator: 1}, offset_ticks: "${guest_offset}", description: Boot offset}
time_progression_policies:
  guest-policy: {clock_ref: guest, advancement_mode: real_time, synchronization_mode: authority, reset_behavior: unsupported, replay_behavior: unsupported, description: Real time}
`

const plainSnapshotSource = "name: plain\nnodes: {server: {type: compute}}\n"

// emittedSnapshot is the exact artifact that the writer ships.
type emittedSnapshot struct {
	instance sdl.InstantiatedScenario
	raw      []byte
	digest   string
}

func emitSnapshot(t *testing.T, source sdl.SourceContext) emittedSnapshot {
	t.Helper()
	family, err := sdl.ParseContext(source, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	instance, err := sdl.Instantiate(family, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sdl.CanonicalBytes(instance)
	if err != nil {
		t.Fatal(err)
	}
	return emittedSnapshot{instance: instance, raw: raw, digest: digest.SHA256(raw)}
}

func textSource(source string) sdl.SourceContext {
	return sdl.SourceContext{Root: "root.yaml", Sources: map[string][]byte{"root.yaml": []byte(source)}}
}

// typedSource selects an integer field of the recorded route scenario.
func typedSource() sdl.SourceContext {
	return textSource(strings.NewReplacer(
		"{type: string, default: blue, allowed_values: [blue, green]}", "{type: integer, default: 200}",
		"'/${value}/${value}'", "/",
		"status_code: 200", "status_code: '${value}'",
	).Replace(parameterImageScenario))
}

// workflowSource reuses the recorded workflow whose two branch targets differ.
func workflowSource(t *testing.T) sdl.SourceContext {
	t.Helper()
	raw, err := os.ReadFile("testdata/envelope-model-names.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []envelopeModelReference
	if err = json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("workflow fixture: %v", err)
	}
	return textSource(cases[0].Source)
}

func composedSource() sdl.SourceContext {
	return sdl.SourceContext{Root: "root.yaml", FS: numericFixture("1.5", "module-provided").files}
}

// checkEmittedSchema selects the published contract from the profile in raw.
func checkEmittedSchema(t *testing.T, raw []byte) error {
	t.Helper()
	var envelope struct {
		Profile string `json:"profile"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	contract, known := map[string]string{
		"raes-sdl-instantiated-snapshot/v2": "instantiated-scenario-snapshot-v1",
		"raes-sdl-instantiated-snapshot/v3": "instantiated-scenario-snapshot-v2",
	}[envelope.Profile]
	if !known {
		t.Fatalf("no published contract for emitted profile %q", envelope.Profile)
	}
	schemas, err := validation.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return schemas.CheckSchema(contract, raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 128})
}

// readbackCase gives the JSON values and reference identities that must survive.
type readbackCase struct {
	name       string
	source     sdl.SourceContext
	values     map[string]string
	references map[string]string
}

func TestEmittedSnapshotReadback(t *testing.T) {
	const (
		typedField      = "/nodes/host/runtime/applications/0/routes/0/responses/0/status_code"
		composedField   = "/nodes/lib.box/runtime/software_components/0/model"
		composedSegment = `{"allowed_values":[],"kind":"parameter","parameter":["lib","v"],"variable_type":"number"}`
	)
	for _, test := range []readbackCase{
		{
			name:   "plain",
			source: textSource(plainSnapshotSource),
			values: map[string]string{
				"/name":                              `"plain"`,
				"/nodes/server/type":                 `"compute"`,
				"/instantiation_provenance/bindings": `[]`,
			},
			references: map[string]string{"server": "nodes.server"},
		},
		{
			name:   "guest-wall-clock",
			source: textSource(clockSnapshotSource),
			values: map[string]string{
				"/nodes/workstation/guest_wall_clock":              `{"clock_ref":"guest","mapping_ref":"real-to-guest"}`,
				"/time_domain_mappings/real-to-guest/offset_ticks": `-120`,
			},
			references: map[string]string{"workstation": "nodes.workstation"},
		},
		{
			name:   "workflow-branch",
			source: workflowSource(t),
			values: map[string]string{
				"/workflows/flow/start":                        `"branch"`,
				"/workflows/flow/steps/branch/then":            `"execute"`,
				"/workflows/flow/steps/branch/else":            `"finish"`,
				"/workflows/flow/steps/branch/when/assertions": `["gate"]`,
				"/workflows/flow/steps/execute/objective":      `"first"`,
				"/workflows/flow/steps/execute/on_success":     `"finish"`,
			},
			references: map[string]string{"flow": "workflows.flow", "first": "objectives.first", "gate": "assertions.gate"},
		},
		{
			name:   "typed-scalar",
			source: typedSource(),
			values: map[string]string{
				typedField:                           `200`,
				"/instantiation_provenance/bindings": `[{"origin":"default","parameter":["value"],"value":200}]`,
				"/instantiation_provenance/parameter_derivations": `[{"field_pointer":"` + typedField + `","segments":[{"allowed_values":[],"kind":"parameter","parameter":["value"],"variable_type":"integer"}]}]`,
			},
			references: map[string]string{"nodes.host.services.http": "nodes.host.services.http"},
		},
		{
			name:   "composed-parameter",
			source: composedSource(),
			values: map[string]string{
				composedField: `"model-1.5-1.5"`,
				"/instantiation_provenance/imports/0/namespace": `["lib"]`,
				"/instantiation_provenance/imports/0/bindings":  `[{"origin":"provided","parameter":["v"],"value":1.5}]`,
				"/instantiation_provenance/parameter_derivations": `[{"field_pointer":"` + composedField + `","segments":[` +
					`{"kind":"literal","value":"model-"},` + composedSegment + `,{"kind":"literal","value":"-"},` + composedSegment + `]}]`,
			},
			references: map[string]string{"lib.box": "nodes.lib.box"},
		},
	} {
		t.Run(test.name, func(t *testing.T) { checkEmittedReadback(t, test) })
	}
}

func checkEmittedReadback(t *testing.T, test readbackCase) {
	t.Helper()
	emitted := emitSnapshot(t, test.source)
	if err := checkEmittedSchema(t, emitted.raw); err != nil {
		t.Fatalf("emitted snapshot fails its own schema: %v", err)
	}
	restored, err := sdl.AdmitSnapshotWithContext(t.Context(), emitted.raw, emitted.digest)
	if err != nil {
		t.Fatalf("emitted snapshot refused: %v", err)
	}
	for pointer, want := range test.values {
		if got := string(snapshotTestJSON(t, documentValue(t, restored.Document(), pointer))); got != want {
			t.Errorf("%s = %s, want %s", pointer, got, want)
		}
	}
	checkRestoredReferences(t, emitted.instance, restored, test.references)
	again, err := sdl.CanonicalBytes(restored)
	if err != nil || !bytes.Equal(again, emitted.raw) {
		t.Errorf("restored scenario emits different bytes: %v", err)
	}
}

func checkRestoredReferences(t *testing.T, instance, restored sdl.Scenario, references map[string]string) {
	t.Helper()
	before, err := sdl.ReferenceBindings(instance)
	if err != nil {
		t.Fatal(err)
	}
	after, err := sdl.ReferenceBindings(restored)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(before, after); diff != "" {
		t.Errorf("reference identities changed on readback:\n%s", diff)
	}
	for alias, want := range references {
		if diff := cmp.Diff([]string{want}, after[alias]); diff != "" {
			t.Errorf("reference %q:\n%s", alias, diff)
		}
	}
}

func documentValue(t *testing.T, document any, pointer string) any {
	t.Helper()
	for _, token := range jsonpointer.Tokens(pointer) {
		if items, ok := document.([]any); ok {
			index, valid := jsonpointer.ArrayIndex(token, len(items))
			if !valid {
				t.Fatalf("%s: no item %q", pointer, token)
			}
			document = items[index]
			continue
		}
		value, present := requireType[map[string]any](t, document)[token]
		if !present {
			t.Fatalf("%s: no member %q", pointer, token)
		}
		document = value
	}
	return document
}

func TestChangedSnapshotFailsTheOwningCheck(t *testing.T) {
	for _, test := range []struct {
		name, before, after string
		source              sdl.SourceContext
		staleDigest         bool
		schema, admission   string
	}{
		{name: "wrong-wire-name", source: workflowSource(t), before: `"then":"execute"`, after: `"then_step":"execute"`, schema: "contract-schema-mismatch", admission: "sdl-model-invalid"},
		{name: "inconsistent-derivation", source: composedSource(), before: `"model":"model-1.5-1.5"`, after: `"model":"model-1.5-2"`, admission: "sdl-model-invalid"},
		{name: "undeclared-branch-target", source: workflowSource(t), before: `"then":"execute"`, after: `"then":"absent"`, admission: "sdl-semantic-invalid"},
		{name: "foreign-clock", source: textSource(clockSnapshotSource), before: `"clock_ref":"guest","mapping_ref"`, after: `"clock_ref":"absent","mapping_ref"`, admission: "sdl-semantic-invalid"},
		{name: "clock-mapping-stale-digest", source: textSource(clockSnapshotSource), before: `"clock_ref":"guest","mapping_ref":"real-to-guest"`, after: `"clock_ref":"guest"`, staleDigest: true, admission: "sdl-scenario-invalid"},
		{name: "stale-digest", source: textSource(plainSnapshotSource), before: `"name":"plain"`, after: `"name":"other"`, staleDigest: true, admission: "sdl-scenario-invalid"},
	} {
		t.Run(test.name, func(t *testing.T) {
			emitted := emitSnapshot(t, test.source)
			if bytes.Count(emitted.raw, []byte(test.before)) != 1 {
				t.Fatalf("emitted snapshot does not contain %s exactly once", test.before)
			}
			changed, err := canonjson.JCS(bytes.Replace(emitted.raw, []byte(test.before), []byte(test.after), 1))
			if err != nil {
				t.Fatal(err)
			}
			requireErrorCode(t, "schema", checkEmittedSchema(t, changed), test.schema)
			_, err = sdl.AdmitSnapshotWithContext(t.Context(), changed, digest.SHA256(changed))
			if test.staleDigest {
				requireErrorCode(t, "current digest", err, "")
				_, err = sdl.AdmitSnapshotWithContext(t.Context(), changed, emitted.digest)
			}
			requireErrorCode(t, "admission", err, test.admission)
		})
	}
}

// requireErrorCode checks a stable error code. An empty want requires success.
func requireErrorCode(t *testing.T, check string, err error, want string) {
	t.Helper()
	got := ""
	if coded, ok := errors.AsType[interface {
		error
		Code() string
	}](err); ok {
		got = coded.Code()
	}
	if got != want || (err == nil) != (want == "") {
		t.Fatalf("%s check: got %v, want code %q", check, err, want)
	}
}
