package control

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

const (
	executionScope       = "participant.autonomous-execution.participant-behavior"
	executionParticipant = "participant.behavior.participant-agent"
)

// initializedExecutionSnapshot gives the reference snapshot after
// scheduling initialization, with one idle execution service.
func initializedExecutionSnapshot(t *testing.T) binding.RuntimeSnapshotV1 {
	t.Helper()
	var reference struct {
		After binding.RuntimeSnapshotV1 `json:"after"`
	}
	if err := json.Unmarshal(readTestdata(t, "scheduling-initialization.json"), &reference); err != nil {
		t.Fatal(err)
	}
	return reference.After
}

func executionInput(scope string, generation int64) runtimecontract.ParticipantActionInput {
	return runtimecontract.ParticipantActionInput{ParticipantAddress: executionParticipant, ExecutionScopeRef: &scope, ExecutionGeneration: &generation}
}

// editExecutionDocument changes the transport form of a snapshot.
func editExecutionDocument(t *testing.T, snapshot binding.RuntimeSnapshotV1, edit func(services, states map[string]any)) binding.RuntimeSnapshotV1 {
	t.Helper()
	document, err := transportObject(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	edit(asObject(document["participant_execution_services"]), asObject(document["participant_autonomous_execution_states"]))
	var out binding.RuntimeSnapshotV1
	if err = encodeTo(document, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSchedulingExecutionReservationNeedsOneIdleAcceptingService(t *testing.T) {
	initial := initializedExecutionSnapshot(t)
	stateKey := executionScope + ".state." + executionParticipant
	service := func(edit func(map[string]any)) func(services, states map[string]any) {
		return func(services, _ map[string]any) { edit(asObject(services[executionScope])) }
	}
	for name, test := range map[string]struct {
		input runtimecontract.ParticipantActionInput
		edit  func(services, states map[string]any)
	}{
		"no scope":           {input: runtimecontract.ParticipantActionInput{ParticipantAddress: executionParticipant}},
		"unknown scope":      {input: executionInput("participant.autonomous-execution.absent", 0)},
		"stale generation":   {input: executionInput(executionScope, 1)},
		"no service":         {input: executionInput(executionScope, 0), edit: func(services, _ map[string]any) { delete(services, executionScope) }},
		"busy participant":   {input: executionInput(executionScope, 0), edit: func(_, states map[string]any) { asObject(states[stateKey])["in_flight"] = 1 }},
		"no participant row": {input: executionInput(executionScope, 0), edit: func(_, states map[string]any) { delete(states, stateKey) }},
		"draining":           {input: executionInput(executionScope, 0), edit: service(func(row map[string]any) { row["draining"] = true })},
		"not accepting":      {input: executionInput(executionScope, 0), edit: service(func(row map[string]any) { row["accepting_new_work"] = false })},
		"unobserved":         {input: executionInput(executionScope, 0), edit: service(func(row map[string]any) { row["observed_generation"] = 1 })},
		"full":               {input: executionInput(executionScope, 0), edit: service(func(row map[string]any) { row["reserved"] = 1 })},
		"no capacity field":  {input: executionInput(executionScope, 0), edit: service(func(row map[string]any) { delete(row, "capacity") })},
	} {
		snapshot := initial
		if test.edit != nil {
			snapshot = editExecutionDocument(t, initial, test.edit)
		}
		got, err := reserveSchedulingExecution(snapshot, test.input)
		if err == nil || !sameWire(got, snapshot) {
			t.Fatalf("%s: the reservation was accepted or changed the snapshot: %v", name, err)
		}
	}
	reserved, err := reserveSchedulingExecution(initial, executionInput(executionScope, 0))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = reserveSchedulingExecution(reserved, executionInput(executionScope, 0)); err == nil {
		t.Fatal("a second reservation was accepted for a busy participant")
	}
	released := reserved
	if err = releaseSchedulingExecution(&released, executionInput(executionScope, 0)); err != nil {
		t.Fatal(err)
	}
	if !sameWire(released.ParticipantExecutionServices, initial.ParticipantExecutionServices) {
		t.Fatal("the release did not restore the idle quiescent service")
	}
}

func TestSchedulingExecutionReleaseNeedsTheReservedGeneration(t *testing.T) {
	initial := initializedExecutionSnapshot(t)
	reserved, err := reserveSchedulingExecution(initial, executionInput(executionScope, 0))
	if err != nil {
		t.Fatal(err)
	}
	stateKey := executionScope + ".state." + executionParticipant
	for name, test := range map[string]struct {
		input runtimecontract.ParticipantActionInput
		edit  func(services, states map[string]any)
	}{
		"no scope":           {input: runtimecontract.ParticipantActionInput{ParticipantAddress: executionParticipant}},
		"unknown scope":      {input: executionInput("participant.autonomous-execution.absent", 0)},
		"stale generation":   {input: executionInput(executionScope, 1)},
		"idle participant":   {input: executionInput(executionScope, 0), edit: func(_, states map[string]any) { asObject(states[stateKey])["in_flight"] = 0 }},
		"no service":         {input: executionInput(executionScope, 0), edit: func(services, _ map[string]any) { delete(services, executionScope) }},
		"idle service":       {input: executionInput(executionScope, 0), edit: func(services, _ map[string]any) { asObject(services[executionScope])["in_flight"] = 0 }},
		"unobserved service": {input: executionInput(executionScope, 0), edit: func(services, _ map[string]any) { asObject(services[executionScope])["observed_generation"] = 1 }},
	} {
		snapshot := reserved
		if test.edit != nil {
			snapshot = editExecutionDocument(t, reserved, test.edit)
		}
		if err = releaseSchedulingExecution(&snapshot, test.input); err == nil {
			t.Fatalf("%s: the release was accepted", name)
		}
	}
}
