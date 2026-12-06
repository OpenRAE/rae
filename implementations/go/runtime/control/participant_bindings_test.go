package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type episodeOnlyCut struct{ CutResolver }

func TestRuntimeControlledDeliveryRequiresACommonCompiledModel(t *testing.T) {
	model := readCompiledControlFixture(t)
	mixed, err := NewMixedControlBinding(model, controlCutFixture{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	withoutDeliveryCut, err := NewMixedControlBinding(model, episodeOnlyCut{controlCutFixture{}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	delivery, err := NewInjectDeliveryBinding(model, deliveryTestResolver{})
	if err != nil {
		t.Fatal(err)
	}
	foreignDelivery, err := NewInjectDeliveryBinding(readCompiledControlFixture(t), deliveryTestResolver{})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		name     string
		mixed    MixedControlBinding
		delivery InjectDeliveryBinding
		crossing CrossingResolver
		accepted bool
	}{
		{"missing delivery binding", mixed, nil, &crossingFixture{}, false},
		{"resolver lacks a delivery cut", withoutDeliveryCut, delivery, &crossingFixture{}, false},
		{"delivery was bound to a different compilation", mixed, foreignDelivery, &crossingFixture{}, false},
		{"delivery has no crossing policy", mixed, delivery, nil, false},
		{"typed nil mixed binding", (*mixedControlInstallation)(nil), delivery, &crossingFixture{}, false},
		{"matching bindings", mixed, delivery, &crossingFixture{}, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			store := pendingStore(t, stateRunning)
			clear(store.records)
			options := Options{Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{},
				MixedControl: row.mixed, InjectDelivery: row.delivery, CrossingPolicy: row.crossing,
				FlowSink: &refusingFlowSink{}, Clock: testStartupClock}
			verifyControlledDeliveryComposition(t, store, model, options, row.accepted)
		})
	}
}

func verifyControlledDeliveryComposition(t *testing.T, store *startupStore, model processor.RuntimeModel, options Options, accepted bool) {
	t.Helper()
	owner, err := newRuntimeOwner(t.Context(), &runtimeTarget{name: "stub"}, options)
	if !accepted {
		if category, _ := fault.CategoryOf(err); category != fault.InvalidInput || owner != nil || store.admitCalls != 0 {
			t.Fatalf("unusable binding opened the ledger: %d admissions, %v", store.admitCalls, err)
		}
		return
	}
	if err != nil || owner == nil || store.admitCalls != 1 {
		t.Fatalf("matching bindings did not open: %d admissions, %v", store.admitCalls, err)
	}
	t.Cleanup(func() {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	permitted, err := owner.MixedControlPlanningAdmission(t.Context())
	if err != nil || permitted == nil || permitted.Model() != model {
		t.Fatalf("planning did not retain the admitted compilation: %v", err)
	}
}

func TestRuntimeMixedControlPlanningAuthorityRequiresALiveContext(t *testing.T) {
	owner, _ := emptyOwner(t)
	if _, err := owner.MixedControlPlanningAdmission(t.Context()); err == nil {
		t.Fatal("runtime provided a planning binding without a mixed-control model")
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := owner.MixedControlPlanningAdmission(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled admission was not refused: %v", err)
	}
	reentry := context.WithValue(t.Context(), extensionContextKey{}, true)
	if _, err := owner.MixedControlPlanningAdmission(reentry); err == nil {
		t.Fatal("an extension obtained a planning binding through reentry")
	}
}

func TestRuntimePlanRegistrationRequiresItsOwnMixedControlAuthority(t *testing.T) {
	const source = "name: control-planning\nnodes: {}\n"
	owner, store, baseline := plannerRuntimeConfigured(t, source, nil)
	scenario, err := sdl.Parse([]byte(source), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	authority, err := planning.NewMixedControlAdmission(compiled.Model())
	if err != nil {
		t.Fatal(err)
	}
	result, err := planning.PlanWithManifest(compiled, owner.target.Manifest(), planning.Options{
		Snapshot: &store.snapshot.Snapshot, MixedControlAdmission: authority,
		RealizationEnvelope: baseline.Context().RealizationEnvelope,
	})
	if err != nil || result.Plan == nil || !result.Plan.Valid() {
		t.Fatalf("planning fixture failed: %v, %v", err, result.Diagnostics)
	}
	before := store.snapshot.Revision
	for _, row := range []struct {
		name  string
		model processor.RuntimeModel
	}{
		{"uninstalled", nil},
		{"different compilation of the same source", compilePlanningControlFixture(t, scenario)},
		{"shared compiler-owned model", compiled.Model()},
	} {
		t.Run(row.name, func(t *testing.T) {
			checkMixedControlRegistration(t, owner, result.Plan, row.model, row.model == compiled.Model())
			if store.snapshot.Revision != before || len(store.records) != 0 {
				t.Fatal("plan registration changed execution state")
			}
		})
	}
}

func checkMixedControlRegistration(t *testing.T, owner *runtimeOwner, plan planning.ExecutionPlan, model processor.RuntimeModel, accepted bool) {
	t.Helper()
	owner.mixed = nil
	if model != nil {
		bound, err := NewMixedControlBinding(model, controlCutFixture{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		owner.mixed, _ = bound.(*mixedControlInstallation)
	}
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if accepted {
		if err != nil || registered == nil {
			t.Fatalf("shared planning authority was refused: %v", err)
		}
	} else if category, _ := fault.CategoryOf(err); category != fault.Conflict || registered != nil {
		t.Fatalf("accepted plan without matching runtime authority: %v", err)
	}
}

//nolint:ireturn // Recompilation must produce a distinct compiler-owned model.
func compilePlanningControlFixture(t *testing.T, scenario sdl.Scenario) processor.RuntimeModel {
	t.Helper()
	second, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	return second.Model()
}
