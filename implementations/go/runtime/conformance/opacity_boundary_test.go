package conformance

import (
	"context"
	"errors"
	"testing"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
)

type boundaryOpacityHarness struct {
	*liveOpacityHarness

	supplyErr, reportedErr, readbackErr error
}

func (h boundaryOpacityHarness) Cases(ctx context.Context, target Target) ([]OpacityCase, string, error) {
	if h.supplyErr != nil {
		return nil, "", h.supplyErr
	}
	return h.liveOpacityHarness.Cases(ctx, target)
}
func (h boundaryOpacityHarness) ReportedObservation(ctx context.Context, target Target, probe OpacityCase, point string) (OpacityObservation, error) {
	if h.reportedErr != nil {
		return OpacityObservation{}, h.reportedErr
	}
	return h.liveOpacityHarness.ReportedObservation(ctx, target, probe, point)
}
func (h boundaryOpacityHarness) BackendReadback(ctx context.Context, target Target, probe OpacityCase, request OpacityReadbackRequest) (OpacityReadback, error) {
	if h.readbackErr != nil {
		return OpacityReadback{}, h.readbackErr
	}
	return h.liveOpacityHarness.BackendReadback(ctx, target, probe, request)
}

func TestOpacityBoundaryMissingOrFailedHarnessCannotEstablishExecution(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, variant := range []string{"nil", "empty", "supply", "reported", "readback"} {
		t.Run(variant, func(t *testing.T) {
			checkBoundaryOpacitySupply(t, runner, variant)
		})
	}
}

func TestOpacityBoundaryRequiresProfileBindingAndVerifiedCleanup(t *testing.T) {
	target, harness := opacityLiveFixture(t)
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	declaration, err := runner.opacityProbeDeclaration(target, harness.probe)
	if err != nil {
		t.Fatal(err)
	}
	undeclared := policyTarget(t)
	if _, err = runner.opacityProbeDeclaration(undeclared, harness.probe); err == nil {
		t.Fatal("unbound profile supplied an opacity declaration")
	}
	points := []pointMeasurement{{cleanup: new(false)}, {cleanup: new(true)}}
	pair := opacityPair{points: points, reported: []*OpacityObservation{nil, nil}}
	observations := []map[string]any{projectOpacity(points[0]), projectOpacity(points[1])}
	result, err := runner.opacityCaseResult(target, harness.probe, "set", portable.HermeticLive, declaration, pair, observations, nil, true)
	if err != nil || result.Passed || result.CleanupVerified == nil || *result.CleanupVerified || len(result.ResidualState) == 0 {
		t.Fatal("unverified point cleanup disappeared from the opacity case")
	}
	if typeName("synthetic-private-value") != "string" {
		t.Fatal("primitive type reporting disclosed its value")
	}
}

func TestOpacityBoundaryInvalidOwnerCannotInitializeAPoint(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, variant := range []string{"component", "identity"} {
		target, harness := opacityLiveFixture(t)
		if variant == "component" {
			target.Components.Participant = nil
		} else {
			harness.probe.Identity = nil
		}
		measured, callErr := runner.measureOpacityPoint(t.Context(), target, harness, harness.probe, harness.probe.Points[0])
		if callErr == nil || len(harness.backend.effects) != 0 || measured.ingress != nil {
			t.Fatal("invalid point ownership reached a native effect")
		}
		if measured.cleanup != nil && !*measured.cleanup {
			t.Fatal("point refusal lost runtime cleanup")
		}
	}
	if typeName(nil) != "" {
		t.Fatal("absent type reporting changed")
	}
}

func checkBoundaryOpacitySupply(t *testing.T, runner *Runner, variant string) {
	t.Helper()
	target, reference := opacityLiveFixture(t)
	h := boundaryOpacityHarness{liveOpacityHarness: reference}
	var harness OpacityHarness = h
	switch variant {
	case "nil":
		harness = nil
	case "empty":
		harness = &readbackHarness{}
	case "supply":
		h.supplyErr = errors.New("synthetic supply failure")
		harness = h
	case "reported":
		h.reportedErr = errors.New("synthetic report failure")
		harness = h
	case "readback":
		h.readbackErr = errors.New("synthetic readback failure")
		harness = h
	}
	cases, callErr := runner.opacityCases(t.Context(), target, harness, portable.HermeticLive)
	if callErr != nil || len(cases) != 1 || cases[0].Passed {
		t.Fatal("missing or failed harness supplied opacity execution evidence")
	}
	if variant == "nil" || variant == "empty" || variant == "supply" {
		if len(reference.backend.effects) != 0 {
			t.Fatal("invalid harness supply reached a native participant")
		}
	}
}
