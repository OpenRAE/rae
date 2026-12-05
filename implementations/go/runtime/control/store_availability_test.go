package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type unavailableRuntimeStore struct {
	provider.AtomicStore

	err error
}

func (store unavailableRuntimeStore) LoadSnapshotState(context.Context) (provider.SnapshotState, error) {
	return provider.SnapshotState{}, store.err
}

func (store unavailableRuntimeStore) LoadRecords(context.Context) (map[string]provider.OperationRecord, error) {
	return nil, store.err
}

func (store unavailableRuntimeStore) ReadAudit(context.Context) ([]provider.AuditEvent, error) {
	return nil, store.err
}

func (store unavailableRuntimeStore) StopEffectAdmission(context.Context, provider.AuditEvent) error {
	return store.err
}

type unavailableSnapshotStore struct {
	provider.AtomicStore

	err error
}

func (store unavailableSnapshotStore) LoadSnapshotState(context.Context) (provider.SnapshotState, error) {
	return provider.SnapshotState{}, store.err
}

func TestRuntimeSupervisionRequiresSnapshotBeforePublishingAControl(t *testing.T) {
	owner, store := emptyOwner(t)
	bindTestInvocation(t, store)
	original, baseline := store.records[interruptedID], store.snapshot
	dispatched := 0
	owner.target.components.Operations = supervisedBackend{cancel: func(binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
		dispatched++
		return binding.BackendOperationResponseV1{}, errors.New("unexpected control delivery")
	}}
	unavailable := fault.New(fault.Operational, "fixture-snapshot-unavailable", nil)
	owner.store = unavailableSnapshotStore{store, unavailable}
	request := SupervisionRequest{OperationID: interruptedID, ControlID: "unavailable-snapshot", Action: Cancel}
	control, err := owner.SuperviseOperation(t.Context(), startupIdentity("operator"), request)
	if !errors.Is(err, unavailable) || control.ControlId.Present() || dispatched != 0 ||
		!provider.RecordsEqual(original, store.records[interruptedID]) || !sameWire(store.snapshot, baseline) || len(store.events) != 0 {
		t.Fatalf("snapshot outage published a control or changed the ledger: %v", err)
	}
}

func TestRuntimeResolutionRequiresSnapshotBeforeClaimingChild(t *testing.T) {
	owner, store := emptyOwner(t)
	store.records[interruptedID] = pendingStore(t, stateRunning).records[interruptedID]
	if err := owner.recoverLedger(t.Context()); err != nil {
		t.Fatal(err)
	}
	parent := store.records[interruptedID]
	events := len(store.events)
	unavailable := fault.New(fault.Operational, "fixture-snapshot-unavailable", nil)
	owner.store = unavailableSnapshotStore{store, unavailable}
	request := ResolutionRequest{OperationID: interruptedID, IdempotencyKey: "unavailable-snapshot", Disposition: AcceptCurrentSnapshot}
	receipt, err := owner.ResolveIndeterminateOperation(t.Context(), startupIdentity("operator"), request)
	if !errors.Is(err, unavailable) || receipt.OperationId.Present() || len(store.records) != 1 ||
		!provider.RecordsEqual(parent, store.records[interruptedID]) || len(store.events) != events {
		t.Fatalf("snapshot outage published a resolution or changed the parent: %v", err)
	}
}

func TestRuntimeStoreOutageStopsCommandsWithoutDispatch(t *testing.T) {
	owner, store, plan := plannerRuntime(t)
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	provision, err := PlanCommand(registered, Provisioning, false)
	if err != nil {
		t.Fatal(err)
	}
	participant := unavailableStoreParticipant(t, owner)
	owner.target.components.Time = testTimeRuntime{}
	unavailable := fault.New(fault.Operational, "fixture-ledger-unavailable", nil)
	owner.store = unavailableRuntimeStore{store, unavailable}
	testUnavailableStoreReads(t, owner, unavailable)
	testUnavailableStoreCommands(t, owner, unavailable, provision, participant)
	if store.snapshot.Revision != 12 || len(store.records) != 0 || len(store.events) != 0 || store.stopped {
		t.Fatal("an unavailable ledger accepted new work")
	}
}

//nolint:ireturn // Only the native constructor mints the runtime command.
func unavailableStoreParticipant(t *testing.T, owner *runtimeOwner) Command {
	t.Helper()
	component, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	command, err := ParticipantCommand(ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{
		ParticipantAddress: "participant.behavior.agent",
	}})
	if err != nil {
		t.Fatal(err)
	}
	return command
}

func testUnavailableStoreReads(t *testing.T, owner *runtimeOwner, unavailable error) {
	t.Helper()
	actor := startupIdentity("operator")
	const id = "unavailable-operation"
	for _, row := range []struct {
		name string
		call func(context.Context) error
	}{
		{"snapshot", func(ctx context.Context) error { _, err := owner.Snapshot(ctx, actor); return err }},
		{"operation", func(ctx context.Context) error { _, err := owner.Operation(ctx, actor, "operation-1"); return err }},
		{"audit", func(ctx context.Context) error { _, err := owner.Audit(ctx, actor); return err }},
		{"read clock", func(ctx context.Context) error { _, err := owner.ReadTime(ctx, actor); return err }},
		{"observation", func(ctx context.Context) error { _, err := owner.Observation(ctx, actor, id); return err }},
		{"inject occurrence", func(ctx context.Context) error { _, err := owner.InjectOccurrence(ctx, actor, id); return err }},
		{"inject result", func(ctx context.Context) error { _, err := owner.InjectResult(ctx, actor, id); return err }},
		{"inject outcome", func(ctx context.Context) error { _, err := owner.InjectOutcome(ctx, actor, id); return err }},
		{"inject correlation", func(ctx context.Context) error { _, err := owner.InjectCorrelation(ctx, actor, id); return err }},
		{"inject capture", func(ctx context.Context) error { _, err := owner.InjectCapture(ctx, actor, id); return err }},
		{"inject delivery", func(ctx context.Context) error { _, err := owner.InjectDelivery(ctx, actor, id); return err }},
		{"inject artifact", func(ctx context.Context) error {
			_, _, err := owner.InjectArtifact(ctx, actor, id, "artifact:retained")
			return err
		}},
		{"supervision response", func(ctx context.Context) error {
			_, err := owner.ControlResponse(ctx, actor, id, "control:retained")
			return err
		}},
		{"participant cancellation", func(ctx context.Context) error {
			_, err := owner.ParticipantCancellationStatus(ctx, actor, id)
			return err
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			if err := row.call(t.Context()); !errors.Is(err, unavailable) {
				t.Fatalf("read returned %v while its ledger was unavailable", err)
			}
		})
	}
}

func testUnavailableStoreCommands(t *testing.T, owner *runtimeOwner, unavailable error, provision, participant Command) {
	t.Helper()
	actor := startupIdentity("operator")
	for _, row := range []struct {
		name string
		call func(context.Context) error
	}{
		{"provision", func(ctx context.Context) error {
			_, err := owner.Submit(ctx, actor, Request{Command: provision})
			return err
		}},
		{"participant", func(ctx context.Context) error {
			_, err := owner.TransitionParticipant(ctx, actor, ParticipantTransition{ParticipantAddress: "participant.behavior.agent", Command: participant})
			return err
		}},
		{"advance clock", func(ctx context.Context) error {
			_, err := owner.ApplyTime(ctx, actor, TimeRequest{Action: PauseTime, Clock: "time.clock.logical"})
			return err
		}},
		{"admission stop", func(ctx context.Context) error { return owner.StopAdmission(ctx, actor) }},
		{"indeterminate resolution", func(ctx context.Context) error {
			_, err := owner.ResolveIndeterminateOperation(ctx, actor, ResolutionRequest{OperationID: "operation-1",
				IdempotencyKey: "resolve", Disposition: AcceptCurrentSnapshot})
			return err
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			if err := row.call(t.Context()); !errors.Is(err, unavailable) {
				t.Fatalf("command returned %v while its ledger was unavailable", err)
			}
		})
	}
}

type unconfirmedClaimStore struct {
	*startupStore

	acknowledge bool
	calls       int
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (store *unconfirmedClaimStore) ClaimRecord(_ context.Context, candidate provider.OperationRecord, _ provider.ClaimOptions) (provider.OperationRecord, error) {
	store.calls++
	if store.acknowledge {
		return candidate, nil
	}
	return nil, nil //nolint:nilnil // This fixture simulates a store losing the acknowledgement.
}

func TestRuntimeUnconfirmedClaimPreventsDispatch(t *testing.T) {
	for _, row := range []struct {
		name        string
		acknowledge bool
		revision    *int64
	}{
		{"missing retained claim", false, nil},
		{"store ignored the snapshot precondition", true, new(int64(11))},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner, store := emptyOwner(t)
			adapter := &unconfirmedClaimStore{startupStore: store, acknowledge: row.acknowledge}
			owner.store = adapter
			calls := 0
			effect := effectRequest{kind: provisioningDomain, key: "missing-claim", revision: row.revision,
				commitment: requestCommitment{valueFree: digest.SHA256([]byte("claim fixture"))},
				apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
					calls++
					return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
				}}
			_, _, err := owner.submitEffect(t.Context(), startupIdentity("operator"), effect)
			if !errors.Is(err, provider.ErrConflict) || adapter.calls != 1 || calls != 0 || !owner.poisoned.Load() || store.snapshot.Revision != 12 {
				t.Fatalf("unconfirmed claim dispatched %d times at revision %d: %v", calls, store.snapshot.Revision, err)
			}
		})
	}
}
