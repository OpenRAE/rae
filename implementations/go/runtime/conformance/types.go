package conformance

import (
	"context"
	"io/fs"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/conformance/realization"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

// Runner combines portable contract checks with finite probes through the real runtime.
type Runner struct {
	checker *conformance.Checker
	version string
}

// Target supplies typed backend construction inputs for instrumentation before admission.
type Target struct {
	Name       string
	Manifest   backend.Manifest
	Components control.Components
	Providers  control.TargetOptions
}

// TargetOptions selects the corpus, explicit runtime authority and optional probe families.
type TargetOptions struct {
	Profile            string
	Fixtures, Profiles fs.FS
	ReferenceSource    []byte
	Runtime            control.Options
	Identity           control.Identity
	Realization        realization.Harness
	Basis              conformance.ExecutionBasis
	Envelope           *binding.RealizationEnvelopeV1
	ObserverVersion    string
	NativeConformance  bool
	Policy             PolicyHarness
	Opacity            OpacityHarness
	Modular            ModularHarness
	ModularSelection   *ModularSelection
	EpisodeModel       processor.RuntimeModel
	EpisodeSnapshot    *binding.RuntimeSnapshotV1
}

// ActionInput carries one typed action, crossing evidence and idempotency key.
type ActionInput struct {
	Request  runtimecontract.ParticipantActionRequest
	Evidence *control.CrossingEvidence
	Key      string
}

// PolicyCase supplies policy inputs and a finite expectation; the runner measures effects.
type PolicyCase struct {
	Obligation, Feature, Expectation, Operation string
	Binding                                     conformance.ParticipantPolicyBinding
	Runtime                                     control.Options
	Identity                                    control.Identity
	Participant, Episode, Key                   string
	Action                                      ActionInput
	Control                                     admission.Fragment
	Evidence                                    *control.CrossingEvidence
	Setup                                       []ActionInput
	ExpectAudit                                 bool
}

// PolicyHarness supplies trusted policy inputs without supplying execution measurements.
type PolicyHarness interface {
	Cases(ctx context.Context, target Target) ([]PolicyCase, string, error)
}

// OpacityPoint binds one named possible point to its trusted crossing resolver.
type OpacityPoint struct {
	Reference string
	Resolver  control.CrossingResolver
}

// OpacityCase selects two points and the exact governed opacity profile for a finite probe.
type OpacityCase struct {
	Name, ProfileID, ProfileRevision, ProfileDigest string
	Points                                          [2]OpacityPoint
	Participant, Episode, Key, EnvironmentDigest    string
	Runtime                                         control.Options
	Identity                                        control.Identity
	Action                                          ActionInput
	Evidence                                        *control.CrossingEvidence
	EvidenceRefs, Limitations, ExplicitNonClaims    []string
}

// OpacityReadbackRequest binds an independent state collection to a fresh runner nonce.
type OpacityReadbackRequest struct{ CollectionID, CaseName, PointRef, Phase string }

// OpacityReadback returns the requested collection identity and independently read state digest.
type OpacityReadback struct {
	Request                OpacityReadbackRequest
	SourceRef, StateDigest string
}

// OpacityObservation is the harness's reported closed observation transcript for comparison.
type OpacityObservation struct {
	Decision, Failure, ActionAvailability, Delivery, Omission, Retry string
	LogicalTiming, LogicalOrder, PolicyReleaseEffect, ExternalEffect string
	PayloadReleased                                                  bool
}

// OpacityHarness supplies finite inputs, reported transcripts and independently bound readbacks.
type OpacityHarness interface {
	Cases(ctx context.Context, target Target) ([]OpacityCase, string, error)
	ReportedObservation(ctx context.Context, target Target, probe OpacityCase, pointRef string) (OpacityObservation, error)
	BackendReadback(ctx context.Context, target Target, probe OpacityCase, request OpacityReadbackRequest) (OpacityReadback, error)
}

// ControlInput carries one participant control intent and its crossing evidence.
type ControlInput struct {
	Participant string
	Intent      admission.Fragment
	Evidence    *control.CrossingEvidence
	Key         string
}

// ProjectionInput selects one participant status projection under its admitted view scope.
type ProjectionInput struct {
	Participant string
	Scope       control.ParticipantViewScope
}

// ModularStep selects exactly one typed runtime operation or durable reopen.
type ModularStep struct {
	Action                *ActionInput
	Selection             *control.ParticipantSelectionRequest
	DecisionResolver      control.ParticipantDecisionResolver
	Control               *ControlInput
	Dispatch              string
	Projection            *ProjectionInput
	Inject                *binding.InjectTriggerRequestV1
	Provisioning          *planning.ExecutionPlan
	Resolve               *control.ResolutionRequest
	Reopen, ExpectRefusal bool
	Prepare               func(ctx context.Context, plane control.ControlPlane, receipts []binding.OperationReceiptV1) (ModularStep, error)
}

// ModularCase supplies construction inputs, ordered steps and independent effect observations.
type ModularCase struct {
	Installation                           *control.ControlInstallation
	Name, Obligation, Participant, Episode string
	Runtime                                control.Options
	Identity                               control.Identity
	Steps                                  []ModularStep
	ExpectedCompositions                   []string
	ExpectedCalls                          map[string]int
	ExpectedEffects                        map[string]string
	Observe                                func(ctx context.Context, plane control.ControlPlane) ([]conformance.ModularOwnerObservation, error)
	Cleanup                                func(ctx context.Context) ([]string, error)
}

// ModularHarness supplies trusted finite modular cases; it supplies no measured verdict.
type ModularHarness interface {
	Cases(ctx context.Context, target Target) ([]ModularCase, error)
}

// ModularSelection selects the obligation and effect subset and optional private store parent.
type ModularSelection struct {
	Obligations, EffectKinds []string
	StoreRoot                string
}

// MixedRequest requests fresh configuration, a specified time cut or a durable reopen.
type MixedRequest struct {
	CaseID, Subject, CollectionID, RestartOf string
	TimeState                                *binding.TimeRuntimeStateV1
}

// MixedConfiguration supplies raw components and portable services before mixed runtime admission.
type MixedConfiguration struct {
	Target                           Target
	Components                       map[string]Target
	Installation                     control.MixedRuntimeInstallation
	Runtime                          control.Options
	Identity                         control.Identity
	Obligation, Participant, Episode string
	Action                           ActionInput
	ApplyCondition                   func(context.Context, string) (bool, error)
}

// MixedControlConfiguration supplies the compiled model and admitted reusable-control installation.
type MixedControlConfiguration struct {
	Target                                                 Target
	Model                                                  processor.RuntimeModel
	Runtime                                                control.Options
	Identity, Actor                                        control.Identity
	Participant, Episode, TakeTransition, ReturnTransition string
	Action                                                 ActionInput
	Intent                                                 func(transition string, revision int64, head *int64, order int64, key string) (admission.Fragment, error)
	ApplyCondition                                         func(context.Context, string) (bool, error)
}

// MixedHarness supplies fresh configurations and realizes conditions without deciding verdicts.
type MixedHarness interface {
	EnvironmentDigest() string
	Composition(ctx context.Context, request MixedRequest) (*MixedConfiguration, error)
	Control(ctx context.Context, request MixedRequest) (*MixedControlConfiguration, error)
}

// ClockAdvance requests a finite number of ticks on one admitted shared clock.
type ClockAdvance struct {
	Clock string
	Ticks int64
}

// TemporalRequest selects the scenario, runtime authority and finite shared-time advances.
type TemporalRequest struct {
	Source             []byte
	Envelope           *binding.RealizationEnvelopeV1
	Runtime            control.Options
	Identity           control.Identity
	Advances           []ClockAdvance
	StochasticControls []admission.Fragment
}
