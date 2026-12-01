package control

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

func TestRuntimeCloseRetainsOwnershipUntilTheInFlightEffectSettles(t *testing.T) {
	owner, _ := emptyOwner(t)
	started, release := make(chan struct{}), make(chan struct{})
	finishEffect := sync.OnceFunc(func() { close(release) })
	defer finishEffect()
	done := make(chan error, 1)
	effect := effectRequest{kind: provisioningDomain, key: "close-while-active",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("retained active effect"))},
		apply: func(ctx context.Context, before binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			close(started)
			select {
			case <-release:
				return runtimecontract.ApplyResult{Success: true, Snapshot: before}, nil
			case <-ctx.Done():
				return runtimecontract.ApplyResult{}, ctx.Err()
			}
		}}
	actor := startupIdentity("operator")
	go func() {
		_, _, err := owner.submitEffect(t.Context(), actor, effect)
		done <- err
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("effect did not enter the backend: %v", err)
	}
	if err := owner.Close(); err == nil || owner.target.owner.Load() != owner {
		t.Fatalf("in-flight operation lost ownership: %v", err)
	}
	finishEffect()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := owner.Close(); err != nil || owner.target.owner.Load() != nil {
		t.Fatalf("settled operation held target ownership: %v", err)
	}
}

type deferredDrainFixture struct {
	execution.Adapter

	drainCalls int
}

func (fixture *deferredDrainFixture) Drain(ctx context.Context, budget time.Duration) (bool, error) {
	fixture.drainCalls++
	if fixture.drainCalls == 1 {
		return false, nil
	}
	return fixture.Adapter.Drain(ctx, budget)
}

func TestRuntimeCloseKeepsAdmissionStoppedUntilACompleteDrain(t *testing.T) {
	owner, _ := emptyOwner(t)
	adapter := &deferredDrainFixture{Adapter: owner.adapter}
	owner.adapter = adapter
	if err := owner.Close(); err == nil || owner.target.owner.Load() != owner {
		t.Fatalf("incomplete drain released the target: %v", err)
	}
	if _, err := owner.Snapshot(t.Context(), startupIdentity("operator")); err == nil {
		t.Fatal("runtime accepted a read during an incomplete drain")
	} else if category, _ := fault.CategoryOf(err); category != fault.Operational {
		t.Fatalf("draining runtime returned %v", err)
	}
	if err := owner.Close(); err != nil || owner.target.owner.Load() != nil || adapter.drainCalls != 2 {
		t.Fatalf("second drain did not release ownership: %v", err)
	}
}
