package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

type boundaryReadPlane struct {
	control.ControlPlane

	snapshot                        provider.SnapshotState
	snapshotCalls, operationCalls   int
	failSnapshotAt, failOperationAt int
	auditErr, submitErr             error
	receipt                         binding.OperationReceiptV1
	status                          binding.OperationStatusV1
}

func (p *boundaryReadPlane) Snapshot(context.Context, control.Identity) (provider.SnapshotState, error) {
	p.snapshotCalls++
	if p.snapshotCalls == p.failSnapshotAt {
		return provider.SnapshotState{}, errors.New("synthetic snapshot failure")
	}
	return p.snapshot, nil
}
func (p *boundaryReadPlane) Audit(context.Context, control.Identity) ([]provider.AuditEvent, error) {
	return nil, p.auditErr
}
func (p *boundaryReadPlane) Submit(context.Context, control.Identity, control.Request) (binding.OperationReceiptV1, error) {
	return p.receipt, p.submitErr
}
func (p *boundaryReadPlane) Operation(context.Context, control.Identity, string) (binding.OperationStatusV1, error) {
	p.operationCalls++
	if p.operationCalls == p.failOperationAt {
		return binding.OperationStatusV1{}, errors.New("synthetic status failure")
	}
	return p.status, nil
}

func TestOpacityBoundaryFailedReadbackCannotSupplyAnObservation(t *testing.T) {
	for _, variant := range []string{"before", "after", "audit", "operation", "history-shrink"} {
		t.Run(variant, func(t *testing.T) {
			checkBoundaryReadFailure(t, variant)
		})
	}
}

func TestOpacityBoundaryIngressRequiresBothOperationStatusReads(t *testing.T) {
	request := referenceParticipantAction(t)
	for _, variant := range []string{"submit", "first-status", "second-status"} {
		plane := &boundaryReadPlane{}
		if variant == "submit" {
			plane.submitErr = errors.New("synthetic submit failure")
		}
		if variant == "first-status" {
			plane.failOperationAt = 1
		}
		if variant == "second-status" {
			plane.failOperationAt = 2
		}
		owner := &probeOwner{plane: plane}
		probe := OpacityCase{Action: ActionInput{Request: request}, Identity: operator("target:stub")}
		if observation, err := readOpacityIngress(t.Context(), owner, probe); err == nil || observation != nil {
			t.Fatal("missing ingress status became established evidence")
		}
		if observation, err := readOpacityEgress(t.Context(), owner, probe); err == nil || observation != nil {
			t.Fatal("unsupported status owner supplied an egress projection")
		}
	}
}

func TestTargetBoundaryLifecycleDoesNotTreatSubmittedFailuresAsSuccess(t *testing.T) {
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	plane := &boundaryReadPlane{}
	cases, err := runner.targetLifecycle(t.Context(), plane, operator("target:stub"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 5 || slices.ContainsFunc(cases, func(item portable.Case) bool { return item.Passed }) {
		t.Fatal("empty lifecycle evidence supplied a successful case")
	}
	plane.failSnapshotAt = plane.snapshotCalls + 1
	if _, err = runner.targetLifecycle(t.Context(), plane, operator("target:stub")); err == nil {
		t.Fatal("failed snapshot read supplied lifecycle evidence")
	}
}

func checkBoundaryReadFailure(t *testing.T, variant string) {
	t.Helper()
	plane := &boundaryReadPlane{}
	owner := &probeOwner{plane: plane, store: store.NewMemory(), counts: newCounts()}
	measured := pointMeasurement{}
	probe := OpacityCase{Participant: referenceParticipant, Identity: operator("target:stub")}
	switch variant {
	case "before":
		plane.failSnapshotAt = 1
	case "after":
		plane.failSnapshotAt = 2
	case "audit":
		plane.auditErr = errors.New("synthetic audit failure")
	case "history-shrink":
		if err := json.Unmarshal([]byte(`{"entries":{},"participant_crossing_history":{"`+referenceParticipant+`":[{}]}}`), &plane.snapshot.Snapshot); err != nil {
			t.Fatal(err)
		}
	}
	read := measureOpacityOperation(t.Context(), owner, probe, &measured, func() (*operationFacts, error) {
		if variant == "operation" {
			return nil, errors.New("synthetic operation failure")
		}
		if variant == "history-shrink" {
			plane.snapshot = provider.SnapshotState{}
		}
		return &operationFacts{}, nil
	})
	if read != nil || len(measured.failures) != 1 {
		t.Fatal("failed or shortened readback supplied an observation")
	}
}
