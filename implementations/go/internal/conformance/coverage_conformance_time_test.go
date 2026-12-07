package conformance

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

func timeConformanceFixture(t *testing.T) (*Checker, timeVector) {
	t.Helper()
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("testdata/time-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []timeVector
	if err := json.Unmarshal(raw, &vectors); err != nil || len(vectors) == 0 {
		t.Fatalf("read time reference: %v", err)
	}
	return checker, vectors[0]
}

func changeTimeFixture(t *testing.T, raw []byte, change func(map[string]any)) []byte {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	change(document)
	updated, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	return updated
}

func TestTimeConformanceReportsMissingContractsAndInsufficientCapabilities(t *testing.T) {
	checker, v := timeConformanceFixture(t)
	v.Manifest = changeTimeFixture(t, v.Manifest, func(manifest map[string]any) {
		versions, _ := manifest["supported_contract_versions"].([]any)
		manifest["supported_contract_versions"] = slices.DeleteFunc(versions, func(entry any) bool { return entry == "realized-time-model-v1" })
		capabilities, _ := manifest["capabilities"].(map[string]any)
		time, _ := capabilities["time"].(map[string]any)
		time["supported_advancement_modes"] = []string{"real_time"}
		time["max_time_domains"], time["max_clocks"] = 1, 1
		time["supports_pause"], time["supports_exact_rational_mappings"] = false, false
	})
	model, _, _, err := checker.timeDeclaration(admitted(t, checker, "time-model-v1", v.Declaration))
	if err != nil {
		t.Fatal(err)
	}
	// The larger declaration needs capacities beyond the one-domain fixture.
	model.Domains["other-domain"] = model.Domains["time.domain.scenario"]
	model.Clocks["other-clock"] = model.Clocks["time.clock.scenario-clock"]
	model.Mappings["bridge"] = struct {
		Kind string `json:"mapping_kind"`
	}{Kind: "affine_rational"}
	gaps := timeGaps(v.manifest(t), model)
	want := []string{
		"capabilities.time missing required contracts: realized-time-model-v1", "unsupported time advancement modes: stepped",
		"time model requires 2 domains; backend limit is 1", "time model requires 2 clocks; backend limit is 1",
		"time model requires pause control", "time model requires exact rational mappings",
	}
	if !slices.Equal(gaps, want) {
		t.Fatalf("declared capability gaps = %v, want %v", gaps, want)
	}
}

func TestTimeConformanceBindsReadbackToAdmittedClockAuthority(t *testing.T) {
	checker, v := timeConformanceFixture(t)
	decl := admitted(t, checker, "time-model-v1", v.Declaration)
	for _, test := range []struct{ field, unexpected string }{
		{"authority_ref", "runtime.other-authority"},
		{"progression_policy_address", "time.policy.other-policy"},
	} {
		t.Run(test.field, func(t *testing.T) {
			evidence := v.evidence(t, checker)
			raw := changeTimeFixture(t, v.RuntimeState, func(state map[string]any) {
				clocks, _ := state["clocks"].(map[string]any)
				for _, value := range clocks {
					clock, _ := value.(map[string]any)
					clock[test.field] = test.unexpected
				}
			})
			state := admitted(t, checker, "time-runtime-state-v1", raw)
			evidence.RuntimeState = &state
			result := checker.CheckTimeModel(v.manifest(t), decl, evidence)
			requireTimeGap(t, result, "conformance.time-runtime-state-invalid")
		})
	}
}

func TestTimeConformanceRequiresAnAdmittedDeclaration(t *testing.T) {
	checker, v := timeConformanceFixture(t)
	result := checker.CheckTimeModel(binding.BackendManifestV2{}, validation.Value{}, v.evidence(t, checker))
	requireTimeGap(t, result, "conformance.time-capability-gap")
}

func requireTimeGap(t *testing.T, found []diagnostic.Diagnostic, code string) {
	t.Helper()
	if len(found) != 1 || found[0].Code != code || found[0].Severity != severityError {
		t.Fatalf("diagnostics = %+v, want one %s error", found, code)
	}
}
