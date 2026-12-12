package control

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestParticipantExecutionChangeCannotReassignSchedulerOwnership(t *testing.T) {
	owner, store := emptyOwner(t)
	fixture, _ := installExecutionServiceFixture(t, owner, &store.snapshot.Snapshot)
	const original, foreign = "participant.scheduler.current", "participant.scheduler.foreign"
	before := store.snapshot.Snapshot
	setParticipantSchedulerCut(t, &before, original, executionFixtureScope, "running")
	for _, row := range []struct {
		name      string
		scheduler string
		policy    string
		changed   []string
		admitted  bool
	}{
		{"owned scheduler", original, executionFixtureScope, []string{executionFixtureScope, original}, true},
		{"foreign policy", original, "participant.execution-policy.other", []string{executionFixtureScope, original}, false},
		{"missing scope in changed list", original, executionFixtureScope, []string{original}, false},
		{"foreign change declaration", original, executionFixtureScope, []string{executionFixtureScope, foreign}, false},
		{"scheduler replaced", foreign, executionFixtureScope, []string{executionFixtureScope}, false},
		{"scheduler removed", "", "", []string{executionFixtureScope}, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			proposed := before
			if err := writeFixtureExecutionService(&proposed, fixture.after); err != nil {
				t.Fatal(err)
			}
			setParticipantSchedulerCut(t, &proposed, row.scheduler, row.policy, "paused")
			if admitted := scopedExecutionChange(before, proposed, executionFixtureScope, row.changed); admitted != row.admitted {
				t.Fatalf("scope admission = %t, want %t", admitted, row.admitted)
			}
		})
	}
	if scopedExecutionChange(before, before, executionFixtureScope, []string{executionFixtureScope}) {
		t.Fatal("declaring an unchanged service as changed was admitted")
	}
}

func setParticipantSchedulerCut(t *testing.T, snapshot *binding.RuntimeSnapshotV1, scheduler, policy, lifecycle string) {
	t.Helper()
	rows := make(map[string]any)
	if scheduler != "" {
		rows[scheduler] = map[string]any{"policy_address": policy, "lifecycle_state": lifecycle}
	}
	if err := setField(&snapshot.ParticipantAutonomousExecutionStates, rows); err != nil {
		t.Fatal(err)
	}
}

func TestParticipantExecutionRefusesUnadvertisedCapability(t *testing.T) {
	owner, store := emptyOwner(t)
	component, control := installExecutionServiceFixture(t, owner, &store.snapshot.Snapshot)
	owner.target.manifest = crossingManifest(t)
	before := store.snapshot
	command, err := ParticipantCommand(ParticipantCommandInput{ExecutionControl: &control})
	if err != nil {
		t.Fatal(err)
	}
	// As Python control_participant_execution, an unadvertised operation
	// returns a rejected receipt and records no operation.
	receipt, err := owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command})
	accepted, _ := receipt.Accepted.Value()
	diagnostics, _ := receipt.Diagnostics.Value()
	if err != nil || accepted || len(diagnostics) != 1 {
		t.Fatalf("unadvertised execution control was not rejected: %v", err)
	}
	if component.calls != 0 || len(store.records) != 0 || !sameWire(store.snapshot, before) {
		t.Fatal("execution control without declared support reached the backend or ledger")
	}
}
