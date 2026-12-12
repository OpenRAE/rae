package control

import (
	"context"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/result"
)

// faultBridge fails one mixed bridge call of the plan.
type faultBridge struct {
	plan  *faultPlan
	inner backend.MixedBridge
}

func (b faultBridge) OperationCapabilities(ctx context.Context) (binding.BackendOperationCapabilitiesV1, error) {
	if err := b.plan.fail(); err != nil {
		return binding.BackendOperationCapabilitiesV1{}, err
	}
	return b.inner.OperationCapabilities(ctx)
}

func (b faultBridge) CheckOperation(ctx context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	if err := b.plan.fail(); err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	return b.inner.CheckOperation(ctx, request)
}

func (b faultBridge) StartOperation(ctx context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	if err := b.plan.fail(); err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	return b.inner.StartOperation(ctx, request)
}

func (b faultBridge) ObserveOperation(ctx context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	if err := b.plan.fail(); err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	return b.inner.ObserveOperation(ctx, control)
}

func (b faultBridge) CancelOperation(ctx context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	if err := b.plan.fail(); err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	return b.inner.CancelOperation(ctx, control)
}

func (b faultBridge) ReconcileOperation(ctx context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	if err := b.plan.fail(); err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	return b.inner.ReconcileOperation(ctx, control)
}

func (b faultBridge) ExecutionBinding(ctx context.Context) (binding.MixedBackendExecutionBindingV1, error) {
	if err := b.plan.fail(); err != nil {
		return binding.MixedBackendExecutionBindingV1{}, err
	}
	return b.inner.ExecutionBinding(ctx)
}

func (b faultBridge) StageReports(ctx context.Context, control binding.BackendOperationControlV1) ([]binding.MixedBackendStageReportV1, error) {
	if err := b.plan.fail(); err != nil {
		return nil, err
	}
	return b.inner.StageReports(ctx, control)
}

// faultCoordinator fails one time grant of the plan.
type faultCoordinator struct {
	plan  *faultPlan
	inner backend.MixedTimeCoordinator
}

func (c faultCoordinator) Grant(ctx context.Context, request binding.BackendOperationRequestV1, state binding.TimeRuntimeStateV1) (binding.MixedBackendStageReportV1, error) {
	if err := c.plan.fail(); err != nil {
		return binding.MixedBackendStageReportV1{}, err
	}
	return c.inner.Grant(ctx, request, state)
}

// faultReader fails one stage read of the plan.
type faultReader struct {
	plan  *faultPlan
	inner backend.MixedStageReader
}

func (r faultReader) ReadStage(ctx context.Context, control binding.BackendOperationControlV1) (binding.MixedBackendStageReportV1, error) {
	if err := r.plan.fail(); err != nil {
		return binding.MixedBackendStageReportV1{}, err
	}
	return r.inner.ReadStage(ctx, control)
}

// faultEvidence fails one evidence resolution of the plan.
type faultEvidence struct {
	plan  *faultPlan
	inner result.EvidenceResolver
}

func (e faultEvidence) ValidateEffects(ctx context.Context, request binding.BackendOperationRequestV1, response binding.BackendOperationResponseV1) (bool, error) {
	if err := e.plan.fail(); err != nil {
		return false, err
	}
	return e.inner.ValidateEffects(ctx, request, response)
}

func (e faultEvidence) ResolveResult(ctx context.Context, request binding.BackendOperationRequestV1, response binding.BackendOperationResponseV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	if err := e.plan.fail(); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	return e.inner.ResolveResult(ctx, request, response, snapshot)
}

// faultTime fails one time state read of the plan.
type faultTime struct {
	backend.TimeRuntime

	plan *faultPlan
}

func (f faultTime) State(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (binding.TimeRuntimeStateV1, error) {
	if err := f.plan.fail(); err != nil {
		return binding.TimeRuntimeStateV1{}, err
	}
	return f.TimeRuntime.State(ctx, snapshot)
}

// mixedServiceFaults wraps each mixed backend service with the plan.
func mixedServiceFaults(plan *faultPlan) func(*mixedEdgeServices, *MixedRuntimeInstallation) {
	return func(_ *mixedEdgeServices, input *MixedRuntimeInstallation) {
		for id, installed := range input.Backends {
			for ref, service := range installed.Services {
				installed.Services[ref] = faultService(plan, service)
			}
			installed.Evidence = faultEvidence{plan, installed.Evidence}
			installed.Time = faultTime{installed.Time, plan}
			input.Backends[id] = installed
		}
	}
}

// faultService wraps each present port of one mixed service with the plan.
func faultService(plan *faultPlan, service MixedBackendService) MixedBackendService {
	if service.Bridge != nil {
		service.Bridge = faultBridge{plan, service.Bridge}
	}
	if service.Coordinator != nil {
		service.Coordinator = faultCoordinator{plan, service.Coordinator}
	}
	if service.Reader != nil {
		service.Reader = faultReader{plan, service.Reader}
	}
	return service
}

func TestMixedSubmissionKeepsTheRuntimeBoundaryAtEachBackendServiceFailure(t *testing.T) {
	sweepFaults(t, func(t *testing.T, plan *faultPlan) error {
		t.Helper()
		h := newMixedEdgeCase(t, mixedServiceFaults(plan))
		_, err := h.owner.Submit(t.Context(), h.identity, h.action)
		return err
	})
}

// faultParticipant fails one autonomous participant runtime call of the plan.
type faultParticipant struct {
	backend.AutonomousParticipantRuntime

	plan *faultPlan
}

func (f faultParticipant) Initialize(ctx context.Context, request runtimecontract.EpisodeInitializeRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	if err := f.plan.fail(); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	return f.AutonomousParticipantRuntime.Initialize(ctx, request, snapshot)
}

func (f faultParticipant) Reset(ctx context.Context, request runtimecontract.EpisodeResetRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	if err := f.plan.fail(); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	return f.AutonomousParticipantRuntime.Reset(ctx, request, snapshot)
}

func (f faultParticipant) AdmitAutonomousAction(ctx context.Context, request runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionApplyResult, error) {
	if err := f.plan.fail(); err != nil {
		return runtimecontract.ParticipantActionApplyResult{}, err
	}
	return f.AutonomousParticipantRuntime.AdmitAutonomousAction(ctx, request, snapshot)
}

//nolint:ireturn // The port interface fixes this result type.
func (f faultParticipant) BindAutonomousAction(ctx context.Context, action backend.AutonomousActionBinding, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionRequest, error) {
	if err := f.plan.fail(); err != nil {
		return nil, err
	}
	return f.AutonomousParticipantRuntime.BindAutonomousAction(ctx, action, snapshot)
}

// faultEpisodes fails one episode lifecycle call of the plan.
type faultEpisodes struct {
	backend.ParticipantRuntime

	plan *faultPlan
}

func (f faultEpisodes) Initialize(ctx context.Context, request runtimecontract.EpisodeInitializeRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	if err := f.plan.fail(); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	return f.ParticipantRuntime.Initialize(ctx, request, snapshot)
}

func (f faultEpisodes) Reset(ctx context.Context, request runtimecontract.EpisodeResetRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	if err := f.plan.fail(); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	return f.ParticipantRuntime.Reset(ctx, request, snapshot)
}

func TestSchedulingPassKeepsTheRuntimeBoundaryAtEachParticipantRuntimeFailure(t *testing.T) {
	for _, source := range []string{"scheduling-due.json", "resource-due.json"} {
		t.Run(source, func(t *testing.T) {
			sweepFaults(t, func(t *testing.T, plan *faultPlan) error {
				t.Helper()
				var owner *runtimeOwner
				var fixture *scheduledNativeFixture
				if source == "resource-due.json" {
					owner, fixture = resourceDueOwner(t)
				} else {
					owner, _ = emptyOwner(t)
					installScheduling(t, owner, schedulingModel(t))
					fixture = schedulingReferenceFixtureAt(t, owner, source)
				}
				owner.target.components.Participant = faultParticipant{fixture, plan}
				requireType[*startupStore](t, owner.store).snapshot.Snapshot = fixture.reference.Before
				_, err := owner.ApplyScheduling(t.Context(), startupIdentity("operator"), SchedulingRequest{Action: "run-due", IdempotencyKey: "participant-faults"})
				return err
			})
		})
	}
}

func TestSchedulingInitializeKeepsTheRuntimeBoundaryAtEachParticipantRuntimeFailure(t *testing.T) {
	sweepFaults(t, func(t *testing.T, plan *faultPlan) error {
		t.Helper()
		owner, _, _ := initializedSchedulingOwner(t)
		owner.target.components.Participant = faultEpisodes{owner.target.components.Participant, plan}
		_, err := owner.ApplyScheduling(t.Context(), startupIdentity("operator"), SchedulingRequest{Action: "initialize", IdempotencyKey: "initialize-faults"})
		return err
	})
}

func TestSchedulingClockResetKeepsTheRuntimeBoundaryAtEachParticipantRuntimeFailure(t *testing.T) {
	// ApplyScheduling makes the reset error value-free, as the scenario does here.
	sweepFaults(t, func(t *testing.T, plan *faultPlan) error {
		t.Helper()
		owner, ref := resetOwner(t)
		owner.target.components.Participant = faultEpisodes{owner.target.components.Participant, plan}
		_, err := owner.resetSchedulingClock(t.Context(), ref.Before, ref.Clock, true)
		return valueFreeError(err)
	})
}
