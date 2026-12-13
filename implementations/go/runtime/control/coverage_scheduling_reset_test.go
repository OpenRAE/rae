package control

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

type schedulingResetReference struct {
	Before binding.RuntimeSnapshotV1 `json:"before"`
	After  binding.RuntimeSnapshotV1 `json:"after"`
	Clock  string                    `json:"clock"`
}

func resetOwner(t *testing.T) (*runtimeOwner, schedulingResetReference) {
	t.Helper()
	owner, _ := emptyOwner(t)
	installScheduling(t, owner, schedulingModel(t))
	component, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	var ref schedulingResetReference
	if err = json.Unmarshal(readTestdata(t, "scheduling-reset.json"), &ref); err != nil {
		t.Fatal(err)
	}
	return owner, ref
}

func TestSchedulingResetWithServiceMatchesTheReference(t *testing.T) {
	owner, ref := resetOwner(t)
	result, err := owner.resetSchedulingClock(t.Context(), ref.Before, ref.Clock, true)
	if err != nil || !result.Success {
		t.Fatalf("reset=%v,%v", result.Diagnostics, err)
	}
	if !sameWire(result.Snapshot.ParticipantAutonomousExecutionStates, ref.After.ParticipantAutonomousExecutionStates) {
		t.Fatal("reset state differs from Python")
	}
	if !sameWire(result.Snapshot.ParticipantExecutionServices, ref.After.ParticipantExecutionServices) {
		t.Fatal("reset service differs from Python")
	}
}

func TestSchedulingResetOfAnUndeclaredClockIsRefused(t *testing.T) {
	owner, ref := resetOwner(t)
	if _, err := owner.resetSchedulingClock(t.Context(), ref.Before, "time.clock.absent", true); err == nil {
		t.Fatal("a reset of an undeclared clock was accepted")
	}
}

func TestSchedulingResetOfAResourceGovernedPolicyReconcilesItsBudgets(t *testing.T) {
	owner, fixture := resourceDueOwner(t)
	policy := owner.scheduling.policies[0]
	const participant = "participant.behavior.participant-agent"
	// The coordinated time reset has started segment 1 and the episode of
	// that segment. The scheduler reset follows it.
	before := editSnapshot(t, fixture.reference.Before, func(document map[string]any) {
		clocks := asObject(asObject(document["time_model_state"])["clocks"])
		asObject(clocks[policy.Clock])["coordinate"] = map[string]any{"segment": 1, "tick": 0, "microstep": 0}
		asObject(asObject(document["participant_episode_results"])[participant])["episode_id"] = participant + "-autonomous-1"
	})
	result, err := owner.resetSchedulingClock(t.Context(), before, policy.Clock, false)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Success {
		t.Fatalf("reset diagnostics = %v", result.Diagnostics)
	}
	services, _ := result.Snapshot.ParticipantExecutionServices.Value()
	if generation, _ := resourceFieldNumber(services[policy.Address].Generation); generation != 1 {
		t.Fatalf("the reset service generation is %d, want 1", generation)
	}
	budgets, _ := result.Snapshot.ParticipantResourceBudgetStates.Value()
	for ref, state := range budgets {
		if generation, _ := resourceFieldNumber(state.Generation); generation != 1 {
			t.Fatalf("budget %s has generation %d, want 1", ref, generation)
		}
	}
	states, _ := result.Snapshot.ParticipantAutonomousExecutionStates.Value()
	if segment, _ := resourceFieldNumber(states[policy.Address+".state."+participant].TimeSegment); segment != 1 {
		t.Fatalf("the participant segment is %d, want 1", segment)
	}
}
