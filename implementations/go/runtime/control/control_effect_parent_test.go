package control

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeControlParentApplicationRequiresItsReleasedOutcome(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), participant, "teacher"}
	pending := runningCancellationInvocation(t, pendingCancellationInvocation(t, owner, store.snapshot, actor))
	data := provider.OperationData(pending)
	data.ResultHistoryHeads = map[string]*string{crossingHistory + ":" + participant: new("crossing-approved")}
	if admitted, applied := owner.controlParentState(t.Context(), participant, sealParentEffectRecord(t, data)); !admitted || applied {
		t.Fatal("admitted parent invocation counted as applied before release")
	}
	cases := []struct {
		name      string
		committed bool
		reserved  bool
	}{
		{"released outcome", true, false},
		{"different release commitment", false, false},
		{"outcome still reserved", true, true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			settled := provider.OperationData(pending)
			settled.ResultHistoryHeads = data.ResultHistoryHeads
			parent := sealSuccessfulParentEffect(t, settled, test.committed, test.reserved)
			admitted, applied := owner.controlParentState(t.Context(), participant, parent)
			if !admitted || applied != (test.committed && !test.reserved) {
				t.Fatalf("parent evidence status = %t, %t", admitted, applied)
			}
		})
	}
}

//nolint:ireturn // Only the provider can seal the parent operation record.
func sealSuccessfulParentEffect(t *testing.T, data provider.OperationRecordData, committed, reserved bool) provider.OperationRecord {
	t.Helper()
	evidence := []any{map[string]any{"contract_id": "runtime-snapshot-v1", "artifact_id": "evidence:applied", "digest": controlWitnessDigest}}
	effects := map[string]any{"effect": stateComplete, keyEvidenceRefs: evidence,
		"cessation_established": true, "residual_scope": []any{}, "residual_state": nil, "external_fence": nil}
	response, err := makeProviderResponse(data.Invocation.Request, 2, map[string]any{
		keyKind: responseOutcome, "proposed_state": stateSucceeded, "effects": effects, "satisfaction": "satisfied",
		"release_gates_satisfied": true, "cancellation_established": false, "result": evidence[0]})
	if err != nil {
		t.Fatal(err)
	}
	digest, err := commitmentOf(effects)
	if err != nil {
		t.Fatal(err)
	}
	if !committed {
		digest = controlWitnessDigest
	}
	data.Invocation.Reserved, data.Invocation.ReleaseCommitment = reserved, &digest
	data.Invocation.Responses = append(data.Invocation.Responses, response)
	if err := setField(&data.Status.State, stateSucceeded); err != nil {
		t.Fatal(err)
	}
	return sealParentEffectRecord(t, data)
}

//nolint:ireturn // Only the provider can seal the parent operation record.
func sealParentEffectRecord(t *testing.T, data provider.OperationRecordData) provider.OperationRecord {
	t.Helper()
	record, err := provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	return record
}
