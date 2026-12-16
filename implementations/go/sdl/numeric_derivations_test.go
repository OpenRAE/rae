package sdl_test

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func numericSource(spelling string) string {
	return "name: example\nvariables: {v: {type: number, default: " + spelling + "}}\n" +
		`nodes: {box: {type: compute, runtime: {software_components: [{component_id: c, name: demo, model: "model-${v}-${v}"}]}}}` + "\n"
}

type numericReadbackFixture struct {
	files      fstest.MapFS
	node       string
	parameters map[string]any
}

func numericFixture(spelling, mode string) numericReadbackFixture {
	fixture := numericReadbackFixture{files: fstest.MapFS{"root.yaml": {Data: []byte(numericSource(spelling))}}, node: "box"}
	if !strings.Contains(mode, "module") {
		if strings.HasSuffix(mode, "provided") {
			fixture.parameters = map[string]any{"v": json.Number(spelling)}
		}
		return fixture
	}
	parameter := ""
	if strings.HasSuffix(mode, "provided") {
		parameter = ", parameters: {v: " + spelling + "}"
	}
	fixture.files["child.yaml"] = &fstest.MapFile{Data: []byte(numericSource(spelling) + "module: {id: example/child, version: 1.0.0, parameters: [v], exports: {nodes: [box]}}\n")}
	fixture.files["root.yaml"].Data = []byte("name: root\nimports: [{path: child.yaml, namespace: lib" + parameter + "}]\n")
	fixture.node = "lib.box"
	if strings.HasPrefix(mode, "nested") {
		fixture.files["wrapper.yaml"] = &fstest.MapFile{Data: []byte("name: wrapper\nmodule: {id: example/wrapper, version: 1.0.0, exports: {nodes: [lib.box]}}\nimports: [{path: child.yaml, namespace: lib}]\n")}
		fixture.files["root.yaml"].Data = []byte("name: root\nimports: [{path: wrapper.yaml, namespace: outer}]\n")
		fixture.node = "outer.lib.box"
	}
	return fixture
}

func TestNumericSnapshotReadback(t *testing.T) {
	for _, number := range []struct{ source, text string }{{"1", "1"}, {"1.0", "1"}, {"1e0", "1"}, {"1.5", "1.5"}, {"-0.0", "0"}, {"1e-6", "0.000001"}} {
		for _, mode := range []string{"root-default", "root-provided", "module-default", "module-provided", "nested-module-default"} {
			t.Run(number.source+"/"+mode, func(t *testing.T) { checkNumericReadback(t, number.source, number.text, mode) })
		}
	}
}

func checkNumericReadback(t *testing.T, spelling, rendered, mode string) {
	t.Helper()
	fixture := numericFixture(spelling, mode)
	family, err := sdl.ParseContext(sdl.SourceContext{Root: "root.yaml", FS: fixture.files}, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	instance, err := sdl.Instantiate(family, fixture.parameters)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := sdl.CanonicalBytes(instance)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := sdl.AdmitSnapshotWithContext(t.Context(), sealed, digest.SHA256(sealed))
	if err != nil {
		t.Fatalf("canonical readback: %v", err)
	}
	model := numericModel(t, restored.Document(), fixture.node)
	if model["model"] != "model-"+rendered+"-"+rendered {
		t.Fatalf("selected model=%v", model["model"])
	}
	after, err := sdl.CanonicalBytes(restored)
	if err != nil || digest.SHA256(after) != digest.SHA256(sealed) {
		t.Fatal("snapshot identity changed")
	}
}

func numericModel(t *testing.T, document map[string]any, node string) map[string]any {
	t.Helper()
	nodes := requireType[map[string]any](t, document["nodes"])
	runtime := requireType[map[string]any](t, requireType[map[string]any](t, nodes[node])["runtime"])
	return requireType[map[string]any](t, requireType[[]any](t, runtime["software_components"])[0])
}

func TestNumericRevisionCutover(t *testing.T) {
	old := "semantic_revision: raes-progressive-semantics/v1\n" + numericSource("1e-6")
	if _, err := sdl.Parse([]byte(old), sdl.DefaultParseOptions()); err == nil {
		t.Fatal("old revision admitted")
	}
	adopted := strings.ReplaceAll(strings.ReplaceAll(old, "raes-progressive-semantics/v1", "raes-progressive-semantics/v2"), "model-${v}-${v}", "model-1e-06-1e-06")
	family, err := sdl.Parse([]byte(adopted), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	instance, err := sdl.Instantiate(family, nil)
	if err != nil {
		t.Fatal(err)
	}
	if numericModel(t, instance.Document(), "box")["model"] != "model-1e-06-1e-06" {
		t.Fatal("adoption changed selected name")
	}
}

func TestUnstableNumericBindingRefusedBeforeInstance(t *testing.T) {
	for _, number := range []string{"1e20", "9007199254740992.0"} {
		for _, finite := range []bool{false, true} {
			source := numericSource(number)
			if finite {
				source = strings.Replace(numericSource("1.0"), "default: 1.0", "default: 1.0, allowed_values: [1.0, "+number+"]", 1)
			}
			authored, err := sdl.Parse([]byte(source), sdl.DefaultParseOptions())
			if err != nil {
				t.Fatal(err)
			}
			if _, err = sdl.Instantiate(authored, nil); err == nil {
				t.Fatal("unstable numeric binding produced an instance")
			}
		}
	}
}

func TestNumericSnapshotRejectsChangedDerivations(t *testing.T) {
	authored, err := sdl.Parse([]byte(numericSource("1.0")), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	instance, err := sdl.Instantiate(authored, nil)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := sdl.CanonicalBytes(instance)
	if err != nil {
		t.Fatal(err)
	}
	for _, tamper := range []string{"field", "binding", "type", "pointer", "revision", "digest"} {
		t.Run(tamper, func(t *testing.T) { checkNumericTamper(t, sealed, tamper) })
	}
}

func checkNumericTamper(t *testing.T, sealed []byte, tamper string) {
	t.Helper()
	var snapshot map[string]any
	if err := json.Unmarshal(sealed, &snapshot); err != nil {
		t.Fatal(err)
	}
	scenario := requireType[map[string]any](t, snapshot["scenario"])
	provenance := requireType[map[string]any](t, scenario["instantiation_provenance"])
	binding := requireType[map[string]any](t, requireType[[]any](t, provenance["bindings"])[0])
	switch tamper {
	case "field":
		numericModel(t, scenario, "box")["model"] = "model-1.0-1.0"
	case "binding":
		binding["value"] = 1.5
	case "type":
		binding["value"] = true
	case "pointer":
		record := requireType[map[string]any](t, requireType[[]any](t, provenance["parameter_derivations"])[0])
		record["field_pointer"] = "/nodes/box/runtime/software_components/0/name"
	case "revision":
		scenario["semantic_revision"] = "raes-progressive-semantics/v1"
	}
	raw, err := canonjson.JCS(snapshotTestJSON(t, snapshot))
	if err != nil {
		t.Fatal(err)
	}
	expected := digest.SHA256(raw)
	if tamper == "digest" {
		expected = "sha256:" + strings.Repeat("0", 64)
	}
	if _, err = sdl.AdmitSnapshotWithContext(t.Context(), raw, expected); err == nil {
		t.Fatal("altered snapshot admitted")
	}
}

func TestNumericFiniteImageAndWholeField(t *testing.T) {
	source := strings.Replace(numericSource("1.0"), "default: 1.0", "default: 1.0, allowed_values: [1.0, 1.5]", 1)
	family, err := sdl.Parse([]byte(source), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	instance, err := sdl.Instantiate(family, nil)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := sdl.CanonicalBytes(instance)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := sdl.AdmitSnapshotWithContext(t.Context(), sealed, digest.SHA256(sealed))
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []sdl.Scenario{instance, restored} {
		image, found, imageErr := sdl.ParameterDerivationImage(scenario, "/nodes/box/runtime/software_components/0/model")
		if imageErr != nil || !found || image == nil {
			t.Fatalf("image unavailable: %v", imageErr)
		}
		values := requireType[[]any](t, image.Document())
		if len(values) != 2 || values[0] != "model-1-1" || values[1] != "model-1.5-1.5" {
			t.Fatalf("numeric image=%v", values)
		}
	}
	whole, err := sdl.Parse([]byte(strings.ReplaceAll(numericSource("1.5"), "model-${v}-${v}", "${v}")), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = sdl.Instantiate(whole, nil); err == nil {
		t.Fatal("whole-field number became a string")
	}
}

func TestNumericAuthoredIdentityUsesValues(t *testing.T) {
	identities := map[string]bool{}
	sources := map[string]bool{}
	for _, number := range []string{"1", "1.0", "1e0"} {
		source := []byte(numericSource(number))
		family, err := sdl.Parse(source, sdl.DefaultParseOptions())
		if err != nil {
			t.Fatal(err)
		}
		identity, err := sdl.CanonicalDigest(family)
		if err != nil {
			t.Fatal(err)
		}
		identities[identity], sources[digest.SHA256(source)] = true, true
	}
	if len(identities) != 1 || len(sources) != 3 {
		t.Fatal("authored and source-byte identities were conflated")
	}
}

func TestSnapshotFiniteDomainsBindTrustedIdentity(t *testing.T) {
	for _, whole := range []bool{false, true} {
		checkFiniteDomainIdentity(t, whole)
	}
}

func checkFiniteDomainIdentity(t *testing.T, whole bool) {
	t.Helper()
	source := strings.Replace(numericSource("1.0"), "default: 1.0", "default: 1.0, allowed_values: [1.0, 1.5]", 1)
	if whole {
		source = "name: example\nvariables: {v: {type: string, default: linux, allowed_values: [linux]}}\nnodes: {box: {type: compute, os: '${v}'}}\n"
	}
	family, err := sdl.Parse([]byte(source), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	instance, err := sdl.Instantiate(family, nil)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := sdl.CanonicalBytes(instance)
	if err != nil {
		t.Fatal(err)
	}
	trusted := digest.SHA256(sealed)
	var snapshot map[string]any
	if err = json.Unmarshal(sealed, &snapshot); err != nil {
		t.Fatal(err)
	}
	scenario := requireType[map[string]any](t, snapshot["scenario"])
	provenance := requireType[map[string]any](t, scenario["instantiation_provenance"])
	extendFiniteDomain(t, provenance, whole)
	changed, err := canonjson.JCS(snapshotTestJSON(t, snapshot))
	if err != nil {
		t.Fatal(err)
	}
	if digest.SHA256(changed) == trusted {
		t.Fatal("finite domain missing from identity")
	}
	if _, err = sdl.AdmitSnapshotWithContext(t.Context(), changed, trusted); err == nil {
		t.Fatal("changed domain inherited trusted identity")
	}
	// A caller-selected new digest cannot authenticate the original artifact.
	if _, err = sdl.AdmitSnapshotWithContext(t.Context(), changed, digest.SHA256(changed)); err != nil {
		t.Fatalf("consistent new artifact refused: %v", err)
	}
}

func extendFiniteDomain(t *testing.T, provenance map[string]any, whole bool) {
	t.Helper()
	if whole {
		constraint := requireType[map[string]any](t, requireType[[]any](t, provenance["capability_constraints"])[0])
		constraint["allowed_values"] = append(requireType[[]any](t, constraint["allowed_values"]), "windows")
	} else {
		record := requireType[map[string]any](t, requireType[[]any](t, provenance["parameter_derivations"])[0])
		for _, raw := range requireType[[]any](t, record["segments"]) {
			segment := requireType[map[string]any](t, raw)
			if segment["kind"] == "parameter" {
				segment["allowed_values"] = append(requireType[[]any](t, segment["allowed_values"]), 2)
			}
		}
	}
}
