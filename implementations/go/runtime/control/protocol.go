// Package control owns runtime operation admission, execution, and publication.
package control

import (
	"context"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/processor/trial"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/experiment"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/result"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// Identity binds the authenticated actor and authorization scope to a runtime target.
type Identity interface {
	ActorRef() string
	ScopeRef() string
	TargetRef() string
}

// Authority checks a named action for an identity at a target.
type Authority interface {
	Authorize(ctx context.Context, identity Identity, action, target string) error
}

// Target holds an admitted backend manifest and its installed components.
type Target interface {
	Manifest() binding.BackendManifestV2
	target()
}

// Components supplies the backend instances that the manifest declares.
type Components struct {
	Provisioner          backend.Provisioner
	Orchestrator         backend.Orchestrator
	Evaluator            backend.Evaluator
	Participant          backend.ParticipantRuntime
	Time                 backend.TimeRuntime
	ParticipantControl   backend.ParticipantControlProvider
	ParticipantControlV2 backend.ParticipantControlProviderV2
	Operations           backend.OperationProvider
	NativeActions        runtimecontract.NativeActionExecution
}

// TargetOptions supplies independent recovery and observation providers.
type TargetOptions struct {
	Name             string
	RecoveryObserver backend.RecoveryObserver
	Observation      ObservationProvider
}

// MaterializationArchivePublisher writes and reads verified materialization bytes.
// An installed archive can implement this interface in addition to its admission context.
type MaterializationArchivePublisher interface {
	PublishMaterialization(ctx context.Context, source []byte) (binding.MaterializationArchiveRecordV1, error)
	ReadMaterialization(ctx context.Context, record binding.MaterializationArchiveRecordV1) ([]byte, error)
}

// AugmentationContentCompiler projects admitted common SDL for the augmentation check.
type AugmentationContentCompiler interface {
	CompileAugmentationContent(ctx context.Context, source sdl.ProspectiveContent) (admission.MaterializationCompilation, error)
}

// ObservationSelector limits the values that an observation can collect.
type ObservationSelector struct {
	Scope, Kind, Coverage                string
	Excluded, Components, Names, Windows []string
	MaxItems                             *int
}

// ObservationCapability describes which selectors, stages and protections a provider supports.
type ObservationCapability struct {
	ID, Capture, Channel                 string
	Selector                             ObservationSelector
	CoverageProfiles                     []string
	Stages, Bases, Redactions, Integrity []string
}

// ObservationRequest binds a selected capability and demand to a plan and snapshot.
type ObservationRequest struct {
	Selector     ObservationSelector
	CapabilityID string
	Demand       admission.Fragment
	Plan         validation.Value
	Snapshot     binding.RuntimeSnapshotV1
}

// ObservationItem carries observed values with their basis and evidence references.
type ObservationItem struct {
	Values             []any
	Basis, EvidenceRef string
	IntegrityRef       string
}

// ObservationProvider collects, protects and verifies observations.
type ObservationProvider interface {
	Capabilities() []ObservationCapability
	Collect(ctx context.Context, request ObservationRequest) ([]any, error)
	Describe(ctx context.Context, request ObservationRequest) (*ObservationItem, error)
	Protect(ctx context.Context, request ObservationRequest, item ObservationItem) (ObservationItem, error)
	VerifyEvidence(ctx context.Context, request ObservationRequest, item ObservationItem) (bool, error)
}

// ObservationReader reads committed observation metadata within an operation's actor scope.
type ObservationReader interface {
	Observation(ctx context.Context, identity Identity, operationID string) (*provider.ObservationResult, error)
}

// TimeAction identifies a change to a declared semantic clock.
type TimeAction string

// These actions control a clock's position or progression.
const (
	AdvanceTime TimeAction = "advance"
	PauseTime   TimeAction = "pause"
	ResumeTime  TimeAction = "resume"
	JumpTime    TimeAction = "jump"
	ResetTime   TimeAction = "reset"
)

// TimeRequest binds a time action to one clock and its requested coordinates.
type TimeRequest struct {
	Action    TimeAction
	Clock     string
	Tick      int64
	Microstep int64
	Replay    bool
}

// TimeControl applies a time change and reads the committed time state.
type TimeControl interface {
	ApplyTime(ctx context.Context, identity Identity, request TimeRequest) (runtimecontract.ApplyResult, error)
	ReadTime(ctx context.Context, identity Identity) (binding.TimeRuntimeStateV1, error)
}

// ParticipantContexts supplies contract admission with the trusted participant models and facts.
type ParticipantContexts struct {
	OutcomeModel     processor.RuntimeModel
	Crossing         admission.CrossingContext
	InformationState admission.InformationStateContext
	Control          admission.ControlOccurrenceContext
	Flow             admission.FlowControlContext
	Mixed            admission.MixedCompositionContext
	Inject           admission.InjectOutcomeContext
}

// CrossingIntent describes a proposed boundary crossing for one participant and audience.
type CrossingIntent struct {
	ParticipantAddress, EpisodeID, Direction, InteractionKind, AudienceScopeRef string
	Subject                                                                     admission.Fragment
	ControllerRef                                                               string
	AuthorityBasisRefs                                                          []string
	RequestedOperation, ActionOrProjectionRef                                   string
	RequiredEvidenceRefs                                                        []string
	EffectiveOrder                                                              int64
	OrderModel                                                                  string
	ProvenanceRefs, EvidenceRefs, ObjectMarkingRefs                             []string
	AuthorizationScope                                                          string
	LossAndLimitations                                                          []string
}

// CrossingGates carries the policy decisions that govern a proposed crossing.
type CrossingGates struct {
	ParticipantAuthority, ActionAdmission, Visibility, MarkingAuthorization, Declassification, TransformationValidity string
}

// CrossingTransformation describes a policy-approved change to the crossing subject and its markings.
type CrossingTransformation struct {
	ResultSubject            admission.Fragment
	RuleRef, RuleRevision    string
	ResultMarkingRefs        []string
	DeclassificationBasisRef *string
	Losses                   []map[string]string
}

// CrossingResolution carries the policy and support evidence that the runtime checks before permitting a crossing.
type CrossingResolution struct {
	Policy                                     admission.Fragment
	Gates                                      CrossingGates
	ReasonCode                                 string
	RequiredOperation                          *string
	RequiredSupportLevel                       string
	AllowedDowngrades                          map[string]string
	DowngradePolicyRef, DowngradeProvenanceRef *string
	Transformation                             *CrossingTransformation
	OpacityEnforcement                         admission.Fragment
}

// CrossingValidation provides the trusted facts used to admit a crossing history.
type CrossingValidation struct {
	KnownSubjects, Policies                    []admission.Fragment
	KnownEvidenceRefs, KnownAuthorityBasisRefs []string
	OpacityEnforcementSupports                 []admission.Fragment
}

// CrossingEvidence binds evidence and disclosure markings to an audience and authorization scope.
type CrossingEvidence struct {
	AudienceScopeRef                                                      string
	RequiredEvidenceRefs, ProvenanceRefs, EvidenceRefs, ObjectMarkingRefs []string
	AuthorizationScope                                                    string
	LossAndLimitations                                                    []string
}

// ParticipantAudienceBinding associates one participant address with an authorized audience.
type ParticipantAudienceBinding struct{ ParticipantAddress, AudienceScopeRef string }

// ViewEvidenceRequest asks for evidence about a proposed projection of one episode.
type ViewEvidenceRequest struct {
	Snapshot                                                      binding.RuntimeSnapshotV1
	ParticipantAddress, EpisodeID, InteractionKind, ProjectionRef string
	AudienceBinding                                               ParticipantAudienceBinding
}

// CrossingResolver supplies policy decisions and evidence for participant boundary crossings.
type CrossingResolver interface {
	Resolve(ctx context.Context, intent CrossingIntent, snapshot binding.RuntimeSnapshotV1) (CrossingResolution, error)
	ValidationContext(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string) (CrossingValidation, error)
	ResolveParticipantViewEvidence(ctx context.Context, request ViewEvidenceRequest) (CrossingEvidence, error)
}

// CrossingCut binds a crossing decision to the snapshot and history heads it observed.
type CrossingCut struct {
	Intent               CrossingIntent
	Identity             Identity
	NextSnapshot         binding.RuntimeSnapshotV1
	ExpectedHistoryHeads map[string]*string
	Record               provider.OperationRecord
	Audit                provider.AuditEvent
	Decision             *binding.ParticipantCrossingOccurrenceV1
	Disposition          *string
	GovernedSubject      admission.Fragment
	ExistingReceipt      *binding.OperationReceiptV1
}

// FlowSinkRequest binds a proposed flow decision to the crossing, sink and expected history heads.
type FlowSinkRequest struct {
	Snapshot                binding.RuntimeSnapshotV1
	Intent                  CrossingIntent
	Crossing                CrossingCut
	SinkKind                string
	ExpectedHistoryHeadRefs []string
}

// FlowSinkResolution carries the proposed final-sink relation and its validation context.
type FlowSinkResolution struct {
	Relation binding.ParticipantFlowControlRelationV1
	Context  admission.FlowControlContext
}

// FlowSinkResolver supplies the policy relation for one proposed disclosure or effect.
type FlowSinkResolver interface {
	ResolveFlowSinkDecision(ctx context.Context, request FlowSinkRequest) (FlowSinkResolution, error)
}

// ControlResolution carries control selection and the proposed result for runtime admission.
//
//nolint:revive // The approved consumer API fixes this type name.
type ControlResolution struct {
	Request                  admission.Fragment
	Support                  []admission.Fragment
	IncumbentGateDisposition string
	IncumbentGateEvidence    admission.Fragment
}

// ControlResolver supplies participant control decisions and their validation facts.
//
//nolint:revive // The approved consumer API fixes this type name.
type ControlResolver interface {
	Resolve(ctx context.Context, request map[string]any) (*ControlResolution, error)
	ValidationContext(ctx context.Context, request admission.Fragment) (admission.ControlResolutionContext, error)
	EffectOperation(ctx context.Context, effect admission.Fragment, witness admission.ControlResolutionContext) (*EffectOperation, error)
}

// EffectKind identifies the supported participant control effects.
type EffectKind string

// These effects identify the three admitted forms of participant control.
const (
	InjectEffect    EffectKind = "inject"
	HandoffEffect   EffectKind = "handoff"
	InterruptEffect EffectKind = "interrupt"
)

// EffectOperation describes an effect proposal from a control resolver. The runtime still checks dispatch authority.
type EffectOperation struct {
	Kind               EffectKind
	View               *binding.ParticipantStatusViewV1
	Intent             admission.Fragment
	CrossingEvidence   *CrossingEvidence
	InjectApplication  *binding.ParticipantInjectApplicationV1
	InjectRequest      *binding.InjectTriggerRequestV1
	ParticipantAddress *string
}

// EffectRealization records the disposition and receipt of an effect.
type EffectRealization struct {
	EffectID, Disposition, ReceiptRef string
	Binding                           admission.Fragment
}

// ParticipantCancellationStatus links a cancellation to the targeted operation and its settlement evidence.
type ParticipantCancellationStatus struct {
	ControlOperationID, OccurrenceRef, ControlDisposition                       string
	TargetOperationID, BackendControlID, BackendDisposition, CancellationEffect *string
	EvidenceRefs                                                                []string
}

// ControlResolverV2 adds stage projection to the participant control resolver.
//
//nolint:revive // The approved consumer API fixes this type name.
type ControlResolverV2 interface {
	ControlResolver
	Projection(ctx context.Context, request admission.Fragment, slotID string, predecessors []admission.Fragment) (admission.Fragment, error)
}

// ControlStageBinding binds a stage to its commit policy and predecessor slot.
//
//nolint:revive // The approved consumer API fixes this type name.
type ControlStageBinding struct {
	UnavailableProjection            admission.Fragment
	CommitOn, StatePredecessorSlotID *string
}

// ControlInstallation supplies the admitted stage selection and the installed providers and resolvers.
//
//nolint:revive // The approved consumer API fixes this type name.
type ControlInstallation struct {
	Selection       validation.Value
	Providers       map[string]backend.ParticipantControlProvider
	ProvidersV2     map[string]backend.ParticipantControlProviderV2
	Resolver        ControlResolver
	ResolverV2      ControlResolverV2
	Stages          map[string]ControlStageBinding
	ContractDigests map[string]string
}

// ParticipantControlBinding seals a checked participant control installation.
type ParticipantControlBinding interface{ participantControlBinding() }

// LiveCut records the relevant authority and scopes at one order position.
type LiveCut struct {
	RequestRef               string   `json:"RequestRef"`
	EffectiveOrder           int64    `json:"EffectiveOrder"`
	ActiveAuthorityBasisRefs []string `json:"ActiveAuthorityBasisRefs"`
	AuthorizedScopeRefs      []string `json:"AuthorizedScopeRefs"`
	EvidenceRefs             []string `json:"EvidenceRefs"`
}

// CutResolver supplies the live authority for an episode policy and proposed control intent.
type CutResolver interface {
	ResolveCut(ctx context.Context, policy, intent admission.Fragment, snapshot binding.RuntimeSnapshotV1) (LiveCut, error)
}

// DeliveryCutResolver adds a live authority check for directed inject delivery.
type DeliveryCutResolver interface {
	CutResolver
	ResolveDeliveryCut(ctx context.Context, policy admission.Fragment, application binding.ParticipantInjectApplicationV1, snapshot binding.RuntimeSnapshotV1) (LiveCut, error)
}

// MixedControlBinding seals the association between a compiled model and its live policy resolver.
type MixedControlBinding interface{ mixedControlBinding() }

// InjectResolution carries proposed delivery content, evidence and the live authority for it.
type InjectResolution struct {
	Content  binding.ParticipantInjectDeliveryV1
	Evidence admission.Fragment
	Cut      LiveCut
}

// InjectDeliveryResolver supplies the governed content and evidence for a scheduled inject.
type InjectDeliveryResolver interface {
	ResolveDelivery(ctx context.Context, delivery admission.Fragment, application binding.ParticipantInjectApplicationV1, correlation binding.InjectOccurrenceCorrelationV1, snapshot binding.RuntimeSnapshotV1) (InjectResolution, error)
}

// InvocationCutResolver adds the live authority for tool actions of a delivery invocation.
type InvocationCutResolver interface {
	InjectDeliveryResolver
	ResolveInvocationCut(ctx context.Context, invocation binding.ParticipantDeliveryInvocationContextV1, request runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1) (LiveCut, error)
}

// InjectDeliveryBinding seals the compiled delivery model and its resolver.
type InjectDeliveryBinding interface{ injectDeliveryBinding() }

// InjectAdmission binds an admitted inject occurrence to its orchestration plan.
type InjectAdmission struct {
	Plan       binding.OrchestrationPlanV1
	Occurrence binding.InjectOccurrenceV1
}

// ResolvedInjectOutcome carries the admitted outcome and its associated artifact manifest and bytes.
type ResolvedInjectOutcome struct {
	Outcome  binding.InjectOccurrenceOutcomeV1
	Manifest validation.Value
	Contents map[string][]byte
}

// InjectExecutionResolver admits and revalidates inject occurrences and resolves their outcome evidence.
type InjectExecutionResolver interface {
	Admit(ctx context.Context, request binding.InjectTriggerRequestV1, scope provider.OperationAdmissionContext, operationID string, revision int64, snapshot binding.RuntimeSnapshotV1) (InjectAdmission, error)
	Revalidate(ctx context.Context, occurrence binding.InjectOccurrenceV1, snapshot binding.RuntimeSnapshotV1) error
	ResolveOutcome(ctx context.Context, occurrence binding.InjectOccurrenceV1, request binding.BackendOperationRequestV1, response binding.BackendOperationResponseV1) (ResolvedInjectOutcome, error)
}

// Supervision sets limits on callback time and concurrency.
type Supervision struct {
	Admission, Execution, Observation, Commit, Drain time.Duration
	EffectCapacity, ControlCapacity, StoreCapacity   int
}

// Options supplies the store, authority and other collaborators for one runtime scope.
type Options struct {
	Scheduling                  SchedulingBinding
	MixedRuntime                MixedRuntimeBinding
	ParticipantEpisodes         ParticipantEpisodeBinding
	RunScope                    string
	Store                       provider.AtomicStore
	Lease                       provider.OwnerLease
	Clock                       clock.Clock
	Execution                   execution.Adapter
	Authority                   Authority
	Profile                     profile.ID
	InitialSnapshot             *binding.RuntimeSnapshotV1
	Distributed                 execution.Dispatcher
	Participants                ParticipantContexts
	CrossingPolicy              CrossingResolver
	FlowSink                    FlowSinkResolver
	EnforceFinalSinkFlowControl *bool
	ParticipantControl          ParticipantControlBinding
	MixedControl                MixedControlBinding
	InjectDelivery              InjectDeliveryBinding
	InjectExecution             InjectExecutionResolver
	Evidence                    result.EvidenceResolver
	Materialization             admission.MaterializationExecutionContext
	MaterializationInventory    admission.MaterializationInventoryContext
	MaterializationArchive      admission.MaterializationArchiveContext
	Supervision                 Supervision
	StochasticControls          []admission.Fragment
	RequiredOperationGuarantees []string
}

// PlanPhase identifies one phase of a registered execution plan.
type PlanPhase string

// These phases identify provisioning, orchestration and evaluation.
const (
	Provisioning  PlanPhase = "provisioning"
	Orchestration PlanPhase = "orchestration"
	Evaluation    PlanPhase = "evaluation"
)

// RegisteredPlan holds planner artifacts admitted by one runtime owner.
type RegisteredPlan interface {
	Digest(phase PlanPhase) (string, error)
	registeredPlan()
}

// Command holds a sealed native operation request.
type Command interface{ operationCommand() }

// ParticipantCommandInput supplies one participant action, episode transition or execution control.
type ParticipantCommandInput struct {
	Action           runtimecontract.ParticipantActionRequest
	Initialize       *runtimecontract.EpisodeInitializeRequest
	Reset            *runtimecontract.EpisodeResetRequest
	Restart          *runtimecontract.EpisodeRestartRequest
	Terminate        *runtimecontract.EpisodeTerminateRequest
	ExecutionControl *binding.ParticipantExecutionControlV1
}

// Request binds a command to its optional predecessor snapshot and retry key.
type Request struct {
	Command        Command
	IdempotencyKey string
	BaseSnapshot   *binding.RuntimeSnapshotV1
}

// ParticipantTransition binds a command to a participant and the history heads it expects.
type ParticipantTransition struct {
	ParticipantAddress   string
	ExpectedHistoryHeads map[string]*string
	Command              Command
}

// SupervisionAction identifies a control request for a retained backend invocation.
type SupervisionAction string

// These actions request observation, cancellation or reconciliation.
const (
	Observe   SupervisionAction = "observe"
	Cancel    SupervisionAction = "cancel"
	Reconcile SupervisionAction = "reconcile"
)

// SupervisionRequest binds a control identifier and action to an existing operation.
type SupervisionRequest struct {
	OperationID, ControlID string
	Action                 SupervisionAction
}

// ResolutionDisposition identifies how an operator resolves an indeterminate claim.
type ResolutionDisposition string

// AcceptCurrentSnapshot retains the current snapshot and records the resolution.
const AcceptCurrentSnapshot ResolutionDisposition = "accept-current-snapshot"

// ResolutionRequest binds a resolution and retry key to an indeterminate operation.
type ResolutionRequest struct {
	OperationID, IdempotencyKey string
	Disposition                 ResolutionDisposition
}

// InjectCaptureResult reports whether a post-delivery observation was captured.
type InjectCaptureResult struct {
	SchemaVersion, Status string
	Observation           map[string]any
}

// RunProgress reports the current phase and retained operations of a run program.
type RunProgress struct {
	ExecutionID, RunScope, State string
	Phase                        int
	OperationIDs                 []string
}

// RunContext exposes control and progress for one admitted run.
type RunContext interface {
	ScopeRef() string
	Control() ControlPlane
	AdvancePlan(ctx context.Context, identity Identity, plan planning.ExecutionPlan, executionID string) (RunProgress, error)
	runContext()
}

// SequenceOptions binds an ordered run program to its worker and delivery limits.
type SequenceOptions struct {
	Kind, ScopeID, ExecutionID, WorkerID, StateQueue string
	Plan                                             planning.ExecutionPlan
	ActivityBudget, PollInterval                     time.Duration
}

// TrialUnitRequest binds an admitted trial attempt to the exact plans and scenario digest.
type TrialUnitRequest struct {
	Plan                                                   binding.AdmittedTrialPlanV1
	PlanEntryID, ExecutionAttemptID, InstantiatedSDLDigest string
	ProvisioningPlan                                       binding.ProvisioningPlanV1
	OrchestrationPlan                                      binding.OrchestrationPlanV1
	EvaluationPlan                                         binding.EvaluationPlanV1
}

// TrialUnitResult collects the retained receipts, snapshot and evidence from a trial attempt.
type TrialUnitResult struct {
	OperationReceipts []binding.OperationReceiptV1
	ExecutionSnapshot binding.RuntimeSnapshotV1
	Evidence          []binding.ExperimentEvidenceRecordV1
	CleanupReceipt    binding.TrialCleanupReceiptV1
	CleanupEvidence   []binding.ExperimentEvidenceRecordV1
}

// TrialObservation identifies a sealed observation from a trial phase.
type TrialObservation interface{ trialObservation() }

// TrialConfigurationObservation reports participant configuration results and their evidence.
type TrialConfigurationObservation struct {
	Configurations []binding.ParticipantConfigurationResultV1 `json:"Configurations"`
	Evidence       []binding.ExperimentEvidenceRecordV1       `json:"Evidence"`
}

// TrialExecutionObservation reports a trial's execution state and evidence about remaining effects.
type TrialExecutionObservation struct {
	State                 string
	Ceased, EffectsAbsent bool
	Evidence              []binding.ExperimentEvidenceRecordV1
}

// TrialCaptureObservation reports capture completion and the evidence collected.
type TrialCaptureObservation struct {
	Complete bool                                 `json:"Complete"`
	Evidence []binding.ExperimentEvidenceRecordV1 `json:"Evidence"`
}

// TrialCleanupObservation links cleanup and checked compensation to a trial receipt.
type TrialCleanupObservation struct {
	Receipt               binding.TrialCleanupReceiptV1        `json:"Receipt"`
	Evidence              []binding.ExperimentEvidenceRecordV1 `json:"Evidence"`
	IdempotentEffects     bool                                 `json:"IdempotentEffects"`
	VerifiedCompensations []string                             `json:"VerifiedCompensations"`
}

// TrialRetryObservation reports whether the trial meets the conditions for another attempt.
type TrialRetryObservation struct {
	Ready                 bool
	ObligationResults     map[string]admission.Fragment
	VerifiedCompensations []string
	Evidence              []binding.ExperimentEvidenceRecordV1
}

// TrialRuntimeServices supplies the host callbacks for one trial attempt.
type TrialRuntimeServices interface {
	Admit(ctx context.Context, request TrialUnitRequest) error
	Configure(ctx context.Context, request TrialUnitRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialConfigurationObservation, error)
	Observe(ctx context.Context, request TrialUnitRequest, snapshot binding.RuntimeSnapshotV1) (TrialExecutionObservation, error)
	Capture(ctx context.Context, request TrialUnitRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialCaptureObservation, error)
	Cleanup(ctx context.Context, request TrialUnitRequest, reason string, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialCleanupObservation, error)
	Stop(ctx context.Context, request TrialUnitRequest, reason string, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error)
	Verify(ctx context.Context, request TrialUnitRequest, observation TrialObservation) error
}

// RetryTrialRuntimeServices adds a bounded retry preparation stage to trial services.
type RetryTrialRuntimeServices interface {
	TrialRuntimeServices
	PrepareRetry(ctx context.Context, request TrialUnitRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialRetryObservation, error)
}

// TrialArchiveOwner builds, writes and reads retained experiment run records.
type TrialArchiveOwner interface {
	BuildRun(ctx context.Context, request TrialUnitRequest, realization trial.Realization, results []TrialUnitResult) (binding.ExperimentRunV1, error)
	WriteRun(ctx context.Context, record binding.ExperimentRunV1) error
	ReadRun(ctx context.Context, id, version string) (binding.ExperimentRunV1, error)
}

// ExperimentReplacement supplies compilation and archive inputs for a replacement attempt.
type ExperimentReplacement struct {
	CompilationRequest trial.Request
	Archive            TrialArchiveOwner
}

// ExperimentRequest supplies the realization and run-scoped store factory for an experiment.
type ExperimentRequest struct {
	Inputs          trial.RealizationInputs
	Services        TrialRuntimeServices
	StoreFactory    func(context.Context, string) (provider.AtomicStore, error)
	Replacement     *ExperimentReplacement
	OutcomeVerifier TrialOutcomeVerifier
}

// ExperimentProgress identifies the current experiment state and attempt.
type ExperimentProgress struct {
	ExperimentID, State             string
	PlanEntryID, ExecutionAttemptID *string
}

// ControlPlane admits commands and reads committed state within an authorized runtime scope.
//
//nolint:revive,interfacebloat // The approved consumer API fixes this name and groups these calls on one authorized handle.
type ControlPlane interface {
	RegisterPlannerProducedPlan(ctx context.Context, plan planning.ExecutionPlan) (RegisteredPlan, error)
	MixedControlPlanningAdmission(ctx context.Context) (planning.MixedControlAdmission, error)
	WorkerAuthority(ctx context.Context, identity Identity) (execution.WorkerAuthority, error)
	IsPlannerAuthorized(ctx context.Context, plan RegisteredPlan, phase PlanPhase) (bool, error)
	Submit(ctx context.Context, identity Identity, request Request) (binding.OperationReceiptV1, error)
	SubmitInject(ctx context.Context, identity Identity, request binding.InjectTriggerRequestV1) (binding.OperationReceiptV1, error)
	DeliverParticipantInject(ctx context.Context, identity Identity, application binding.ParticipantInjectApplicationV1) (binding.ParticipantInjectDeliveryReceiptV1, error)
	// InvokeParticipantDelivery runs one retained successful delivery once in its participant runtime.
	InvokeParticipantDelivery(ctx context.Context, identity Identity, request binding.ParticipantDeliveryInvocationRequestV1) (binding.OperationReceiptV1, error)
	InjectOccurrence(ctx context.Context, identity Identity, operationID string) (*binding.InjectOccurrenceV1, error)
	InjectOutcome(ctx context.Context, identity Identity, operationID string) (*binding.InjectOccurrenceOutcomeV1, error)
	InjectCorrelation(ctx context.Context, identity Identity, operationID string) (*binding.InjectOccurrenceCorrelationV1, error)
	InjectResult(ctx context.Context, identity Identity, operationID string) (*binding.AssociatedArtifactManifestV1, error)
	InjectArtifact(ctx context.Context, identity Identity, operationID, artifactID string) ([]byte, bool, error)
	InjectDelivery(ctx context.Context, identity Identity, operationID string) (*binding.ParticipantInjectDeliveryV1, error)
	InjectCapture(ctx context.Context, identity Identity, operationID string) (*InjectCaptureResult, error)
	DeliverParticipantDirectedView(ctx context.Context, identity Identity, participant string, view binding.ParticipantStatusViewV1, evidence *CrossingEvidence, key string) (binding.ParticipantStatusViewV1, error)
	RecordParticipantControl(ctx context.Context, identity Identity, participant string, intent admission.Fragment, evidence *CrossingEvidence, key string) (binding.OperationReceiptV1, error)
	RecordParticipantOutcome(ctx context.Context, identity Identity, request ParticipantOutcomeRequest) (binding.OperationReceiptV1, error)
	DispatchParticipantControlEffects(ctx context.Context, identity Identity, participant string) ([]EffectRealization, error)
	DispatchParticipantCancellation(ctx context.Context, identity Identity, operationID string) (ParticipantCancellationStatus, error)
	ParticipantCancellationStatus(ctx context.Context, identity Identity, operationID string) (ParticipantCancellationStatus, error)
	SuperviseOperation(ctx context.Context, identity Identity, request SupervisionRequest) (binding.BackendOperationControlV1, error)
	SubmitOperationControl(ctx context.Context, identity Identity, control binding.BackendOperationControlV1) (binding.BackendOperationControlV1, error)
	ControlResponse(ctx context.Context, identity Identity, operationID, controlID string) (*binding.BackendOperationResponseV1, error)
	StopAdmission(ctx context.Context, identity Identity) error
	ResolveIndeterminateOperation(ctx context.Context, identity Identity, request ResolutionRequest) (binding.OperationReceiptV1, error)
	ResolveBackendAbsence(ctx context.Context, identity Identity, operationID, controlID, idempotencyKey string) (binding.OperationReceiptV1, error)
	OpenRun(ctx context.Context, identity Identity, options Options) (RunContext, error)
	Run(ctx context.Context, identity Identity, scope string) (RunContext, error)
	RetireRun(ctx context.Context, identity Identity, scope string) error
	AdmitExperiment(ctx context.Context, identity Identity, request ExperimentRequest) (string, error)
	AdvanceExperiment(ctx context.Context, identity Identity, id string) (ExperimentProgress, error)
	CancelExperiment(ctx context.Context, identity Identity, id string) error
	ExperimentResults(ctx context.Context, identity Identity, id string) ([]TrialUnitResult, error)
	ExperimentRecords(ctx context.Context, identity Identity, id string, options experiment.RecordOptions) (experiment.RecordBundle, error)
	AssignTrial(ctx context.Context, identity Identity, experimentID, entryID, ownerID string, parallelism int) (binding.AssignedTrialV1, error)
	IngestTrialOutcome(ctx context.Context, identity Identity, experimentID string, outcome binding.TrialOutcomeV1) (ExperimentProgress, error)
	AssignedTrialControl(ctx context.Context, identity Identity, experimentID, assignmentDigest string) (binding.AssignedTrialControlV1, error)
	AdvanceTrial(ctx context.Context, identity Identity, experimentID, entryID string) (ExperimentProgress, error)
	BindAssignedTrial(ctx context.Context, identity Identity, request AssignedTrialRequest) (AssignedTrial, error)
	BindSequence(ctx context.Context, identity Identity, options SequenceOptions) (execution.RuntimeSequenceReference, error)
	AdvanceSequence(ctx context.Context, identity Identity, reference execution.RuntimeSequenceReference) (string, error)
	Operation(ctx context.Context, identity Identity, operationID string) (binding.OperationStatusV1, error)
	Snapshot(ctx context.Context, identity Identity) (provider.SnapshotState, error)
	TransitionParticipant(ctx context.Context, identity Identity, transition ParticipantTransition) (binding.OperationReceiptV1, error)
	ParticipantExecutionState(ctx context.Context, identity Identity, executionScopeRef string) (binding.ParticipantExecutionServiceStateV1, int64, error)
	Audit(ctx context.Context, identity Identity) ([]provider.AuditEvent, error)
	Close() error
}
