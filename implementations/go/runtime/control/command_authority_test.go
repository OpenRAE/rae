package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
)

func TestRuntimePlanAuthorizationRequiresItsRegisteredOwner(t *testing.T) {
	owner, _, plan := plannerRuntime(t)
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, phase := range []PlanPhase{Provisioning, Orchestration, Evaluation} {
		if allowed, err := owner.IsPlannerAuthorized(t.Context(), registered, phase); err != nil || !allowed {
			t.Fatalf("registered plan was refused for %s: %v", phase, err)
		}
	}
	if allowed, err := owner.IsPlannerAuthorized(t.Context(), registered, PlanPhase("unsupported")); err != nil || allowed {
		t.Fatalf("an unsupported phase gained planner authority: %v", err)
	}
	other, _ := emptyOwner(t)
	if allowed, err := other.IsPlannerAuthorized(t.Context(), registered, Provisioning); err != nil || allowed {
		t.Fatalf("registered plan crossed its owner boundary: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if allowed, err := owner.IsPlannerAuthorized(ctx, registered, Provisioning); !errors.Is(err, context.Canceled) || allowed {
		t.Fatalf("cancelled context obtained planner authority: %v", err)
	}
	extension := context.WithValue(t.Context(), extensionContextKey{}, true)
	if allowed, err := owner.IsPlannerAuthorized(extension, registered, Provisioning); err == nil || allowed {
		t.Fatal("extension callback obtained planner authority through public readback")
	}
}

func TestRuntimeRunRejectsPlansBoundToAnotherTargetOrRun(t *testing.T) {
	const source = "name: example\nnodes:\n  server: {type: compute}\n"
	for _, row := range []struct {
		name  string
		scope planning.Scope
	}{
		{"another target", planning.Scope{TargetName: new("other-target")}},
		{"another run", planning.Scope{RunID: new("other-run")}},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner, store, plan := plannerRuntimeConfigured(t, source, func(_ *binding.BackendManifestV2, _ *Components, options *planning.Options) {
				options.Scope = &row.scope
			})
			baseline, decisions := store.snapshot, len(store.decisions)
			_, err := owner.advancePlan(t.Context(), startupIdentity("operator"), plan, "foreign-plan")
			if category, _ := fault.CategoryOf(err); category != fault.InvalidInput {
				t.Fatalf("the runtime admitted a plan for %s: %v", row.name, err)
			}
			if !sameWire(store.snapshot, baseline) || len(store.records) != 0 || len(store.events) != 0 || len(store.decisions) != decisions {
				t.Fatal("foreign run plan changed the ledger")
			}
		})
	}
}

type foreignRegistrationPlan struct {
	planning.ExecutionPlan

	read bool
}

func (plan *foreignRegistrationPlan) Valid() bool {
	plan.read = true
	return plan.ExecutionPlan.Valid()
}

func TestRuntimePlanRegistrationChecksThePlannerOwnsTheHandle(t *testing.T) {
	owner, _, plan := plannerRuntime(t)
	foreign := &foreignRegistrationPlan{ExecutionPlan: plan}
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), foreign)
	if registered != nil || err == nil || foreign.read {
		t.Fatalf("plan registration accessed a foreign handle: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if registered, cancelErr := owner.RegisterPlannerProducedPlan(ctx, plan); registered != nil || !errors.Is(cancelErr, context.Canceled) {
		t.Fatalf("cancelled context registered a plan: %v", cancelErr)
	}
}
