package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

func executionReference(t *testing.T) (Target, map[string]any) {
	t.Helper()
	raw, err := os.ReadFile("testdata/execution-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var capture struct {
		Manifest backend.Manifest `json:"manifest"`
		Services map[string]any   `json:"services"`
	}
	if err = json.Unmarshal(raw, &capture); err != nil {
		t.Fatal(err)
	}
	return Target{Manifest: capture.Manifest}, capture.Services
}
func TestParticipantExecutionInitialStateMatchesPython(t *testing.T) {
	target, expected := executionReference(t)
	snapshot, err := participantExecutionSnapshot(target)
	if err != nil {
		t.Fatal(err)
	}
	got := mapValue(snapshotDocument(snapshot), "participant_execution_services")
	if !equalValue(got, expected) {
		t.Fatalf("service state differs from independent source: %+v", got)
	}
	ordinary, err := participantExecutionSnapshot(Target{})
	if err != nil {
		t.Fatal(err)
	}
	if len(mapValue(snapshotDocument(ordinary), "participant_execution_services")) != 0 {
		t.Fatal("unclaimed autonomous execution acquired service state")
	}
}
func TestParticipantExecutionRequiresTypedOutcomeAndBehavior(t *testing.T) {
	results := []executionActionResult{{success: true, outcome: true, history: true}}
	if executionResultsInert(results, 1) {
		t.Fatal("complete typed outcome was rejected")
	}
	for _, bad := range []executionActionResult{{success: false, outcome: true, history: true}, {success: true, history: true}, {success: true, outcome: true}} {
		if !executionResultsInert([]executionActionResult{bad}, 1) {
			t.Fatal("inert execution passed")
		}
	}
	if !executionResultsInert(results, 2) {
		t.Fatal("missing concurrent outcome passed")
	}
}

type executionPlane struct {
	control.ControlPlane

	state   binding.ParticipantExecutionServiceStateV1
	readErr error
	status  string
}

func (p executionPlane) Submit(context.Context, control.Identity, control.Request) (binding.OperationReceiptV1, error) {
	var receipt binding.OperationReceiptV1
	err := json.Unmarshal([]byte(`{"operation_id":"operation:probe","accepted":true}`), &receipt)
	return receipt, err
}
func (p executionPlane) Operation(context.Context, control.Identity, string) (binding.OperationStatusV1, error) {
	var status binding.OperationStatusV1
	raw, err := json.Marshal(map[string]string{"state": p.status})
	if err != nil {
		return status, err
	}
	return status, json.Unmarshal(raw, &status)
}
func (p executionPlane) ParticipantExecutionState(context.Context, control.Identity, string) (binding.ParticipantExecutionServiceStateV1, int64, error) {
	return p.state, 1, p.readErr
}
func TestParticipantExecutionControlRequiresCommittedReadbackEvidence(t *testing.T) {
	target, expected := executionReference(t)
	_ = target
	var state binding.ParticipantExecutionServiceStateV1
	raw, err := json.Marshal(expected[executionProbeScope])
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	plane := executionPlane{state: state, status: stateSucceeded}
	good, err := participantExecutionOperation(t.Context(), plane, operator("target:stub"), "start", 0)
	if err != nil || !good.Passed || len(good.Accounted) != 1 {
		t.Fatalf("verified lifecycle failed: %+v %v", good, err)
	}
	for _, bad := range []executionPlane{{state: state, status: stateFailed}, {state: state, status: stateSucceeded, readErr: invalid()}, {status: stateSucceeded}} {
		result, callErr := participantExecutionOperation(t.Context(), bad, operator("target:stub"), "start", 0)
		if callErr != nil {
			t.Fatal(callErr)
		}
		if result.Passed || len(result.Accounted) != 0 {
			t.Fatal("unconfirmed lifecycle was accounted")
		}
	}
}

type refusingAutonomous struct {
	backend.ControlledAutonomousParticipantRuntime

	binds int
}

//nolint:ireturn // The backend protocol returns an owner-admitted action request.
func (p *refusingAutonomous) BindAutonomousAction(context.Context, backend.AutonomousActionBinding, binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionRequest, error) {
	p.binds++
	return nil, errors.New("PRIVATE-EXECUTION-DETAIL")
}
func (p executionPlane) Snapshot(context.Context, control.Identity) (provider.SnapshotState, error) {
	return provider.SnapshotState{}, nil
}
func TestParticipantExecutionForeignBindingFailureIsUnaccounted(t *testing.T) {
	target, _ := executionReference(t)
	if _, err := executionTemporalContext(); err != nil {
		t.Fatalf("temporal context: %v", err)
	}
	runtime := &refusingAutonomous{}
	target.Components.Participant = runtime
	result, err := participantExecutionActions(t.Context(), target, executionPlane{status: stateSucceeded}, operator("target:stub"))
	if err != nil {
		t.Fatal(err)
	}
	if result.Passed || len(result.Accounted) > 0 || runtime.binds != 1 {
		t.Fatalf("failed binding was accounted: %+v calls:%d", result, runtime.binds)
	}
	for _, d := range result.Diagnostics {
		if strings.Contains(d.Message, "PRIVATE-EXECUTION-DETAIL") {
			t.Fatal("foreign binding error leaked")
		}
	}
}

func TestExecutionFixtureSeedsOnlyAnEmptyDisposableStore(t *testing.T) {
	target, _ := executionReference(t)
	snapshot, err := participantExecutionSnapshot(target)
	if err != nil {
		t.Fatal(err)
	}
	ledger := store.NewMemory()
	options := control.Options{Store: ledger}
	if err = ledger.AdmitRuntime(t.Context(), "target:"+targetName(target), "run:default"); err != nil {
		t.Fatal(err)
	}
	if err = seedProbeSnapshot(t.Context(), options, snapshot); err != nil {
		t.Fatal(err)
	}
	saved, err := ledger.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(mapValue(snapshotDocument(saved.Snapshot), "participant_execution_services")) != 1 {
		t.Fatal("service fixture was not admitted")
	}
	if err = seedProbeSnapshot(t.Context(), options, binding.RuntimeSnapshotV1{}); err == nil {
		t.Fatal("a used probe store was overwritten")
	}
}

func TestParticipantExecutionIsolatedControlsHaveOnlyTheirClaimedPreconditions(t *testing.T) {
	target, _ := executionReference(t)
	snapshot, err := participantExecutionSnapshot(target)
	if err != nil {
		t.Fatal(err)
	}
	for action, lifecycle := range map[string]string{executionPause: stateRunning, executionResume: "paused", executionDrain: stateRunning, executionReset: stateQuiescent, executionTeardown: stateQuiescent} {
		isolated, fixtureErr := executionControlFixture(snapshot, action)
		if fixtureErr != nil {
			t.Fatal(fixtureErr)
		}
		state := mapValue(mapValue(snapshotDocument(isolated), "participant_execution_services"), executionProbeScope)
		if state["observed_lifecycle"] != lifecycle || state["desired_lifecycle"] != lifecycle || state[stateQuiescent] != true || state["accepting_new_work"] != (lifecycle == stateRunning) {
			t.Fatalf("%s fixture: %+v", action, state)
		}
	}
	original := mapValue(mapValue(snapshotDocument(snapshot), "participant_execution_services"), executionProbeScope)
	if original["observed_lifecycle"] != "stopped" {
		t.Fatal("isolated fixture mutated its source snapshot")
	}
	if _, err = executionControlFixture(snapshot, "unclaimed"); err == nil {
		t.Fatal("unknown control acquired a fixture")
	}
}
