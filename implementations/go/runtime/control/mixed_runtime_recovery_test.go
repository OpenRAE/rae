package control

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// testdata/mixed-dispatch-staged.json is the Python _runtime_staged_profile
// with the Go governed action binding (generator gen/dispatch_staged.py).
const mixedDispatchStagedFixture = "mixed-dispatch-staged.json"

type mixedBlockingRuntime struct {
	*mixedCountingRuntime

	started, release chan struct{}
}

func (r *mixedBlockingRuntime) AdmitAction(ctx context.Context, request runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	close(r.started)
	<-r.release
	return r.mixedCountingRuntime.AdmitAction(ctx, request, snapshot)
}

// mixedConflict reports the conflict class that Python raises as ConflictError.
func mixedConflict(err error) bool {
	category, ok := fault.CategoryOf(err)
	return errors.Is(err, provider.ErrConflict) || ok && category == fault.Conflict
}

func mixedPhaseID(t *testing.T, owner *runtimeOwner) any {
	t.Helper()
	state, err := owner.loadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	current, err := owner.mixedRuntime.state(state.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return current["phase_id"]
}

// test_phase_progression_rejects_an_outstanding_mixed_effect. The Go store
// lease admits one owner for a target, so the second advance uses the owner
// of the outstanding action.
func TestMixedPhaseProgressionRejectsAnOutstandingMixedEffect(t *testing.T) {
	c := newMixedDispatchCase(t, mixedDispatchStagedFixture, nil, true)
	second := c.owner
	blocking := &mixedBlockingRuntime{mixedCountingRuntime: c.runtime, started: make(chan struct{}), release: make(chan struct{})}
	c.owner.mixedRuntime.components[mixedDispatchComponentID].components.Participant = blocking
	type outcome struct {
		receipt binding.OperationReceiptV1
		err     error
	}
	done := make(chan outcome, 1)
	go func() {
		receipt, err := c.owner.Submit(context.WithoutCancel(t.Context()), c.identity, c.action)
		done <- outcome{receipt, err}
	}()
	<-blocking.started
	_, err := second.ApplyMixedRuntime(t.Context(), startupIdentity("operator"),
		MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "blocked-advance"})
	phase := mixedPhaseID(t, second)
	close(blocking.release)
	first := <-done
	if !mixedConflict(err) || c.evaluations.Load() != 0 || phase != "phase.sim" {
		t.Fatalf("advance err=%v evaluations=%d phase=%v", err, c.evaluations.Load(), phase)
	}
	if first.err != nil {
		t.Fatal(first.err)
	}
	if state := mixedOperationState(t, c.owner, first.receipt); state != stateSucceeded {
		t.Fatalf("outstanding action = %s", state)
	}
}

// test_action_dispatch_commits_exact_provider_cut_before_effect
// (mixed_recovery_target part).
func TestMixedRecoveryTargetUsesTheAttemptComponent(t *testing.T) {
	c := newMixedDispatchCase(t, mixedDispatchFixture, nil, false)
	initialize, err := c.initialize(t, c.identity, "mixed-initialize")
	if err != nil {
		t.Fatal(err)
	}
	state, err := c.owner.loadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := initialize.OperationId.Value()
	if target := c.owner.mixedRecoveryTarget(state.Snapshot, id); target == nil || target != c.owner.mixedRuntime.components[mixedDispatchComponentID] {
		t.Fatal("the recovery target is not the component of the attempt fact")
	}
	if c.owner.mixedRecoveryTarget(state.Snapshot, "unknown-operation") != nil {
		t.Fatal("an operation without an attempt fact has a recovery target")
	}
}

// test_interrupted_native_handoff_retains_uncertain_owner_on_restart.
func TestMixedInterruptedNativeHandoffRetainsUncertainOwnerOnRestart(t *testing.T) {
	owner, store, services := newMixedHandoffCase(t, "committed", nil)
	var crashed *startupStore
	services.crash = func() {
		// The durable cut at the bridge start is the state after a crash.
		crashed = pendingStore(t, "running")
		crashed.records, crashed.snapshot, crashed.run = maps.Clone(store.records), store.snapshot, store.run
	}
	receipt := advanceMixedHandoff(t, owner)
	id, _ := receipt.OperationId.Value()
	if crashed == nil {
		t.Fatal("the handoff never started")
	}
	if state, _ := crashed.records[id].Status().State.Value(); state != stateRunning {
		t.Fatalf("interrupted handoff = %s", state)
	}
	restarted, err := newRuntimeOwner(t.Context(), &runtimeTarget{name: "stub"}, Options{
		Profile: profile.P1, Store: &executionGenerationStore{startupStore: crashed, generation: 2}, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock,
		RunScope: crashed.run, MixedRuntime: owner.mixedRuntime,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := restarted.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	status, err := restarted.Operation(t.Context(), startupIdentity("operator"), id)
	if err != nil {
		t.Fatal(err)
	}
	if state, _ := status.State.Value(); string(state) != stateIndeterminate || mixedPhaseID(t, restarted) != "phase.sim" {
		t.Fatalf("restart state=%s phase=%v", state, mixedPhaseID(t, restarted))
	}
	if _, err = restarted.ResolveIndeterminateOperation(t.Context(), startupIdentity("operator"), ResolutionRequest{
		OperationID: id, IdempotencyKey: "accept-handoff", Disposition: AcceptCurrentSnapshot,
	}); err == nil {
		t.Fatal("generic resolution released an unproved mixed handoff")
	}
	if _, err = restarted.ApplyMixedRuntime(t.Context(), startupIdentity("operator"),
		MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "after-restart"}); !mixedConflict(err) {
		t.Fatalf("advance over an unresolved mixed handoff: %v", err)
	}
	if services.starts != 1 || mixedPhaseID(t, restarted) != "phase.sim" {
		t.Fatalf("restart reinvoked the bridge: %d starts", services.starts)
	}
}
