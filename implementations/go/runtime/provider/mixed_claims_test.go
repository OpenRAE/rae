package provider_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const mixedHistory = "mixed_composition_history:run-1355"

type mixedClaimHeads struct {
	decision, result []string
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func mixedClaimRecord(t *testing.T, id, kind, state, run string, heads mixedClaimHeads) provider.OperationRecord {
	t.Helper()
	input := recordInput(t)
	input.IdempotencyKey = id
	scope := map[string]any{
		"actor_id": "operator", "authorization_scope": []string{"role:operator"}, "operation_kind": kind,
		"parent_operation_id": nil, "request_commitment": commitment, "run_scope": run, "target_scope": "target:stub",
	}
	var receiptDocument, statusDocument map[string]any
	decode(t, receipt, &receiptDocument)
	decode(t, status, &statusDocument)
	for _, document := range []map[string]any{receiptDocument, statusDocument} {
		document["context"], document["operation_id"], document["domain"] = scope, id, "participant"
	}
	statusDocument["state"] = state
	if state == "indeterminate" {
		statusDocument["diagnostics"] = []any{map[string]string{"code": "runtime.control-plane.operation-indeterminate", "severity": "error",
			"address": "/state", "domain": "runtime", "message": "Operation outcome could not be established; explicit resolution is required."}}
	}
	for _, field := range []struct {
		document map[string]any
		target   any
	}{{receiptDocument, &input.Receipt}, {statusDocument, &input.Status}} {
		raw, err := json.Marshal(field.document)
		if err != nil {
			t.Fatal(err)
		}
		decode(t, string(raw), field.target)
	}
	input.DecisionHistoryHeads, input.ResultHistoryHeads = map[string]*string{}, map[string]*string{}
	for _, key := range heads.decision {
		input.DecisionHistoryHeads[key] = nil
	}
	for _, key := range heads.result {
		input.ResultHistoryHeads[key] = nil
	}
	return makeRecord(t, input)
}

// TestMixedClaimConflictsSerializeMixedEffectsOfOneRun ports the reference
// rule mixed_claim_conflicts. A mixed claim conflicts with an active or
// indeterminate mixed claim of the same target and run that binds one of its
// mixed composition histories. The store refuses it as current state.
func TestMixedClaimConflictsSerializeMixedEffectsOfOneRun(t *testing.T) {
	both := mixedClaimHeads{[]string{mixedHistory}, []string{mixedHistory}}
	action := mixedClaimRecord(t, "action", "participant-action", "running", "run:default", both)
	for _, row := range []struct {
		name      string
		candidate provider.OperationRecord
		existing  []provider.OperationRecord
		want      error
	}{
		{"running phase", action, []provider.OperationRecord{mixedClaimRecord(t, "phase", "composition-phase", "running", "run:default", both)},
			provider.ErrAdmissionStopped},
		{"accepted crossing", action, []provider.OperationRecord{mixedClaimRecord(t, "crossing", "participant-crossing", "accepted", "run:default", both)},
			provider.ErrAdmissionStopped},
		{"crossing candidate", mixedClaimRecord(t, "crossing", "participant-crossing", "running", "run:default", both),
			[]provider.OperationRecord{mixedClaimRecord(t, "phase", "composition-phase", "running", "run:default", both)}, provider.ErrAdmissionStopped},
		{"decision head meets result head", mixedClaimRecord(t, "action", "participant-action", "running", "run:default", mixedClaimHeads{decision: []string{mixedHistory}}),
			[]provider.OperationRecord{mixedClaimRecord(t, "phase", "composition-phase", "running", "run:default", mixedClaimHeads{result: []string{mixedHistory}})},
			provider.ErrAdmissionStopped},
		{"result head meets decision head", mixedClaimRecord(t, "action", "participant-action", "running", "run:default", mixedClaimHeads{result: []string{mixedHistory}}),
			[]provider.OperationRecord{mixedClaimRecord(t, "phase", "composition-phase", "running", "run:default", mixedClaimHeads{decision: []string{mixedHistory}})},
			provider.ErrAdmissionStopped},
		{"unresolved indeterminate phase", action, []provider.OperationRecord{mixedClaimRecord(t, "phase", "composition-phase", "indeterminate", "run:default", both)},
			provider.ErrAdmissionStopped},
		{"succeeded phase", action, []provider.OperationRecord{mixedClaimRecord(t, "phase", "composition-phase", "succeeded", "run:default", both)}, nil},
		{"another run", action, []provider.OperationRecord{mixedClaimRecord(t, "phase", "composition-phase", "running", "run:other", both)}, nil},
		{"another history", action, []provider.OperationRecord{mixedClaimRecord(t, "phase", "composition-phase", "running", "run:default",
			mixedClaimHeads{[]string{"mixed_composition_history:other"}, nil})}, nil},
		{"nonmixed prior kind", action, []provider.OperationRecord{mixedClaimRecord(t, "provisioning", "provisioning", "running", "run:default", both)}, nil},
		{"nonmixed candidate kind", mixedClaimRecord(t, "provisioning", "provisioning", "running", "run:default", both),
			[]provider.OperationRecord{mixedClaimRecord(t, "phase", "composition-phase", "running", "run:default", both)}, nil},
		{"candidate without mixed history", mixedClaimRecord(t, "action", "participant-action", "running", "run:default",
			mixedClaimHeads{[]string{"participant_behavior_history:red"}, nil}),
			[]provider.OperationRecord{mixedClaimRecord(t, "phase", "composition-phase", "running", "run:default",
				mixedClaimHeads{[]string{mixedHistory, "participant_behavior_history:red"}, nil})}, nil},
	} {
		t.Run(row.name, func(t *testing.T) {
			if err := provider.ValidateNewClaim(row.candidate, provider.ClaimState{Records: row.existing}, provider.ClaimOptions{}); !errors.Is(err, row.want) {
				t.Fatalf("admission returned %v, want %v", err, row.want)
			}
		})
	}
}

// TestMixedClaimNeedsReconciliationNotSnapshotAcceptance checks the
// valid_reconciliation_child exemption of mixed_claim_conflicts. An operator
// acceptance of the current snapshot resolves an indeterminate parent whose
// mixed history is only a result head. It is not a reconciliation of an
// invocation, so the mixed claim stays excluded.
func TestMixedClaimNeedsReconciliationNotSnapshotAcceptance(t *testing.T) {
	parent := mixedClaimRecord(t, "phase", "composition-phase", "indeterminate", "run:default", mixedClaimHeads{result: []string{mixedHistory}})
	resolution := resolutionClaimFixture(t, "phase")
	records := []provider.OperationRecord{parent, resolution}
	nonmixed := mixedClaimRecord(t, "provisioning", "provisioning", "running", "run:default", mixedClaimHeads{})
	if err := provider.ValidateNewClaim(nonmixed, provider.ClaimState{Records: records}, provider.ClaimOptions{}); err != nil {
		t.Fatalf("the accepted snapshot did not resolve the parent for a nonmixed claim: %v", err)
	}
	action := mixedClaimRecord(t, "action", "participant-action", "running", "run:default", mixedClaimHeads{decision: []string{mixedHistory}})
	if err := provider.ValidateNewClaim(action, provider.ClaimState{Records: records}, provider.ClaimOptions{}); !errors.Is(err, provider.ErrAdmissionStopped) {
		t.Fatalf("snapshot acceptance released the mixed claim: %v", err)
	}
}
