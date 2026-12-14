package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

//nolint:ireturn // Only the native runtime can register the planner's execution plan.
func boundaryRegisteredPlan(t *testing.T) control.RegisteredPlan {
	t.Helper()
	target, options := boundaryWholeTargetFixture(t)
	planned, err := planProbeScoped(t.Context(), target, options.ReferenceSource, options.Envelope, nil)
	if err != nil || planned.Plan == nil {
		t.Fatal("authentic planner fixture failed")
	}
	owner, err := openProbe(t.Context(), target, options.Runtime, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := closeProbe(t.Context(), owner.plane); closeErr != nil {
			t.Error(closeErr)
		}
	})
	registered, err := owner.plane.RegisterPlannerProducedPlan(t.Context(), planned.Plan)
	if err != nil {
		t.Fatal(err)
	}
	return registered
}

func TestTargetBoundaryPhaseRequiresAcceptanceAndRetainedSuccess(t *testing.T) {
	registered := boundaryRegisteredPlan(t)
	for _, variant := range []string{"submit-error", "status-error", "missing-ack", "negative-ack", "failed-state", "success"} {
		t.Run(variant, func(t *testing.T) {
			checkBoundaryPhase(t, registered, variant)
		})
	}
}

func configureBoundaryPhase(t *testing.T, plane *boundaryReadPlane, variant string) {
	t.Helper()
	switch variant {
	case "submit-error":
		plane.submitErr = errors.New("synthetic submit failure")
	case "status-error":
		plane.failOperationAt = 1
	case "missing-ack":
		if err := plane.receipt.Accepted.UnmarshalJSON([]byte("null")); err != nil {
			t.Fatal(err)
		}
	case "negative-ack":
		if err := plane.receipt.Accepted.UnmarshalJSON([]byte("false")); err != nil {
			t.Fatal(err)
		}
	case "failed-state":
		if err := plane.status.State.UnmarshalJSON([]byte(`"failed"`)); err != nil {
			t.Fatal(err)
		}
	}
}

type boundaryRun struct {
	control.RunContext

	progress control.RunProgress
	err      error
	calls    int
}

func (r *boundaryRun) AdvancePlan(context.Context, control.Identity, planning.ExecutionPlan, string) (control.RunProgress, error) {
	r.calls++
	return r.progress, r.err
}

func TestTemporalBoundaryRequiresProgressAndCompleteNativePhases(t *testing.T) {
	for _, variant := range []string{"error", "failed-state", "incomplete", "complete"} {
		run := &boundaryRun{progress: control.RunProgress{State: "progress", Phase: 1}}
		switch variant {
		case "error":
			run.err = errors.New("synthetic phase failure")
		case "failed-state":
			run.progress.State = stateFailed
		case "complete":
			run.progress.State = stateSucceeded
			run.progress.Phase = 6
		}
		err := advanceTemporalPlan(t.Context(), run, operator("target:stub"), nil)
		if (err == nil) != (variant == "complete") {
			t.Fatal("failed or incomplete run acquired complete phase evidence")
		}
		if variant == "incomplete" && run.calls != 8 {
			t.Fatal("bounded progress stopped at a different phase limit")
		}
	}
}

func checkBoundaryPhase(t *testing.T, registered control.RegisteredPlan, variant string) {
	t.Helper()
	plane := &boundaryReadPlane{}
	if err := json.Unmarshal([]byte(`{"operation_id":"phase-boundary","accepted":true}`), &plane.receipt); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"state":"succeeded"}`), &plane.status); err != nil {
		t.Fatal(err)
	}
	configureBoundaryPhase(t, plane, variant)
	err := driveTargetPhase(t.Context(), plane, operator("target:stub"), registered, control.Provisioning)
	if (err == nil) != (variant == "success") {
		t.Fatal("phase acceptance and retained outcome were confused")
	}
	plane.operationCalls = 0
	result, err := targetProvisioning(t.Context(), plane, operator("target:stub"), registered)
	if variant == "submit-error" || variant == "status-error" {
		if err == nil {
			t.Fatal("missing provisioning result was accepted")
		}
		return
	}
	if err != nil || result.Passed {
		t.Fatal("failed or unchanged provisioning established mutation")
	}
}
