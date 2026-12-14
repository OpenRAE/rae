package control

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

func schedulingInitializedReference(t *testing.T, owner *runtimeOwner) binding.RuntimeSnapshotV1 {
	t.Helper()
	installed, err := NewSchedulingBinding(schedulingModel(t))
	if err != nil {
		t.Fatal(err)
	}
	owner.scheduling = requireType[*schedulingInstallation](t, installed)
	component, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	raw, err := os.ReadFile("testdata/scheduling-initialization.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		After binding.RuntimeSnapshotV1 `json:"after"`
	}
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	return reference.After
}

func TestSchedulingTimeResetCommitsOneConsistentSnapshot(t *testing.T) {
	owner, _ := emptyOwner(t)
	before := schedulingInitializedReference(t, owner)
	clock := owner.scheduling.policies[0].Clock
	request := TimeRequest{Action: ResetTime, Clock: clock}
	owner.target.components.Time = &coordinatedSchedulingClock{clockTransitionFixture{want: request, segment: 1, lifecycle: stateRunning}}
	capabilities, _ := owner.target.manifest.Capabilities.Value()
	_ = setField(&capabilities.Time, map[string]any{"supports_coordinated_participant_reset": true})
	_ = setField(&owner.target.manifest.Capabilities, capabilities)
	state, err := owner.timeState(before)
	if err != nil {
		t.Fatal(err)
	}
	result, err := owner.checkedTimeEffect(request, before, state)(t.Context(), before)
	if err != nil || !result.Success {
		t.Fatalf("reset: success=%v err=%v", result.Success, err)
	}
	if _, err = owner.checkedSnapshot(result.Snapshot); err != nil {
		t.Fatalf("time and scheduler were not reconciled atomically: %v", err)
	}
	states, _ := result.Snapshot.ParticipantAutonomousExecutionStates.Value()
	for _, value := range states {
		segment, _ := value.TimeSegment.Value()
		if segment != "1" {
			t.Fatalf("retained segment %s", segment)
		}
	}
}

func TestSchedulingTimeRefusesSkippedBoundaryBeforeCallingClock(t *testing.T) {
	owner, _ := emptyOwner(t)
	before := schedulingInitializedReference(t, owner)
	states, _ := before.ParticipantAutonomousExecutionStates.Value()
	for key, state := range states {
		_ = setField(&state.NextTick, 2)
		states[key] = state
	}
	_ = setField(&before.ParticipantAutonomousExecutionStates, states)
	clock := owner.scheduling.policies[0].Clock
	request := TimeRequest{Action: AdvanceTime, Clock: clock, Tick: 3}
	// No clock installed: a rejected skip must not call it.
	state, err := owner.timeState(before)
	if err != nil {
		t.Fatal(err)
	}
	result, err := owner.checkedTimeEffect(request, before, state)(t.Context(), before)
	if err != nil || result.Success || !sameWire(result.Snapshot, before) || len(result.Diagnostics) != 1 || result.Diagnostics[0].Code != "runtime.participant-autonomous-cadence-skipped" {
		t.Fatalf("skip accepted: %+v, %v", result, err)
	}
}

type coordinatedSchedulingClock struct{ clockTransitionFixture }

func (clock coordinatedSchedulingClock) ResetWithParticipants(ctx context.Context, address string, replay bool, participant backend.CoordinatedParticipantResetRuntime, requests []runtimecontract.EpisodeResetRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	out, err := participant.ResetMany(ctx, requests, snapshot)
	if err != nil || !out.Success {
		return out, err
	}
	return clock.Reset(ctx, address, replay, out.Snapshot)
}

func TestSchedulingTimeAdvanceRunsActionsAtTheCommittedBoundary(t *testing.T) {
	owner := activityOwner(t)
	store := requireType[*startupStore](t, owner.store)
	fixture := schedulingReferenceFixtureAt(t, owner, "activity-due.json")
	owner.target.components.Participant = fixture
	raw, err := os.ReadFile("testdata/activity-initialization.json")
	if err != nil {
		t.Fatal(err)
	}
	var initialized struct {
		Control json.RawMessage           `json:"control"`
		After   binding.RuntimeSnapshotV1 `json:"after"`
	}
	if err = json.Unmarshal(raw, &initialized); err != nil {
		t.Fatal(err)
	}
	document, err := transportObject(initialized.Control)
	if err != nil {
		t.Fatal(err)
	}
	control, err := admission.AdmitFragment(owner.validator, admission.StochasticControl, document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	owner.stochastic = map[string]admission.Fragment{owner.scheduling.policies[0].Stochastic: control}
	store.snapshot.Snapshot = initialized.After
	owner.store = &schedulingCheckpointStore{startupStore: store}
	clock := owner.scheduling.policies[0].Clock
	request := TimeRequest{Action: AdvanceTime, Clock: clock, Tick: 10}
	owner.target.components.Time = &clockTransitionFixture{want: request, lifecycle: stateRunning, next: timeCoordinate{Tick: 10}}
	out, err := owner.ApplyTime(t.Context(), startupIdentity("operator"), request)
	if err != nil || !out.Success || fixture.calls != 1 {
		t.Fatalf("advance success=%v calls=%d err=%v", out.Success, fixture.calls, err)
	}
	states, _ := out.Snapshot.ParticipantAutonomousExecutionStates.Value()
	for _, state := range states {
		attempted, _ := state.AttemptedActions.Value()
		if attempted != "1" {
			t.Fatalf("clock committed without its due action: %s", attempted)
		}
	}
}
