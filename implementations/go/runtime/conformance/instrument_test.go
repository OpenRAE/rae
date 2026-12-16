package conformance

import (
	"context"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

type baseOnlyParticipant struct{ backend.ParticipantRuntime }
type controlledParticipant struct {
	backend.ControlledAutonomousParticipantRuntime
}

func (controlledParticipant) ControlExecution(context.Context, binding.ParticipantExecutionControlV1, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{Success: true}, nil
}
func TestInstrumentationPreservesOptionalRoles(t *testing.T) {
	participant, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	c := newCounts()
	wrapped := instrumentParticipant(baseOnlyParticipant{participant}, c)
	if _, ok := wrapped.(backend.AutonomousParticipantRuntime); ok {
		t.Fatal("instrumentation added an autonomous role")
	}
	full := instrumentParticipant(controlledParticipant{}, c)
	controlled, ok := full.(backend.ControlledAutonomousParticipantRuntime)
	if !ok {
		t.Fatal("instrumentation concealed an installed autonomous control role")
	}
	if _, err := controlled.ControlExecution(t.Context(), binding.ParticipantExecutionControlV1{}, binding.RuntimeSnapshotV1{}); err != nil {
		t.Fatal(err)
	}
	if got := c.snapshot()["participant_runtime.control_execution"]; got != 1 {
		t.Errorf("calls = %d, want 1", got)
	}
}

func TestPolicyInstrumentationCountsEveryParticipantRead(t *testing.T) {
	participant, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	counts := newCounts()
	counts.includeReads = true
	wrapped := instrumentParticipant(participant, counts)
	if _, err = wrapped.Status(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err = wrapped.Results(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err = wrapped.History(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"status", "results", "history"} {
		if counts.snapshot()["participant_runtime."+method] != 1 {
			t.Fatalf("a participant %s call was invisible to the policy probe", method)
		}
	}
	effects := newCounts()
	modular := instrumentParticipant(participant, effects)
	if _, err = modular.Status(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(effects.snapshot()) != 0 {
		t.Fatal("a read became modular effect evidence")
	}
}
