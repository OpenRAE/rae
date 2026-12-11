package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	runtimestore "github.com/OpenRAE/rae/implementations/go/runtime/store"
)

const cancellationRecoveryParticipant = "participant.alice"
const cancellationRecoveryControl = "accepted-cancellation"

func TestRuntimeCancellationResumesAnAcceptedOccurrenceBeforeDelivery(t *testing.T) {
	for _, row := range []struct {
		name                              string
		pending, interruptCommit, restart bool
	}{
		{name: "before owner supervision"},
		{name: "before durable delivery reservation", interruptCommit: true, restart: true},
		{name: "pending work after restart", pending: true, restart: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner, actor, parent, cancellation, directory := prepareCancellationRecovery(t, row.pending)
			before := cancellationRecoverySnapshot(t, owner)
			var calls atomic.Int32
			observeCancellationDelivery(owner, &calls)
			interruptAcceptedCancellation(t, owner, actor, cancellation, row.interruptCommit)
			if calls.Load() != 0 {
				t.Fatal("cancellation reached the backend before its delivery reservation")
			}
			checkCancellationRecoveryControl(t, owner, parent, 0)
			if row.restart {
				if err := owner.Close(); err != nil {
					t.Fatal(err)
				}
				owner = reopenCancellationRecoveryLedger(t, directory)
				observeCancellationDelivery(owner, &calls)
				checkCancellationRestartState(t, owner, actor, parent, row.pending)
			}
			checkResumedAcceptedCancellation(t, owner, actor, parent, cancellation, &calls, row.pending)
			after := cancellationRecoverySnapshot(t, owner)
			if !sameWire(after.Snapshot.ParticipantControlHistory, before.Snapshot.ParticipantControlHistory) {
				t.Fatal("delivery changed the accepted participant-control occurrence")
			}
		})
	}
}

func prepareCancellationRecovery(t *testing.T, pending bool) (*runtimeOwner, policyTestIdentity, string, string, string) {
	t.Helper()
	directory := t.TempDir()
	owner := reopenCancellationRecoveryLedger(t, directory)
	const participant, episode = cancellationRecoveryParticipant, "ep-0001"
	actor := policyTestIdentity{startupIdentity("operator"), participant, participant}
	baseline := cancellationRecoverySnapshot(t, owner)
	parent := pendingCancellationInvocation(t, owner, baseline, actor)
	if !pending {
		parent = runningCancellationInvocation(t, parent)
	}
	parentID, _ := parent.Receipt().OperationId.Value()
	if err := owner.store.SaveRecord(t.Context(), parent); err != nil {
		t.Fatal(err)
	}
	setActiveCancellationHistory(t, &baseline.Snapshot, participant, parentID)
	baseline, err := owner.store.SaveSnapshot(t.Context(), baseline.Snapshot, baseline.Revision)
	if err != nil {
		t.Fatal(err)
	}
	link := cancellationLink{Participant: participant, Episode: episode, Occurrence: cancellationRecoveryControl,
		Disposition: stateAccepted, TargetKind: attemptKind, TargetRef: parentID, TargetRevision: json.Number("1")}
	cancellation := retainAttemptCancellation(t, owner, actor, baseline, link)
	status, err := owner.ParticipantCancellationStatus(t.Context(), actor, cancellation)
	if err != nil || status.ControlDisposition != stateAccepted || status.BackendDisposition != nil ||
		status.BackendControlID == nil || *status.BackendControlID != link.Occurrence {
		t.Fatalf("the accepted cancellation was not visible before delivery: %v", err)
	}
	return owner, actor, parentID, cancellation, directory
}

func reopenCancellationRecoveryLedger(t *testing.T, directory string) *runtimeOwner {
	t.Helper()
	ledger, err := runtimestore.NewSQLite(directory)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := ledger.Acquire(t.Context(), "target:stub")
	if err != nil {
		t.Fatal(errors.Join(err, ledger.Close()))
	}
	return openProductionControl(t, ledger, lease)
}

type interruptionBeforeSupervision struct{ Authority }

func (a interruptionBeforeSupervision) Authorize(ctx context.Context, actor Identity, action, target string) error {
	if action == "operation_supervision" {
		return fault.New(fault.Operational, "synthetic-supervision-interruption", nil)
	}
	return a.Authority.Authorize(ctx, actor, action, target)
}

type interruptionBeforeCancellationDelivery struct{ provider.AtomicStore }

func (interruptionBeforeCancellationDelivery) CommitInvocationTransition(context.Context, provider.OperationRecord, provider.OperationRecord,
	provider.AuditEvent) (provider.SnapshotState, error) {
	return provider.SnapshotState{}, errors.New("synthetic delivery reservation failure")
}

func interruptAcceptedCancellation(t *testing.T, owner *runtimeOwner, actor Identity, cancellation string, interruptCommit bool) {
	t.Helper()
	authority, store := owner.authority, owner.store
	wantCategory := fault.Authorization
	if interruptCommit {
		owner.store = interruptionBeforeCancellationDelivery{store}
		wantCategory = fault.EvidenceIntegrity
	} else {
		owner.authority = interruptionBeforeSupervision{authority}
	}
	_, err := owner.DispatchParticipantCancellation(t.Context(), actor, cancellation)
	owner.authority, owner.store = authority, store
	if category, _ := fault.CategoryOf(err); category != wantCategory || owner.poisoned.Load() != interruptCommit {
		t.Fatalf("dispatch interruption = %v, want %v", err, wantCategory)
	}
}

func cancellationRecoverySnapshot(t *testing.T, owner *runtimeOwner) provider.SnapshotState {
	t.Helper()
	snapshot, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func checkCancellationRestartState(t *testing.T, owner *runtimeOwner, actor Identity, parent string, pending bool) {
	t.Helper()
	status, err := owner.Operation(t.Context(), actor, parent)
	state, _ := status.State.Value()
	want := stateIndeterminate
	if pending {
		want = stateCancelled
	}
	if err != nil || string(state) != want {
		t.Fatalf("reopened action state = %s, want %s: %v", state, want, err)
	}
}

func observeCancellationDelivery(owner *runtimeOwner, calls *atomic.Int32) {
	owner.target.components.Operations = supervisedBackend{cancel: func(control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
		calls.Add(1)
		bound, _ := control.Binding.Value()
		operation, _ := bound.OperationId.Value()
		records, err := owner.store.LoadRecords(context.Background())
		if err != nil || records[operation] == nil {
			return binding.BackendOperationResponseV1{}, errors.Join(err, provider.ErrConflict)
		}
		invocation := provider.OperationData(records[operation]).Invocation
		id, _ := control.ControlId.Value()
		if id != cancellationRecoveryControl || !slices.Equal(invocation.Delivered, []string{id}) {
			return binding.BackendOperationResponseV1{}, provider.ErrConflict
		}
		digest, err := commitmentOf(control)
		if err != nil {
			return binding.BackendOperationResponseV1{}, err
		}
		return makeProviderResponse(invocation.Request, len(invocation.Responses)+1, map[string]any{
			"kind": "control", "control_id": id, "control_digest": digest, "disposition": stateAccepted,
		})
	}}
}

func checkResumedAcceptedCancellation(t *testing.T, owner *runtimeOwner, actor Identity, parent, cancellation string, calls *atomic.Int32, pending bool) {
	t.Helper()
	ctx := t.Context()
	status, err := owner.DispatchParticipantCancellation(ctx, actor, cancellation)
	if err != nil || status.ControlOperationID != cancellation || status.BackendControlID == nil || *status.BackendControlID != cancellationRecoveryControl {
		t.Fatalf("resumed cancellation lost its accepted identity: %v", err)
	}
	if pending {
		if calls.Load() != 0 || status.CancellationEffect == nil || *status.CancellationEffect != "prevented" || status.BackendDisposition != nil {
			t.Fatal("pending work was not prevented without a backend call")
		}
	} else if calls.Load() != 1 || status.BackendDisposition == nil || *status.BackendDisposition != stateAccepted || status.CancellationEffect != nil {
		t.Fatal("running work did not retain one backend acknowledgement without claiming cessation")
	}
	replayed, err := owner.DispatchParticipantCancellation(ctx, actor, cancellation)
	if err != nil || !sameWire(replayed, status) {
		t.Fatalf("replay changed the cancellation status: %v", err)
	}
	checkCancellationRecoveryControl(t, owner, parent, 1)
	if pending && calls.Load() != 0 || !pending && calls.Load() != 1 {
		t.Fatal("replay made another backend call")
	}
}

func checkCancellationRecoveryControl(t *testing.T, owner *runtimeOwner, parent string, count int) {
	t.Helper()
	records, err := owner.store.LoadRecords(t.Context())
	if err != nil || records[parent] == nil {
		t.Fatalf("missing retained action: %v", err)
	}
	invocation := provider.OperationData(records[parent]).Invocation
	if invocation == nil || len(invocation.Controls) != count {
		t.Fatalf("retained action does not have %d control records", count)
	}
	if count != 0 {
		control, _ := invocation.Controls[0].ControlId.Value()
		if control != cancellationRecoveryControl {
			t.Fatalf("retained control ID = %q", control)
		}
	}
}
