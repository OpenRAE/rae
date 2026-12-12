package control

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

type mixedRuntimeFixtureContext struct {
	snapshot admission.MixedCompositionSnapshot
	features []mixedFixtureFeature
}

// mixedFixtureFeature is one feature requirement of a Python mixed composition context.
type mixedFixtureFeature struct {
	Component   string          `json:"component"`
	Requirement json.RawMessage `json:"requirement"`
}

func (c *mixedRuntimeFixtureContext) MixedCompositionSnapshot() admission.MixedCompositionSnapshot {
	return c.snapshot
}
func (c *mixedRuntimeFixtureContext) ResolveMixedFeature(_, component string, raw json.RawMessage) error {
	for _, feature := range c.features {
		if component == feature.Component && sameTimeJSON(feature.Requirement, raw) {
			return nil
		}
	}
	return invalidTarget()
}

// mixedFixtureRow is one keyed row of a Python mixed composition context.
type mixedFixtureRow[V any] struct {
	Key   [2]string `json:"key"`
	Value V         `json:"value"`
}

type mixedActivationReference struct {
	Plan        binding.AdmittedTrialPlanV1          `json:"plan"`
	EntryID     string                               `json:"entry_id"`
	Profile     json.RawMessage                      `json:"profile"`
	OperationID string                               `json:"operation_id"`
	Before      binding.RuntimeSnapshotV1            `json:"before"`
	After       binding.RuntimeSnapshotV1            `json:"after"`
	Components  map[string]binding.BackendManifestV2 `json:"components"`
	Context     struct {
		Scenarios   map[string]json.RawMessage         `json:"scenario_snapshots"`
		Targets     map[string]string                  `json:"compiled_targets"`
		Components  []mixedFixtureRow[json.RawMessage] `json:"components"`
		Allocations []mixedFixtureRow[json.RawMessage] `json:"allocations"`
		Edges       []mixedFixtureRow[json.RawMessage] `json:"edges"`
		Transitions []mixedFixtureRow[json.RawMessage] `json:"transitions"`
		Models      map[string]json.RawMessage         `json:"time_models"`
		Digests     map[string]string                  `json:"time_model_digests"`
		Evidence    []mixedFixtureRow[[]string]        `json:"evidence_satisfaction"`
		Effects     []mixedFixtureRow[[]string]        `json:"allocation_effects"`
		Membership  []mixedFixtureRow[bool]            `json:"component_projection_membership"`
		Refs        map[string][]string                `json:"resource_refs"`
		Nested      map[string]json.RawMessage         `json:"nested_profiles"`
		Features    []mixedFixtureFeature              `json:"features"`
	} `json:"context"`
}

func mixedRuntimeFixture(t *testing.T, owner *runtimeOwner) (MixedRuntimeInstallation, mixedActivationReference) {
	t.Helper()
	return mixedRuntimeFixtureAt(t, owner, "mixed-activation.json")
}

func mixedRuntimeFixtureAt(t *testing.T, owner *runtimeOwner, path string) (MixedRuntimeInstallation, mixedActivationReference) {
	t.Helper()
	raw := readTestdata(t, path)
	var ref mixedActivationReference
	if err := json.Unmarshal(raw, &ref); err != nil {
		t.Fatal(err)
	}
	context := &mixedRuntimeFixtureContext{features: ref.Context.Features}
	snapshot := admission.MixedCompositionSnapshot{ScenarioSnapshots: map[string][]byte{}, CompiledTargets: ref.Context.Targets, TimeModels: map[string]validation.Value{}, TimeModelDigests: ref.Context.Digests, Components: map[[2]string][]byte{}, Allocations: map[[2]string][]byte{}, Edges: map[[2]string][]byte{}, Transitions: map[[2]string][]byte{}, EvidenceSatisfaction: map[[2]string][]string{}, AllocationEffects: map[[2]string][]string{}, ProjectionMembership: map[[2]string]bool{}, ResourceRefs: ref.Context.Refs, NestedProfiles: map[string][]byte{}, TrialAdmission: true}
	for key, body := range ref.Context.Scenarios {
		snapshot.ScenarioSnapshots[key] = body
	}
	for key, body := range ref.Context.Nested {
		snapshot.NestedProfiles[key] = body
	}
	for key, body := range ref.Context.Models {
		value, err := owner.validator.Validate("time-model-v1", body, snapshotLimits(), nil)
		if err != nil {
			t.Fatalf("time declaration: %v", err)
		}
		snapshot.TimeModels[key] = value
	}
	for _, row := range ref.Context.Components {
		snapshot.Components[row.Key] = row.Value
	}
	for _, row := range ref.Context.Allocations {
		snapshot.Allocations[row.Key] = row.Value
	}
	for _, row := range ref.Context.Edges {
		snapshot.Edges[row.Key] = row.Value
	}
	for _, row := range ref.Context.Transitions {
		snapshot.Transitions[row.Key] = row.Value
	}
	for _, row := range ref.Context.Evidence {
		snapshot.EvidenceSatisfaction[row.Key] = row.Value
	}
	for _, row := range ref.Context.Effects {
		snapshot.AllocationEffects[row.Key] = row.Value
	}
	for _, row := range ref.Context.Membership {
		snapshot.ProjectionMembership[row.Key] = row.Value
	}
	context.snapshot = snapshot
	profile, err := owner.validator.Validate("mixed-participant-composition-profile-v1", ref.Profile, snapshotLimits(), context)
	if err != nil {
		t.Fatalf("mixed profile: %v", err)
	}

	components, manifests := map[string]Target{}, map[string]binding.BackendManifestV2{}
	for id, manifest := range ref.Components {
		components[id] = mixedManifestTarget(t, owner, manifest)
		manifests[id] = manifest
	}
	return MixedRuntimeInstallation{Plan: ref.Plan, PlanEntryID: ref.EntryID, Profile: profile, Context: context, Components: components, Manifests: manifests}, ref
}

func TestMixedRuntimeBindingRequiresExactDetachedAdmission(t *testing.T) {
	owner, _ := emptyOwner(t)
	input, _ := mixedRuntimeFixture(t, owner)
	installed, err := NewMixedRuntimeBinding(input)
	if err != nil {
		t.Fatal(err)
	}
	binding := requireType[*mixedRuntimeInstallation](t, installed)
	original := requireType[*mixedRuntimeFixtureContext](t, input.Context)
	for key := range original.snapshot.Components {
		delete(original.snapshot.Components, key)
	}
	if len(binding.context.snapshot.Components) == 0 {
		t.Fatal("installation retained mutable host context")
	}
	input.Context = nil
	if _, err = NewMixedRuntimeBinding(input); err == nil {
		t.Fatal("profile admitted without trusted relationships")
	}
}

func TestMixedRuntimeActivationMatchesReference(t *testing.T) {
	owner, _ := emptyOwner(t)
	input, ref := mixedRuntimeFixture(t, owner)
	installed, err := NewMixedRuntimeBinding(input)
	if err != nil {
		t.Fatal(err)
	}
	owner.mixedRuntime = requireType[*mixedRuntimeInstallation](t, installed)
	out, err := owner.initialMixedComposition(ref.Before, ref.OperationID)
	if err != nil || !out.Success {
		t.Fatalf("activation=%v err=%v", out.Success, err)
	}
	actual, _ := transportObject(out.Snapshot)
	expected, _ := transportObject(ref.After)
	if !sameWire(actual, expected) {
		t.Fatal("mixed activation differs from Python")
	}
}

// readTestdata reads one named file inside testdata. The root keeps the read
// inside that directory.
func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	root, err := os.OpenRoot("testdata")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := root.ReadFile(name)
	if closeErr := root.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
