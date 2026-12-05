package control

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
)

const descriptionPurpose = "realization-description"

type observationSelectorWire struct {
	Scope      string   `json:"semantic_scope"`
	Excluded   []string `json:"excluded_scopes"`
	Components []string `json:"component_refs"`
	Kind       string   `json:"data_kind"`
	Names      []string `json:"names"`
	Windows    []string `json:"window_refs"`
	Coverage   string   `json:"coverage_profile,omitempty"`
	MaxItems   *int     `json:"max_items,omitempty"`
}

type observationDemandWire struct {
	Scope      string                    `json:"scope"`
	Purpose    string                    `json:"purpose"`
	Mode       string                    `json:"mode"`
	Collection string                    `json:"collection"`
	Retention  string                    `json:"retention"`
	Export     string                    `json:"export"`
	Basis      string                    `json:"basis"`
	Redaction  string                    `json:"redaction"`
	Integrity  string                    `json:"integrity"`
	Prohibited []string                  `json:"prohibited_stages"`
	Required   bool                      `json:"required"`
	Selectors  []observationSelectorWire `json:"selectors"`
}

type observationStep struct {
	demand   observationDemandWire
	request  ObservationRequest
	key      string
	maxItems int
}

type observationManifest struct {
	CaptureKinds []string `json:"supported_capture_kinds"`
	ChannelKinds []string `json:"supported_channel_kinds"`
	SealingModes []string `json:"supported_sealing_modes"`
	Redaction    bool     `json:"supports_redaction"`
}

func observationRefusal(code string) error { return fault.New(fault.InvalidInput, code, nil) }

func (p *runtimeOwner) planObservations(ctx context.Context, phase PlanPhase, plan any) ([]observationStep, error) {
	return p.planObservationCut(ctx, phase, plan, false)
}

func (p *runtimeOwner) planObservationCut(ctx context.Context, phase PlanPhase, plan any, captureOnly bool) ([]observationStep, error) {
	document, err := transportObject(plan)
	if err != nil {
		return nil, err
	}
	demands, _ := document["observation_demands"].([]any)
	if len(demands) == 0 {
		return nil, nil
	}
	if len(demands) > 16384 {
		return nil, observationRefusal("observation-demand-limit")
	}
	body, err := json.Marshal(plan)
	if err != nil {
		return nil, invalidCommand()
	}
	validated, err := p.validator.Validate(string(phase)+"-plan-v1", body, snapshotLimits(), nil)
	if err != nil {
		return nil, err
	}
	capabilities, err := p.observationCapabilities(ctx)
	if err != nil {
		return nil, err
	}
	var manifest *observationManifest
	caps, _ := p.target.manifest.Capabilities.Value()
	if body, ok := caps.Observation.Value(); ok {
		if json.Unmarshal(body, &manifest) != nil {
			return nil, invalidTarget()
		}
	}
	return p.observationSteps(demands, validated, capabilities, manifest, !captureOnly && planMutates(document))
}

func planMutates(document map[string]any) bool {
	if document["preparation"] != nil || document["materialization_source"] != nil || document["augmentation_scope_required"] == true {
		return true
	}
	operations, _ := document["operations"].([]any)
	for _, item := range operations {
		op, _ := item.(map[string]any)
		if op[keyAction] != actionUnchanged {
			return true
		}
	}
	return false
}

func (p *runtimeOwner) observationCapabilities(ctx context.Context) ([]ObservationCapability, error) {
	if !componentPresent(p.target.observation) {
		return nil, nil
	}
	return boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(context.Context) ([]ObservationCapability, error) {
		source := p.target.observation.Capabilities()
		if len(source) > 16384 {
			return nil, observationRefusal("observation-capability-limit")
		}
		ids := make(map[string]bool, len(source))
		out := make([]ObservationCapability, 0, len(source))
		for _, input := range source {
			if ids[input.ID] || !validObservationCapability(input) {
				return nil, observationRefusal("observation-capability-invalid")
			}
			ids[input.ID] = true
			input.Selector = copyObservationSelector(input.Selector)
			input.CoverageProfiles = slices.Clone(input.CoverageProfiles)
			input.Stages, input.Bases = slices.Clone(input.Stages), slices.Clone(input.Bases)
			input.Redactions, input.Integrity = slices.Clone(input.Redactions), slices.Clone(input.Integrity)
			out = append(out, input)
		}
		return out, nil
	})
}

func validObservationCapability(input ObservationCapability) bool {
	selector := input.Selector
	if !validReference(input.ID) || !validReference(input.Capture) || !validReference(input.Channel) ||
		!slices.Contains([]string{"field", "stream", "artifact"}, selector.Kind) ||
		selector.Scope != "" && !strings.HasPrefix(selector.Scope, "/") ||
		len(selector.Names) == 0 || len(input.Stages)+len(input.Bases) == 0 ||
		selector.MaxItems != nil && (*selector.MaxItems < 1 || *selector.MaxItems > 1_000_000) {
		return false
	}
	for _, values := range [][]string{selector.Names, selector.Components, selector.Windows, input.CoverageProfiles,
		input.Stages, input.Bases, input.Redactions, input.Integrity} {
		if len(values) > 256 || slices.ContainsFunc(values, func(value string) bool { return !validReference(value) }) {
			return false
		}
	}
	return true
}

func copyObservationSelector(input ObservationSelector) ObservationSelector {
	input.Names, input.Components = slices.Clone(input.Names), slices.Clone(input.Components)
	input.Excluded, input.Windows = slices.Clone(input.Excluded), slices.Clone(input.Windows)
	if input.MaxItems != nil {
		input.MaxItems = new(*input.MaxItems)
	}
	return input
}

func (p *runtimeOwner) observationSteps(documents []any, plan validation.Value, capabilities []ObservationCapability, manifest *observationManifest, mutates bool) ([]observationStep, error) {
	policies, fragments, err := p.admitObservationDemands(documents, mutates)
	if err != nil {
		return nil, err
	}
	steps := []observationStep{}
	remaining := 1_048_576
	for index, policy := range policies {
		for _, selector := range policy.Selectors {
			remaining -= len(policies) + len(capabilities)
			if remaining < 0 {
				return nil, observationRefusal("observation-selection-limit")
			}
			step, selected, err := p.observationStep(policy, selector, policies, capabilities, manifest)
			if err != nil {
				return nil, err
			}
			if selected {
				step.request.Plan, step.request.Demand = plan, fragments[index]
				steps = append(steps, step)
			}
		}
	}
	return steps, nil
}

func (p *runtimeOwner) admitObservationDemands(documents []any, mutates bool) ([]observationDemandWire, []admission.Fragment, error) {
	policies := make([]observationDemandWire, len(documents))
	fragments := make([]admission.Fragment, len(documents))
	for index, doc := range documents {
		admitted, err := admission.AdmitFragment(p.validator, admission.EffectiveObservationDemand, doc, snapshotLimits())
		if err != nil {
			return nil, nil, err
		}
		if err := encodeTo(admitted.Document(), &policies[index]); err != nil {
			return nil, nil, err
		}
		if err := checkObservationPolicy(policies[index], mutates); err != nil {
			return nil, nil, err
		}
		fragments[index] = admitted
	}
	return policies, fragments, nil
}

func checkObservationPolicy(policy observationDemandWire, mutates bool) error {
	for index, decision := range []string{policy.Collection, policy.Retention, policy.Export} {
		if decision == requiredPolicy && slices.Contains(policy.Prohibited, []string{"collection", "retention", "export"}[index]) {
			return observationRefusal("observation-required-prohibited-conflict")
		}
	}
	if policy.Export == requiredPolicy {
		return observationRefusal("observation-export-runtime-unavailable")
	}
	if policy.Purpose == "operational" && policy.Retention == requiredPolicy {
		return observationRefusal("observation-operational-persistence-conflict")
	}
	if policy.Required && len(policy.Selectors) > 0 && mutates {
		return observationRefusal("observation-required-atomicity-unavailable")
	}
	return nil
}

func (p *runtimeOwner) observationStep(policy observationDemandWire, selector observationSelectorWire, policies []observationDemandWire, capabilities []ObservationCapability, manifest *observationManifest) (observationStep, bool, error) {
	if policy.Collection != requiredPolicy && policy.Purpose != descriptionPurpose {
		return observationStep{}, false, nil
	}
	capability, matched := observationCapability(selector, capabilities)
	if !matched || !admitsObservation(policy, capability, manifest) || partitionedObservation(policy, selector, policies) {
		if policy.Required {
			return observationStep{}, false, observationRefusal("observation-required-selector-unavailable")
		}
		return observationStep{}, false, nil
	}
	if policy.Retention == requiredPolicy && !slices.Contains(p.store.Capabilities().Values(), profile.StoreDurable) {
		return observationStep{}, false, observationRefusal("observation-durable-lifecycle-owner-unavailable")
	}
	key, err := observationSelectorKey(selector)
	if err != nil {
		return observationStep{}, false, err
	}
	maxItems := 1_000_000
	if selector.MaxItems != nil {
		maxItems = *selector.MaxItems
	}
	native := ObservationSelector{Scope: selector.Scope, Kind: selector.Kind, Coverage: selector.Coverage,
		Excluded: selector.Excluded, Components: selector.Components, Names: selector.Names,
		Windows: selector.Windows, MaxItems: selector.MaxItems}
	return observationStep{demand: policy, key: key, maxItems: maxItems,
		request: ObservationRequest{Selector: native, CapabilityID: capability.ID}}, true, nil
}

func observationSelectorKey(selector observationSelectorWire) (string, error) {
	selector.Excluded = append([]string{}, selector.Excluded...)
	selector.Components = append([]string{}, selector.Components...)
	selector.Windows = append([]string{}, selector.Windows...)
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(selector); err != nil {
		return "", invalidCommand()
	}
	return strings.TrimSuffix(body.String(), "\n"), nil
}

func semanticContains(parent, child string) bool {
	return parent == "" || child == parent || strings.HasPrefix(child, parent+"/")
}

func partitionedObservation(policy observationDemandWire, selector observationSelectorWire, policies []observationDemandWire) bool {
	for _, candidate := range policies {
		if candidate.Purpose == policy.Purpose && strings.Count(candidate.Scope, "/") > strings.Count(selector.Scope, "/") &&
			semanticContains(selector.Scope, candidate.Scope) &&
			!slices.ContainsFunc(selector.Excluded, func(scope string) bool { return semanticContains(scope, candidate.Scope) }) {
			return true
		}
	}
	return false
}

func observationCapability(selector observationSelectorWire, capabilities []ObservationCapability) (ObservationCapability, bool) {
	var selected ObservationCapability
	var best [5]int
	matched, tied := false, false
	for _, candidate := range capabilities {
		if !matchesObservation(candidate, selector) {
			continue
		}
		raw := candidate.Selector
		score := [5]int{strings.Count(raw.Scope, "/"), 0, 0, 0, -len(raw.Names)}
		for _, prefix := range raw.Components {
			score[1] = max(score[1], strings.Count(prefix, ".")+1)
		}
		if len(raw.Windows) > 0 {
			score[2] = 1
		}
		if len(candidate.CoverageProfiles) > 0 {
			score[3] = 1
		}
		switch order := slices.Compare(score[:], best[:]); {
		case !matched || order > 0:
			selected, best, matched, tied = candidate, score, true, false
		case order == 0:
			tied = true
		}
	}
	return selected, matched && !tied
}

func matchesObservation(capability ObservationCapability, selector observationSelectorWire) bool {
	pattern := capability.Selector
	return pattern.Kind == selector.Kind && semanticContains(pattern.Scope, selector.Scope) &&
		observationSubset(selector.Names, pattern.Names) && observationSubset(selector.Windows, pattern.Windows) &&
		!slices.ContainsFunc(selector.Components, func(ref string) bool {
			return !slices.ContainsFunc(pattern.Components, func(prefix string) bool {
				return ref == prefix || strings.HasPrefix(ref, prefix+".")
			})
		}) &&
		(selector.Coverage == "" || slices.Contains(capability.CoverageProfiles, selector.Coverage) &&
			selector.MaxItems != nil && pattern.MaxItems != nil && *selector.MaxItems <= *pattern.MaxItems)
}

func observationSubset(values, list []string) bool {
	return !slices.ContainsFunc(values, func(value string) bool { return !slices.Contains(list, value) })
}

func observationProtection(policy string) bool { return policy != "" && policy != noReference }

func admitsObservation(policy observationDemandWire, capability ObservationCapability, manifest *observationManifest) bool {
	description := policy.Purpose == descriptionPurpose
	if !supportsObservationStages(policy, capability, description) {
		return false
	}
	if manifest == nil {
		return description && policy.Basis == backendSelected && slices.Equal(capability.Bases, []string{backendSelected})
	}
	sealing := policy.Integrity
	if sealing == "checksum" {
		sealing = keyDigest
	}
	return slices.Contains(manifest.CaptureKinds, capability.Capture) && slices.Contains(manifest.ChannelKinds, capability.Channel) &&
		(!observationProtection(policy.Redaction) || manifest.Redaction) &&
		(!observationProtection(policy.Integrity) || slices.Contains(manifest.SealingModes, sealing))
}

func supportsObservationStages(policy observationDemandWire, capability ObservationCapability, description bool) bool {
	return (policy.Collection != requiredPolicy || description || slices.Contains(capability.Stages, "collection")) &&
		(policy.Retention != requiredPolicy || slices.Contains(capability.Stages, "retention")) &&
		(!description || slices.ContainsFunc(capability.Bases, func(basis string) bool { return observationBasis(basis, policy.Basis) })) &&
		(!observationProtection(policy.Redaction) || slices.Contains(capability.Redactions, policy.Redaction)) &&
		(!observationProtection(policy.Integrity) || slices.Contains(capability.Integrity, policy.Integrity))
}

func observationBasis(achieved, requested string) bool {
	order := []string{backendSelected, stateObserved, "independently-verified"}
	expected := slices.Index(order, requested)
	return expected >= 0 && slices.Index(order, achieved) >= expected
}
