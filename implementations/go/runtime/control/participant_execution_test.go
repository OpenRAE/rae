package control

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

const executionFixtureScope = "participant.execution-policy.operator"

type executionServiceFixture struct {
	backend.ControlledAutonomousParticipantRuntime

	before, after        binding.ParticipantExecutionServiceStateV1
	foreign, badReadback bool
	calls                int
}

func (runtime *executionServiceFixture) ControlExecution(_ context.Context, _ binding.ParticipantExecutionControlV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	runtime.calls++
	if err := writeFixtureExecutionService(&snapshot, runtime.after); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if runtime.foreign {
		entries, _ := snapshot.Entries.Value()
		entries["provision.node.foreign"] = json.RawMessage(`{"changed":true}`)
	}
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot, ChangedAddresses: []string{executionFixtureScope}}, nil
}

func (runtime *executionServiceFixture) ExecutionState(context.Context, string, binding.RuntimeSnapshotV1) (binding.ParticipantExecutionServiceStateV1, error) {
	if runtime.badReadback {
		return runtime.before, nil
	}
	return runtime.after, nil
}

func writeFixtureExecutionService(snapshot *binding.RuntimeSnapshotV1, state binding.ParticipantExecutionServiceStateV1) error {
	return setField(&snapshot.ParticipantExecutionServices, map[string]binding.ParticipantExecutionServiceStateV1{executionFixtureScope: state})
}

type executionDrainCase struct {
	name, state          string
	stale, foreign, lied bool
	calls                int
}

func TestRuntimeParticipantExecutionDrainsOnlyTheAdmittedGeneration(t *testing.T) {
	for _, test := range []executionDrainCase{
		{name: "drained", state: "succeeded", calls: 1},
		{name: "stale generation", state: "failed", stale: true},
		{name: "unowned entry", state: "indeterminate", foreign: true, calls: 1},
		{name: "different readback", state: "indeterminate", lied: true, calls: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			checkExecutionDrain(t, test)
		})
	}
}

func checkExecutionDrain(t *testing.T, test executionDrainCase) {
	t.Helper()
	owner, store := emptyOwner(t)
	component, control := installExecutionServiceFixture(t, owner, &store.snapshot.Snapshot)
	component.foreign, component.badReadback = test.foreign, test.lied
	if test.stale {
		if err := setField(&control.ExpectedGeneration, 4); err != nil {
			t.Fatal(err)
		}
	}
	command, err := ParticipantCommand(ParticipantCommandInput{ExecutionControl: &control})
	if err != nil {
		t.Fatal(err)
	}
	actor := startupIdentity("operator")
	request := Request{Command: command, IdempotencyKey: "drain-once"}
	receipt, err := owner.Submit(t.Context(), actor, request)
	if err != nil {
		t.Fatal(err)
	}
	checkDrainSettlement(t, store, component, receipt, test.state, test.calls)
	retained, err := owner.Submit(t.Context(), actor, request)
	if err != nil || !sameWire(retained, receipt) || component.calls != test.calls {
		t.Fatalf("drain retry called the backend again or changed the receipt: %v", err)
	}
}

func checkDrainSettlement(t *testing.T, store *startupStore, component *executionServiceFixture, receipt binding.OperationReceiptV1, expected string, calls int) {
	t.Helper()
	id, _ := receipt.OperationId.Value()
	state, _ := store.records[id].Status().State.Value()
	services, _ := store.snapshot.Snapshot.ParticipantExecutionServices.Value()
	wantRevision, wantService := int64(12), component.before
	if expected == "succeeded" {
		wantRevision, wantService = 13, component.after
	}
	if string(state) != expected || component.calls != calls || store.snapshot.Revision != wantRevision ||
		!sameCarrier(wantService, services[executionFixtureScope]) {
		t.Fatalf("drain settled in %q after %d calls at revision %d", state, component.calls, store.snapshot.Revision)
	}
}

func installExecutionServiceFixture(t *testing.T, owner *runtimeOwner, snapshot *binding.RuntimeSnapshotV1) (*executionServiceFixture, binding.ParticipantExecutionControlV1) {
	t.Helper()
	const root = "../../../../contracts/fixtures/participant-runtime/"
	const states = root + "participant-execution-service-state-v1/valid/"
	component := &executionServiceFixture{}
	readMaterializationFixture(t, states+"running-ready.json", &component.before)
	readMaterializationFixture(t, states+"quiescent-after-drain.json", &component.after)
	component.after.Generation, component.after.ObservedGeneration = component.before.Generation, component.before.ObservedGeneration
	if err := setField(&component.before.ExecutionScopeRef, executionFixtureScope); err != nil {
		t.Fatal(err)
	}
	component.after.ExecutionScopeRef = component.before.ExecutionScopeRef
	if err := writeFixtureExecutionService(snapshot, component.before); err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	owner.target.manifest = crossingManifest(t)
	capabilities, _ := owner.target.manifest.Capabilities.Value()
	participant, _ := capabilities.ParticipantRuntime.Value()
	document, err := transportObject(participant)
	if err != nil {
		t.Fatal(err)
	}
	document["supports_execution_control"] = true
	document["supported_execution_control_actions"] = []string{"drain"}
	if err := setField(&capabilities.ParticipantRuntime, document); err != nil {
		t.Fatal(err)
	}
	if err := setField(&owner.target.manifest.Capabilities, capabilities); err != nil {
		t.Fatal(err)
	}
	var control binding.ParticipantExecutionControlV1
	readMaterializationFixture(t, root+"participant-execution-control-v1/valid/drain-with-timeout.json", &control)
	if err := setField(&control.ExecutionScopeRef, executionFixtureScope); err != nil {
		t.Fatal(err)
	}
	return component, control
}
