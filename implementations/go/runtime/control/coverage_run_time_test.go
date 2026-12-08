package control

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type failingClockRuntime struct {
	testTimeRuntime

	calls int
}

func (runtime *failingClockRuntime) State(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (binding.TimeRuntimeStateV1, error) {
	runtime.calls++
	return runtime.testTimeRuntime.State(ctx, snapshot)
}

func (runtime *failingClockRuntime) Pause(context.Context, string, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	runtime.calls++
	return runtimecontract.ApplyResult{}, errors.New("clock owner stopped responding")
}

func TestRuntimeClockAdmissionPrecedesBackendCalls(t *testing.T) {
	unavailable := errors.New("clock state ledger unavailable")
	for _, row := range []struct {
		name     string
		decorate func(*runtimeOwner, *startupStore) error
		want     error
		category fault.Category
	}{
		{name: "unauthorized actor", decorate: func(owner *runtimeOwner, _ *startupStore) error {
			owner.authority = &admissionBoundaryAuthority{}
			return nil
		}, category: fault.Authorization},
		{name: "no backend owner", decorate: func(owner *runtimeOwner, _ *startupStore) error {
			owner.target.components.Time = nil
			return nil
		}, category: fault.Conflict},
		{name: "unavailable ledger", decorate: func(owner *runtimeOwner, store *startupStore) error {
			owner.store = unavailableSnapshotStore{store, unavailable}
			return nil
		}, want: unavailable},
		{name: "uninitialized", category: fault.Conflict},
		{name: "invalid committed clock evidence", decorate: func(_ *runtimeOwner, store *startupStore) error {
			return setField(&store.snapshot.Snapshot.TimeModelState, json.RawMessage(`{"schema_version":"time-runtime-state/v1","clocks":{}}`))
		}, category: fault.EvidenceIntegrity},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner, store := emptyOwner(t)
			runtime := &failingClockRuntime{}
			owner.target.components.Time = runtime
			if row.decorate != nil {
				if err := row.decorate(owner, store); err != nil {
					t.Fatal(err)
				}
			}
			verifyClockAdmissionRefusal(t, owner, store, runtime, row.want, row.category)
		})
	}
}

func verifyClockAdmissionRefusal(t *testing.T, owner *runtimeOwner, store *startupStore, runtime *failingClockRuntime, want error, wantCategory fault.Category) {
	t.Helper()
	before := store.snapshot
	actor := startupIdentity("operator")
	_, readErr := owner.ReadTime(t.Context(), actor)
	_, applyErr := owner.ApplyTime(t.Context(), actor, TimeRequest{Action: PauseTime, Clock: "time.clock.logical"})
	for _, err := range []error{readErr, applyErr} {
		category := categoryOfRunError(err)
		if want != nil && !errors.Is(err, want) || want == nil && category != wantCategory {
			t.Fatalf("time admission error = %v, want %v or category %v", err, want, wantCategory)
		}
	}
	if runtime.calls != 0 || !sameWire(store.snapshot, before) || len(store.records) != 0 {
		t.Fatal("a refused request reached the clock backend or changed retained state")
	}
}

func TestRuntimeTimeWriteDistinguishesUnknownClockFromUncertainBackend(t *testing.T) {
	owner, store := emptyOwner(t)
	installReferenceTimeState(t, &store.snapshot.Snapshot)
	runtime := &failingClockRuntime{}
	owner.target.components.Time = runtime
	before := store.snapshot
	actor := startupIdentity("operator")
	unknown := TimeRequest{Action: PauseTime, Clock: "time.clock.other"}
	if _, err := owner.ApplyTime(t.Context(), actor, unknown); categoryOfRunError(err) != fault.Conflict || runtime.calls != 0 {
		t.Fatalf("unknown clock reached the backend: %v", err)
	}
	request := TimeRequest{Action: PauseTime, Clock: "time.clock.logical"}
	if _, err := owner.ApplyTime(t.Context(), actor, request); categoryOfRunError(err) != fault.EvidenceIntegrity {
		t.Fatalf("ambiguous response did not fail as evidence: %v", err)
	}
	if len(store.records) != 1 || runtime.calls != 1 || !sameWire(store.snapshot, before) {
		t.Fatal("the runtime published an uncertain time effect or failed to retain its claim")
	}
	for _, record := range store.records {
		if state, _ := record.Status().State.Value(); state != stateIndeterminate {
			t.Fatalf("expected indeterminate record, got %q", state)
		}
	}
}

func TestRuntimeTimeEffectCannotRewriteClockDeclarations(t *testing.T) {
	owner, store := emptyOwner(t)
	installReferenceTimeState(t, &store.snapshot.Snapshot)
	const clock = "time.clock.logical"
	request := TimeRequest{Action: PauseTime, Clock: clock}
	fixture := &clockTransitionFixture{want: request, lifecycle: statePaused}
	before := store.snapshot.Snapshot
	expected, err := owner.timeState(before)
	if err != nil {
		t.Fatal(err)
	}
	outcome, err := fixture.Pause(t.Context(), clock, before)
	if err != nil || !owner.validTimeSuccess(request, before, outcome.Snapshot, expected) {
		t.Fatalf("reference time step was refused: %v", err)
	}
	for _, row := range []struct {
		name   string
		mutate func(*binding.RuntimeSnapshotV1) error
	}{
		{name: "lost clock evidence", mutate: func(snapshot *binding.RuntimeSnapshotV1) error {
			snapshot.TimeModelState = binding.Field[json.RawMessage]{}
			return nil
		}},
		{name: "unrelated snapshot page", mutate: func(snapshot *binding.RuntimeSnapshotV1) error {
			return setField(&snapshot.Metadata, map[string]string{"unrelated": "changed"})
		}},
		{name: "different declaration", mutate: func(snapshot *binding.RuntimeSnapshotV1) error {
			return replaceRuntimeClockDeclaration(owner, snapshot)
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			candidate, err := isolatedSnapshot(outcome.Snapshot)
			if err != nil {
				t.Fatal(err)
			}
			if err := row.mutate(&candidate); err != nil {
				t.Fatal(err)
			}
			if owner.validTimeSuccess(request, before, candidate, expected) {
				t.Fatal("a time response exceeded its clock authority")
			}
		})
	}
}

func replaceRuntimeClockDeclaration(owner *runtimeOwner, snapshot *binding.RuntimeSnapshotV1) error {
	state, err := owner.timeState(*snapshot)
	if err != nil {
		return err
	}
	if err = setField(&state.DeclarationDigest, digest.SHA256([]byte("other declaration"))); err != nil {
		return err
	}
	return setField(&snapshot.TimeModelState, state)
}

func TestRuntimeTimeApplyRequiresFreshOwnershipAtClaim(t *testing.T) {
	owner, store := emptyOwner(t)
	installReferenceTimeState(t, &store.snapshot.Snapshot)
	runtime := &failingClockRuntime{}
	owner.target.components.Time = runtime
	store.stopped = true
	_, err := owner.ApplyTime(t.Context(), startupIdentity("operator"), TimeRequest{Action: PauseTime, Clock: "time.clock.logical"})
	if !errors.Is(err, provider.ErrAdmissionStopped) || runtime.calls != 0 || len(store.records) != 0 {
		t.Fatalf("a stopped runtime admitted a clock mutation: %v", err)
	}
}

func categoryOfRunError(err error) fault.Category {
	category, _ := fault.CategoryOf(err)
	return category
}
