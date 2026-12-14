package conformance

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type mixedReferenceRow[V any] struct {
	Key   [2]string `json:"key"`
	Value V         `json:"value"`
}
type mixedReferenceFeature struct {
	Component   string          `json:"component"`
	Requirement json.RawMessage `json:"requirement"`
}
type mixedContextReference struct {
	Scenarios   map[string]json.RawMessage           `json:"scenario_snapshots"`
	Targets     map[string]string                    `json:"compiled_targets"`
	Components  []mixedReferenceRow[json.RawMessage] `json:"components"`
	Allocations []mixedReferenceRow[json.RawMessage] `json:"allocations"`
	Edges       []mixedReferenceRow[json.RawMessage] `json:"edges"`
	Transitions []mixedReferenceRow[json.RawMessage] `json:"transitions"`
	Models      map[string]json.RawMessage           `json:"time_models"`
	Digests     map[string]string                    `json:"time_model_digests"`
	Evidence    []mixedReferenceRow[[]string]        `json:"evidence_satisfaction"`
	Effects     []mixedReferenceRow[[]string]        `json:"allocation_effects"`
	Membership  []mixedReferenceRow[bool]            `json:"component_projection_membership"`
	Refs        map[string][]string                  `json:"resource_refs"`
	Nested      map[string]json.RawMessage           `json:"nested_profiles"`
	Features    []mixedReferenceFeature              `json:"features"`
}
type mixedLiveReference struct {
	Plan             binding.AdmittedTrialPlanV1            `json:"plan"`
	EntryID          string                                 `json:"entry_id"`
	Profile          json.RawMessage                        `json:"profile"`
	Before           binding.RuntimeSnapshotV1              `json:"before"`
	Components       map[string]binding.BackendManifestV2   `json:"components"`
	Context          mixedContextReference                  `json:"context"`
	Binding          binding.MixedBackendExecutionBindingV1 `json:"binding"`
	Capabilities     binding.BackendOperationCapabilitiesV1 `json:"capabilities"`
	CapabilityDigest string                                 `json:"capability_digest"`
}
type mixedLiveContext struct {
	snapshot admission.MixedCompositionSnapshot
	features []mixedReferenceFeature
}

func (c *mixedLiveContext) MixedCompositionSnapshot() admission.MixedCompositionSnapshot {
	return c.snapshot
}
func (c *mixedLiveContext) ResolveMixedFeature(_ string, component string, raw json.RawMessage) error {
	for _, feature := range c.features {
		if feature.Component == component && equalValue(document(feature.Requirement), document(raw)) {
			return nil
		}
	}
	return invalid()
}
func mixedReferenceRows[V any](input []mixedReferenceRow[V]) map[[2]string]V {
	out := make(map[[2]string]V, len(input))
	for _, row := range input {
		out[row.Key] = row.Value
	}
	return out
}
func mixedReferenceBytes(input map[string]json.RawMessage) map[string][]byte {
	out := make(map[string][]byte, len(input))
	for key, raw := range input {
		out[key] = raw
	}
	return out
}
func mixedReferenceByteRows(input []mixedReferenceRow[json.RawMessage]) map[[2]string][]byte {
	out := make(map[[2]string][]byte, len(input))
	for _, row := range input {
		out[row.Key] = row.Value
	}
	return out
}
func readMixedLiveReference(t *testing.T) mixedLiveReference {
	t.Helper()
	raw, err := os.ReadFile("../control/testdata/mixed-edge.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference mixedLiveReference
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	return reference
}
func mixedLiveInstallation(t *testing.T, reference mixedLiveReference) control.MixedRuntimeInstallation {
	t.Helper()
	capture := reference.Context
	snapshot := admission.MixedCompositionSnapshot{ScenarioSnapshots: mixedReferenceBytes(capture.Scenarios), CompiledTargets: capture.Targets, TimeModels: map[string]validation.Value{}, TimeModelDigests: capture.Digests, Components: mixedReferenceByteRows(capture.Components), Allocations: mixedReferenceByteRows(capture.Allocations), Edges: mixedReferenceByteRows(capture.Edges), Transitions: mixedReferenceByteRows(capture.Transitions), EvidenceSatisfaction: mixedReferenceRows(capture.Evidence), AllocationEffects: mixedReferenceRows(capture.Effects), ProjectionMembership: mixedReferenceRows(capture.Membership), ResourceRefs: capture.Refs, NestedProfiles: mixedReferenceBytes(capture.Nested), TrialAdmission: true}
	owner, err := liveAdmission()
	if err != nil {
		t.Fatal(err)
	}
	for key, raw := range capture.Models {
		admitted, admitErr := owner.Validate("time-model-v1", raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}, nil)
		if admitErr != nil {
			t.Fatal(admitErr)
		}
		snapshot.TimeModels[key] = admitted
	}
	context := &mixedLiveContext{snapshot: snapshot, features: capture.Features}
	profile, err := owner.Validate("mixed-participant-composition-profile-v1", reference.Profile, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}, context)
	if err != nil {
		t.Fatal(err)
	}
	transitions := map[string]control.MixedTransitionEvaluator{}
	if len(capture.Transitions) > 0 {
		transitions["evaluator:admitted"] = permittedReferenceTransition{}
	}
	return control.MixedRuntimeInstallation{Plan: reference.Plan, PlanEntryID: reference.EntryID, Profile: profile, Context: context, Manifests: reference.Components, Components: map[string]control.Target{}, Transitions: transitions}
}
