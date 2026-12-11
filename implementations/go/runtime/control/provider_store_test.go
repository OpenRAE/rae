package control

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

func TestControlPlaneUsesProductionStores(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		checkProductionStore(t, profile.P0, store.NewMemory(), nil)
	})
	t.Run("sqlite", func(t *testing.T) {
		registry, err := store.NewSQLite(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		lease, err := registry.Acquire(t.Context(), "target:stub")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := lease.Close(); err != nil {
				t.Error(err)
			}
		})
		checkProductionStore(t, profile.P1, struct{ store.DurableStore }{registry}, lease)
	})
}

func checkProductionStore(t *testing.T, mode profile.ID, backend provider.AtomicStore, lease provider.OwnerLease) {
	t.Helper()
	ctx := t.Context()
	target := &runtimeTarget{name: "stub"}
	owner, err := New(target, Options{
		Profile: mode, Store: backend, Lease: lease, Authority: startupAuthority{}, Clock: testStartupClock,
		Supervision: productionStoreSupervision(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	runtime, ok := owner.(*runtimeOwner)
	if !ok {
		t.Fatal("owner type differs from runtime core")
	}
	actor := startupIdentity("operator")
	request := Request{Command: participantInitializationForTest(t, runtime), IdempotencyKey: "production-store-episode"}
	first, err := owner.Submit(ctx, actor, request)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := owner.Submit(ctx, actor, request)
	if err != nil || !sameCarrier(first, replayed) {
		t.Fatalf("operation retry = %v, want the retained receipt", err)
	}
	id, _ := first.OperationId.Value()
	status, err := owner.Operation(ctx, actor, id)
	state, _ := status.State.Value()
	if err != nil || state != stateSucceeded {
		diagnostic, marshalErr := json.Marshal(status)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		t.Fatalf("operation state = %s, %v, want succeeded, nil: %s", state, err, diagnostic)
	}
	snapshot, err := owner.Snapshot(ctx, actor)
	if err != nil || snapshot.Revision != 1 {
		t.Fatalf("snapshot revision = %d, %v, want 1, nil", snapshot.Revision, err)
	}
	if decodeErr := snapshot.Snapshot.ParticipantEpisodeHistory.UnmarshalJSON([]byte(`{}`)); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if _, saveErr := backend.SaveSnapshot(ctx, snapshot.Snapshot, snapshot.Revision); !errors.Is(saveErr, provider.ErrConflict) {
		t.Fatalf("erase committed history = %v, want conflict", saveErr)
	}
}

func TestControlPlaneRefusesUnrelatedStoreLease(t *testing.T) {
	for _, wrap := range []bool{false, true} {
		name := "direct"
		if wrap {
			name = "decorated"
		}
		t.Run(name, func(t *testing.T) { checkUnrelatedStoreLease(t, wrap) })
	}
}

func checkUnrelatedStoreLease(t *testing.T, wrap bool) {
	t.Helper()
	ledger, intended := newLocalControlStore(t)
	_, unrelated := newLocalControlStore(t)
	var backend provider.AtomicStore = ledger
	if wrap {
		backend = struct{ provider.AtomicStore }{ledger}
	}
	target := &runtimeTarget{name: "stub"}
	owner, err := New(target, Options{Profile: profile.P1, Store: backend, Lease: unrelated, Authority: startupAuthority{}, Clock: testStartupClock})
	if owner != nil {
		t.Cleanup(func() {
			if closeErr := owner.Close(); closeErr != nil {
				t.Error(closeErr)
			}
		})
	}
	if err == nil || owner != nil || target.owner.Load() != nil {
		t.Fatal("control plane admitted a lease from another store")
	}
	if err := intended.AssertOwner(); err != nil {
		t.Fatalf("the intended lease was lost: %v", err)
	}
}

type snapshotAcknowledgementLostStore struct{ store.DurableStore }

func (s snapshotAcknowledgementLostStore) CommitTerminalOperation(ctx context.Context, commit provider.TerminalCommit) (provider.SnapshotState, error) {
	if _, err := s.DurableStore.CommitTerminalOperation(ctx, commit); err != nil {
		return provider.SnapshotState{}, err
	}
	return provider.SnapshotState{}, errors.New("commit acknowledgement lost")
}

func TestRuntimeConfirmsAdmittedSnapshotWithProductionStore(t *testing.T) {
	ledger, lease := newLocalControlStore(t)
	owner := openProductionControl(t, snapshotAcknowledgementLostStore{ledger}, lease)
	before, err := owner.loadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	next := before.Snapshot
	if err := next.Metadata.UnmarshalJSON([]byte(`{"backend":{"z":1.0,"a":9223372036854775807}}`)); err != nil {
		t.Fatal(err)
	}
	committed := commitProductionSnapshot(t, owner, before, next, nil)
	if !sameWire(committed.Snapshot, next) || committed.Revision != before.Revision+1 {
		t.Fatal("confirmation changed admitted raw JSON")
	}
}

func TestRuntimeRetiresDeletedWorkflowHistoryWithProductionStore(t *testing.T) {
	fixtureOwner, fixture, plan := plannerRuntimeSource(t, workflowTestSource)
	entry, _ := installRunningTestWorkflow(t, fixtureOwner, fixture, plan, "run-to-delete")
	ledger, lease := newLocalControlStore(t)
	owner := openProductionControl(t, ledger, lease)
	before, err := ledger.SaveSnapshot(t.Context(), fixture.snapshot.Snapshot, 0)
	if err != nil {
		t.Fatal(err)
	}
	partial := before.Snapshot
	if decodeErr := partial.OrchestrationHistory.UnmarshalJSON([]byte(`{}`)); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if _, saveErr := ledger.SaveSnapshot(t.Context(), partial, before.Revision); !errors.Is(saveErr, provider.ErrConflict) {
		t.Fatalf("erasing a retained workflow history = %v, want conflict", saveErr)
	}
	entry.Action = actionDelete
	next, changed, err := installWorkflowEntries(before.Snapshot, []workflowEntry{entry})
	if err != nil {
		t.Fatal(err)
	}
	partial = next
	partial.OrchestrationResults = before.Snapshot.OrchestrationResults
	if _, saveErr := ledger.SaveSnapshot(t.Context(), partial, before.Revision); !errors.Is(saveErr, provider.ErrConflict) {
		t.Fatalf("erasing history while retaining a workflow result = %v, want conflict", saveErr)
	}
	committed := commitProductionSnapshot(t, owner, before, next, changed)
	retained, err := ledger.LoadSnapshotState(t.Context())
	if err != nil || !sameWire(retained, committed) || !sameWire(retained.Snapshot, next) {
		t.Fatalf("workflow deletion did not read back the committed snapshot: %v", err)
	}
}

func openProductionControl(t *testing.T, ledger provider.AtomicStore, lease provider.OwnerLease) *runtimeOwner {
	t.Helper()
	owner, err := newRuntimeOwner(t.Context(), &runtimeTarget{name: "stub"}, Options{
		Profile: profile.P1, Store: ledger, Lease: lease, Authority: startupAuthority{}, Clock: testStartupClock,
		Supervision: productionStoreSupervision(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	return owner
}

func productionStoreSupervision() Supervision {
	budget := DefaultSupervision()
	// Allow for cold schema loading and durable ledger readback under the race detector.
	budget.Commit, budget.Drain = 15*time.Second, 15*time.Second
	return budget
}

type replayInvocationStore struct{ provider.AtomicStore }

func (s replayInvocationStore) CommitInvocationTransition(ctx context.Context, before, after provider.OperationRecord,
	audit provider.AuditEvent) (provider.SnapshotState, error) {
	committed, err := s.AtomicStore.CommitInvocationTransition(ctx, before, after, audit)
	if err != nil {
		return provider.SnapshotState{}, err
	}
	replayed, err := s.AtomicStore.CommitInvocationTransition(ctx, before, after, audit)
	if err != nil || !sameWire(replayed, committed) {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	return replayed, nil
}

func TestRuntimeWorkflowReplaysProductionDispatchGrants(t *testing.T) {
	fixture, _, plan := plannerRuntimeSource(t, workflowTestSource)
	target, err := NewTarget(fixture.target.manifest, fixture.target.components)
	if err != nil {
		t.Fatal(err)
	}
	ledger := replayInvocationStore{store.NewMemory()}
	owner, err := newRuntimeOwner(t.Context(), target, Options{
		Store: ledger, Authority: startupAuthority{}, Clock: testStartupClock, Supervision: productionStoreSupervision(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	command := workflowFixtureCommand(t, owner, plan)
	actor := startupIdentity("operator")
	receipt, err := owner.Submit(t.Context(), actor, Request{Command: command, IdempotencyKey: "workflow-durable-cut"})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	status, err := owner.Operation(t.Context(), actor, id)
	state, _ := status.State.Value()
	if err != nil || state != stateSucceeded {
		t.Fatalf("workflow settled in %q: %v", state, err)
	}
	checkProductionDispatchGrants(t, ledger)
}

func checkProductionDispatchGrants(t *testing.T, ledger provider.AtomicStore) {
	t.Helper()
	audit, err := ledger.ReadAudit(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	grants := make(map[string]bool)
	for _, event := range audit {
		if event.Action != workflowDispatchAudit {
			continue
		}
		if !event.Allowed || grants[event.OperationID] {
			t.Fatal("workflow did not keep one audit event for each dispatch grant")
		}
		grants[event.OperationID] = true
	}
	if len(grants) != 2 {
		t.Fatalf("recorded %d dispatch grants, want two", len(grants))
	}
}

func commitProductionSnapshot(t *testing.T, owner *runtimeOwner, before provider.SnapshotState, next binding.RuntimeSnapshotV1,
	changed []string) provider.SnapshotState {
	t.Helper()
	const key = "production-store-checkpoint"
	commitment, err := commitmentOf(key)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := owner.bindClaim(startupIdentity("operator"), orchestrationDomain, key, requestCommitment{valueFree: commitment})
	if err != nil {
		t.Fatal(err)
	}
	record, err := owner.newClaim(claim, stateRunning)
	if err != nil {
		t.Fatal(err)
	}
	if _, claimErr := owner.store.ClaimRecord(t.Context(), record, provider.ClaimOptions{}); claimErr != nil {
		t.Fatal(claimErr)
	}
	result := runtimecontract.ApplyResult{Success: true, Snapshot: next, ChangedAddresses: changed}
	committed, err := owner.commit(t.Context(), before, record, settlement{state: stateSucceeded, applied: &result})
	if err != nil {
		t.Fatal(err)
	}
	return committed
}

//nolint:ireturn // The caller composes the production provider and its owner lease.
func newLocalControlStore(t *testing.T) (store.DurableStore, provider.OwnerLease) {
	t.Helper()
	ledger, err := store.NewSQLite(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lease, err := ledger.Acquire(t.Context(), "target:stub")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := lease.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	t.Cleanup(func() {
		if closeErr := ledger.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	return ledger, lease
}
