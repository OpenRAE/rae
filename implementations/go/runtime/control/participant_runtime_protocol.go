package control

import (
	"context"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/runtime/result"
)

// SchedulingRequest names one scheduling action on one participant clock.
type SchedulingRequest struct {
	Action, ClockAddress, IdempotencyKey string
}

// Pacer supplies monotonic time to the participant clock driver.
type Pacer interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

// SchedulingService schedules and runs participant work on the committed runtime cut.
type SchedulingService interface {
	ApplyScheduling(ctx context.Context, identity Identity, request SchedulingRequest) (binding.OperationReceiptV1, error)
	// DriveClocks advances wall-paced runtime clocks to each participant cadence and runs due work.
	// It blocks until ctx ends or the driver fails. A failure stops admission and is retained.
	DriveClocks(ctx context.Context, identity Identity, pacer Pacer) error
}

// MixedRuntimeBinding is an admitted mixed runtime installation for one exact plan.
type MixedRuntimeBinding interface{ mixedRuntimeBinding() }

// MixedTransitionEvaluation is the result of one mixed phase transition evaluation.
type MixedTransitionEvaluation struct {
	Permitted                    bool
	Attempts                     int
	OrderRef                     string
	EvidenceRefs, ProvenanceRefs []string
}

// MixedTransitionEvaluator evaluates one mixed phase transition against a runtime snapshot.
type MixedTransitionEvaluator interface {
	EvaluateMixedTransition(ctx context.Context, transitionID string, snapshot binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error)
}

// MixedRuntimeInstallation names the plan, profile, components, backends, and evaluators of a mixed runtime.
type MixedRuntimeInstallation struct {
	Plan        binding.AdmittedTrialPlanV1
	PlanEntryID string
	Profile     validation.Value
	Context     admission.MixedCompositionContext
	Components  map[string]Target
	Manifests   map[string]binding.BackendManifestV2
	Backends    map[string]MixedBackendInstallation
	Transitions map[string]MixedTransitionEvaluator
}

// MixedRuntimeRequest names one mixed runtime action on one transition.
type MixedRuntimeRequest struct {
	Action, TransitionID, IdempotencyKey string
}

// MixedRuntimeService applies mixed runtime actions on the committed runtime cut.
type MixedRuntimeService interface {
	ApplyMixedRuntime(ctx context.Context, identity Identity, request MixedRuntimeRequest) (binding.OperationReceiptV1, error)
}

// MixedServiceIdentity is the authenticated identity of one mixed backend service.
type MixedServiceIdentity struct{ Reference, Version, Digest string }

// MixedBackendService carries one service identity, its declared contracts, and exactly one installed role.
type MixedBackendService struct {
	Identity          MixedServiceIdentity
	DeclaredContracts []string
	Bridge            backend.MixedBridge
	Coordinator       backend.MixedTimeCoordinator
	Reader            backend.MixedStageReader
}

// MixedBackendInstallation names the execution binding, services, time readback, and evidence resolver of one mixed backend.
type MixedBackendInstallation struct {
	Binding  binding.MixedBackendExecutionBindingV1
	Services map[string]MixedBackendService
	Time     backend.TimeRuntime
	Evidence result.EvidenceResolver
}
