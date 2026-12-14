package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type boundaryControlResolver struct {
	control.ControlResolverV2

	resolution *control.ControlResolution
	err        error
}

func (r boundaryControlResolver) Resolve(context.Context, map[string]any) (*control.ControlResolution, error) {
	return r.resolution, r.err
}

//nolint:ireturn // Implements the declared control resolver witness protocol.
func (r boundaryControlResolver) ValidationContext(context.Context, admission.Fragment) (admission.ControlResolutionContext, error) {
	return nil, r.err
}
func (r boundaryControlResolver) EffectOperation(context.Context, admission.Fragment, admission.ControlResolutionContext) (*control.EffectOperation, error) {
	return nil, r.err
}

//nolint:ireturn // Implements the declared control resolver projection protocol.
func (r boundaryControlResolver) Projection(context.Context, admission.Fragment, string, []admission.Fragment) (admission.Fragment, error) {
	return nil, r.err
}

type boundaryStage struct {
	results []admission.Fragment
	err     error
}

func (s boundaryStage) ResolveStage(context.Context, admission.Fragment) ([]admission.Fragment, error) {
	return s.results, s.err
}

//nolint:ireturn // Tests use fragments sealed by their existing admission owner.
func boundaryControlFragments(t *testing.T) (admission.Fragment, admission.Fragment, admission.Fragment) {
	t.Helper()
	raw, err := os.ReadFile("../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v2/valid/dependency-chain.json")
	if err != nil {
		t.Fatal(err)
	}
	doc := document(json.RawMessage(raw))
	owner, err := liveAdmission()
	if err != nil {
		t.Fatal(err)
	}
	admit := func(profile admission.FragmentProfile, value any) admission.Fragment {
		fragment, callErr := admission.AdmitFragment(owner, profile, value, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64})
		if callErr != nil {
			t.Fatalf("%s: %v", profile, callErr)
		}
		return fragment
	}
	return admit(admission.ParticipantControlRequest, doc["request"]), admit(admission.ParticipantControlInvocation, listValue(doc, "invocations")[0]), admit(admission.ParticipantControlStageResult, listValue(doc, "results")[0])
}

func TestModularBoundaryObserversRetainOnlyEstablishedResolution(t *testing.T) {
	request, _, _ := boundaryControlFragments(t)
	measured := newModularMeasurement()
	inner := boundaryControlResolver{resolution: &control.ControlResolution{Request: request}}
	observer := &controlResolverObserver{inner: inner, measured: measured}
	result, err := observer.Resolve(t.Context(), map[string]any{"crossing": control.CrossingCut{}})
	if err != nil || result != inner.resolution || len(measured.resolutions) != 1 || !equalValue(measured.resolutions[0].request, request.Document()) {
		t.Fatal("observed resolution did not retain the supplied owner result")
	}
	observer.inner = boundaryControlResolver{}
	if result, err = observer.Resolve(t.Context(), nil); err != nil || result != nil || measured.resolutions[1].request != nil {
		t.Fatal("an absent resolution acquired a request")
	}
	sentinel := errors.New("synthetic resolver refusal")
	inner.err = sentinel
	observer.inner = inner
	if _, err = observer.Resolve(t.Context(), nil); !errors.Is(err, sentinel) || len(measured.resolutions) != 2 {
		t.Fatal("failed resolution became successful evidence")
	}
	if _, err = observer.ValidationContext(t.Context(), request); !errors.Is(err, sentinel) {
		t.Fatal("validation refusal was lost")
	}
	if _, err = observer.EffectOperation(t.Context(), request, nil); !errors.Is(err, sentinel) {
		t.Fatal("effect refusal was lost")
	}
	v2 := controlResolverV2Observer{controlResolverObserver: observer, innerV2: inner}
	if _, err = v2.Projection(t.Context(), request, "slot", nil); !errors.Is(err, sentinel) {
		t.Fatal("projection refusal was lost")
	}
}

func TestModularBoundaryStageFailureMarksEveryRequestedSlot(t *testing.T) {
	_, invocation, result := boundaryControlFragments(t)
	for _, input := range []boundaryStage{{results: []admission.Fragment{result}}, {results: []admission.Fragment{nil}}, {err: errors.New("synthetic provider failure")}} {
		measured := newModularMeasurement()
		observer := stageObserver{inner: input, measured: measured}
		returned, err := observer.ResolveStage(t.Context(), invocation)
		bad := input.err != nil || len(input.results) > 0 && input.results[0] == nil
		if !bad && (err != nil || len(returned) != 1 || !equalValue(returned[0].Document(), result.Document()) || len(measured.integritySlots) != 0) {
			t.Fatal("valid stage evidence changed")
		}
		doc := document(invocation.Document())
		for _, slot := range stringsOf(listValue(doc, "requested_slot_ids")) {
			if measured.integritySlots[stringValue(doc, "context_digest")+":"+slot] != bad {
				t.Fatal("stage failure was attributed to the wrong context or slot")
			}
		}
	}
}

func TestModularBoundaryInstallationDoesNotReplaceProviderMap(t *testing.T) {
	owner, err := liveAdmission()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../../../contracts/fixtures/participant-runtime/participant-control-selection-v1/valid/teaching-inject.json")
	if err != nil {
		t.Fatal(err)
	}
	selection, err := owner.Validate("participant-control-selection-v1", raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}, nil)
	if err != nil {
		t.Fatal(err)
	}
	stage := boundaryStage{}
	providers := map[string]backend.ParticipantControlProviderV2{"influence": stage}
	resolver := boundaryControlResolver{}
	_, _ = observedControlInstallation(control.ControlInstallation{Selection: selection, Resolver: resolver, ResolverV2: resolver, ProvidersV2: providers}, newModularMeasurement())
	if _, ok := providers["influence"].(boundaryStage); !ok {
		t.Fatal("observation replaced the operator's provider map")
	}
}
