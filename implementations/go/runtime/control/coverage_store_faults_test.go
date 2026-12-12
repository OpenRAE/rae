package control

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// injectedSecret is foreign text that a store or port failure carries. A
// runtime entry point must not return it.
const injectedSecret = "injected failure for ledger tenant-9"

// faultPlan counts the calls of the wrapped store and ports. It fails only
// the call with the number failAt.
type faultPlan struct {
	mutex  sync.Mutex
	failAt int
	calls  int
	hit    bool
}

func (plan *faultPlan) fail() error {
	plan.mutex.Lock()
	defer plan.mutex.Unlock()
	plan.calls++
	if plan.calls != plan.failAt {
		return nil
	}
	plan.hit = true
	return errors.New(injectedSecret)
}

func (plan *faultPlan) injected() bool {
	plan.mutex.Lock()
	defer plan.mutex.Unlock()
	return plan.hit
}

// faultStore fails one store call of its plan. Capabilities, Identity and
// Close do not fail.
type faultStore struct {
	provider.AtomicStore

	plan *faultPlan
}

func (s faultStore) AdmitRuntime(ctx context.Context, target, run string) error {
	if err := s.plan.fail(); err != nil {
		return err
	}
	return s.AtomicStore.AdmitRuntime(ctx, target, run)
}

func (s faultStore) LoadSnapshot(ctx context.Context) (binding.RuntimeSnapshotV1, error) {
	if err := s.plan.fail(); err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	return s.AtomicStore.LoadSnapshot(ctx)
}

func (s faultStore) LoadSnapshotState(ctx context.Context) (provider.SnapshotState, error) {
	if err := s.plan.fail(); err != nil {
		return provider.SnapshotState{}, err
	}
	return s.AtomicStore.LoadSnapshotState(ctx)
}

func (s faultStore) SaveSnapshot(ctx context.Context, snapshot binding.RuntimeSnapshotV1, expected int64) (provider.SnapshotState, error) {
	if err := s.plan.fail(); err != nil {
		return provider.SnapshotState{}, err
	}
	return s.AtomicStore.SaveSnapshot(ctx, snapshot, expected)
}

func (s faultStore) LoadRecords(ctx context.Context) (map[string]provider.OperationRecord, error) {
	if err := s.plan.fail(); err != nil {
		return nil, err
	}
	return s.AtomicStore.LoadRecords(ctx)
}

func (s faultStore) SaveRecord(ctx context.Context, record provider.OperationRecord) error {
	if err := s.plan.fail(); err != nil {
		return err
	}
	return s.AtomicStore.SaveRecord(ctx, record)
}

//nolint:ireturn // The port interface fixes this result type.
func (s faultStore) FindByIdempotency(ctx context.Context, key string, scope *provider.OperationAdmissionContext) (provider.OperationRecord, error) {
	if err := s.plan.fail(); err != nil {
		return nil, err
	}
	return s.AtomicStore.FindByIdempotency(ctx, key, scope)
}

func (s faultStore) AppendAudit(ctx context.Context, event provider.AuditEvent) error {
	if err := s.plan.fail(); err != nil {
		return err
	}
	return s.AtomicStore.AppendAudit(ctx, event)
}

func (s faultStore) ReadAudit(ctx context.Context) ([]provider.AuditEvent, error) {
	if err := s.plan.fail(); err != nil {
		return nil, err
	}
	return s.AtomicStore.ReadAudit(ctx)
}

func (s faultStore) CommitControlTransition(ctx context.Context, transition provider.Transition) (provider.SnapshotState, error) {
	if err := s.plan.fail(); err != nil {
		return provider.SnapshotState{}, err
	}
	return s.AtomicStore.CommitControlTransition(ctx, transition)
}

func (s faultStore) CommitParticipantTransition(ctx context.Context, transition provider.Transition) (provider.SnapshotState, error) {
	if err := s.plan.fail(); err != nil {
		return provider.SnapshotState{}, err
	}
	return s.AtomicStore.CommitParticipantTransition(ctx, transition)
}

//nolint:ireturn // The port interface fixes this result type.
func (s faultStore) ClaimRecord(ctx context.Context, candidate provider.OperationRecord, options provider.ClaimOptions) (provider.OperationRecord, error) {
	if err := s.plan.fail(); err != nil {
		return nil, err
	}
	return s.AtomicStore.ClaimRecord(ctx, candidate, options)
}

func (s faultStore) CommitTerminalOperation(ctx context.Context, commit provider.TerminalCommit) (provider.SnapshotState, error) {
	if err := s.plan.fail(); err != nil {
		return provider.SnapshotState{}, err
	}
	return s.AtomicStore.CommitTerminalOperation(ctx, commit)
}

func (s faultStore) CommitInvocationTransition(ctx context.Context, expected, record provider.OperationRecord, event provider.AuditEvent) (provider.SnapshotState, error) {
	if err := s.plan.fail(); err != nil {
		return provider.SnapshotState{}, err
	}
	return s.AtomicStore.CommitInvocationTransition(ctx, expected, record, event)
}

func (s faultStore) AdmitExecutionGeneration(ctx context.Context) (int64, error) {
	if err := s.plan.fail(); err != nil {
		return 0, err
	}
	return s.AtomicStore.AdmitExecutionGeneration(ctx)
}

func (s faultStore) EffectAdmissionStopped(ctx context.Context) (bool, error) {
	if err := s.plan.fail(); err != nil {
		return false, err
	}
	return s.AtomicStore.EffectAdmissionStopped(ctx)
}

func (s faultStore) StopEffectAdmission(ctx context.Context, event provider.AuditEvent) error {
	if err := s.plan.fail(); err != nil {
		return err
	}
	return s.AtomicStore.StopEffectAdmission(ctx, event)
}

func (s faultStore) LoadRuntimeDecisions(ctx context.Context) ([]provider.RuntimeDecision, error) {
	if err := s.plan.fail(); err != nil {
		return nil, err
	}
	return s.AtomicStore.LoadRuntimeDecisions(ctx)
}

func (s faultStore) ClaimRuntimeDecision(ctx context.Context, candidate provider.RuntimeDecision) (bool, error) {
	if err := s.plan.fail(); err != nil {
		return false, err
	}
	return s.AtomicStore.ClaimRuntimeDecision(ctx, candidate)
}

// faultAuthority fails one authorization of its plan.
type faultAuthority struct {
	Authority

	plan *faultPlan
}

func (a faultAuthority) Authorize(ctx context.Context, identity Identity, action, target string) error {
	if err := a.plan.fail(); err != nil {
		return err
	}
	return a.Authority.Authorize(ctx, identity, action, target)
}

// injectFaults routes the store and authority calls of the owner through
// one plan.
func injectFaults(owner *runtimeOwner, plan *faultPlan) {
	owner.store = faultStore{AtomicStore: owner.store, plan: plan}
	owner.authority = faultAuthority{Authority: owner.authority, plan: plan}
}

func sweepFaults(t *testing.T, scenario func(t *testing.T, plan *faultPlan) error) {
	t.Helper()
	const limit = 400
	for failAt := 1; failAt <= limit; failAt++ {
		plan := &faultPlan{failAt: failAt}
		err := scenario(t, plan)
		if !plan.injected() {
			if failAt == 1 {
				t.Fatal("the scenario made no store or authority call")
			}
			return
		}
		requireRuntimeBoundary(t, failAt, err)
	}
	t.Fatalf("the scenario made more than %d calls", limit)
}

func requireRuntimeBoundary(t *testing.T, failAt int, err error) {
	t.Helper()
	if err == nil {
		return
	}
	if strings.Contains(err.Error(), injectedSecret) {
		t.Fatalf("call %d: the runtime returned the foreign failure text: %v", failAt, err)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return
	}
	//nolint:errorlint // The boundary returns the runtime fault itself, not a wrapper.
	if known, ok := errors.AsType[*fault.Error](err); !ok || error(known) != err {
		t.Fatalf("call %d: the runtime returned a foreign error type %T", failAt, err)
	}
}

func TestSchedulingRunDueKeepsTheRuntimeBoundaryAtEachStoreAndAuthorityFailure(t *testing.T) {
	sweepFaults(t, func(t *testing.T, plan *faultPlan) error {
		t.Helper()
		owner, store := emptyOwner(t)
		installed, err := NewSchedulingBinding(schedulingModel(t))
		if err != nil {
			t.Fatal(err)
		}
		owner.scheduling = requireType[*schedulingInstallation](t, installed)
		fixture := schedulingReferenceFixture(t, owner)
		owner.target.components.Participant = fixture
		store.snapshot.Snapshot = fixture.reference.Before
		owner.store = &schedulingCheckpointStore{startupStore: store}
		injectFaults(owner, plan)
		_, err = owner.ApplyScheduling(t.Context(), startupIdentity("operator"), SchedulingRequest{Action: "run-due", IdempotencyKey: "fault-sweep"})
		return err
	})
}

func TestDeliveryToolFlowKeepsTheRuntimeBoundaryAtEachStoreAndAuthorityFailure(t *testing.T) {
	sweepFaults(t, func(t *testing.T, plan *faultPlan) error {
		t.Helper()
		var rig *deliveryToolRig
		rig = newDeliveryToolRig(t, func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
			if _, err := admitDispatchAndComplete(ctx, t, rig, port); err != nil {
				return deliveryOutcome("failed"), err
			}
			return deliveryOutcome("succeeded"), nil
		})
		injectFaults(rig.owner, plan)
		_, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request)
		return err
	})
}

func TestMixedSubmissionKeepsTheRuntimeBoundaryAtEachStoreAndAuthorityFailure(t *testing.T) {
	sweepFaults(t, func(t *testing.T, plan *faultPlan) error {
		t.Helper()
		h := newMixedEdgeCase(t)
		injectFaults(h.owner, plan)
		_, err := h.owner.Submit(t.Context(), h.identity, h.action)
		return err
	})
}

func TestParticipantOutcomeKeepsTheRuntimeBoundaryAtEachStoreAndAuthorityFailure(t *testing.T) {
	reference := loadOutcomeReference(t)
	item := reference.Cases[0]
	sweepFaults(t, func(t *testing.T, plan *faultPlan) error {
		t.Helper()
		owner := outcomeOwner(t, outcomeModel(t, reference.Scenario), outcomeSnapshot(t, item.Snapshot))
		injectFaults(owner, plan)
		_, err := owner.RecordParticipantOutcome(t.Context(), outcomeIdentity(item.Request.Participant), item.request(1))
		return err
	})
}

func TestConcurrentSchedulingKeepsTheRuntimeBoundaryAtEachStoreAndAuthorityFailure(t *testing.T) {
	sweepFaults(t, func(t *testing.T, plan *faultPlan) error {
		t.Helper()
		owner, _, _, _ := concurrentStoreOwner(t)
		injectFaults(owner, plan)
		_, err := owner.ApplyScheduling(t.Context(), startupIdentity("operator"), SchedulingRequest{Action: "run-due", IdempotencyKey: "concurrent-faults"})
		return err
	})
}

func TestResourceSchedulingKeepsTheRuntimeBoundaryAtEachStoreAndAuthorityFailure(t *testing.T) {
	sweepFaults(t, func(t *testing.T, plan *faultPlan) error {
		t.Helper()
		owner := schedulingOwnerForSource(t, "resource-reference.sdl.yaml")
		fixture := schedulingReferenceFixtureAt(t, owner, "resource-due.json")
		owner.target.components.Participant = fixture
		requireType[*startupStore](t, owner.store).snapshot.Snapshot = fixture.reference.Before
		injectFaults(owner, plan)
		_, err := owner.ApplyScheduling(t.Context(), startupIdentity("operator"), SchedulingRequest{Action: "run-due", IdempotencyKey: "resource-faults"})
		return err
	})
}

func TestExecutionStateReadKeepsTheRuntimeBoundaryAtEachStoreAndAuthorityFailure(t *testing.T) {
	sweepFaults(t, func(t *testing.T, plan *faultPlan) error {
		t.Helper()
		owner, store := emptyOwner(t)
		component, _ := installExecutionServiceFixture(t, owner, &store.snapshot.Snapshot)
		component.after = component.before
		injectFaults(owner, plan)
		_, _, err := owner.ParticipantExecutionState(t.Context(), startupIdentity("operator"), executionFixtureScope)
		return err
	})
}

func TestMixedPhaseChangesKeepTheRuntimeBoundaryAtEachStoreAndAuthorityFailure(t *testing.T) {
	sweepFaults(t, func(t *testing.T, plan *faultPlan) error {
		t.Helper()
		owner, _ := mixedStagedOwner(t, mixedEvaluatorFunc(permitMixedTransition))
		injectFaults(owner, plan)
		actor := startupIdentity("operator")
		if _, err := owner.ApplyMixedRuntime(t.Context(), actor, MixedRuntimeRequest{Action: "activate", IdempotencyKey: "activate"}); err != nil {
			return err
		}
		_, err := owner.ApplyMixedRuntime(t.Context(), actor, MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "advance"})
		return err
	})
}

func TestBackendAbsenceKeepsTheRuntimeBoundaryAtEachStoreAndAuthorityFailure(t *testing.T) {
	sweepFaults(t, func(t *testing.T, plan *faultPlan) error {
		t.Helper()
		c := newAbsenceCase(t)
		c.backend.effect = "absent"
		c.reconcile(t, "absent")
		injectFaults(c.owner, plan)
		_, err := c.owner.ResolveBackendAbsence(t.Context(), c.actor, c.parent, "absent", "verified-proof")
		return err
	})
}

func TestInjectDeliveryKeepsTheRuntimeBoundaryAtEachStoreAndAuthorityFailure(t *testing.T) {
	sweepFaults(t, func(t *testing.T, plan *faultPlan) error {
		t.Helper()
		owner, store, runtimePlan := plannerRuntimeConfigured(t, directedDeliverySource(t), func(manifest *binding.BackendManifestV2, components *Components, _ *planning.Options) {
			configureDirectedDeliveryPlanner(t, manifest, components)
		})
		actor := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{directedParticipant, directedAudience}}}
		world := submitDirectedWorldFixture(t, owner, store, runtimePlan, actor)
		application, _, _ := installScheduledDeliveryFixture(t, owner, store, runtimePlan, actor, world)
		injectFaults(owner, plan)
		receipt, err := owner.DeliverParticipantInject(t.Context(), actor, application)
		if err != nil {
			return err
		}
		id, _ := receipt.OperationId.Value()
		_, err = owner.InjectDelivery(t.Context(), actor, id)
		return err
	})
}

func TestClockDriverFailureKeepsTheRuntimeBoundaryAtEachStoreAndAuthorityFailure(t *testing.T) {
	// DriveClocks makes the failure commit error value-free, as the scenario
	// does here.
	sweepFaults(t, func(t *testing.T, plan *faultPlan) error {
		t.Helper()
		rig := newDriverRig(t, "real_time", exhaustedAfterFirstAction(t))
		injectFaults(rig.owner, plan)
		_, err := rig.owner.tryClockDriverFailure(t.Context(), startupIdentity("operator"))
		return valueFreeError(err)
	})
}

func TestClockDriverFailureWaitsForTheEffectInFlight(t *testing.T) {
	rig := newDriverRig(t, "real_time", exhaustedAfterFirstAction(t))
	rig.owner.inFlight = true
	done, err := rig.owner.tryClockDriverFailure(t.Context(), startupIdentity("operator"))
	if done || err != nil || len(rig.store.records) != 0 {
		t.Fatalf("done=%v err=%v records=%d", done, err, len(rig.store.records))
	}
	rig.owner.inFlight = false
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	rig.owner.inFlight = true
	if err = rig.owner.commitClockDriverFailure(ctx, startupIdentity("operator"), newStepPacer()); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled wait returned %v", err)
	}
	rig.owner.inFlight = false
}
