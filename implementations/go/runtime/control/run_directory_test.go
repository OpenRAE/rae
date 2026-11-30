package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeRunMountRestoresAndReservesTarget(t *testing.T) {
	root, rootStore := emptyOwner(t)
	childStore := pendingStore(t, "running")
	clear(childStore.records)
	childStore.run = "run:child"
	actor := startupIdentity("operator")
	open := Options{RunScope: childStore.run, Store: childStore, Lease: &ownerLease{}}
	if _, err := root.openScopedRun(t.Context(), actor, open); err != nil {
		t.Fatal(err)
	}
	if err := root.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := newRuntimeOwner(t.Context(), root.target, Options{
		Profile: profile.P1, Store: rootStore, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := reopened.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	calls := 0
	effect := effectRequest{kind: "provisioning", commitment: requestCommitment{valueFree: digest.SHA256([]byte("run effect"))},
		apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			calls++
			return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
		}}
	if _, _, submitErr := reopened.submitEffect(t.Context(), actor, effect); !errors.Is(submitErr, provider.ErrAdmissionStopped) || calls != 0 {
		t.Fatalf("unrestored run did not block dispatch: %v", submitErr)
	}
	open.Lease = &ownerLease{}
	child, err := reopened.openScopedRun(t.Context(), actor, open)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := child.submitEffect(t.Context(), actor, effect); err != nil || calls != 1 {
		t.Fatalf("restored run could not dispatch: %v", err)
	}
	if _, _, err := reopened.submitEffect(t.Context(), actor, effect); !errors.Is(err, provider.ErrAdmissionStopped) || calls != 1 {
		t.Fatalf("another run escaped the target reservation: %v", err)
	}
	if err := reopened.RetireRun(t.Context(), actor, open.RunScope); err != nil {
		t.Fatal(err)
	}
	if _, _, err := reopened.submitEffect(t.Context(), actor, effect); err != nil || calls != 2 {
		t.Fatalf("retirement did not release the target: %v", err)
	}
}
