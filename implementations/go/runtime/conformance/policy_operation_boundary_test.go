package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type boundaryPolicyPlane struct {
	*boundaryReadPlane

	submitCalls, failSubmitAt int
}

func (p *boundaryPolicyPlane) Submit(context.Context, control.Identity, control.Request) (binding.OperationReceiptV1, error) {
	p.submitCalls++
	if p.submitCalls == p.failSubmitAt {
		return binding.OperationReceiptV1{}, p.submitErr
	}
	return p.receipt, nil
}

func (p *boundaryPolicyPlane) RecordParticipantControl(context.Context, control.Identity, string, admission.Fragment, *control.CrossingEvidence, string) (binding.OperationReceiptV1, error) {
	return p.receipt, p.submitErr
}

func TestPolicyBoundaryOperationReadbackPreservesFailure(t *testing.T) {
	for _, operation := range []string{"action-ingress", "supervisory-control"} {
		for _, variant := range []string{"submission", "readback", "failed", "succeeded"} {
			t.Run(operation+"/"+variant, func(t *testing.T) { checkBoundaryPolicyOperation(t, operation, variant) })
		}
	}
}

func checkBoundaryPolicyOperation(t *testing.T, operation, variant string) {
	t.Helper()
	plane := &boundaryPolicyPlane{boundaryReadPlane: &boundaryReadPlane{}}
	if err := json.Unmarshal([]byte(`{"operation_id":"policy-boundary","accepted":true}`), &plane.receipt); err != nil {
		t.Fatal(err)
	}
	state := stateFailed
	if variant == "succeeded" {
		state = stateSucceeded
	}
	if err := plane.status.State.UnmarshalJSON([]byte(`"` + state + `"`)); err != nil {
		t.Fatal(err)
	}
	if variant == "submission" {
		plane.failSubmitAt = 1
		plane.submitErr = errors.New("synthetic policy submission failure")
	}
	if variant == "readback" {
		plane.failOperationAt = 1
	}
	probe := PolicyCase{Operation: operation, Identity: operator("target:stub"), Action: ActionInput{Request: referenceParticipantAction(t)}}
	var id string
	released, refused, err := drivePolicy(t.Context(), &probeOwner{plane: plane}, probe, &id)
	if variant == "submission" || variant == "readback" {
		if err == nil {
			t.Fatal("an absent operation result became policy evidence")
		}
		return
	}
	if err != nil || id != "policy-boundary" || released != (variant == "succeeded") || refused == released {
		t.Fatal("policy evidence did not reflect the retained operation state")
	}
}

func TestPolicyBoundarySetupFailureStopsTheProbe(t *testing.T) {
	for _, failAt := range []int{1, 2, 3} {
		plane := &boundaryPolicyPlane{boundaryReadPlane: &boundaryReadPlane{}, failSubmitAt: failAt}
		plane.submitErr = errors.New("synthetic setup failure")
		if err := plane.status.State.UnmarshalJSON([]byte(`"succeeded"`)); err != nil {
			t.Fatal(err)
		}
		input := ActionInput{Request: referenceParticipantAction(t)}
		probe := PolicyCase{Identity: operator("target:stub"), Participant: referenceParticipant, Episode: "episode:boundary", Setup: []ActionInput{input, input}}
		err := preparePolicy(t.Context(), &probeOwner{plane: plane}, probe)
		if !errors.Is(err, plane.submitErr) || plane.submitCalls != failAt {
			t.Fatal("setup continued after the first failed native operation")
		}
	}
}

func TestPolicyBoundaryProjectionRequiresEgressAndKnownOperation(t *testing.T) {
	for _, operation := range []string{policyStatusProjection, policyInjectDelivery, "unknown"} {
		probe := PolicyCase{Operation: operation}
		for _, direction := range []string{"ingress", "egress"} {
			matched := policyRequestMatches(probe, map[string]any{"requested_operation": "projection", "direction": direction})
			if matched != (operation != "unknown" && direction == "egress") {
				t.Fatal("an unrelated crossing request was attributed to the projection")
			}
		}
		var id string
		if _, _, err := drivePolicy(t.Context(), &probeOwner{plane: &boundaryReadPlane{}}, probe, &id); err == nil {
			t.Fatal("an unavailable policy operation supplied execution evidence")
		}
	}
}
