package control

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/processor/trial"
)

type mixedRuntimeInstallation struct {
	plan                   binding.AdmittedTrialPlanV1
	entryID, runID, planID string
	profile                validation.Value
	document               map[string]any
	context                *mixedRuntimeContext
	components             map[string]*runtimeTarget
	backends               map[string]*mixedRuntimeBackend
	transitions            map[string]MixedTransitionEvaluator
}

func (*mixedRuntimeInstallation) mixedRuntimeBinding() {
	// Seal installed mixed runtime bindings to this package.
}

// NewMixedRuntimeBinding freezes the admitted profile, its trusted resolution
// context and exact component targets. It starts no native work.
//
//nolint:ireturn // The optional installation is sealed at its public boundary.
func NewMixedRuntimeBinding(input MixedRuntimeInstallation) (MixedRuntimeBinding, error) {
	validator, err := contractOwner()
	if err != nil {
		return nil, err
	}
	if input.Profile.ContractID() != "mixed-participant-composition-profile-v1" || !componentPresent(input.Context) {
		return nil, invalidTarget()
	}
	if _, err = trial.PlanBatchSchedule(input.Plan); err != nil {
		return nil, invalidTarget()
	}
	planDocument, entry, profile, err := mixedPlanProfile(input)
	if err != nil {
		return nil, err
	}
	context, err := freezeMixedRuntimeContext(input.Context)
	if err != nil || !context.snapshot.TrialAdmission {
		return nil, invalidTarget()
	}
	admitted, err := validator.Validate("mixed-participant-composition-profile-v1", input.Profile.JSON(), snapshotLimits(), context)
	if err != nil {
		return nil, invalidTarget()
	}
	context.source = nil
	out := &mixedRuntimeInstallation{entryID: input.PlanEntryID, profile: admitted, document: profile, context: context, transitions: maps.Clone(input.Transitions)}
	out.runID, _ = entry[keyRunID].(string)
	out.planID, _ = planDocument[keyPlanID].(string)
	if !resourceReference(out.runID) || !resourceReference(out.planID) || encodeTo(input.Plan, &out.plan) != nil {
		return nil, invalidTarget()
	}
	if out.components, err = admitMixedComponents(validator, profile, input); err != nil {
		return nil, err
	}
	if out.backends, err = admitMixedRuntimeBackends(out, input.Backends); err != nil {
		return nil, err
	}
	if err = out.checkTransitionEvaluators(); err != nil {
		return nil, err
	}
	return out, nil
}

// mixedPlanProfile returns the plan, the plan entry and the profile document.
// The entry must reference the exact profile.
func mixedPlanProfile(input MixedRuntimeInstallation) (map[string]any, map[string]any, map[string]any, error) {
	planDocument, err := transportObject(input.Plan)
	if err != nil {
		return nil, nil, nil, invalidTarget()
	}
	entries, _ := planDocument["entries"].(map[string]any)
	entry, _ := entries[input.PlanEntryID].(map[string]any)
	apparatus, _ := entry["apparatus"].(map[string]any)
	reference, _ := apparatus["profile_ref"].(map[string]any)
	profile, err := transportObject(json.RawMessage(input.Profile.JSON()))
	if err != nil || reference["ref_id"] != profile[keyProfileID] || reference["ref_version"] != profile["profile_revision"] || reference["ref_digest"] != profile[keyProfileDigest] {
		return nil, nil, nil, invalidTarget()
	}
	return planDocument, entry, profile, nil
}

// admitMixedComponents binds each declared component to its exact runtime
// target and admitted manifest.
func admitMixedComponents(validator *admission.Validator, profile map[string]any, input MixedRuntimeInstallation) (map[string]*runtimeTarget, error) {
	declarations, _ := profile["components"].(map[string]any)
	if len(declarations) != len(input.Components) || len(declarations) != len(input.Manifests) {
		return nil, invalidTarget()
	}
	components := map[string]*runtimeTarget{}
	for id, declaration := range declarations {
		target, ok := input.Components[id].(*runtimeTarget)
		admittedManifest, known := input.Manifests[id]
		if !ok || target == nil || !known {
			return nil, invalidTarget()
		}
		document, _ := declaration.(map[string]any)
		if !mixedTargetMatches(validator, target, admittedManifest, document) {
			return nil, invalidTarget()
		}
		components[id] = target
	}
	return components, nil
}

// checkTransitionEvaluators requires exactly one installed evaluator for
// each evaluator that the declared transitions name.
func (installed *mixedRuntimeInstallation) checkTransitionEvaluators() error {
	declarations, _ := installed.document["transitions"].(map[string]any)
	required := map[string]bool{}
	for _, value := range declarations {
		transition, _ := value.(map[string]any)
		evaluator, _ := transition["evaluator_ref"].(string)
		if !resourceReference(evaluator) || !componentPresent(installed.transitions[evaluator]) {
			return invalidTarget()
		}
		required[evaluator] = true
	}
	if len(required) != len(installed.transitions) {
		return invalidTarget()
	}
	return nil
}

// mixedTargetMatches requires the admitted manifest to match its profile
// reference. A backend can hold the admitted contract in another order, so
// the target must carry the normalized contract form of that manifest.
func mixedTargetMatches(validator *admission.Validator, target *runtimeTarget, admitted binding.BackendManifestV2, declaration map[string]any) bool {
	document, err := transportObject(admitted)
	if err != nil {
		return false
	}
	identity, _ := document["identity"].(map[string]any)
	reference, _ := declaration["manifest_ref"].(map[string]any)
	subject, _ := reference["subject_ref"].(map[string]any)
	digest, err := commitmentOf(document)
	if err != nil || subject["ref_id"] != identity["name"] || subject["ref_version"] != identity["version"] || reference["ref_digest"] != digest {
		return false
	}
	actual, _ := document["realization_envelope"].(map[string]any)
	expected, _ := declaration["realization_envelope"].(map[string]any)
	if actual == nil || !sameWire(actual, expected) {
		return false
	}
	normalized, err := admission.NormalizeBackendManifest(validator, admitted)
	return err == nil && sameWire(normalized, target.manifest)
}

type mixedRuntimeContext struct {
	snapshot admission.MixedCompositionSnapshot
	features map[string]bool
	source   admission.MixedCompositionContext
}

func (c *mixedRuntimeContext) MixedCompositionSnapshot() admission.MixedCompositionSnapshot {
	return c.snapshot
}
func (c *mixedRuntimeContext) ResolveMixedFeature(profile, component string, requirement json.RawMessage) error {
	key, err := commitmentOf(map[string]any{keyProfile: profile, "component": component, "requirement": requirement})
	if err != nil {
		return invalidTarget()
	}
	if c.features[key] {
		return nil
	}
	if c.source == nil || c.source.ResolveMixedFeature(profile, component, slices.Clone(requirement)) != nil {
		return invalidTarget()
	}
	c.features[key] = true
	return nil
}

func freezeMixedRuntimeContext(source admission.MixedCompositionContext) (_ *mixedRuntimeContext, err error) {
	defer func() {
		if recover() != nil {
			err = invalidTarget()
		}
	}()
	snapshot := source.MixedCompositionSnapshot()
	for _, count := range []int{len(snapshot.ScenarioSnapshots), len(snapshot.CompiledTargets), len(snapshot.Components), len(snapshot.Allocations), len(snapshot.Edges), len(snapshot.Transitions), len(snapshot.FeatureDowngrades), len(snapshot.TimeModels), len(snapshot.TimeModelDigests), len(snapshot.EvidenceSatisfaction), len(snapshot.NestedProfiles), len(snapshot.AllocationEffects), len(snapshot.ResourceRefs), len(snapshot.ProjectionMembership)} {
		if count > 4096 {
			return nil, invalidTarget()
		}
	}
	if snapshot.ScenarioSnapshots, err = cloneMixedRaw(snapshot.ScenarioSnapshots); err != nil {
		return nil, err
	}
	if snapshot.NestedProfiles, err = cloneMixedRaw(snapshot.NestedProfiles); err != nil {
		return nil, err
	}
	for _, field := range []*map[[2]string][]byte{&snapshot.Components, &snapshot.Allocations, &snapshot.Edges, &snapshot.Transitions} {
		if *field, err = cloneMixedPairs(*field); err != nil {
			return nil, err
		}
	}
	documents := cloneMixedReferences(&snapshot)
	limits := snapshotLimits()
	limits.MaxBytes = mixedContextBytes
	if admission.CheckTransportTree(documents, limits) != nil {
		return nil, invalidTarget()
	}
	return &mixedRuntimeContext{snapshot: snapshot, features: map[string]bool{}, source: source}, nil
}

// mixedContextBytes bounds each frozen raw member set and the transport tree
// of the frozen references.
const mixedContextBytes = 64 << 20

// cloneMixedRaw copies raw documents keyed by reference within the byte bound.
func cloneMixedRaw(input map[string][]byte) (map[string][]byte, error) {
	out := make(map[string][]byte, len(input))
	remaining := mixedContextBytes
	for key, body := range input {
		charge := len(key) + len(body)
		if charge > remaining || !resourceReference(key) {
			return nil, invalidTarget()
		}
		remaining -= charge
		out[key] = slices.Clone(body)
	}
	return out, nil
}

// cloneMixedPairs copies raw documents keyed by reference pairs within the byte bound.
func cloneMixedPairs(input map[[2]string][]byte) (map[[2]string][]byte, error) {
	out := make(map[[2]string][]byte, len(input))
	remaining := mixedContextBytes
	for key, body := range input {
		charge := len(key[0]) + len(key[1]) + len(body)
		if charge > remaining || !resourceReference(key[0]) || !resourceReference(key[1]) {
			return nil, invalidTarget()
		}
		remaining -= charge
		out[key] = slices.Clone(body)
	}
	return out, nil
}

// cloneMixedReferences copies the reference members of the snapshot and
// returns them as one transport tree for the size check.
func cloneMixedReferences(snapshot *admission.MixedCompositionSnapshot) []any {
	snapshot.CompiledTargets = maps.Clone(snapshot.CompiledTargets)
	snapshot.TimeModelDigests = maps.Clone(snapshot.TimeModelDigests)
	snapshot.TimeModels = maps.Clone(snapshot.TimeModels)
	snapshot.FeatureDowngrades = slices.Clone(snapshot.FeatureDowngrades)
	snapshot.ProjectionMembership = maps.Clone(snapshot.ProjectionMembership)
	snapshot.EvidenceSatisfaction = maps.Clone(snapshot.EvidenceSatisfaction)
	snapshot.AllocationEffects = maps.Clone(snapshot.AllocationEffects)
	snapshot.ResourceRefs = maps.Clone(snapshot.ResourceRefs)
	documents := []any{snapshot.CompiledTargets, snapshot.TimeModelDigests}
	for key, refs := range snapshot.EvidenceSatisfaction {
		snapshot.EvidenceSatisfaction[key] = slices.Clone(refs)
		documents = append(documents, []string{key[0], key[1]}, refs)
	}
	for key, refs := range snapshot.AllocationEffects {
		snapshot.AllocationEffects[key] = slices.Clone(refs)
		documents = append(documents, []string{key[0], key[1]}, refs)
	}
	for key, refs := range snapshot.ResourceRefs {
		snapshot.ResourceRefs[key] = slices.Clone(refs)
		documents = append(documents, key, refs)
	}
	for key, value := range snapshot.ProjectionMembership {
		documents = append(documents, []string{key[0], key[1]}, value)
	}
	for key, model := range snapshot.TimeModels {
		documents = append(documents, key, json.RawMessage(model.JSON()))
	}
	for _, grant := range snapshot.FeatureDowngrades {
		documents = append(documents, []string{grant.ProfileID, grant.ComponentID, grant.Feature, grant.RequiredLevel, grant.AllowedLevel, grant.PolicyRef, grant.ProvenanceRef})
	}
	return documents
}
