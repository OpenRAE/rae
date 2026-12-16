package planning_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
)

func TestProvisioningOnlyRetainsNativeOwnerAndRejectsForeignPlans(t *testing.T) {
	for _, foreign := range []planning.ExecutionPlan{nil, replacedPlan{}} {
		if _, err := planning.ProvisioningOnly(foreign); err == nil {
			t.Fatal("foreign planning authority accepted")
		}
	}
}

func TestProvisioningOnlyRetainsNativePlanCoordinates(t *testing.T) {
	source := basicScenario + "workflows:\n  response:\n    start: finish\n    steps:\n      finish: {type: end}\n"
	input, err := planning.PlanWithManifest(compile(t, source), manifest(t), planning.Options{Scope: &planning.Scope{TargetName: new("retained-target")}})
	requireNoError(t, err)
	originalPhase := input.Plan.Orchestration()
	output, err := planning.ProvisioningOnly(input.Plan)
	requireNoError(t, err)
	if !planning.IsPlannerProduced(output.Plan) || output.Plan == input.Plan || !output.Plan.Valid() {
		t.Fatal("projection lost native independent authority")
	}
	if output.Plan.Model() != input.Plan.Model() || (string(requireJSON(t, output.Plan.Context())) != string(requireJSON(t, input.Plan.Context()))) || (string(requireJSON(t, output.Plan.Manifest())) != string(requireJSON(t, input.Plan.Manifest()))) {
		t.Fatal("projection changed original plan coordinates")
	}
	if string(requireJSON(t, output.Plan.Provisioning())) != string(requireJSON(t, input.Plan.Provisioning())) {
		t.Fatal("provisioning phase changed")
	}
	if len(field(output.Plan.Orchestration().Operations)) != 0 || len(field(output.Plan.Evaluation().Operations)) != 0 || output.Plan.ObservationOwner() != "provisioning" {
		t.Fatal("nonprovisioning phase retained")
	}
	if (string(requireJSON(t, input.Plan.Orchestration())) != string(requireJSON(t, originalPhase))) || len(field(originalPhase.Operations)) == 0 {
		t.Fatal("projection changed input")
	}
	if output.Resources["provisioning"] != input.Resources["provisioning"] || len(output.Resources) != 1 {
		t.Fatal("excluded resource count retained")
	}
	projected := output.Plan.Provisioning()
	field(field(projected.Operations)[0].Payload)["changed"] = json.RawMessage(`true`)
	if string(requireJSON(t, output.Plan.Provisioning())) != string(requireJSON(t, input.Plan.Provisioning())) {
		t.Fatal("caller mutated projection")
	}
}

func TestProvisioningOnlyFiltersOnlyExcludedDomainDiagnostics(t *testing.T) {
	input, err := planning.PlanWithManifest(compile(t, "name: cycle\nnodes:\n  a: {type: compute}\n  b: {type: compute}\ninfrastructure:\n  a: {dependencies: [b]}\n  b: {dependencies: [a]}\n"), manifest(t), planning.Options{})
	requireNoError(t, err)
	output, err := planning.ProvisioningOnly(input.Plan)
	requireNoError(t, err)
	if output.Plan.Valid() || len(output.Diagnostics) == 0 {
		t.Fatal("projection erased retained errors")
	}
	for _, d := range output.Diagnostics {
		if d.Domain == "orchestration" || d.Domain == "evaluation" {
			t.Fatal("excluded diagnostic retained")
		}
	}
}

func TestProvisioningOnlyExcludesMissingOtherCapabilities(t *testing.T) {
	m := manifest(t)
	raw, err := json.Marshal(m)
	requireNoError(t, err)
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	caps, ok := doc["capabilities"].(map[string]any)
	if !ok {
		t.Fatal("manifest capabilities absent")
	}
	delete(caps, "orchestrator")
	delete(caps, "evaluator")
	bindings := []any{}
	rows, ok := doc["concept_bindings"].([]any)
	if !ok {
		t.Fatal("manifest bindings absent")
	}
	for _, item := range rows {
		row, ok := item.(map[string]any)
		if !ok {
			t.Fatal("manifest binding is not an object")
		}
		scope, _ := row["scope"].(string)
		if !strings.HasPrefix(scope, "capabilities.orchestrator.") && !strings.HasPrefix(scope, "capabilities.evaluator.") {
			bindings = append(bindings, row)
		}
	}
	doc["concept_bindings"] = bindings
	raw, err = json.Marshal(doc)
	requireNoError(t, err)
	m = binding.BackendManifestV2{}
	if err = json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	source := basicScenario + "workflows:\n  response:\n    start: finish\n    steps:\n      finish: {type: end}\n"
	input, err := planning.PlanWithManifest(compile(t, source), m, planning.Options{})
	requireNoError(t, err)
	if input.Plan.Valid() {
		t.Fatal("missing orchestrator fixture did not exercise admission")
	}
	output, err := planning.ProvisioningOnly(input.Plan)
	requireNoError(t, err)
	if !output.Plan.Valid() {
		t.Fatalf("excluded phase prevented provisioning: %+v", output.Diagnostics)
	}
	if input.Plan.Valid() {
		t.Fatal("projection erased input findings")
	}
}
