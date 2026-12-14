package conformance

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestMixedCatalogMatchesPythonReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/mixed-catalog-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected []struct {
		CaseID string `json:"case_id"`
		Digest string `json:"digest"`
	}
	if err = json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	ids := MixedCaseIDs()
	if len(ids) != 20 || len(expected) != 20 {
		t.Fatal("catalog incomplete")
	}
	for i, definition := range mixedCatalog() {
		digest, hashErr := mixedProbeDigest(definition)
		if hashErr != nil {
			t.Fatal(hashErr)
		}
		if ids[i] != expected[i].CaseID || digest != expected[i].Digest {
			t.Fatalf("catalog definition changed: %s %s, expected %s %s", ids[i], digest, expected[i].CaseID, expected[i].Digest)
		}
	}
	ids[0] = "changed"
	if MixedCaseIDs()[0] == "changed" {
		t.Fatal("caller mutated catalog")
	}
}

type emptyMixedHarness struct {
	panicComposition bool
	requests         []MixedRequest
}

func (h *emptyMixedHarness) EnvironmentDigest() string { return "sha256:" + strings.Repeat("a", 64) }
func (h *emptyMixedHarness) Composition(_ context.Context, request MixedRequest) (*MixedConfiguration, error) {
	h.requests = append(h.requests, request)
	if h.panicComposition {
		panic("PRIVATE-SENTINEL")
	}
	return nil, nil //nolint:nilnil // An absent configuration explicitly means the capability is unsupported.
}
func (h *emptyMixedHarness) Control(_ context.Context, request MixedRequest) (*MixedControlConfiguration, error) {
	h.requests = append(h.requests, request)
	return nil, nil //nolint:nilnil // An absent configuration explicitly means the capability is unsupported.
}
func TestMixedMissingConfigurationCannotPass(t *testing.T) {
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	h := &emptyMixedHarness{}
	report, err := r.CheckMixed(t.Context(), h, nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed || len(report.Cases) != 20 || len(report.CapabilityGaps) != 20 || report.NativeConformance {
		t.Fatal("missing configuration was counted as execution")
	}
	nonces := map[string]bool{}
	for _, request := range h.requests {
		if request.CollectionID == "" || nonces[request.CollectionID] {
			t.Fatal("case reused a collection identity")
		}
		nonces[request.CollectionID] = true
	}
	if _, err = r.checker.EncodeReport(report); err != nil {
		t.Fatal(err)
	}
}
func TestMixedSelectionUsesCatalogOrderAndIsValueFree(t *testing.T) {
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	h := &emptyMixedHarness{panicComposition: true}
	report, err := r.CheckMixed(t.Context(), h, []string{"edge-start-refused", "edge-executes", "edge-executes"})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Cases) != 2 || report.Cases[0].Name != "edge-executes" || report.Cases[0].Outcome != portable.OutcomeFailed {
		t.Fatal(report)
	}
	for _, c := range report.Cases {
		for _, d := range c.Diagnostics {
			if strings.Contains(d.Message, "PRIVATE-SENTINEL") {
				t.Fatal("callback value leaked")
			}
		}
	}
	for _, selection := range [][]string{{}, {"PRIVATE-SENTINEL"}} {
		if _, err = r.CheckMixed(t.Context(), h, selection); err == nil {
			t.Fatal("invalid selection accepted")
		}
	}
	if !slices.Equal(MixedCaseIDs(), MixedCaseIDs()) {
		t.Fatal("catalog unstable")
	}
}

func TestMixedConfigurationDigestProjectsOwnedMetadata(t *testing.T) {
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	digest, err := r.mixedConfigurationDigest(MixedConfiguration{}, binding.MixedBackendExecutionBindingV1{})
	if err != nil {
		t.Fatal(err)
	}
	if !validDigest(digest) {
		t.Fatal("configuration identity missing")
	}
}

func TestMixedReportMetadataMatchesIndependentPython(t *testing.T) {
	raw, err := os.ReadFile("testdata/mixed-metadata-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected struct {
		Version string `json:"version"`
		Tool    string `json:"tool_digest"`
		Probes  string `json:"probe_set_digest"`
	}
	if err = json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	runner, err := New(expected.Version)
	if err != nil {
		t.Fatal(err)
	}
	report, err := runner.CheckMixed(t.Context(), &emptyMixedHarness{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.ProbeSetDigest != expected.Probes || len(report.Cases) != 20 {
		t.Fatal("probe selection metadata differs from its source catalog")
	}
	for _, item := range report.Cases {
		if item.ToolDigest != expected.Tool {
			t.Fatalf("tool commitment %s differs from source %s", item.ToolDigest, expected.Tool)
		}
	}
}

func TestMixedRepeatedSelectionKeepsTheSourceDeduplicationRule(t *testing.T) {
	selected, err := mixedSelection(slices.Repeat([]string{"edge-executes"}, 4097))
	if err != nil || len(selected) != 1 || selected[0].id != "edge-executes" {
		t.Fatalf("a finite repeated selection acquired an unrelated input limit: %v", err)
	}
}

func TestMixedConfigurationCommitsConfiguredComponentNames(t *testing.T) {
	reference := readMixedLiveReference(t)
	input := mixedLiveInstallation(t, reference)
	components, err := mixedReferenceComponents(t, reference, &input)
	if err != nil {
		t.Fatal(err)
	}
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	configuration := MixedConfiguration{Installation: input, Components: components}
	before, err := runner.mixedConfigurationDigest(configuration, reference.Binding)
	if err != nil {
		t.Fatal(err)
	}
	component := components["sim"]
	originalManifest := manifestDocument(component)
	component.Name = "configured-sim"
	components["sim"] = component
	after, err := runner.mixedConfigurationDigest(configuration, reference.Binding)
	if err != nil {
		t.Fatal(err)
	}
	if after == before {
		t.Fatal("a changed configured component name retained the configuration commitment")
	}
	measured := newMixedMeasurement()
	measured.configuration = configuration
	measured.declaration = reference.Binding
	binding, err := runner.mixedReportBinding(mixedCatalog()[0], measured)
	if err != nil {
		t.Fatal(err)
	}
	for _, coordinate := range binding.Components {
		if coordinate.ComponentID == "sim" && coordinate.TargetName != "configured-sim" {
			t.Fatal("mixed report used the manifest identity in place of its configured target name")
		}
	}
	if !equalValue(originalManifest, manifestDocument(components["sim"])) {
		t.Fatal("configured component identity changed its manifest")
	}
}
