package conformance

import (
	"slices"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/conformance/realization"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

func realizationMeasuredCase(name string, scope realizationContext, request realization.Request, evidence realization.Evidence) portable.Case {
	result := scope.base(name)
	result.Passed = true
	result.ProbeKind = request.ProbeKind
	result.ProbeDigest = request.ProbeDigest
	for _, finding := range evidence.Diagnostics {
		result.Diagnostics = append(result.Diagnostics, diagnostic.FromExtension(finding))
	}
	result.PortableUnchanged = new(evidence.PortableBefore == evidence.PortableAfter)
	result.NativeUnchanged = new(evidence.NativeBefore == evidence.NativeAfter)
	result.CleanupVerified = new(evidence.CleanupVerified)
	result.ResidualState = slices.Clone(evidence.ResidualState)
	result.EvidenceRefs = slices.Clone(evidence.EvidenceRefs)
	if request.Negative {
		negativeRealizationChecks(&result, evidence)
	} else {
		positiveRealizationChecks(&result, scope, request, evidence)
	}
	if !evidence.CleanupVerified {
		appendFailure(&result, "conformance.cleanup-unverified", "runtime.cleanup")
	}
	if len(evidence.ResidualState) > 0 {
		appendFailure(&result, "conformance.residual-state", "runtime.cleanup")
	}
	result.Passed = len(result.Diagnostics) == 0
	if result.Passed {
		result.Outcome = portable.OutcomePassed
	} else {
		result.Outcome = portable.OutcomeFailed
	}
	return result
}
func negativeRealizationChecks(result *portable.Case, evidence realization.Evidence) {
	for _, check := range []struct {
		violated bool
		code     string
	}{
		{evidence.Accepted, "conformance.negative-probe-accepted"},
		{evidence.DriverInvoked, "conformance.negative-driver-invoked"},
		{evidence.NativeMutated, "conformance.negative-native-mutation"},
		{evidence.PortableBefore != evidence.PortableAfter, "conformance.negative-portable-state-mutated"},
		{evidence.NativeBefore != evidence.NativeAfter, "conformance.negative-native-state-mutated"},
	} {
		if check.violated {
			appendFailure(result, check.code, "runtime.target.realization-probe")
		}
	}
}
func positiveRealizationChecks(result *portable.Case, scope realizationContext, request realization.Request, evidence realization.Evidence) {
	if request.Plan == nil {
		appendFailure(result, "conformance.positive-probe-plan-failed", "runtime.target.realization-probe")
		return
	}
	if !evidence.Accepted {
		appendFailure(result, "conformance.positive-probe-rejected", "runtime.target.realization-probe")
	}
	strengths := realization.RequiredStrengths(scope.envelope)
	result.Diagnostics = append(result.Diagnostics, realization.OperationInventoryDiagnostics(*request.Plan, evidence, strengths)...)
	result.Diagnostics = append(result.Diagnostics, realization.ObservationDiagnostics(request, evidence, strengths)...)
	result.Diagnostics = append(result.Diagnostics, realization.TransformationDiagnostics(evidence)...)
	for _, operation := range objectRows(listValue(document(*request.Plan), "operations")) {
		if operation[keyAction] != "unchanged" {
			result.Expected = append(result.Expected, stringValue(operation, "address"))
		}
	}
	result.Accounted = slices.Clone(evidence.AccountedOperations)
	if len(result.Expected) > 0 && evidence.PortableBefore == evidence.PortableAfter {
		appendFailure(result, "conformance.positive-portable-state-unchanged", "runtime.snapshot")
	}
	for _, strength := range strengths {
		if !slices.Contains(result.ExpectedStrengths, strength) {
			result.ExpectedStrengths = append(result.ExpectedStrengths, strength)
		}
	}
	slices.Sort(result.ExpectedStrengths)
	for _, observation := range evidence.Observations {
		if !slices.Contains(result.ActualStrengths, observation.Source) {
			result.ActualStrengths = append(result.ActualStrengths, observation.Source)
		}
	}
	slices.Sort(result.ActualStrengths)
}
