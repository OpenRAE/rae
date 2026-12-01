package control

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type staleReleaseAdmission struct{ *releaseResolverFixture }

func (fixture staleReleaseAdmission) Admit(ctx context.Context, request binding.InjectTriggerRequestV1, scope provider.OperationAdmissionContext,
	id string, revision int64, snapshot binding.RuntimeSnapshotV1) (InjectAdmission, error) {
	result, err := fixture.releaseResolverFixture.Admit(ctx, request, scope, id, revision, snapshot)
	if err != nil {
		return result, err
	}
	err = setField(&result.Occurrence.StoreRevision, strconv.FormatInt(revision-1, 10))
	return result, err
}

func TestRuntimeInjectAdmissionRefusesADifferentSnapshotCut(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, releaseFixtureSource)
	fixture, command := prepareReleaseFixture(t, owner, plan)
	installReleaseFixture(t, owner, store, fixture)
	owner.inject = staleReleaseAdmission{fixture}
	actor := startupIdentity("operator")
	revision := store.snapshot.Revision
	receipt, err := owner.SubmitInject(t.Context(), actor, command)
	accepted, _ := receipt.Accepted.Value()
	if err != nil || accepted || fixture.admitted != 1 || fixture.fresh != 0 || len(store.records) != 0 || store.snapshot.Revision != revision {
		t.Fatalf("a stale admission created a claim at revision %d: %v", store.snapshot.Revision, err)
	}
	owner.inject = fixture
	receipt, err = owner.SubmitInject(t.Context(), actor, command)
	if err != nil {
		t.Fatal(err)
	}
	checkReleaseReadback(t, owner, store, actor, receipt)
}

type withdrawnReleaseAdmission struct{ *releaseResolverFixture }

func (fixture withdrawnReleaseAdmission) Revalidate(context.Context, binding.InjectOccurrenceV1, binding.RuntimeSnapshotV1) error {
	fixture.fresh++
	return errors.New("the fixture withdrew release permission")
}

func TestRuntimeInjectRevalidationCanWithdrawPermissionBeforeDispatch(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, releaseFixtureSource)
	fixture, command := prepareReleaseFixture(t, owner, plan)
	installReleaseFixture(t, owner, store, fixture)
	owner.inject = withdrawnReleaseAdmission{fixture}
	actor := startupIdentity("operator")
	revision := store.snapshot.Revision
	receipt, err := owner.SubmitInject(t.Context(), actor, command)
	if err != nil {
		t.Fatal(err)
	}
	accepted, _ := receipt.Accepted.Value()
	id, _ := receipt.OperationId.Value()
	data := provider.OperationData(store.records[id])
	state, _ := data.Status.State.Value()
	if !accepted || state != stateCancelled || data.Invocation == nil || data.Invocation.Consumed || data.Invocation.Reserved ||
		data.InjectOutcome != nil || store.snapshot.Revision != revision {
		t.Fatalf("withdrawn inject retained an effect or reservation: state %q at revision %d", state, store.snapshot.Revision)
	}
	if replay, err := owner.SubmitInject(t.Context(), actor, command); err != nil || !sameWire(replay, receipt) || fixture.admitted != 1 || fixture.fresh != 1 {
		t.Fatalf("retained cancellation re-entered release admission: %v", err)
	}
}
