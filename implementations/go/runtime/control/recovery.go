package control

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type settlement struct {
	state                string
	changedAddresses     []string
	diagnostics          []portableDiagnostic
	applied              *runtimecontract.ApplyResult
	observation          *completedObservation
	release              *string
	injectOutcome        *binding.InjectOccurrenceOutcomeV1
	injectEvidence       *provider.RetainedInjectEvidence
	trialObservation     json.RawMessage
	workflowResponse     *binding.WorkflowStepResponseV1
	providerStepResponse *binding.WorkflowStepResponseV1
	workflowContinuation json.RawMessage
}

func (p *runtimeOwner) recover(ctx context.Context, snapshot provider.SnapshotState, records map[string]provider.OperationRecord, pending []provider.OperationRecord) error {
	resumableRoot := recoverableWorkflowRoot(snapshot, records)
	for _, record := range pending {
		data := provider.OperationData(record)
		if controlEffectDispatchClaim(record) || data.Workflow != nil && resumableRoot != "" && data.Workflow.RootOperationID == resumableRoot {
			continue
		}
		if deliveryToolChild(record) {
			// A delivery tool child settles with its behavior history.
			next, err := p.recoverDeliveryTool(ctx, record, records)
			if err != nil {
				return err
			}
			snapshot = next
			continue
		}
		outcome := p.classifyRecovery(ctx, snapshot.Snapshot, record, data)
		next, err := p.commit(ctx, snapshot, record, outcome)
		if err != nil {
			return err
		}
		snapshot = next
	}
	return nil
}

// A dispatch claim delegates all side effects to its child operation. The
// effect drain recovers it from the child's ledger or submits the missing child.
func controlEffectDispatchClaim(record provider.OperationRecord) bool {
	scope := record.AdmissionContext()
	return scope.OperationKind == participantControlKind && scope.ParentOperationID != nil &&
		strings.HasPrefix(record.ClaimIdentity().IdempotencyKey, controlEffectPrefix)
}

func (p *runtimeOwner) pendingRecovery(records map[string]provider.OperationRecord) ([]provider.OperationRecord, error) {
	pending := make([]provider.OperationRecord, 0)
	for key, record := range records {
		if record == nil {
			return nil, fault.New(fault.EvidenceIntegrity, "runtime-record-scope-invalid", nil)
		}
		id, _ := record.Receipt().OperationId.Value()
		scope := record.AdmissionContext()
		if key != id || scope.TargetScope != p.targetRef() || scope.RunScope != p.scope {
			return nil, fault.New(fault.EvidenceIntegrity, "runtime-record-scope-invalid", nil)
		}
		state, _ := record.Status().State.Value()
		if state == stateAccepted || state == stateRunning {
			pending = append(pending, record)
		}
	}
	slices.SortFunc(pending, func(a, b provider.OperationRecord) int {
		initial, _ := a.Receipt().SubmittedAt.Value()
		later, _ := b.Receipt().SubmittedAt.Value()
		before, _ := time.Parse(time.RFC3339Nano, initial)
		after, _ := time.Parse(time.RFC3339Nano, later)
		if difference := before.Compare(after); difference != 0 {
			return difference
		}
		leftID, _ := a.Receipt().OperationId.Value()
		rightID, _ := b.Receipt().OperationId.Value()
		return strings.Compare(leftID, rightID)
	})
	return pending, nil
}

func recoveryOutcome(state, reason, message string) settlement {
	severity := severityError
	if state == stateSucceeded {
		severity = "info"
	}
	return settlement{state: state, diagnostics: []portableDiagnostic{{
		"runtime.control-plane." + reason, runtimeDomain, "/runtime.control-plane.recovery", message, severity,
	}}}
}

func (p *runtimeOwner) classifyRecovery(ctx context.Context, snapshot binding.RuntimeSnapshotV1, record provider.OperationRecord, data provider.OperationRecordData) settlement {
	unknown := recoveryOutcome(stateIndeterminate, "recovery-effect-unobservable", "The interrupted effect could not be established by recovery observation.")
	scope := record.AdmissionContext()
	state, _ := data.Status.State.Value()
	switch {
	case state == stateRunning && boundCancellationClaim(data.ParticipantResult):
		return recoveryOutcome(stateCancelled, "recovery-control-uncommitted", "Participant cancellation was claimed but its control occurrence was not committed.")
	case state == stateAccepted:
		if slices.Contains(scope.AuthorizationScope, "legacy:unattributed") {
			return unknown
		}
		return recoveryOutcome(stateCancelled, "recovery-effect-absent", "Recovery observation established that the interrupted effect was absent.")
	}
	if requiresIncumbentRecovery(data) || p.mixedStageRecoveryRequired(snapshot, record) {
		return unknown
	}
	target := p.recoveryTarget(snapshot, record)
	if target == nil || !componentPresent(target.recovery) || !slices.Contains(target.recoveryKinds, scope.OperationKind) {
		return unknown
	}
	id, _ := data.Receipt.OperationId.Value()
	baseline, err := isolatedSnapshot(snapshot)
	if err != nil {
		return unknown
	}
	request := runtimecontract.RecoveryObservationRequest{
		OperationID: id, OperationKind: scope.OperationKind, TargetScope: scope.TargetScope, RunScope: scope.RunScope,
		RequestCommitment: scope.RequestCommitment, BaselineSnapshot: baseline,
	}
	if request.Validate() != nil {
		return unknown
	}
	proposal, err := boundedCall(ctx, p, execution.Control, p.supervision.Observation, func(ctx context.Context) (runtimecontract.RecoveryObservationResult, error) {
		return target.recovery.ObserveEffect(ctx, request)
	})
	if err != nil || proposal.Validate() != nil || proposal.OperationID != request.OperationID ||
		proposal.RequestCommitment != request.RequestCommitment {
		return unknown
	}
	switch proposal.Classification {
	case "effect-absent":
		return recoveryOutcome(stateFailed, "recovery-effect-absent", "Recovery observation established that the interrupted effect was absent.")
	case "effect-applied":
		applied, err := p.admitRuntimeResult(snapshot, runtimecontract.ApplyResult{
			Success: true, Snapshot: *proposal.Snapshot, ChangedAddresses: proposal.ChangedAddresses,
		})
		if err != nil {
			return unknown
		}
		out := recoveryOutcome(stateSucceeded, "recovery-effect-applied", "Recovery observation established and validated the interrupted effect.")
		out.applied = &applied
		return out
	default:
		return unknown
	}
}

func requiresIncumbentRecovery(data provider.OperationRecordData) bool {
	return data.Invocation != nil || data.Workflow != nil || schedulingRecoveryRequired(data.ParticipantResult)
}

func isolatedSnapshot(snapshot binding.RuntimeSnapshotV1) (binding.RuntimeSnapshotV1, error) {
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	var detached binding.RuntimeSnapshotV1
	if err := json.Unmarshal(raw, &detached); err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	return detached, nil
}

func (p *runtimeOwner) commit(ctx context.Context, previous provider.SnapshotState, original provider.OperationRecord, outcome settlement) (provider.SnapshotState, error) {
	record, event, err := p.terminalRecord(original, outcome)
	if err != nil {
		return provider.SnapshotState{}, err
	}
	input := provider.TerminalCommit{
		Snapshot: previous.Snapshot, Record: record, Audit: &event, Mode: provider.OperationOnly, ExpectedRevision: previous.Revision,
	}
	expected := previous
	if outcome.applied != nil && (outcome.applied.Success || !sameWire(outcome.applied.Snapshot, previous.Snapshot)) {
		if previous.Revision == math.MaxInt64 {
			return provider.SnapshotState{}, provider.ErrConflict
		}
		input.Snapshot, input.Mode = outcome.applied.Snapshot, provider.SnapshotBearing
		expected.Snapshot, expected.Revision = input.Snapshot, previous.Revision+1
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), p.supervision.Commit)
	defer cancel()
	next, err := storeCall(ctx, p, func(ctx context.Context) (provider.SnapshotState, error) {
		return p.store.CommitTerminalOperation(ctx, input)
	})
	if err == nil && next.Revision == expected.Revision && sameWire(next.Snapshot, expected.Snapshot) && ctx.Err() == nil {
		return next, nil
	}
	confirmed, match := p.confirmCommit(ctx, expected, record, event)
	if match {
		return confirmed, nil
	}
	p.poisoned.Store(true)
	return provider.SnapshotState{}, fault.New(fault.EvidenceIntegrity, "runtime-terminal-commit-unverified", nil)
}

//nolint:ireturn // Terminal records use the provider-owned sealed interface.
func (p *runtimeOwner) terminalRecord(original provider.OperationRecord, outcome settlement) (provider.OperationRecord, provider.AuditEvent, error) {
	data := provider.OperationData(original)
	if state, _ := data.Status.State.Value(); state == stateRunning && boundCancellationClaim(data.ParticipantResult) {
		data.ParticipantResult = nil
	}
	if err := attachSettlementEvidence(&data, outcome); err != nil {
		return nil, provider.AuditEvent{}, err
	}
	if err := settleDeliveryInvocationPayload(&data); err != nil {
		return nil, provider.AuditEvent{}, err
	}
	updated := referenceTimestamp(clock.Read(p.clock))
	if err := setTerminalStatus(&data.Status, outcome, updated); err != nil {
		return nil, provider.AuditEvent{}, err
	}
	record, err := provider.NewOperationRecord(data)
	if err != nil {
		return nil, provider.AuditEvent{}, err
	}
	scope := record.AdmissionContext()
	id, _ := record.Receipt().OperationId.Value()
	event := provider.AuditEvent{
		Timestamp: updated, Action: scope.OperationKind + "_terminal", Identity: scope.ActorID, Target: scope.TargetScope,
		OperationID: id, Reason: "operation-" + outcome.state, Allowed: true, Details: map[string]any{"state": outcome.state},
	}
	return record, event, nil
}

func attachSettlementEvidence(data *provider.OperationRecordData, outcome settlement) error {
	if data.Invocation != nil && (!data.Invocation.Consumed || outcome.release != nil) {
		data.Invocation.Reserved = false
		data.Invocation.ReleaseCommitment = outcome.release
	}
	if outcome.observation != nil {
		data.Observation = &outcome.observation.metadata
		data.RetainedObservations = outcome.observation.retained
	}
	if outcome.injectOutcome != nil {
		data.InjectOutcome = outcome.injectOutcome
		data.InjectEvidence = outcome.injectEvidence
	}
	if outcome.trialObservation != nil {
		data.TrialObservation = outcome.trialObservation
	}
	return attachWorkflowSettlement(data.Workflow, outcome)
}

func attachWorkflowSettlement(workflow *provider.WorkflowState, outcome settlement) error {
	if outcome.workflowResponse == nil && len(outcome.workflowContinuation) == 0 {
		return nil
	}
	if workflow == nil || workflow.Kind != checkpointKind || workflow.Response != nil || len(workflow.Continuation) != 0 ||
		outcome.workflowResponse != nil && workflow.Dispatch == nil {
		return provider.ErrConflict
	}
	workflow.Response, workflow.Continuation = outcome.workflowResponse, outcome.workflowContinuation
	return nil
}

func setTerminalStatus(status *binding.OperationStatusV1, outcome settlement, updated string) error {
	if err := setField(&status.State, outcome.state); err != nil {
		return err
	}
	if err := setField(&status.UpdatedAt, updated); err != nil {
		return err
	}
	if err := setField(&status.Diagnostics, terminalDiagnostics(outcome)); err != nil {
		return err
	}
	changed := slices.Clone(outcome.changedAddresses)
	if changed == nil {
		changed = []string{}
	}
	if outcome.applied != nil {
		changed = append(changed, outcome.applied.ChangedAddresses...)
	}
	return setField(&status.ChangedAddresses, changed)
}

func referenceTimestamp(instant time.Time) string {
	instant = instant.UTC().Truncate(time.Microsecond)
	if instant.Nanosecond() == 0 {
		return instant.Format(time.RFC3339)
	}
	return instant.Format("2006-01-02T15:04:05.000000Z")
}

func setField[T any](field *binding.Field[T], value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return field.UnmarshalJSON(data)
}

func (p *runtimeOwner) confirmCommit(ctx context.Context, expected provider.SnapshotState, record provider.OperationRecord, audit provider.AuditEvent) (provider.SnapshotState, bool) {
	actual, err := p.loadSnapshot(ctx)
	if err != nil || actual.Revision != expected.Revision || !sameWire(actual.Snapshot, expected.Snapshot) {
		return provider.SnapshotState{}, false
	}
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil || !provider.RecordsEqual(record, records[audit.OperationID]) {
		return provider.SnapshotState{}, false
	}
	events, err := storeCall(ctx, p, p.store.ReadAudit)
	if err != nil {
		return provider.SnapshotState{}, false
	}
	want, err := commitmentOf(audit)
	if err != nil {
		return provider.SnapshotState{}, false
	}
	for _, event := range events {
		if event.OperationID != audit.OperationID || event.Action != audit.Action || event.Timestamp != audit.Timestamp {
			continue
		}
		got, err := commitmentOf(event)
		if err == nil && got == want && ctx.Err() == nil {
			return actual, true
		}
	}
	return provider.SnapshotState{}, false
}
