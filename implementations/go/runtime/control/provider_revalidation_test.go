package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type changingProviderCapabilities struct {
	*providerExecutionTestBackend
}

type refusingProviderAdmission struct {
	*providerExecutionTestBackend

	cause error
}

func (component refusingProviderAdmission) CheckOperation(ctx context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	response, err := component.providerExecutionTestBackend.CheckOperation(ctx, request)
	if err != nil {
		return response, err
	}
	if component.cause != nil {
		return binding.BackendOperationResponseV1{}, component.cause
	}
	err = setField(&response.RequestDigest, digest.SHA256([]byte("different request")))
	return response, err
}

func TestRuntimeProviderRefusalBeforeClaimAllowsAFreshAdmission(t *testing.T) {
	for _, row := range []struct {
		name string
		err  error
	}{
		{name: "foreign request digest"},
		{name: "provider unavailable", err: errors.New("fixture transport unavailable")},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner, store := emptyOwner(t)
			owner.evidence, owner.generation = providerExecutionEvidence{}, 1
			component := installProviderResultBackend(t, owner, store, true)
			owner.target.components.Operations = refusingProviderAdmission{component, row.err}
			effect := effectRequest{kind: provisioningDomain, key: "before-claim",
				commitment: requestCommitment{valueFree: digest.SHA256([]byte("admission fixture"))},
				plan:       map[string]any{"purpose": "execution", "operations": []any{}}}
			actor := startupIdentity("operator")
			refused, err := owner.submitProviderEffect(t.Context(), actor, effect)
			accepted, _ := refused.Accepted.Value()
			if err != nil || accepted || component.checks != 1 || component.starts != 0 || len(store.records) != 0 || store.snapshot.Revision != 12 {
				t.Fatalf("refusal was recorded as a new claim: %v", err)
			}
			owner.target.components.Operations = component
			admitted, err := owner.submitProviderEffect(t.Context(), actor, effect)
			accepted, _ = admitted.Accepted.Value()
			if err != nil || !accepted || component.checks != 3 || component.starts != 1 || len(store.records) != 1 || store.snapshot.Revision != 13 {
				t.Fatalf("fresh admission did not commit once: %v", err)
			}
		})
	}
}

func (component changingProviderCapabilities) CheckOperation(ctx context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	response, err := component.providerExecutionTestBackend.CheckOperation(ctx, request)
	if err != nil {
		return response, err
	}
	if component.checks == 1 {
		err = setField(&component.caps.Revision, digest.SHA256([]byte("next capability revision")))
	}
	return response, err
}

func TestRuntimeRechecksProviderCapabilityRevisionBeforeDispatch(t *testing.T) {
	owner, store := emptyOwner(t)
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	installed := installProviderResultBackend(t, owner, store, true)
	owner.target.components.Operations = changingProviderCapabilities{installed}
	effect := effectRequest{kind: provisioningDomain, key: "capability-change",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("admitted plan"))},
		plan:       map[string]any{"purpose": "execution", "operations": []any{}}}
	actor := startupIdentity("operator")
	receipt, err := owner.submitProviderEffect(t.Context(), actor, effect)
	if err != nil || installed.checks != 2 || installed.starts != 0 {
		t.Fatalf("changed provider capability dispatched or skipped revalidation: %v", err)
	}
	id, _ := receipt.OperationId.Value()
	record := store.records[id]
	if record == nil {
		t.Fatal("withdrawal lost the operation receipt")
	}
	state, _ := record.Status().State.Value()
	invocation := provider.OperationData(record).Invocation
	if state != stateCancelled || invocation == nil || invocation.Consumed || invocation.Reserved || store.snapshot.Revision != 12 {
		t.Fatalf("withdrawn provider left an effect reservation, state %q at revision %d", state, store.snapshot.Revision)
	}
	replayed, err := owner.submitProviderEffect(t.Context(), actor, effect)
	if err != nil || !sameWire(replayed, receipt) || installed.checks != 2 {
		t.Fatalf("withdrawn operation retried admission: %v", err)
	}
}
