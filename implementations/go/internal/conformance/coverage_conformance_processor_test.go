package conformance

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

func TestProcessorConformanceRefusesInvalidCheckBeforeCallingProcessor(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	unused := stubProcessor{
		manifest: func() (binding.ProcessorManifestV2, error) {
			t.Fatal("processor called before check prerequisites were satisfied")
			return binding.ProcessorManifestV2{}, nil
		},
	}
	if report, err := checker.CheckProcessor(ctx, unused, ProcessorRequest{}); !errors.Is(err, context.Canceled) || len(report.Cases) != 0 {
		t.Fatalf("pre-canceled check yielded %+v, %v", report, err)
	}
	if report, err := checker.CheckProcessor(t.Context(), unused, ProcessorRequest{}); err == nil || len(report.Cases) != 0 {
		t.Fatalf("empty backend declaration yielded %+v, %v", report, err)
	}
}

func TestProcessorConformancePlanningRequiresAPlanForTheSelectedBackend(t *testing.T) {
	other, err := ReferenceBackend("12.0.1")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, diagnostic string
		realize          func(context.Context, []byte, binding.BackendManifestV2) (Realization, error)
	}{
		{"missing-plan", codeProcessorPlan, func(context.Context, []byte, binding.BackendManifestV2) (Realization, error) {
			return Realization{}, nil
		}},
		{"foreign-backend", codeProcessorBackend, func(ctx context.Context, raw []byte, _ binding.BackendManifestV2) (Realization, error) {
			return reference(ctx, raw, other)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			probe := Probe{Name: test.name, Source: "name: example\n", Valid: true}
			report, _ := processorReport(t, stubProcessor{realize: test.realize}, []string{featurePlanning}, []Probe{probe})
			if report.Passed || len(report.Cases) != 2 || report.Cases[1].Passed ||
				!slices.ContainsFunc(report.Cases[1].Diagnostics, func(finding diagnostic.Diagnostic) bool { return finding.Code == test.diagnostic }) {
				t.Fatalf("incompatible planning evidence yielded %+v", report.Cases)
			}
		})
	}
}

func TestNegativeProcessorProbeRequiresObservedExpectedCompilationCode(t *testing.T) {
	const code = "processor.expected-refusal"
	for _, test := range []struct {
		name, severity, code string
		passed               bool
	}{
		{"expected-error", severityError, code, true},
		{"warning", "warning", code, false},
		{"private-text", severityError, "provider private text", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			target := stubProcessor{realize: func(context.Context, []byte, binding.BackendManifestV2) (Realization, error) {
				return Realization{Compilation: []diagnostic.Diagnostic{{Code: test.code, Severity: test.severity}}}, nil
			}}
			probe := Probe{Name: test.name, Source: "name: example\n", ExpectedErrorCodes: []string{code}}
			report, encoded := processorReport(t, target, []string{featureCompilation}, []Probe{probe})
			if len(report.Cases) != 2 || report.Cases[1].Passed != test.passed || strings.Contains(encoded, "provider private text") {
				t.Fatalf("unexpected negative case result: %+v", report.Cases)
			}
		})
	}
}
