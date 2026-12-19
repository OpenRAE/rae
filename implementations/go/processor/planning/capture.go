package planning

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/base/value"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/capture"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

const wholeFileContract = "whole-file-v1"

func captureAdmission(model processor.CompiledScenario, component json.RawMessage) ([]diagnostic.Diagnostic, error) {
	offers, err := capture.ParseOffers(component, value.Plan().MaxOperations)
	if err != nil {
		return nil, invalidPlan()
	}
	return captureDiagnostics(model.CaptureDemands, offers)
}

func captureDiagnostics(demands []processor.CaptureDemand, offers *capture.Offers) ([]diagnostic.Diagnostic, error) {
	result := []diagnostic.Diagnostic{}
	ordered := slices.Clone(demands)
	slices.SortFunc(ordered, func(a, b processor.CaptureDemand) int {
		if order := strings.Compare(a.Address, b.Address); order != 0 {
			return order
		}
		return strings.Compare(a.DemandID, b.DemandID)
	})
	for _, demand := range ordered {
		failures, err := captureDemandFailures(demand, offers)
		if err != nil {
			return nil, invalidPlan()
		}
		for _, failure := range failures {
			result = append(result, planDiagnostic("capture."+failure, "capture", demand.Address, "Required capture '"+demand.DemandID+"' is not covered: "+strings.ReplaceAll(failure, "-", " ")+"."))
		}
	}
	return result, nil
}

func captureDemandFailures(demand processor.CaptureDemand, offers *capture.Offers) ([]string, error) {
	if demand.CaptureSpecRef != "" || demand.CaptureRequirementRef != "" {
		return []string{"reference-unresolved"}, nil
	}
	if !admission.EvidenceIntegrityModes(demand.IntegrityModes) {
		// A guarantee needs a response verifier, not only a declared offer.
		return []string{"integrity-verifier-unavailable"}, nil
	}
	if demand.OutputContract == wholeFileContract && demand.RedactionPolicy != nil {
		// Matching policy names cannot prove that a file's bytes are redacted.
		return []string{"redaction-verifier-unavailable"}, nil
	}
	return offers.Failures(capture.Dimensions{
		OutputContract: demand.OutputContract, CaptureKind: demand.CaptureKind, Sensitivity: demand.Sensitivity, Disclosure: demand.Disclosure, ExportPolicy: demand.ExportPolicy,
		FieldSelectors: demand.FieldSelectors, ArtifactRoles: demand.ArtifactRoles, MediaTypes: demand.MediaTypes, SourceClasses: demand.SourceClasses, SourceRefs: demand.SourceRefs, Scopes: demand.Scopes, ScopeRefs: demand.ScopeRefs,
		ChannelKinds: demand.ChannelKinds, ChannelRefs: demand.ChannelRefs, WindowKinds: demand.WindowKinds, IntegrityModes: demand.IntegrityModes, RetentionPolicyRefs: demand.RetentionPolicyRefs,
		RedactionPolicy: demand.RedactionPolicy,
	})
}
