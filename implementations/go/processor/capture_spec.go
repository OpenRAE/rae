package processor

import (
	"maps"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/capture"
)

func captureSpecDemandValues(specs []binding.ExperimentCaptureSpecV1) ([]CaptureDemand, error) {
	ordered := slices.Clone(specs)
	slices.SortStableFunc(ordered, func(left, right binding.ExperimentCaptureSpecV1) int {
		if order := strings.Compare(fieldValue(left.CaptureSpecId), fieldValue(right.CaptureSpecId)); order != 0 {
			return order
		}
		return strings.Compare(fieldValue(left.SpecVersion), fieldValue(right.SpecVersion))
	})
	result := []CaptureDemand{}
	for _, spec := range ordered {
		demands, err := oneCaptureSpecDemands(spec)
		if err != nil {
			return nil, err
		}
		result = append(result, demands...)
	}
	return result, nil
}
func oneCaptureSpecDemands(spec binding.ExperimentCaptureSpecV1) ([]CaptureDemand, error) {
	requirements, err := capture.SpecDimensions(spec)
	if err != nil {
		return nil, invalidCompiled()
	}
	result := make([]CaptureDemand, 0, len(requirements))
	for _, name := range slices.Sorted(maps.Keys(requirements)) {
		terms := requirements[name]
		result = append(result, CaptureDemand{
			DemandID: fieldValue(fieldValue(spec.CaptureRequirements)[name].RequirementId), Address: "capture_specs." + fieldValue(spec.CaptureSpecId) + ".capture_requirements." + name,
			OutputContract: terms.OutputContract, FieldSelectors: terms.FieldSelectors, ArtifactRoles: terms.ArtifactRoles, MediaTypes: terms.MediaTypes,
			CaptureKind: terms.CaptureKind, SourceClasses: terms.SourceClasses, SourceRefs: terms.SourceRefs, Scopes: terms.Scopes, ScopeRefs: terms.ScopeRefs,
			ChannelKinds: terms.ChannelKinds, ChannelRefs: terms.ChannelRefs, WindowKinds: terms.WindowKinds, IntegrityModes: terms.IntegrityModes,
			Sensitivity: terms.Sensitivity, Disclosure: terms.Disclosure, RetentionPolicyRefs: terms.RetentionPolicyRefs, ExportPolicy: terms.ExportPolicy, RedactionPolicy: terms.RedactionPolicy,
		})
	}
	return result, nil
}
