package control

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

// uncertainResetRuntime fails each clock reset after the call.
type uncertainResetRuntime struct {
	testTimeRuntime

	resets int
}

func (runtime *uncertainResetRuntime) Reset(context.Context, string, bool, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	runtime.resets++
	return runtimecontract.ApplyResult{}, errors.New(injectedSecret)
}

// initializedSchedulingOwner installs the scheduling reference model, the
// stub participant runtime and the reference initial snapshot.
func initializedSchedulingOwner(t *testing.T) (*runtimeOwner, *startupStore, binding.RuntimeSnapshotV1) {
	t.Helper()
	owner, store := emptyOwner(t)
	installScheduling(t, owner, schedulingModel(t))
	component, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	var reference struct {
		Before binding.RuntimeSnapshotV1 `json:"before"`
		After  binding.RuntimeSnapshotV1 `json:"after"`
	}
	if err = json.Unmarshal(readTestdata(t, "scheduling-initialization.json"), &reference); err != nil {
		t.Fatal(err)
	}
	store.snapshot.Snapshot = reference.Before
	return owner, store, reference.After
}

func TestSchedulingInitializeRequestCommitsTheReferenceServices(t *testing.T) {
	owner, store, after := initializedSchedulingOwner(t)
	receipt, err := owner.ApplyScheduling(t.Context(), startupIdentity("operator"), SchedulingRequest{Action: "initialize", IdempotencyKey: "initialize"})
	if err != nil {
		t.Fatal(err)
	}
	if accepted, _ := receipt.Accepted.Value(); !accepted {
		t.Fatal("the initialize request was not accepted")
	}
	if !sameWire(store.snapshot.Snapshot.ParticipantExecutionServices, after.ParticipantExecutionServices) {
		t.Fatal("initialized services differ from Python")
	}
	replay, err := owner.ApplyScheduling(t.Context(), startupIdentity("operator"), SchedulingRequest{Action: "initialize", IdempotencyKey: "initialize"})
	if err != nil || !sameWire(replay, receipt) {
		t.Fatalf("an idempotent initialize changed its receipt: %v", err)
	}
}

func TestSchedulingRequestsRefuseInvalidActionsAndClockArguments(t *testing.T) {
	owner, store, _ := initializedSchedulingOwner(t)
	before := store.snapshot
	actor := startupIdentity("operator")
	for name, request := range map[string]SchedulingRequest{
		"unknown action":        {Action: "rewind", IdempotencyKey: "a"},
		"reset without a clock": {Action: "reset-clock", IdempotencyKey: "b"},
		"initialize with clock": {Action: "initialize", ClockAddress: "time.clock.shared", IdempotencyKey: "c"},
		"run-due with clock":    {Action: "run-due", ClockAddress: "time.clock.shared", IdempotencyKey: "d"},
	} {
		if _, err := owner.ApplyScheduling(t.Context(), actor, request); categoryOfRunError(err) != fault.InvalidInput {
			t.Fatalf("%s: %v", name, err)
		}
	}
	reset := SchedulingRequest{Action: "reset-clock", ClockAddress: "time.clock.shared", IdempotencyKey: "reset"}
	owner.target.components.Time = nil
	if _, err := owner.ApplyScheduling(t.Context(), actor, reset); err == nil {
		t.Fatal("a reset without a time runtime was accepted")
	}
	owner.authority = refusingAuthority{action: "time.reset"}
	if _, err := owner.ApplyScheduling(t.Context(), actor, reset); categoryOfRunError(err) != fault.Authorization {
		t.Fatalf("a reset without time authority: %v", err)
	}
	owner.authority = refusingAuthority{action: participantActionKind}
	if _, err := owner.ApplyScheduling(t.Context(), actor, SchedulingRequest{Action: "run-due", IdempotencyKey: "e"}); categoryOfRunError(err) != fault.Authorization {
		t.Fatalf("a scheduling pass without participant authority: %v", err)
	}
	owner.authority = startupAuthority{}
	owner.target.components.Participant = nil
	if _, err := owner.ApplyScheduling(t.Context(), actor, SchedulingRequest{Action: "run-due", IdempotencyKey: "f"}); err == nil {
		t.Fatal("a scheduling pass without a participant runtime was accepted")
	}
	if !sameWire(store.snapshot, before) || len(store.records) != 0 {
		t.Fatal("a refused scheduling request changed retained state")
	}
}

func TestSchedulingClockResetKeepsAnUncertainBackendResultIndeterminate(t *testing.T) {
	owner, store, _ := initializedSchedulingOwner(t)
	installReferenceTimeState(t, &store.snapshot.Snapshot)
	runtime := &uncertainResetRuntime{}
	owner.target.components.Time = runtime
	before := store.snapshot
	reset := SchedulingRequest{Action: "reset-clock", ClockAddress: "time.clock.logical", IdempotencyKey: "reset"}
	_, err := owner.ApplyScheduling(t.Context(), startupIdentity("operator"), reset)
	if runtime.resets != 1 || len(store.records) != 1 {
		t.Fatalf("an uncertain reset: resets=%d records=%d err=%v", runtime.resets, len(store.records), err)
	}
	requireRuntimeBoundary(t, 1, err)
	if !sameWire(store.snapshot, before) {
		t.Fatal("an uncertain reset published state")
	}
	for _, record := range store.records {
		if state, _ := record.Status().State.Value(); state != stateIndeterminate {
			t.Fatalf("an uncertain reset is %s", state)
		}
	}
}
