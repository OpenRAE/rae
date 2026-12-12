package providertest

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// The record kinds of the claims that bind one mixed composition history.
const (
	phaseKind  = "composition-phase"
	actionKind = "participant-action"
)

// testMixedClaimExclusion ports the reference test
// test_phase_and_action_claims_exclude_each_other_at_the_store. Phase and
// action claims of one run that bind its mixed composition history exclude
// each other until the active claim is terminal.
func testMixedClaimExclusion(t *testing.T, store provider.AtomicStore) {
	t.Helper()
	ctx := t.Context()
	phase := mixedRecord(t, "phase-1355", phaseKind, "running")
	action := mixedRecord(t, "action-1355", actionKind, "running")
	claim := func(record provider.OperationRecord, want error) {
		t.Helper()
		if _, err := store.ClaimRecord(ctx, record, provider.ClaimOptions{}); !errors.Is(err, want) {
			t.Fatalf("claim %s = %v, want %v", record.ClaimIdentity().IdempotencyKey, err, want)
		}
	}
	finish := func(id, kind string) {
		t.Helper()
		if err := store.SaveRecord(ctx, mixedRecord(t, id, kind, "succeeded")); err != nil {
			t.Fatal(err)
		}
	}
	claim(phase, nil)
	claim(action, provider.ErrAdmissionStopped)
	finish("phase-1355", phaseKind)
	claim(action, nil)
	claim(mixedRecord(t, "action-1355-b", actionKind, "running"), provider.ErrAdmissionStopped)
	claim(mixedRecord(t, "phase-1355-b", phaseKind, "running"), provider.ErrAdmissionStopped)
	finish("action-1355", actionKind)
	claim(mixedRecord(t, "action-1355-c", actionKind, "running"), nil)
	rows, err := store.LoadRecords(ctx)
	if err != nil || len(rows) != 3 {
		t.Fatalf("record count = %d, %v, want 3, nil", len(rows), err)
	}
}

//nolint:ireturn // The suite uses sealed provider records.
func mixedRecord(t *testing.T, id, kind, state string) provider.OperationRecord {
	t.Helper()
	context := map[string]any{"actor_id": actor, "authorization_scope": []string{"participant-control"}, "operation_kind": kind,
		"parent_operation_id": nil, "request_commitment": bindingDigest, "run_scope": run, "target_scope": target}
	shared := map[string]any{"context": context, "diagnostics": []any{}, "domain": "participant", "operation_id": id,
		"schema_version": "runtime-operation/v1", "submitted_at": timestamp}
	receipt, status := map[string]any{"accepted": true}, map[string]any{"changed_addresses": []any{}, "state": state, "updated_at": timestamp}
	for key, value := range shared {
		receipt[key], status[key] = value, value
	}
	history := "mixed_composition_history:run-1355"
	input := provider.OperationRecordData{IdempotencyKey: id, RequestFingerprint: bindingDigest,
		DecisionHistoryHeads: map[string]*string{history: nil}, ResultHistoryHeads: map[string]*string{history: nil}}
	for _, field := range []struct {
		document map[string]any
		target   any
	}{{receipt, &input.Receipt}, {status, &input.Status}} {
		raw, err := json.Marshal(field.document)
		if err != nil {
			t.Fatal(err)
		}
		decode(t, string(raw), field.target)
	}
	sealed, err := provider.NewOperationRecord(input)
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}
