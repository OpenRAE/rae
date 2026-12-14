package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/conformance/realization"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

type boundaryPolicyHarness struct{ probe PolicyCase }

func boundaryWholeTargetFixture(t *testing.T) (Target, TargetOptions) {
	t.Helper()
	target, options := targetFixture(t, stub.DefaultOptions())
	participant, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	target.Components.Participant = participant
	return target, options
}

func (h boundaryPolicyHarness) Cases(context.Context, Target) ([]PolicyCase, string, error) {
	return []PolicyCase{h.probe}, "probe-set:boundary", nil
}

func TestPolicyBoundaryOnlyTheReleasedFeatureBecomesEstablished(t *testing.T) {
	target, probe := participantLiveFixture(t, "permit")
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	cases, err := runner.policyCases(t.Context(), target, profileFullControlPlane, boundaryPolicyHarness{probe})
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) < 1 || !cases[0].Passed || cases[0].Feature != probe.Feature {
		t.Fatal("released policy case was not measured")
	}
	if slices.ContainsFunc(cases, func(item portable.Case) bool {
		return item.Feature == probe.Feature && item.Outcome == portable.OutcomeUnsupported
	}) {
		t.Fatal("an established release also remained unprobed")
	}
	for _, feature := range declaredPolicyFeatures(target) {
		if feature == probe.Feature {
			continue
		}
		if !slices.ContainsFunc(cases, func(item portable.Case) bool { return item.Feature == feature && !item.Passed }) {
			t.Fatal("one release established an unrelated declared feature")
		}
	}
}

type boundaryRealizationFailure struct{}

func (boundaryRealizationFailure) Execute(context.Context, realization.Request) (realization.Evidence, error) {
	return realization.Evidence{}, errors.New("synthetic private realization failure")
}

type boundaryRealizationReference struct {
	Name     string                        `json:"target"`
	Manifest backend.Manifest              `json:"manifest"`
	Envelope binding.RealizationEnvelopeV1 `json:"envelope"`
	Requests []realizationRequestReference `json:"requests"`
}

func boundaryRealizationInput(t *testing.T) (Target, TargetOptions, boundaryRealizationReference) {
	t.Helper()
	raw, err := os.ReadFile("testdata/realization-live-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference boundaryRealizationReference
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	target, options := boundaryWholeTargetFixture(t)
	target.Name, target.Manifest = reference.Name, reference.Manifest
	options.Envelope = &reference.Envelope
	return target, options, reference
}

func TestRealizationBoundaryRequiresEnvelopeHarnessAndNativeBasis(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, variant := range []string{"no-envelope", "no-harness", "foreign-harness", "wrong-native-basis"} {
		t.Run(variant, func(t *testing.T) {
			checkBoundaryRealizationVariant(t, runner, variant)
		})
	}
}

func TestTargetBoundaryIncludesModularDiagnosticsAndPreservesCancellation(t *testing.T) {
	target, options := boundaryWholeTargetFixture(t)
	options.ModularSelection = &ModularSelection{Obligations: []string{"unknown"}}
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	report, err := runner.CheckTarget(t.Context(), target, options)
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed || !slices.ContainsFunc(report.Cases, func(item portable.Case) bool { return item.Name == "modular-control-harness" && !item.Passed }) {
		t.Fatal("target report omitted modular harness diagnostics")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = runner.CheckTarget(ctx, target, options); !errors.Is(err, context.Canceled) {
		t.Fatal("target collection hid cancellation")
	}
	if _, err = runner.CheckModular(ctx, target, nil, ModularSelection{}); !errors.Is(err, context.Canceled) {
		t.Fatal("modular collection hid cancellation")
	}
	if _, err = runner.CheckTemporal(ctx, target, TemporalRequest{}); !errors.Is(err, context.Canceled) {
		t.Fatal("temporal collection hid cancellation")
	}
}

func checkBoundaryRealizationVariant(t *testing.T, runner *Runner, variant string) {
	t.Helper()
	target, options, reference := boundaryRealizationInput(t)
	switch variant {
	case "no-envelope":
		options.Envelope = nil
	case "foreign-harness":
		options.Realization = boundaryRealizationFailure{}
	case "wrong-native-basis":
		options.NativeConformance = true
		options.Realization = &recordedRealizationHarness{test: t, rows: reference.Requests}
	}
	run, callErr := runner.realizationCases(t.Context(), target, options)
	if run.native {
		t.Fatal("missing authority or native basis acquired a native claim")
	}
	if callErr != nil || len(run.cases) == 0 || !slices.ContainsFunc(run.cases, func(item portable.Case) bool { return !item.Passed }) {
		t.Fatal("incomplete realization evidence was accepted")
	}
	for _, item := range run.cases {
		for _, finding := range item.Diagnostics {
			if strings.Contains(finding.Message, "synthetic private") {
				t.Fatal("private harness failure reached report output")
			}
		}
	}
}
