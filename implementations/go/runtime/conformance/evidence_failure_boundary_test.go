package conformance

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

type boundaryRecordFailure struct{ provider.AtomicStore }

func (s boundaryRecordFailure) LoadRecords(context.Context) (map[string]provider.OperationRecord, error) {
	return nil, errors.New("synthetic record failure")
}

func TestEvidenceBoundaryRequiresEveryDurableRead(t *testing.T) {
	request := referenceParticipantAction(t)
	for _, variant := range []string{"snapshot", "audit", "records", "after"} {
		plane := &boundaryReadPlane{}
		owner := &probeOwner{plane: plane, store: store.NewMemory(), counts: newCounts()}
		switch variant {
		case "snapshot":
			plane.failSnapshotAt = 1
		case "audit":
			plane.auditErr = errors.New("synthetic audit failure")
		case "records":
			owner.store = boundaryRecordFailure{owner.store}
		case "after":
			plane.failSnapshotAt = 2
		}
		measured := newModularMeasurement()
		probe := ModularCase{Identity: operator("target:stub")}
		if err := driveModular(t.Context(), owner, probe, ModularStep{Action: &ActionInput{Request: request}}, measured); err == nil {
			t.Fatal("incomplete durable evidence supplied a modular step")
		}
		if len(measured.records) != 0 || measured.exactReplays != 0 {
			t.Fatal("missing durable reads supplied replay evidence")
		}
	}
}

func TestEvidenceBoundaryRefusalExpectationRequiresARefusal(t *testing.T) {
	owner := &probeOwner{plane: &boundaryReadPlane{}, store: store.NewMemory(), counts: newCounts()}
	probe := ModularCase{Identity: operator("target:stub")}
	step := ModularStep{Action: &ActionInput{Request: referenceParticipantAction(t)}, ExpectRefusal: true}
	if err := driveModular(t.Context(), owner, probe, step, newModularMeasurement()); err == nil {
		t.Fatal("successful submission satisfied an expected refusal")
	}
	plane := &boundaryReadPlane{failOperationAt: 1}
	if err := newModularMeasurement().recordParent(t.Context(), &probeOwner{plane: plane}, probe.Identity, &binding.OperationReceiptV1{}, true); err == nil {
		t.Fatal("missing parent status supplied an effect owner")
	}
}

func TestEvidenceBoundaryInvalidReplayCannotBecomeStableEvidence(t *testing.T) {
	measured := newModularMeasurement()
	measured.recordReplay("", "receipt", "before", "after")
	if len(measured.replay) != 0 {
		t.Fatal("an absent replay key acquired an identity")
	}
	if _, err := modularReplayKey(nil, ModularStep{Dispatch: "participant"}); err == nil {
		t.Fatal("an absent actor supplied replay authority")
	}
	if _, err := modularReplayKey(operator("target:stub"), ModularStep{Action: &ActionInput{Key: "key"}}); err == nil {
		t.Fatal("an absent admitted action supplied replay identity")
	}
	if err := measured.recordStepOutput(ModularStep{Dispatch: "participant"}, "untyped", "key", "before", "after", nil); err == nil {
		t.Fatal("untyped effect output acquired a replay")
	}
	if _, _, _, err := modularStep(t.Context(), nil, nil, ModularStep{Reopen: true}); err == nil {
		t.Fatal("a storage transition was dispatched as a backend operation")
	}
}
