// Package provider owns the runtime store and lease interfaces.
package provider

import (
	"context"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
)

// Capabilities holds the admitted store facts used during profile selection.
type Capabilities = profile.StoreCapabilities

// SnapshotState binds a snapshot and its revision from the same store view.
type SnapshotState struct {
	Snapshot binding.RuntimeSnapshotV1
	Revision int64
}

// OperationChanges contains a store-confirmed record cut. A reset carries all
// records. A delta carries only records that changed after the requested cursor.
// SnapshotRevision, when present, comes from the same transaction as the cursor.
type OperationChanges struct {
	Cursor           uint64
	Records          map[string]OperationRecord
	Reset            bool
	SnapshotRevision *int64
}

// OperationChangeReader reads the record cut and its cursor in one transaction.
// A nil cursor requires a reset. Changes include operation-only writes. A store
// returns a reset when it cannot supply a complete delta from the given cursor.
type OperationChangeReader interface {
	LoadOperationChanges(ctx context.Context, after *uint64) (OperationChanges, error)
}

// AuditEvent records an operation's actor, target and disposition.
type AuditEvent struct {
	Timestamp   string         `json:"Timestamp"`
	Action      string         `json:"Action"`
	Identity    string         `json:"Identity"`
	Target      string         `json:"Target"`
	OperationID string         `json:"OperationID"`
	Reason      string         `json:"Reason"`
	Allowed     bool           `json:"Allowed"`
	Details     map[string]any `json:"Details"`
}

// OperationRecord holds a sealed receipt, operation state and admission context.
type OperationRecord interface {
	Receipt() binding.OperationReceiptV1
	Status() binding.OperationStatusV1
	JSON() []byte
	ClaimIdentity() ClaimIdentity
	AdmissionContext() OperationAdmissionContext
	RequestFingerprint() string
	DecisionHistoryHeads() map[string]*string
	ResultHistoryHeads() map[string]*string
	LegacyRequestCommitment() bool
	operationRecord()
}

// ObservationMetadata identifies an observation and its integrity evidence.
type ObservationMetadata struct {
	SelectorKey  string `json:"SelectorKey"`
	IntegrityRef string `json:"IntegrityRef"`
}

// ObservationResult records observation and disclosure metadata without retained values.
type ObservationResult struct {
	Collected, Retained, Exported []ObservationMetadata
	OperationalCount              int
	Disclosures                   []admission.Fragment
}

// RetainedObservation carries protected values for the atomic record write.
type RetainedObservation struct {
	Metadata ObservationMetadata `json:"Metadata"`
	Values   []json.RawMessage   `json:"Values"`
}

// RetainedInjectEvidence binds the admitted manifest and its exact artifact bytes.
type RetainedInjectEvidence struct {
	Manifest     binding.AssociatedArtifactManifestV1 `json:"Manifest"`
	Contents     map[string][]byte                    `json:"Contents"`
	CaptureState string                               `json:"CaptureState"`
}

// InvocationState retains the admitted invocation and its control and response history.
// A mixed invocation also retains its binding, its committed time and composition cut,
// its post-effect time readback, and its stage reports.
type InvocationState struct {
	Request           binding.BackendOperationRequestV1       `json:"Request"`
	Delivery          *execution.DeliveryBinding              `json:"Delivery"`
	Native            bool                                    `json:"Native"`
	Consumed          bool                                    `json:"Consumed"`
	Reserved          bool                                    `json:"Reserved"`
	ReleaseCommitment *string                                 `json:"ReleaseCommitment"`
	Responses         []binding.BackendOperationResponseV1    `json:"Responses"`
	Controls          []binding.BackendOperationControlV1     `json:"Controls"`
	Delivered         []string                                `json:"Delivered"`
	Automatic         []string                                `json:"Automatic"`
	MixedBinding      *binding.MixedBackendExecutionBindingV1 `json:"MixedBinding,omitempty"`
	MixedTime         *binding.TimeRuntimeStateV1             `json:"MixedTime,omitempty"`
	MixedComposition  json.RawMessage                         `json:"MixedComposition,omitempty"`
	MixedPostTime     *binding.TimeRuntimeStateV1             `json:"MixedPostTime,omitempty"`
	MixedReports      []binding.MixedBackendStageReportV1     `json:"MixedReports,omitempty"`
}

// WorkflowState binds a workflow checkpoint and response to its predecessor.
type WorkflowState struct {
	RootOperationID     string                          `json:"RootOperationID"`
	Kind                string                          `json:"Kind"`
	ProgramDigest       string                          `json:"ProgramDigest"`
	Sequence            int64                           `json:"Sequence"`
	PredecessorRevision *int64                          `json:"PredecessorRevision"`
	Dispatch            *binding.WorkflowStepDispatchV1 `json:"Dispatch"`
	Response            *binding.WorkflowStepResponseV1 `json:"Response"`
	DispatchStarted     *bool                           `json:"DispatchStarted,omitempty"`
	Continuation        json.RawMessage                 `json:"Continuation,omitempty"`
}

// OperationRecordData supplies the detached data used to seal one operation record.
type OperationRecordData struct {
	Receipt                                  binding.OperationReceiptV1
	Status                                   binding.OperationStatusV1
	IdempotencyKey, RequestFingerprint       string
	DecisionHistoryHeads, ResultHistoryHeads map[string]*string
	Invocation                               *InvocationState
	Workflow                                 *WorkflowState
	Observation                              *ObservationResult
	RetainedObservations                     []RetainedObservation
	Inject                                   *binding.InjectOccurrenceV1
	InjectOutcome                            *binding.InjectOccurrenceOutcomeV1
	InjectEvidence                           *RetainedInjectEvidence
	TrialObservation                         json.RawMessage
	ParticipantResult                        json.RawMessage
}

// OperationAdmissionContext binds an operation to its actor, target, run and request commitment.
type OperationAdmissionContext struct {
	ActorID                                                 string
	AuthorizationScope                                      []string
	TargetScope, RunScope, OperationKind, RequestCommitment string
	ParentOperationID                                       *string
}

// ClaimIdentity identifies one actor's retry key within a store and operation kind.
type ClaimIdentity struct {
	ActorID, OperationKind, IdempotencyKey string
}

// ClaimState supplies the authoritative store view for new-claim validation.
type ClaimState struct {
	Snapshot               SnapshotState
	Records                []OperationRecord
	EffectAdmissionStopped bool
}

// Transition binds a participant state change and audit to the required predecessor revision and histories.
type Transition struct {
	ParticipantAddress   string
	ExpectedHead         *string
	ExpectedHistoryHeads map[string]*string
	ExpectedRevision     int64
	Snapshot             binding.RuntimeSnapshotV1
	Record               OperationRecord
	Audit                AuditEvent
}

// NewClaimBlock identifies why a new claim cannot proceed after replay lookup.
type NewClaimBlock string

// These values encode the outcome of the checks that apply only to a new claim.
const (
	ClaimAllowed           NewClaimBlock = ""
	BlockCurrentState      NewClaimBlock = "current-state"
	BlockIndeterminate     NewClaimBlock = "indeterminate"
	BlockStaleBaseSnapshot NewClaimBlock = "stale-base-snapshot"
)

// ClaimOptions supplies preconditions for atomic claim admission and legacy replay.
type ClaimOptions struct {
	LegacyRequestFingerprint string
	NewClaimBlocked          NewClaimBlock
}

// TerminalCommitMode selects whether a terminal operation changes the snapshot revision.
type TerminalCommitMode string

// These modes distinguish commits that advance the snapshot revision from operation-only commits.
const (
	SnapshotBearing TerminalCommitMode = "snapshot-bearing"
	OperationOnly   TerminalCommitMode = "operation-only"
)

// TerminalCommit publishes the terminal operation record, audit and optional snapshot change together.
type TerminalCommit struct {
	Snapshot         binding.RuntimeSnapshotV1
	Record           OperationRecord
	Audit            *AuditEvent
	Mode             TerminalCommitMode
	ExpectedRevision int64
}

// Store owns persisted state and scoped reads for a target and run.
//
//nolint:interfacebloat // The approved provider contract binds these methods to one scoped store.
type Store interface {
	Capabilities() Capabilities
	Identity() LedgerIdentity
	AdmitRuntime(ctx context.Context, target, run string) error
	LoadSnapshot(ctx context.Context) (binding.RuntimeSnapshotV1, error)
	LoadSnapshotState(ctx context.Context) (SnapshotState, error)
	SaveSnapshot(ctx context.Context, snapshot binding.RuntimeSnapshotV1, expectedRevision int64) (SnapshotState, error)
	LoadRecords(ctx context.Context) (map[string]OperationRecord, error)
	SaveRecord(ctx context.Context, record OperationRecord) error
	FindByIdempotency(ctx context.Context, key string, scope *OperationAdmissionContext) (OperationRecord, error)
	AppendAudit(ctx context.Context, event AuditEvent) error
	ReadAudit(ctx context.Context) ([]AuditEvent, error)
	CommitControlTransition(ctx context.Context, transition Transition) (SnapshotState, error)
	CommitParticipantTransition(ctx context.Context, transition Transition) (SnapshotState, error)
	Close() error
}

// AtomicStore adds atomic claims, terminal publication and invocation supervision.
type AtomicStore interface {
	Store
	ClaimRecord(ctx context.Context, candidate OperationRecord, options ClaimOptions) (OperationRecord, error)
	CommitTerminalOperation(ctx context.Context, commit TerminalCommit) (SnapshotState, error)
	CommitInvocationTransition(ctx context.Context, expected, record OperationRecord, event AuditEvent) (SnapshotState, error)
	AdmitExecutionGeneration(ctx context.Context) (int64, error)
	EffectAdmissionStopped(ctx context.Context) (bool, error)
	StopEffectAdmission(ctx context.Context, event AuditEvent) error
	LoadRuntimeDecisions(ctx context.Context) ([]RuntimeDecision, error)
	ClaimRuntimeDecision(ctx context.Context, candidate RuntimeDecision) (bool, error)
}

// LedgerIdentity supplies the stable coordinates used to bind a run ledger.
type LedgerIdentity struct {
	Kind        string
	Coordinates []any
}

// SequenceDecision binds worker delivery to the original actor's authority.
type SequenceDecision struct {
	Reference          execution.RuntimeSequenceReference
	ActorID            string
	AuthorizationScope []string
}

// RuntimeDecision holds a sealed storeable decision with a stable identity.
type RuntimeDecision interface {
	ID() string
	SchemaVersion() string
	JSON() []byte
	Sequence() *SequenceDecision
	runtimeDecision()
}

// OwnerLease provides the runtime's claim to exclusive store ownership.
type OwnerLease interface {
	AssertOwner() error
	Closed() bool
	Close() error
}

// OwnerBinding lets P1 verify that its lease belongs to its store before recovery.
type OwnerBinding interface {
	MatchesOwner(lease OwnerLease) bool
}

// LeaseProvider acquires the exclusive ownership of a target's store.
type LeaseProvider interface {
	Acquire(ctx context.Context, target string) (OwnerLease, error)
}
