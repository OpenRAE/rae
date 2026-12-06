package planning_test

import (
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
)

type testApparatusResolver func(admission.Fragment, binding.BackendManifestV2) (planning.Closure, error)

func (resolve testApparatusResolver) Resolve(requirement admission.Fragment, manifest binding.BackendManifestV2) (planning.Closure, error) {
	return resolve(requirement, manifest)
}

func TestPlannerFreezesExplicitApparatusDecisions(t *testing.T) {
	compiled := compile(t, `name: delegated
realization: {default: unspecified}
nodes:
  server:
    type: compute
    runtime:
      environment: [{name: SETTING, value: example, value_classification: plain}]
`)
	target := manifest(t)
	wantManifest := string(requireJSON(t, target))
	delegated := make(map[planning.RequirementKey]bool)
	for _, requirement := range compiled.Model().View().RealizationRequirements {
		if requirement.Delegated || requirement.RecursivePending {
			delegated[planning.RequirementKey{Address: requirement.Address, FieldPath: requirement.FieldPath, RequirementKind: requirement.Kind}] = true
		}
	}
	if len(delegated) == 0 {
		t.Fatal("fixture did not include delegated realization")
	}
	refusal := errors.New("apparatus decision unavailable")
	for _, row := range []struct {
		name      string
		closure   planning.Closure
		resolve   error
		wantError bool
	}{
		{name: "open", closure: planning.OpenWorld},
		{name: "closed", closure: planning.ClosedWorld},
		{name: "resolver unavailable", resolve: refusal, wantError: true},
		{name: "unsupported closure", closure: "unknown", wantError: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			checkApparatusDecision(t, compiled, target, wantManifest, delegated, row.closure, row.resolve, row.wantError)
		})
	}
}

func checkApparatusDecision(t *testing.T, compiled processor.Compilation, target binding.BackendManifestV2, wantManifest string, delegated map[planning.RequirementKey]bool, closure planning.Closure, refusal error, wantError bool) {
	t.Helper()
	calls := make(map[planning.RequirementKey]planning.Closure)
	resolve := testApparatusResolver(func(fragment admission.Fragment, received binding.BackendManifestV2) (planning.Closure, error) {
		if string(requireJSON(t, received)) != wantManifest {
			t.Fatal("resolver was not given the selected backend")
		}
		key := apparatusRequirementKey(t, fragment)
		if !delegated[key] || calls[key] != "" {
			t.Fatalf("unexpected or repeated apparatus decision: %+v", key)
		}
		calls[key] = closure
		return closure, refusal
	})
	result, err := planning.PlanWithManifest(compiled, target, planning.Options{ApparatusDefault: resolve})
	if wantError {
		if err == nil || result.Plan != nil || len(calls) != 1 || refusal != nil && !errors.Is(err, refusal) {
			t.Fatalf("failed apparatus decision yielded a usable plan or hid the refusal: %v", err)
		}
		return
	}
	requireNoError(t, err)
	if len(calls) != len(delegated) || !maps.Equal(calls, result.Plan.Context().ApparatusDecisions) {
		t.Fatalf("frozen decisions = %v, resolver returned %v", result.Plan.Context().ApparatusDecisions, calls)
	}
	clear(result.Plan.Context().ApparatusDecisions)
	if !maps.Equal(calls, result.Plan.Context().ApparatusDecisions) {
		t.Fatal("caller changed frozen apparatus decisions")
	}
}

func apparatusRequirementKey(t *testing.T, fragment admission.Fragment) planning.RequirementKey {
	t.Helper()
	var fields struct {
		Address string `json:"address"`
		Path    string `json:"field_path"`
		Kind    string `json:"requirement_kind"`
	}
	requireNoError(t, json.Unmarshal(requireJSON(t, fragment.Document()), &fields))
	return planning.RequirementKey{Address: fields.Address, FieldPath: fields.Path, RequirementKind: fields.Kind}
}

func TestPreparedSelectionRetainsPlanHeaderAndSubmittedOperations(t *testing.T) {
	original := preparedSelectionFixture(t, "name: example\nnodes: {host: {type: compute}}\n")
	for _, row := range []struct {
		name   string
		change func(map[string]any)
		want   string
	}{
		{"omitted operation", func(doc map[string]any) { doc["operations"] = []any{} }, ""},
		{"changed plan purpose", func(doc map[string]any) { doc["purpose"] = "inspection" }, "Backend preparation changed submitted operation authority."},
		{"unsupported plan purpose", func(doc map[string]any) { doc["purpose"] = "unknown" }, ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			selected := changePreparedPlan(t, original.Provisioning(), row.change)
			admitted, violation, err := planning.CheckPreparedSelection(original, selected)
			if admitted != nil || violation != row.want || (err != nil) != (row.want == "") {
				t.Fatalf("prepared plan issued handle=%t, violation %q, err %v", admitted != nil, violation, err)
			}
		})
	}
}

func TestPreparedDeliveryRequiresPresenceOfSelectedValue(t *testing.T) {
	original := preparedSelectionFixture(t, selectedDatabaseSource)
	selected := changePreparedPlan(t, original.Provisioning(), func(doc map[string]any) { preparedDatabaseEngine(t, doc, "sqlite") })
	admitted, violation, err := planning.CheckPreparedSelection(original, selected)
	requireNoError(t, err)
	if admitted == nil || violation != "" {
		t.Fatalf("fixture selection refused: %s", violation)
	}
	snapshot, err := planning.AssumedSnapshot(original)
	requireNoError(t, err)
	violation, err = planning.CheckPreparedDelivery(admitted, snapshot)
	requireNoError(t, err)
	if violation != "Backend did not deliver its admitted realization completion." {
		t.Fatalf("omitted engine yielded violation %q", violation)
	}

	unselected := original.Provisioning()
	withoutChoice, violation, err := planning.CheckPreparedSelection(original, unselected)
	requireNoError(t, err)
	if withoutChoice == nil || violation != "" {
		t.Fatalf("fixture did not admit an unselected engine: %s", violation)
	}
	violation, err = planning.CheckPreparedDelivery(withoutChoice, snapshot)
	requireNoError(t, err)
	if violation != "" {
		t.Fatalf("unselected engine incorrectly created a delivery obligation: %s", violation)
	}
}

func TestPlannerRejectsOptionsBorrowedFromAnotherModel(t *testing.T) {
	compiled := compile(t, basicScenario)
	other := compile(t, "name: other\nnodes: {other: {type: compute}}\n")
	admitted, err := planning.NewMixedControlAdmission(other.Model())
	requireNoError(t, err)
	var wrongSnapshot binding.RuntimeSnapshotV1
	requireNoError(t, wrongSnapshot.SchemaVersion.UnmarshalJSON([]byte(`"runtime-snapshot/v2"`)))
	for _, row := range []struct {
		name    string
		options planning.Options
	}{
		{"foreign mixed control", planning.Options{MixedControlAdmission: admitted}},
		{"unknown reporting scope", planning.Options{MaterializationReporting: "unknown"}},
		{"invalid snapshot version", planning.Options{Snapshot: &wrongSnapshot}},
	} {
		t.Run(row.name, func(t *testing.T) {
			result, planErr := planning.PlanWithManifest(compiled, manifest(t), row.options)
			if planErr == nil || result.Plan != nil {
				t.Fatal("invalid option yielded a usable plan")
			}
		})
	}
	owned, err := planning.NewMixedControlAdmission(compiled.Model())
	requireNoError(t, err)
	result, err := planning.PlanWithManifest(compiled, manifest(t), planning.Options{MixedControlAdmission: owned, MaterializationReporting: "provisioning"})
	requireNoError(t, err)
	if !result.Plan.Valid() || result.Plan.Context().MixedControlAdmission != owned || result.Plan.Context().MaterializationReporting != "provisioning" {
		t.Fatal("planner lost its admitted options")
	}
}

func TestPreparedSelectionDoesNotExpandClosedOrDelegatedCollections(t *testing.T) {
	for _, row := range []struct {
		name, source, want string
	}{
		{"closed", "name: example\nnodes: {host: {type: compute}}\n", "Backend preparation does not satisfy enclosing node collection authority."},
		{"unassigned", "name: example\nrealization: {default: unspecified}\nnodes: {host: {type: compute}}\n", "Backend preparation has no enclosing collection authority."},
	} {
		t.Run(row.name, func(t *testing.T) {
			original := preparedSelectionFixture(t, row.source)
			selected, violation, err := planning.CheckPreparedSelection(original, original.Provisioning())
			if err != nil || violation != "" || selected == nil {
				t.Fatalf("unchanged collection refused: %q, %v", violation, err)
			}
			selected, violation, err = planning.CheckPreparedSelection(original, additionalPreparedNode(t, original.Provisioning(), nil))
			if err != nil || violation != row.want || selected != nil {
				t.Fatalf("extra member gave handle=%t violation %q, err=%v", selected != nil, violation, err)
			}
		})
	}
}
