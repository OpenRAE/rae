package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestPostgreSQLRefusesMiskeyedRuntimeDecision(t *testing.T) {
	config := postgresConfig(t)
	ctx := t.Context()
	expectStoreError(t, InitializePostgreSQL(ctx, config, fixturePassword), nil)
	t.Cleanup(func() { removePostgresFixture(t, config) })
	fixture, closeFixture := openPostgresNamespace(t, config)
	decision := batchFixtureDecision(t, "valid-decision", "retained")
	if wrote, err := fixture.ClaimRuntimeDecision(ctx, decision); err != nil || !wrote {
		t.Fatalf("claiming the valid decision = %t, %v", wrote, err)
	}
	rows, err := fixture.LoadRuntimeDecisions(ctx)
	if err != nil || len(rows) != 1 || provider.ValidateIdenticalDecision(rows[0], decision) != nil {
		t.Fatalf("could not read the valid decision under its own key: %v", err)
	}
	postgres, ok := fixture.(*durableLedger)
	if !ok {
		t.Fatal("fixture did not open a durable ledger")
	}
	wrongID := batchFixtureDecision(t, "other-decision", "other").ID()
	// Copy the sealed cell unchanged so the checksum succeeds under the wrong key.
	err = postgres.withState(ctx, func(rows cells, _ catalog) error {
		sealed, found, readErr := rows.get(ctx, cellKey{decisionFamily, decision.ID()})
		if readErr != nil {
			return readErr
		}
		if !found {
			return errCorruptStore
		}
		return rows.put(ctx, cellKey{decisionFamily, wrongID}, sealed)
	})
	expectStoreError(t, err, nil)
	_, err = fixture.LoadRuntimeDecisions(ctx)
	expectStoreError(t, err, errCorruptStore)
	closeFixture()
	reopened, err := NewPostgreSQL(config, fixturePassword)
	expectStoreError(t, err, nil)
	lease, err := reopened.Acquire(ctx, ledgerTestTarget)
	expectStoreError(t, err, nil)
	t.Cleanup(func() { expectStoreError(t, errors.Join(reopened.Close(), lease.Close()), nil) })
	expectStoreError(t, reopened.AdmitRuntime(ctx, ledgerTestTarget, ledgerTestRun), errCorruptStore)
}

func TestPostgreSQLIsolatesAndReopensLedgerSurfaces(t *testing.T) {
	leftConfig, rightConfig := postgresConfig(t), postgresConfig(t)
	for _, config := range []PostgreSQLConfig{leftConfig, rightConfig} {
		expectStoreError(t, InitializePostgreSQL(t.Context(), config, fixturePassword), nil)
		t.Cleanup(func() { removePostgresFixture(t, config) })
	}
	left, closeLeft := openPostgresNamespace(t, leftConfig)
	right, closeRight := openPostgresNamespace(t, rightConfig)
	leftCut := writePostgresNamespace(t, left, "left", true)
	rightCut := writePostgresNamespace(t, right, "right", false)
	checkPostgresNamespace(t, left, leftCut)
	checkPostgresNamespace(t, right, rightCut)
	closeLeft()
	closeRight()

	left, _ = openPostgresNamespace(t, leftConfig)
	right, _ = openPostgresNamespace(t, rightConfig)
	checkPostgresNamespace(t, left, leftCut)
	checkPostgresNamespace(t, right, rightCut)
	for _, reopened := range []DurableStore{left, right} {
		if generation, err := reopened.AdmitExecutionGeneration(t.Context()); err != nil || generation != 2 {
			t.Fatalf("reopened execution generation = %d, want 2: %v", generation, err)
		}
	}
}

//nolint:ireturn // Reopen uses the public durable store contract.
func openPostgresNamespace(t *testing.T, config PostgreSQLConfig) (DurableStore, func()) {
	t.Helper()
	store, err := NewPostgreSQL(config, fixturePassword)
	expectStoreError(t, err, nil)
	lease, err := store.Acquire(t.Context(), ledgerTestTarget)
	expectStoreError(t, err, nil)
	closeStore := sync.OnceFunc(func() { expectStoreError(t, errors.Join(store.Close(), lease.Close()), nil) })
	t.Cleanup(closeStore)
	expectStoreError(t, store.AdmitRuntime(t.Context(), ledgerTestTarget, ledgerTestRun), nil)
	return store, closeStore
}

type postgresNamespaceCut struct {
	snapshot provider.SnapshotState
	record   provider.OperationRecord
	decision provider.RuntimeDecision
	reason   string
	stopped  bool
}

func writePostgresNamespace(t *testing.T, store DurableStore, label string, stopped bool) postgresNamespaceCut {
	t.Helper()
	ctx := t.Context()
	if generation, err := store.AdmitExecutionGeneration(ctx); err != nil || generation != 1 {
		t.Fatalf("fresh execution generation = %d, want 1: %v", generation, err)
	}
	initial, err := store.LoadSnapshotState(ctx)
	expectStoreError(t, err, nil)
	if initial.Revision != 0 {
		t.Fatalf("fresh snapshot revision = %d, want 0", initial.Revision)
	}
	history := `{"orchestration.workflow.flow":[{"event_type":"workflow_started","timestamp":"` + ledgerTestStamp + `","origin":"runtime","invocation_id":"` + label + `"}]}`
	expectStoreError(t, initial.Snapshot.OrchestrationHistory.UnmarshalJSON([]byte(history)), nil)
	saved, err := store.SaveSnapshot(ctx, initial.Snapshot, initial.Revision)
	expectStoreError(t, err, nil)
	record := ledgerTestRecord(t, ledgerTestRun, "running", "shared-retry")
	if stopped {
		record = ledgerTestRecord(t, ledgerTestRun, "accepted", "shared-retry")
	}
	claimed, err := store.ClaimRecord(ctx, record, provider.ClaimOptions{})
	expectStoreError(t, err, nil)
	if !provider.RecordsEqual(claimed, record) {
		t.Fatal("operation-only claim did not retain the namespace's operation")
	}
	decision := batchFixtureDecision(t, "shared-execution", label)
	if wrote, err := store.ClaimRuntimeDecision(ctx, decision); err != nil || !wrote {
		t.Fatalf("claiming the namespace's decision = %t, %v", wrote, err)
	}
	audit := ledgerTestAudit()
	audit.Reason = label
	expectStoreError(t, store.AppendAudit(ctx, audit), nil)
	if stopped {
		expectStoreError(t, store.StopEffectAdmission(ctx, audit), nil)
	}
	return postgresNamespaceCut{snapshot: saved, record: record, decision: decision, reason: label, stopped: stopped}
}

func checkPostgresNamespace(t *testing.T, store DurableStore, want postgresNamespaceCut) {
	t.Helper()
	ctx := t.Context()
	snapshot, err := store.LoadSnapshotState(ctx)
	expectStoreError(t, err, nil)
	raw, err := json.Marshal(snapshot.Snapshot)
	expectStoreError(t, err, nil)
	expected, err := json.Marshal(want.snapshot.Snapshot)
	expectStoreError(t, err, nil)
	if snapshot.Revision != want.snapshot.Revision || !bytes.Equal(raw, expected) {
		t.Fatal("the operation-only claim changed the retained snapshot or its history")
	}
	checkPostgresNamespaceRecords(t, store, want)
}

func checkPostgresNamespaceRecords(t *testing.T, store DurableStore, want postgresNamespaceCut) {
	t.Helper()
	ctx := t.Context()
	operations, err := store.LoadRecords(ctx)
	if err != nil || len(operations) != 1 || !provider.RecordsEqual(operations[ledgerTestID], want.record) {
		t.Fatalf("the namespace retained the wrong operations: %v", err)
	}
	scope := want.record.AdmissionContext()
	found, err := store.FindByIdempotency(ctx, "shared-retry", &scope)
	if err != nil || !provider.RecordsEqual(found, want.record) {
		t.Fatalf("the namespace retained the wrong idempotency record: %v", err)
	}
	decisions, err := store.LoadRuntimeDecisions(ctx)
	if err != nil || len(decisions) != 1 || provider.ValidateIdenticalDecision(decisions[0], want.decision) != nil {
		t.Fatalf("the namespace retained the wrong decisions: %v", err)
	}
	audit, err := store.ReadAudit(ctx)
	wantEvents := 1
	if want.stopped {
		wantEvents++
	}
	if err != nil || len(audit) != wantEvents || audit[0].Reason != want.reason {
		t.Fatalf("the namespace retained the wrong audit: %v", err)
	}
	if stopped, err := store.EffectAdmissionStopped(ctx); err != nil || stopped != want.stopped {
		t.Fatalf("effect admission stopped = %t, want %t: %v", stopped, want.stopped, err)
	}
}
