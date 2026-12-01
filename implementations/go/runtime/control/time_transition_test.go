package control

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

type clockTransitionFixture struct {
	testTimeRuntime

	want      TimeRequest
	next      timeCoordinate
	segment   int
	lifecycle string
}

func (fixture *clockTransitionFixture) Advance(_ context.Context, clock string, tick, step int64, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return fixture.apply(TimeRequest{Action: AdvanceTime, Clock: clock, Tick: tick, Microstep: step}, snapshot)
}

func (fixture *clockTransitionFixture) Pause(_ context.Context, clock string, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return fixture.apply(TimeRequest{Action: PauseTime, Clock: clock}, snapshot)
}

func (fixture *clockTransitionFixture) Resume(_ context.Context, clock string, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return fixture.apply(TimeRequest{Action: ResumeTime, Clock: clock}, snapshot)
}

func (fixture *clockTransitionFixture) Jump(_ context.Context, clock string, tick, step int64, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return fixture.apply(TimeRequest{Action: JumpTime, Clock: clock, Tick: tick, Microstep: step}, snapshot)
}

func (fixture *clockTransitionFixture) Reset(_ context.Context, clock string, replay bool, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return fixture.apply(TimeRequest{Action: ResetTime, Clock: clock, Replay: replay}, snapshot)
}

func (fixture *clockTransitionFixture) apply(request TimeRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	if request != fixture.want {
		return runtimecontract.ApplyResult{}, errors.New("backend received a different time transition")
	}
	raw, _ := snapshot.TimeModelState.Value()
	var state binding.TimeRuntimeStateV1
	if err := json.Unmarshal(raw, &state); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	clocks, _ := state.Clocks.Value()
	edge, err := fixture.clockEdge(request, clocks[request.Clock])
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	clocks[request.Clock] = edge
	if updateErr := setField(&state.Clocks, clocks); updateErr != nil {
		return runtimecontract.ApplyResult{}, updateErr
	}
	err = setField(&snapshot.TimeModelState, state)
	return runtimecontract.ApplyResult{Success: err == nil, Snapshot: snapshot}, err
}

func (fixture *clockTransitionFixture) clockEdge(request TimeRequest, raw json.RawMessage) (json.RawMessage, error) {
	var clock map[string]json.RawMessage
	if err := json.Unmarshal(raw, &clock); err != nil {
		return nil, err
	}
	var history []json.RawMessage
	if err := json.Unmarshal(clock["history"], &history); err != nil {
		return nil, err
	}
	kind := string(request.Action)
	if request.Replay {
		kind = "replay"
	}
	coordinate := map[string]any{"segment": fixture.segment, "tick": fixture.next.Tick, "microstep": fixture.next.Microstep}
	edge, err := json.Marshal(map[string]any{"sequence": len(history), "kind": kind, "previous": clock["coordinate"],
		"resulting": coordinate, "resulting_state": fixture.lifecycle})
	if err != nil {
		return nil, err
	}
	for key, value := range map[string]any{"history": append(history, edge), "sequence": len(history), "coordinate": coordinate, "state": fixture.lifecycle} {
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		clock[key] = raw
	}
	return json.Marshal(clock)
}

func TestRuntimeTimeTransitionsPreserveLogicalCoordinatesAndReplaySegments(t *testing.T) {
	owner, store := emptyOwner(t)
	fixture := &clockTransitionFixture{}
	owner.target.components.Time = fixture
	installReferenceTimeState(t, &store.snapshot.Snapshot)
	actor := startupIdentity("operator")
	const clock = "time.clock.logical"
	for index, row := range []struct {
		request    TimeRequest
		state      string
		coordinate timeCoordinate
		segment    int
	}{
		{TimeRequest{Action: AdvanceTime, Clock: clock, Tick: 2, Microstep: 3}, stateRunning, timeCoordinate{2, 3}, 0},
		{TimeRequest{Action: AdvanceTime, Clock: clock, Microstep: 2}, stateRunning, timeCoordinate{2, 5}, 0},
		{TimeRequest{Action: PauseTime, Clock: clock}, statePaused, timeCoordinate{2, 5}, 0},
		{TimeRequest{Action: ResumeTime, Clock: clock}, stateRunning, timeCoordinate{2, 5}, 0},
		{TimeRequest{Action: JumpTime, Clock: clock, Tick: 8}, stateRunning, timeCoordinate{8, 0}, 1},
		{TimeRequest{Action: ResetTime, Clock: clock, Replay: true}, stateRunning, timeCoordinate{}, 2},
		{TimeRequest{Action: ResetTime, Clock: clock}, stateRunning, timeCoordinate{}, 3},
	} {
		fixture.want, fixture.lifecycle, fixture.next, fixture.segment = row.request, row.state, row.coordinate, row.segment
		out, err := owner.ApplyTime(t.Context(), actor, row.request)
		if err != nil || !out.Success || store.snapshot.Revision != int64(13+index) {
			t.Fatalf("time transition %d (%s) settled at revision %d: %v", index, row.request.Action, store.snapshot.Revision, err)
		}
	}
	verifyClockSegments(t, owner, store)
}

func verifyClockSegments(t *testing.T, owner *runtimeOwner, store *startupStore) {
	t.Helper()
	state, err := owner.timeState(store.snapshot.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	clocks, _ := state.Clocks.Value()
	var clock struct {
		History []struct {
			Kind string `json:"kind"`
		} `json:"history"`
		Coordinate struct {
			Segment int `json:"segment"`
		} `json:"coordinate"`
	}
	if err := json.Unmarshal(clocks["time.clock.logical"], &clock); err != nil {
		t.Fatal(err)
	}
	if len(clock.History) != 8 || clock.History[6].Kind != "replay" || clock.History[7].Kind != "reset" || clock.Coordinate.Segment != 3 {
		t.Fatalf("time history lost the reset and replay segments: %+v", clock)
	}
}

func TestRuntimeRejectsInconsistentResetAndReplay(t *testing.T) {
	const clock = "time.clock.logical"
	for _, row := range []struct {
		name      string
		replay    bool
		next      timeCoordinate
		lifecycle string
		accepted  bool
	}{
		{name: "reset to zero", lifecycle: stateRunning, accepted: true},
		{name: "replay preserves the coordinate", replay: true, next: timeCoordinate{2, 3}, lifecycle: stateRunning, accepted: true},
		{name: "reset changes to an unrelated coordinate", next: timeCoordinate{2, 4}, lifecycle: stateRunning},
		{name: "replay leaves the clock paused", replay: true, lifecycle: statePaused},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner, store := emptyOwner(t)
			installReferenceTimeState(t, &store.snapshot.Snapshot)
			fixture := &clockTransitionFixture{
				want: TimeRequest{Action: AdvanceTime, Clock: clock, Tick: 2, Microstep: 3},
				next: timeCoordinate{2, 3}, lifecycle: stateRunning,
			}
			owner.target.components.Time = fixture
			actor := startupIdentity("operator")
			if out, err := owner.ApplyTime(t.Context(), actor, fixture.want); err != nil || !out.Success {
				t.Fatalf("advance before reset: %v", err)
			}
			baseline := store.snapshot
			fixture.want = TimeRequest{Action: ResetTime, Clock: clock, Replay: row.replay}
			fixture.next, fixture.lifecycle, fixture.segment = row.next, row.lifecycle, 1
			out, err := owner.ApplyTime(t.Context(), actor, fixture.want)
			if row.accepted {
				if err != nil || !out.Success || store.snapshot.Revision != baseline.Revision+1 {
					t.Fatalf("valid reset or replay did not commit: %v", err)
				}
			} else if err == nil || !sameWire(store.snapshot.Snapshot, baseline.Snapshot) || store.snapshot.Revision != baseline.Revision {
				t.Fatalf("inconsistent reset or replay reached revision %d: %v", store.snapshot.Revision, err)
			}
		})
	}
}

type refusingTimeRuntime struct {
	testTimeRuntime

	rewriteSnapshot bool
}

func (runtime refusingTimeRuntime) Pause(_ context.Context, _ string, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	if runtime.rewriteSnapshot {
		entries, _ := snapshot.Entries.Value()
		entries["provision.node.unexpected"] = json.RawMessage(`{"changed":true}`)
	}
	return runtimecontract.ApplyResult{Snapshot: snapshot}, nil
}

func TestRuntimeTimeRefusalKeepsTheCommittedSnapshot(t *testing.T) {
	for _, row := range []struct {
		name  string
		alter bool
		state string
	}{
		{"unchanged refusal", false, stateFailed},
		{"changed snapshot", true, stateIndeterminate},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner, store := emptyOwner(t)
			installReferenceTimeState(t, &store.snapshot.Snapshot)
			owner.target.components.Time = refusingTimeRuntime{rewriteSnapshot: row.alter}
			baseline := store.snapshot
			request := TimeRequest{Action: PauseTime, Clock: "time.clock.logical"}
			out, err := owner.ApplyTime(t.Context(), startupIdentity("operator"), request)
			if (err != nil) != row.alter || out.Success || store.snapshot.Revision != baseline.Revision || !sameWire(store.snapshot.Snapshot, baseline.Snapshot) {
				t.Fatalf("refusal changed the accepted cut or misclassified its outcome at revision %d: %v", store.snapshot.Revision, err)
			}
			if len(store.records) != 1 {
				t.Fatalf("expected one retained time operation, got %d", len(store.records))
			}
			for _, record := range store.records {
				state, _ := record.Status().State.Value()
				if string(state) != row.state {
					t.Fatalf("state %q, want %q", state, row.state)
				}
			}
		})
	}
}
