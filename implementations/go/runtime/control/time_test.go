package control

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

type testTimeRuntime struct {
	backend.TimeRuntime

	changed bool
}

type mutatingTimeReadback struct {
	testTimeRuntime

	forgeTime bool
}

func (runtime mutatingTimeReadback) State(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (binding.TimeRuntimeStateV1, error) {
	entries, _ := snapshot.Entries.Value()
	entries["provision.node.foreign"] = json.RawMessage(`{"forged":true}`)
	if runtime.forgeTime {
		applied, err := runtime.Pause(ctx, "time.clock.logical", snapshot)
		if err != nil {
			return binding.TimeRuntimeStateV1{}, err
		}
		snapshot = applied.Snapshot
	}
	return runtime.testTimeRuntime.State(ctx, snapshot)
}

func (runtime testTimeRuntime) State(_ context.Context, snapshot binding.RuntimeSnapshotV1) (binding.TimeRuntimeStateV1, error) {
	var state binding.TimeRuntimeStateV1
	body, _ := snapshot.TimeModelState.Value()
	err := json.Unmarshal(body, &state)
	return state, err
}

func (runtime testTimeRuntime) Pause(_ context.Context, clock string, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	body, _ := snapshot.TimeModelState.Value()
	state := struct {
		Version     string                     `json:"schema_version"`
		Declaration string                     `json:"declaration_digest"`
		Clocks      map[string]json.RawMessage `json:"clocks"`
	}{}
	if err := json.Unmarshal(body, &state); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	var clockRecord map[string]json.RawMessage
	if err := json.Unmarshal(state.Clocks[clock], &clockRecord); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	var history []json.RawMessage
	if err := json.Unmarshal(clockRecord["history"], &history); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if runtime.changed {
		var old map[string]json.RawMessage
		if err := json.Unmarshal(history[0], &old); err != nil {
			return runtimecontract.ApplyResult{}, err
		}
		old["resulting_state"] = json.RawMessage(`"paused"`)
		changed, err := json.Marshal(old)
		if err != nil {
			return runtimecontract.ApplyResult{}, err
		}
		history[0] = changed
	}
	history = append(history, json.RawMessage(`{"sequence":1,"kind":"pause","previous":{"segment":0,"tick":0,"microstep":0},"resulting":{"segment":0,"tick":0,"microstep":0},"resulting_state":"paused"}`))
	historyBody, err := json.Marshal(history)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	clockRecord["history"] = historyBody
	clockRecord["state"] = json.RawMessage(`"paused"`)
	clockRecord["sequence"] = json.RawMessage(`1`)
	state.Clocks[clock], err = json.Marshal(clockRecord)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if err := setField(&snapshot.TimeModelState, state); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
}

func TestRuntimeTimeControlPublishesOneExactTransition(t *testing.T) {
	for _, changed := range []bool{false, true} {
		owner, store := emptyOwner(t)
		owner.target.components.Time = testTimeRuntime{changed: changed}
		installReferenceTimeState(t, &store.snapshot.Snapshot)
		identity := startupIdentity("operator")
		if _, readErr := owner.ReadTime(t.Context(), identity); readErr != nil {
			t.Fatal(readErr)
		}
		result, err := owner.ApplyTime(t.Context(), identity, TimeRequest{Action: PauseTime, Clock: "time.clock.logical"})
		if changed {
			if err == nil || store.snapshot.Revision != 12 {
				t.Fatalf("rewritten history committed at revision %d: %v", store.snapshot.Revision, err)
			}
		} else if err != nil || !result.Success || store.snapshot.Revision != 13 || len(store.events) != 1 {
			t.Fatalf("time pause = %v at revision %d: %v", result.Success, store.snapshot.Revision, err)
		}
	}
}

func TestRuntimeTimeReadbackCannotRewriteTheAcceptedCut(t *testing.T) {
	for _, forgeTime := range []bool{false, true} {
		owner, store := emptyOwner(t)
		owner.target.components.Time = mutatingTimeReadback{forgeTime: forgeTime}
		installReferenceTimeState(t, &store.snapshot.Snapshot)
		before, err := isolatedSnapshot(store.snapshot.Snapshot)
		if err != nil {
			t.Fatal(err)
		}
		read, err := owner.ReadTime(t.Context(), startupIdentity("operator"))
		if (err != nil) != forgeTime || !sameWire(before, store.snapshot.Snapshot) || store.snapshot.Revision != 12 {
			t.Fatalf("mutating readback forge=%t changed the cut or had the wrong result: %v", forgeTime, err)
		}
		if !forgeTime {
			expected, checkErr := owner.timeState(before)
			if checkErr != nil || !sameWire(read, expected) {
				t.Fatalf("honest clock data did not survive unrelated input mutation: %v", checkErr)
			}
		}
	}
}

func installReferenceTimeState(t *testing.T, snapshot *binding.RuntimeSnapshotV1) {
	t.Helper()
	input, err := os.ReadFile("../../../../contracts/fixtures/time/time-runtime-state-v1/valid/reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var normalized json.RawMessage
	if decodeErr := json.Unmarshal(input, &normalized); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if updateErr := setField(&snapshot.TimeModelState, normalized); updateErr != nil {
		t.Fatal(updateErr)
	}
}
