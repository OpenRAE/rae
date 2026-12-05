package conformance

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

const testVersion = "12.0.0"

// stubProcessor wraps the reference processor. Each hook may replace one
// behavior of the reference.
type stubProcessor struct {
	manifest func() (binding.ProcessorManifestV2, error)
	realize  func(ctx context.Context, source []byte, backend binding.BackendManifestV2) (Realization, error)
}

func (s stubProcessor) Manifest() (binding.ProcessorManifestV2, error) {
	if s.manifest != nil {
		return s.manifest()
	}
	return ReferenceProcessor(testVersion).Manifest()
}

func (s stubProcessor) Realize(ctx context.Context, source []byte, backend binding.BackendManifestV2) (Realization, error) {
	if s.realize != nil {
		return s.realize(ctx, source, backend)
	}
	return ReferenceProcessor(testVersion).Realize(ctx, source, backend)
}

// reference realizes a source with the reference processor.
func reference(ctx context.Context, source []byte, backend binding.BackendManifestV2) (Realization, error) {
	return ReferenceProcessor(testVersion).Realize(ctx, source, backend)
}

func processorReport(t *testing.T, target Processor, features []string, probes []Probe) (Report, string) {
	t.Helper()
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	backend, err := ReferenceBackend(testVersion)
	if err != nil {
		t.Fatal(err)
	}
	report, err := checker.CheckProcessor(t.Context(), target, ProcessorRequest{Backend: backend, Features: features, Probes: probes})
	if err != nil {
		t.Fatalf("CheckProcessor() error = %v", err)
	}
	encoded, err := checker.EncodeReport(report)
	if err != nil {
		t.Fatalf("EncodeReport() error = %v", err)
	}
	return report, string(encoded)
}

// Source: test_issue_222_conformance_reporting.py::test_processor_reports_actual_checks_versions_and_bounded_evidence.
func TestReferenceProcessorPassesWithBoundedEvidence(t *testing.T) {
	report, _ := processorReport(t, ReferenceProcessor(testVersion), nil, nil)
	if !report.Passed || report.SubjectKind != subjectProcessor || report.Profile != processorSuite || report.NativeConformance {
		t.Fatalf("report = passed %v, subject %q, profile %q, native %v", report.Passed, report.SubjectKind, report.Profile, report.NativeConformance)
	}
	if report.Claim.QuantifierScope != "finite-cases" || len(report.RequiredCaseRefs) == 0 {
		t.Errorf("claim scope = %q, required refs = %d", report.Claim.QuantifierScope, len(report.RequiredCaseRefs))
	}
	for _, item := range report.Cases {
		if item.EvidenceOrigin == originObserved && (item.ManifestDigest == "" || item.ProbeDigest == "") {
			t.Errorf("case %q lacks its manifest or probe digest", item.Name)
		}
	}
}

// Source: test_issue_222_conformance_reporting.py::test_processor_unsupported_request_never_achieves_a_profile.
func TestUnsupportedProcessorRequestNeverPasses(t *testing.T) {
	for _, feature := range []string{"runtime-control-plane", "unregistered-feature"} {
		t.Run(feature, func(t *testing.T) {
			report, _ := processorReport(t, ReferenceProcessor(testVersion), []string{feature}, nil)
			if report.Passed || len(report.CapabilityGaps) == 0 {
				t.Errorf("report passed = %v, capability gaps = %v", report.Passed, report.CapabilityGaps)
			}
			if !slices.ContainsFunc(report.Cases, func(item Case) bool { return item.outcome() == OutcomeUnsupported }) {
				t.Error("report has no unsupported case")
			}
		})
	}
}

// Source: test_issue_222_conformance_reporting.py::test_processor_missing_probes_remain_incomplete.
func TestMissingProcessorProbesStayIncomplete(t *testing.T) {
	report, _ := processorReport(t, ReferenceProcessor(testVersion), nil, []Probe{})
	if report.Passed || !slices.ContainsFunc(report.Diagnostics, func(item diagnostic.Diagnostic) bool { return item.Code == codeProcessorProbesMissing }) {
		t.Errorf("report passed = %v, diagnostics = %v", report.Passed, report.Diagnostics)
	}
}

// Source: test_issue_222_conformance_reporting.py::test_false_processor_support_and_unrelated_negative_failure_are_not_passes.
func TestProcessorFailureIsNotAPass(t *testing.T) {
	broken := stubProcessor{realize: func(context.Context, []byte, binding.BackendManifestV2) (Realization, error) {
		return Realization{}, errors.New("SECRET-provider-error")
	}}
	report, encoded := processorReport(t, broken, nil, nil)
	if report.Passed || strings.Contains(encoded, "SECRET") {
		t.Fatalf("report passed = %v, or it discloses the failure", report.Passed)
	}
	for _, item := range report.Cases {
		if item.ProbeKind == addressProcessor && item.outcome() != OutcomeFailed {
			t.Errorf("case %q outcome = %q, want failed", item.Name, item.outcome())
		}
	}
}

// Source: test_issue_222_conformance_reporting.py::test_processor_manifest_failure_stays_structured_and_does_not_execute.
func TestInvalidProcessorManifestDoesNotExecute(t *testing.T) {
	invalid := stubProcessor{
		manifest: func() (binding.ProcessorManifestV2, error) { return binding.ProcessorManifestV2{}, nil },
		realize: func(context.Context, []byte, binding.BackendManifestV2) (Realization, error) {
			t.Fatal("an invalid declaration must not execute")
			return Realization{}, nil
		},
	}
	report, _ := processorReport(t, invalid, nil, nil)
	if report.Passed || report.SubjectKind != subjectProcessor {
		t.Errorf("report passed = %v, subject = %q", report.Passed, report.SubjectKind)
	}
	failing := stubProcessor{manifest: func() (binding.ProcessorManifestV2, error) {
		return binding.ProcessorManifestV2{}, errors.New("SECRET")
	}}
	if report, encoded := processorReport(t, failing, nil, nil); report.Passed || strings.Contains(encoded, "SECRET") {
		t.Errorf("a manifest failure passed or disclosed its error")
	}
}

// Source: test_issue_222_conformance_reporting.py::test_default_processor_probe_detects_a_canned_empty_plan.
func TestEmptyPlanFailsThePlanningProbe(t *testing.T) {
	empty := stubProcessor{realize: func(ctx context.Context, source []byte, backend binding.BackendManifestV2) (Realization, error) {
		if string(source) == "name: [\n" {
			return reference(ctx, source, backend)
		}
		return reference(ctx, []byte("name: conformance\n"), backend)
	}}
	report, _ := processorReport(t, empty, nil, nil)
	if report.Passed || !slices.ContainsFunc(report.Cases, func(item Case) bool { return item.Feature == featurePlanning && !item.Passed }) {
		t.Errorf("an empty plan passed the planning probe")
	}
}

// Source: test_issue_222_conformance_reporting.py::test_processor_keeps_stage_codes_without_private_diagnostic_values.
func TestStageDiagnosticsKeepCodesWithoutPrivateValues(t *testing.T) {
	failing := stubProcessor{realize: func(ctx context.Context, source []byte, backend binding.BackendManifestV2) (Realization, error) {
		result, err := reference(ctx, source, backend)
		failure := diagnostic.Diagnostic{Code: "processor.test-failed", Domain: "processor", Address: "SECRET-address", Message: "SECRET-message", Severity: severityError}
		result.Compilation = append(result.Compilation, failure)
		result.Diagnostics = []diagnostic.Diagnostic{failure}
		return result, err
	}}
	report, encoded := processorReport(t, failing, nil, nil)
	if report.Passed || strings.Contains(encoded, "SECRET") {
		t.Fatalf("report passed = %v, or it discloses a private value", report.Passed)
	}
	found := false
	for _, item := range report.Cases {
		for _, entry := range item.Diagnostics {
			if entry.Code == "processor.test-failed" {
				found = true
				if entry.Address != "/processor/compilation" {
					t.Errorf("stage address = %q", entry.Address)
				}
			}
		}
	}
	if !found {
		t.Error("the stage code is missing")
	}
}

func planningRefusal(code string) stubProcessor {
	return stubProcessor{realize: func(ctx context.Context, source []byte, backend binding.BackendManifestV2) (Realization, error) {
		result, err := reference(ctx, source, backend)
		refusal := diagnostic.Diagnostic{Code: code, Domain: "provisioner", Address: "provision.node.vm", Message: "Planning refused.", Severity: severityError}
		result.Planning = append(result.Planning, refusal)
		result.Diagnostics = append(result.Diagnostics, refusal)
		return result, err
	}}
}

// Source: test_issue_222_conformance_reporting.py::test_compilation_only_success_is_independent_of_planning_refusal.
func TestCompilationSuccessIsIndependentOfPlanningRefusal(t *testing.T) {
	const code = "provisioner.unsupported-node-type"
	compilation, _ := processorReport(t, planningRefusal(code), []string{featureCompilation}, nil)
	if !compilation.Passed {
		t.Fatal("a planning refusal failed the compilation check")
	}
	for _, item := range compilation.Cases {
		for _, entry := range item.Diagnostics {
			if entry.Address == "/processor/planning" {
				t.Errorf("compilation case %q carries a planning diagnostic", item.Name)
			}
		}
	}
	planned, _ := processorReport(t, planningRefusal(code), []string{featurePlanning}, nil)
	carried := slices.ContainsFunc(planned.Cases, func(item Case) bool {
		return slices.ContainsFunc(item.Diagnostics, func(entry diagnostic.Diagnostic) bool { return entry.Code == code })
	})
	if planned.Passed || !carried {
		t.Errorf("planning report passed = %v, carries the refusal = %v", planned.Passed, carried)
	}
}

// Source: test_issue_222_conformance_reporting.py::test_compilation_negative_cannot_borrow_a_planning_refusal.
func TestCompilationNegativeCannotBorrowAPlanningRefusal(t *testing.T) {
	const code = "provisioner.unsupported-node-type"
	probe := Probe{Name: "negative", Source: "name: conformance\n", ExpectedErrorCodes: []string{code}}
	report, _ := processorReport(t, planningRefusal(code), []string{featureCompilation}, []Probe{probe})
	index := slices.IndexFunc(report.Cases, func(item Case) bool { return item.Name == "negative-compilation" })
	if index < 0 || report.Cases[index].Passed {
		t.Errorf("negative compilation case = %d, a planning refusal satisfied it", index)
	}
}

// The suite keeps the reference probe grammar, source cap and feature list
// rules before it runs any probe.
func TestInvalidSelectionIsRefused(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	backend, err := ReferenceBackend(testVersion)
	if err != nil {
		t.Fatal(err)
	}
	valid := DefaultProbes()[0]
	oversize := valid
	oversize.Source = strings.Repeat("a", probeSourceLimit+1)
	cases := map[string]ProcessorRequest{
		"empty features":     {Features: []string{}},
		"duplicate features": {Features: []string{featureCompilation, featureCompilation}},
		"probe grammar":      {Probes: []Probe{{Name: "Invalid", Source: valid.Source}}},
		"long probe name":    {Probes: []Probe{{Name: "a" + strings.Repeat("b", 64), Source: valid.Source}}},
		"duplicate probes":   {Probes: []Probe{valid, valid}},
		"oversize source":    {Probes: []Probe{oversize}},
	}
	for name, request := range cases {
		t.Run(name, func(t *testing.T) {
			request.Backend = backend
			if _, err := checker.CheckProcessor(t.Context(), ReferenceProcessor(testVersion), request); err == nil {
				t.Error("CheckProcessor() accepted an invalid selection")
			}
		})
	}
	edge := valid
	edge.Name = "a" + strings.Repeat("b", 63)
	edge.Source = valid.Source + strings.Repeat("#", probeSourceLimit-len(valid.Source))
	if _, err := checker.CheckProcessor(t.Context(), ReferenceProcessor(testVersion), ProcessorRequest{Backend: backend, Probes: []Probe{edge}}); err != nil {
		t.Errorf("CheckProcessor() refused a selection at its limits: %v", err)
	}
}

// A canceled run gives no report, even when cancellation arrives before the
// syntax-negative probe, whose expected refusal it could imitate.
func TestCanceledProcessorRunGivesNoReport(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	backend, err := ReferenceBackend(testVersion)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancelling := stubProcessor{realize: func(probe context.Context, source []byte, backend binding.BackendManifestV2) (Realization, error) {
		// The probe itself completes; the caller cancels the run after it.
		result, realizeErr := reference(context.WithoutCancel(probe), source, backend)
		if string(source) != "name: [\n" {
			cancel()
		}
		return result, realizeErr
	}}
	report, err := checker.CheckProcessor(ctx, cancelling, ProcessorRequest{Backend: backend, Features: []string{featureCompilation}})
	if category, known := fault.CategoryOf(err); !known || category != fault.Operational || report.Passed {
		t.Errorf("CheckProcessor() = passed %v, error %v; want an Operational fault", report.Passed, err)
	}
	if _, err := ReferenceProcessor(testVersion).Realize(ctx, []byte("name: [\n"), backend); errors.Is(err, ErrParseRefused) {
		t.Error("the reference processor reports a canceled parse as a parse refusal")
	}
}
