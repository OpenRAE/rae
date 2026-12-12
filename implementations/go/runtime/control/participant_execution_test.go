package control

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

const executionFixtureScope = "participant.execution-policy.operator"

type executionServiceFixture struct {
	backend.ControlledAutonomousParticipantRuntime

	before, after                binding.ParticipantExecutionServiceStateV1
	foreign, badReadback, refuse bool
	controlErr, readbackErr      error
	remaining                    time.Duration
	calls                        int
}

func (runtime *executionServiceFixture) ControlExecution(ctx context.Context, _ binding.ParticipantExecutionControlV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	runtime.calls++
	if deadline, ok := ctx.Deadline(); ok {
		runtime.remaining = time.Until(deadline)
	}
	if runtime.controlErr != nil {
		return runtimecontract.ApplyResult{}, runtime.controlErr
	}
	if runtime.refuse && !runtime.foreign {
		return runtimecontract.ApplyResult{Snapshot: snapshot}, nil
	}
	if err := writeFixtureExecutionService(&snapshot, runtime.after); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if runtime.foreign {
		entries, _ := snapshot.Entries.Value()
		entries["provision.node.foreign"] = json.RawMessage(`{"changed":true}`)
	}
	return runtimecontract.ApplyResult{Success: !runtime.refuse, Snapshot: snapshot, ChangedAddresses: []string{executionFixtureScope}}, nil
}

func (runtime *executionServiceFixture) ExecutionState(context.Context, string, binding.RuntimeSnapshotV1) (binding.ParticipantExecutionServiceStateV1, error) {
	if runtime.readbackErr != nil {
		return binding.ParticipantExecutionServiceStateV1{}, runtime.readbackErr
	}
	if runtime.badReadback {
		return runtime.before, nil
	}
	return runtime.after, nil
}

func writeFixtureExecutionService(snapshot *binding.RuntimeSnapshotV1, state binding.ParticipantExecutionServiceStateV1) error {
	return setField(&snapshot.ParticipantExecutionServices, map[string]binding.ParticipantExecutionServiceStateV1{executionFixtureScope: state})
}

type executionDrainCase struct {
	name, state                  string
	stale, foreign, lied, refuse bool
	calls                        int
}

func TestRuntimeParticipantExecutionDrainsOnlyTheAdmittedGeneration(t *testing.T) {
	for _, test := range []executionDrainCase{
		{name: "drained", state: "succeeded", calls: 1},
		{name: "stale generation", state: "failed", stale: true},
		{name: "unowned entry", state: "indeterminate", foreign: true, calls: 1},
		{name: "different readback", state: "indeterminate", lied: true, calls: 1},
		{name: "backend refusal", state: stateFailed, refuse: true, calls: 1},
		{name: "backend refusal with snapshot change", state: stateIndeterminate, refuse: true, foreign: true, calls: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			checkExecutionDrain(t, test)
		})
	}
}

func TestRuntimeParticipantExecutionBoundsBackendAndRetainsUncertainOutcome(t *testing.T) {
	owner, store := emptyOwner(t)
	component, control := installExecutionServiceFixture(t, owner, &store.snapshot.Snapshot)
	owner.supervision.Execution = time.Minute
	component.controlErr = errors.New("backend lost the execution result")
	if err := setField(&control.TimeoutSeconds, 2); err != nil {
		t.Fatal(err)
	}
	command, err := ParticipantCommand(ParticipantCommandInput{ExecutionControl: &control})
	if err != nil {
		t.Fatal(err)
	}
	actor := startupIdentity("operator")
	request := Request{Command: command, IdempotencyKey: "bounded-drain"}
	receipt, err := owner.Submit(t.Context(), actor, request)
	if err != nil {
		t.Fatal(err)
	}
	checkExecutionSettlement(t, store, component, receipt, stateIndeterminate, 1)
	if component.remaining <= 0 || component.remaining > 2*time.Second {
		t.Fatalf("backend received %v to perform a two-second operation", component.remaining)
	}
	replayed, err := owner.Submit(t.Context(), actor, request)
	if err != nil || !sameWire(replayed, receipt) || component.calls != 1 {
		t.Fatalf("retry dispatched an operation with uncertain outcome: %v", err)
	}
}

func TestRuntimeParticipantExecutionTimeoutUsesOnlyBoundedSeconds(t *testing.T) {
	for _, row := range []struct {
		name    string
		seconds json.RawMessage
		want    time.Duration
		invalid bool
	}{
		{"absent", nil, 0, false},
		{"explicit null", json.RawMessage(`null`), 0, false},
		{"two seconds", json.RawMessage(`2`), 2 * time.Second, false},
		{"zero", json.RawMessage(`0`), 0, true},
		{"fractional", json.RawMessage(`1.5`), 0, true},
		{"duration overflow falls back to runtime budget", json.RawMessage(`9223372037`), 0, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			var request binding.ParticipantExecutionControlV1
			if row.seconds != nil {
				if err := request.TimeoutSeconds.UnmarshalJSON(row.seconds); err != nil {
					t.Fatal(err)
				}
			}
			duration, err := executionControlTimeout(request)
			if duration != row.want || (err != nil) != row.invalid {
				t.Fatalf("execution timeout = %s, %v, want %s", duration, err, row.want)
			}
		})
	}
}

type serviceLifecycleCase struct {
	action, lifecycle, readiness string
	generation                   int64
	released, accepting          bool
	want                         string
}

func TestRuntimeParticipantExecutionAppliesOnlyVerifiedLifecycleChanges(t *testing.T) {
	for _, row := range []serviceLifecycleCase{
		{"pause", "paused", stateNotReady, 5, false, false, stateSucceeded},
		{"reset", stateRunning, "ready", 6, false, true, stateSucceeded},
		{"teardown", "terminated", stateNotReady, 5, true, false, stateSucceeded},
		{"teardown", "terminated", stateNotReady, 5, false, false, stateIndeterminate},
	} {
		t.Run(row.action+"/"+row.want, func(t *testing.T) {
			owner, store := emptyOwner(t)
			component, control := installExecutionServiceFixture(t, owner, &store.snapshot.Snapshot)
			setParticipantLifecycleResult(t, component, row)
			if err := setField(&control.Action, row.action); err != nil {
				t.Fatal(err)
			}
			control.TimeoutSeconds = binding.ParticipantExecutionControlV1{}.TimeoutSeconds
			command, err := ParticipantCommand(ParticipantCommandInput{ExecutionControl: &control})
			if err != nil {
				t.Fatal(err)
			}
			receipt, err := owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command})
			if err != nil {
				t.Fatal(err)
			}
			checkExecutionSettlement(t, store, component, receipt, row.want, 1)
		})
	}
}

func setParticipantLifecycleResult(t *testing.T, component *executionServiceFixture, expected serviceLifecycleCase) {
	t.Helper()
	document, err := transportObject(component.after)
	if err != nil {
		t.Fatal(err)
	}
	document["desired_lifecycle"], document["observed_lifecycle"] = expected.lifecycle, expected.lifecycle
	document["generation"], document["observed_generation"] = expected.generation, expected.generation
	document["readiness"], document["accepting_new_work"] = expected.readiness, expected.accepting
	document["quiescent"], document["resources_released"] = !expected.accepting, expected.released
	document["last_transition_ref"] = "transitions/fixture-" + expected.action
	if err := encodeTo(document, &component.after); err != nil {
		t.Fatal(err)
	}
}

func checkExecutionDrain(t *testing.T, test executionDrainCase) {
	t.Helper()
	owner, store := emptyOwner(t)
	component, control := installExecutionServiceFixture(t, owner, &store.snapshot.Snapshot)
	component.foreign, component.badReadback, component.refuse = test.foreign, test.lied, test.refuse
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
	checkExecutionSettlement(t, store, component, receipt, test.state, test.calls)
	retained, err := owner.Submit(t.Context(), actor, request)
	if err != nil || !sameWire(retained, receipt) || component.calls != test.calls {
		t.Fatalf("drain retry called the backend again or changed the receipt: %v", err)
	}
}

func checkExecutionSettlement(t *testing.T, store *startupStore, component *executionServiceFixture, receipt binding.OperationReceiptV1, expected string, calls int) {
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
		t.Fatalf("execution control settled in %q after %d calls at revision %d", state, component.calls, store.snapshot.Revision)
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
	document["supported_execution_control_actions"] = []string{"drain", "pause", "reset", "teardown"}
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

func TestRuntimeParticipantExecutionRejectsAnUndeclaredControlAction(t *testing.T) {
	long := make([]byte, 5000)
	for i := range long {
		long[i] = 's'
	}
	for _, scope := range []string{executionFixtureScope, string(long)} {
		checkUndeclaredControlAction(t, scope)
	}
}

func checkUndeclaredControlAction(t *testing.T, scope string) {
	t.Helper()
	owner, store := emptyOwner(t)
	component, _ := installExecutionServiceFixture(t, owner, &store.snapshot.Snapshot)
	var control binding.ParticipantExecutionControlV1
	if err := json.Unmarshal([]byte(`{"action":"pause","expected_generation":5,"execution_scope_ref":"`+scope+`"}`), &control); err != nil {
		t.Fatal(err)
	}
	capabilities, _ := owner.target.manifest.Capabilities.Value()
	participant, _ := capabilities.ParticipantRuntime.Value()
	document, err := transportObject(participant)
	if err != nil {
		t.Fatal(err)
	}
	document["supported_execution_control_actions"] = []string{"drain"}
	if err = setField(&capabilities.ParticipantRuntime, document); err != nil {
		t.Fatal(err)
	}
	if err = setField(&owner.target.manifest.Capabilities, capabilities); err != nil {
		t.Fatal(err)
	}
	command, err := ParticipantCommand(ParticipantCommandInput{ExecutionControl: &control})
	if err != nil {
		t.Fatal(err)
	}
	records, audits := len(store.records), len(store.events)
	receipt, err := owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command, IdempotencyKey: "undeclared"})
	accepted, _ := receipt.Accepted.Value()
	diagnostics, _ := receipt.Diagnostics.Value()
	if err != nil || accepted || len(diagnostics) != 1 || component.calls != 0 || len(store.records) != records || len(store.events) != audits+1 {
		t.Fatalf("an undeclared control action was not a rejected, audited receipt: %v", err)
	}
	if code, _ := diagnostics[0].Code.Value(); code != "runtime.control-plane.rejected" {
		t.Fatalf("rejected receipt carried %q", code)
	}
	want, err := commitmentOf(map[string]any{keyDomain: "raes.runtime.control-plane.participant-action.request-commitment/v1",
		keyRequest: map[string]any{"schema_version": "participant-execution-control/v1", "execution_scope_ref": scope, "action": "pause",
			"expected_generation": json.Number("5")}, keyBaseSnapshot: nil})
	if err != nil {
		t.Fatal(err)
	}
	context, _ := receipt.Context.Value()
	if got, _ := context.RequestCommitment.Value(); got != want {
		t.Fatalf("commitment %s is not the projection of the bare defaulted request %s", got, want)
	}
}

func TestRuntimeParticipantExecutionRefusesAnInvalidScopeForADeclaredAction(t *testing.T) {
	owner, store := emptyOwner(t)
	component, control := installExecutionServiceFixture(t, owner, &store.snapshot.Snapshot)
	if err := setField(&control.ExecutionScopeRef, "not an address"); err != nil {
		t.Fatal(err)
	}
	command, err := ParticipantCommand(ParticipantCommandInput{ExecutionControl: &control})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command, IdempotencyKey: "bad-scope"}); err == nil || component.calls != 0 {
		t.Fatalf("a declared backend received an invalid scope: %v", err)
	}
}

func TestRuntimeParticipantExecutionStateReadsTheCommittedService(t *testing.T) {
	owner, store := emptyOwner(t)
	component, _ := installExecutionServiceFixture(t, owner, &store.snapshot.Snapshot)
	component.after = component.before
	actor := startupIdentity("operator")
	audits := len(store.events)
	state, revision, err := owner.ParticipantExecutionState(t.Context(), actor, executionFixtureScope)
	if err != nil || !sameWire(state, component.before) || revision != store.snapshot.Revision || len(store.events) != audits+1 {
		t.Fatalf("the committed execution service was not read and audited: %v", err)
	}
	for name, scope := range map[string]string{"unknown": "participant.execution-policy.absent", "invalid": "not an address"} {
		if _, _, err = owner.ParticipantExecutionState(t.Context(), actor, scope); !isCategory(err, fault.NotFound) {
			t.Fatalf("%s scope: %v", name, err)
		}
	}
	readback := component.after
	if err = setField(&readback.Generation, 99); err != nil {
		t.Fatal(err)
	}
	component.after = readback
	if _, _, err = owner.ParticipantExecutionState(t.Context(), actor, executionFixtureScope); !isCategory(err, fault.EvidenceIntegrity) {
		t.Fatalf("a contradicting backend readback was returned: %v", err)
	}
	owner.target.components.Participant = nil
	if _, _, err = owner.ParticipantExecutionState(t.Context(), actor, executionFixtureScope); !isCategory(err, fault.NotFound) {
		t.Fatalf("a runtime without readback did not refuse as not found: %v", err)
	}
}

func isCategory(err error, category fault.Category) bool {
	got, ok := fault.CategoryOf(err)
	return ok && got == category
}
