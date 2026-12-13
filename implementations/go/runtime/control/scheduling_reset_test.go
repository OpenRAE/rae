package control

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func withoutServices(t *testing.T, snapshot binding.RuntimeSnapshotV1) binding.RuntimeSnapshotV1 {
	t.Helper()
	return editSnapshot(t, snapshot, func(document map[string]any) {
		document["participant_execution_services"] = map[string]any{}
	})
}

// Only a resource-governed policy needs its service to reset budgets.
func TestSchedulingResetWithoutServiceKeepsFixedCadencePolicy(t *testing.T) {
	owner, _ := emptyOwner(t)
	installScheduling(t, owner, schedulingModel(t))
	component, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	raw, err := os.ReadFile("testdata/scheduling-reset.json")
	if err != nil {
		t.Fatal(err)
	}
	var ref struct {
		Before binding.RuntimeSnapshotV1 `json:"before"`
		After  binding.RuntimeSnapshotV1 `json:"after"`
		Clock  string                    `json:"clock"`
	}
	if err = json.Unmarshal(raw, &ref); err != nil {
		t.Fatal(err)
	}
	result, err := owner.resetSchedulingClock(t.Context(), withoutServices(t, ref.Before), ref.Clock, true)
	if err != nil || !result.Success {
		t.Fatalf("reset=%v,%v", result.Diagnostics, err)
	}
	if !sameWire(result.Snapshot.ParticipantAutonomousExecutionStates, ref.After.ParticipantAutonomousExecutionStates) {
		t.Fatal("reset state differs from Python")
	}
	if services, _ := result.Snapshot.ParticipantExecutionServices.Value(); len(services) != 0 {
		t.Fatal("reset created a missing service")
	}
}

func TestSchedulingResetWithoutServiceRefusesResourceGovernedPolicy(t *testing.T) {
	owner := schedulingOwnerForSource(t, "resource-reference.sdl.yaml")
	fixture := schedulingReferenceFixtureAt(t, owner, "resource-due.json")
	owner.target.components.Participant = fixture
	policy := owner.scheduling.policies[0]
	before := withoutServices(t, fixture.reference.Before)
	result, err := owner.resetSchedulingClock(t.Context(), before, policy.Clock, false)
	if err != nil || result.Success || !hasDiagnostic(result.Diagnostics, "runtime.participant-execution-state-missing") || !sameWire(result.Snapshot, before) {
		t.Fatalf("success=%v diagnostics=%v err=%v", result.Success, result.Diagnostics, err)
	}
}
