package control

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const deliveryToolDispatchAction = "dispatch_participant_tool_action"

// grantDispatch commits the dispatch crossing and the running child record
// in one participant transition. Any failure leaves the effect unresolved;
// the grant is returned only after the running record commits.
func (port *deliveryToolPort) grantDispatch(ctx context.Context, entry *deliveryToolEntry, cut CrossingCut,
	governed runtimecontract.ParticipantActionRequest, baseline provider.SnapshotState) (runtimecontract.ToolActionReceipt, string, error) {
	running, err := port.commitDispatch(ctx, entry, cut, governed, baseline)
	if err != nil {
		port.markUnresolved(true)
		return runtimecontract.ToolActionReceipt{}, "", dispatchUnretained()
	}
	entry.record, entry.state, entry.admission = running, toolDispatched, governed
	return port.receipt(entry), "", nil
}

// dispatchUnretained reports a dispatch grant that the ledger did not retain.
func dispatchUnretained() error {
	return fault.New(fault.Operational, "runtime-participant-tool-dispatch-unretained", nil)
}

// commitDispatch retains the proof-bearing admission in the running child
// and commits it with the dispatch crossing.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (port *deliveryToolPort) commitDispatch(ctx context.Context, entry *deliveryToolEntry, cut CrossingCut,
	governed runtimecontract.ParticipantActionRequest, baseline provider.SnapshotState) (provider.OperationRecord, error) {
	p := port.owner
	wire, err := admissionWire(governed)
	if err != nil {
		return nil, err
	}
	running, event, err := port.ledger.runningRecord(entry.record, map[string]any{keyDeliveryTool: map[string]any{keyAdmissionOrdinal: entry.ordinal, keyAdmission: wire}})
	if err != nil {
		return nil, err
	}
	event.Details, event.Action = cut.Audit.Details, deliveryToolDispatchAction
	participant := cut.Intent.ParticipantAddress
	p.mutation.Lock()
	defer p.mutation.Unlock()
	return running, p.publishParticipantWrite(ctx, provider.Transition{
		ParticipantAddress: participant, ExpectedRevision: baseline.Revision, Snapshot: cut.NextSnapshot, ExpectedHistoryHeads: cut.ExpectedHistoryHeads,
		ExpectedHead: cut.ExpectedHistoryHeads[crossingHistory+":"+participant], Record: running, Audit: event,
	})
}

// settleUnknown settles an open child with a runtime-written unknown or
// withheld result.
func (port *deliveryToolPort) settleUnknown(ctx context.Context, entry *deliveryToolEntry, outcome, failureClass string) error {
	status := policyUnknown
	if outcome == toolWithheld {
		status = controlEffectWithheld
	}
	input := entry.admission.Input()
	document := map[string]any{keyStatus: status, keyParticipantAddress: input.ParticipantAddress, keyEpisodeID: port.invocation.episode, keyActionInstanceID: entry.id,
		keyActionContractAddress: input.ActionContractAddress, keyObservationPoint: port.observationPoint(entry), keyFailureClass: failureClass}
	result, err := admission.AdmitFragment(port.owner.validator, admission.ParticipantActionResult, document, snapshotLimits())
	if err != nil {
		return err
	}
	return port.settle(ctx, entry, outcome, result)
}

// settle ports Python settle_delivery_tool. It appends the three v2 history
// events with their temporal assessments and commits them with the terminal
// child record in one participant transition.
func (port *deliveryToolPort) settle(ctx context.Context, entry *deliveryToolEntry, outcome string, result admission.Fragment) error {
	p := port.owner
	ctx = context.WithoutCancel(ctx)
	if outcome == toolIndeterminate {
		port.markUnresolved(false)
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return err
	}
	settledAt := referenceTimestamp(clock.Read(p.clock))
	input := entry.admission.Input()
	native := []admission.Fragment{}
	for _, proof := range asList(asObject(result.Document())[keyTemporalEvidence]) {
		fragment, proofErr := admission.AdmitFragment(p.validator, admission.ParticipantTemporalEvidence, proof, snapshotLimits())
		if proofErr != nil {
			return proofErr
		}
		native = append(native, fragment)
	}
	assessments, err := p.assessTemporal(input, native, baseline.Snapshot, outcome != toolWithheld)
	if err != nil {
		return err
	}
	events := port.historyEvents(entry, outcome, result, settledAt)
	events[len(events)-1]["temporal_assessments"] = assessments
	added := make([]any, len(events))
	for i, event := range events {
		added[i] = event
	}
	next, err := appendBehaviorEvents(baseline.Snapshot, port.invocation.participant, added)
	if err != nil {
		return err
	}
	if _, err = p.checkedSnapshot(next); err != nil {
		return err
	}
	terminal, event, err := port.ledger.settlementRecord(entry.record, outcome, result)
	if err != nil {
		return err
	}
	p.mutation.Lock()
	err = p.publishEffectResult(ctx, port.invocation.participant, baseline, next, terminal, event)
	p.mutation.Unlock()
	if err != nil {
		return err
	}
	entry.record, entry.state, entry.settlement, entry.result, entry.settledAt = terminal, toolSettled, outcome, result, settledAt
	if outcome != toolIndeterminate {
		port.registry.release(entry.id)
	}
	return nil
}

// historyEvents ports participant_tool_history_events with the v2 delivery context.
func (port *deliveryToolPort) historyEvents(entry *deliveryToolEntry, outcome string, result admission.Fragment, settledAt string) []map[string]any {
	input := entry.admission.Input()
	compact := compactToolResult(result.Document())
	status, _ := compact[keyStatus].(string)
	digested := digest.SHA256([]byte(entry.id + "\x00" + outcome + "\x00" + status))
	contexts := fragmentDocuments(input.TemporalContexts)
	common := func(event map[string]any) map[string]any {
		event[keyParticipantAddress], event[keyEpisodeID], event[keyActionInstanceID] = input.ParticipantAddress, port.invocation.episode, entry.id
		event[keyActionContractAddress], event["phase_realization"] = input.ActionContractAddress, phaseRuntimeMediated
		event["invocation_tool_context"] = map[string]any{
			keySemantics: deliveryToolSemantics, "invocation_id": port.invocation.id, "delivery_operation_ref": port.invocation.delivery,
			keyToolAffordanceAddress: entry.request.ToolAffordanceAddress, keyToolCallID: entry.request.ToolCallID, keyAdmissionOrdinal: entry.ordinal,
			"settlement": outcome, keyExecutionScopeRef: port.invocation.scope, keyExecutionGeneration: port.invocation.generation,
		}
		if len(contexts) > 0 {
			event["temporal_contexts"] = contexts
		}
		return event
	}
	observation := observationTerminal
	if outcome == toolIndeterminate {
		observation = "orphaned_action"
	}
	identity := asObject(asObject(input.ImplementationSelection.Document())["implementation_identity"])
	emitted := common(map[string]any{
		keyEventType: eventObservationEmitted, keyTimestamp: settledAt, keyObservationBoundaryAddress: input.ObservationBoundaryAddress,
		"observation_status": observation, keyLifecyclePhase: "observation_emission", keyPostStateDigest: digested, keyActionResult: compact,
	})
	if refs := asList(compact[keyEvidenceRefs]); len(refs) > 0 {
		emitted["details"] = map[string]any{keyEvidenceRefs: refs}
	}
	return []map[string]any{
		common(map[string]any{
			keyEventType: eventActionAttempted, keyTimestamp: entry.admittedAt, keyLifecyclePhase: "selection_or_admission", "admission_disposition": toolAdmitted,
			"actor_provenance": fmt.Sprintf("participant-implementation:%v@%v", identity["name"], identity["version"]),
		}),
		common(map[string]any{
			keyEventType: eventStateTransitionRecorded, keyTimestamp: settledAt, keyLifecyclePhase: "state_update_commit",
			keyStateTransitionKind: "participant_tool_action_settled", keyPostStateDigest: digested,
		}),
		emitted,
	}
}

// deliveryToolChild reports a retained child claim of a delivery invocation.
func deliveryToolChild(record provider.OperationRecord) bool {
	payload, err := toolPayload(provider.OperationData(record).ParticipantResult)
	return err == nil && payload[keyDeliveryTool] != nil
}

// reconcileDeliveryChildren settles every open retained child of the
// invocation that the port does not hold. A claim may commit before its
// acknowledgement is lost.
func (p *runtimeOwner) reconcileDeliveryChildren(ctx context.Context, invocation string, held map[string]*deliveryToolEntry) error {
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return err
	}
	for id := range records {
		record := retainedOperationAt(records, id)
		if record == nil {
			return fault.New(fault.EvidenceIntegrity, "runtime-record-scope-invalid", nil)
		}
		parent := record.AdmissionContext().ParentOperationID
		state, _ := record.Status().State.Value()
		if parent == nil || *parent != invocation || held[id] != nil || state != stateAccepted && state != stateRunning || !deliveryToolChild(record) {
			continue
		}
		if err = p.reconcileDeliveryTool(ctx, record, records); err != nil {
			return err
		}
	}
	return nil
}

// reconcileDeliveryTool ports Python reconcile_delivery_tool. An accepted
// child is withheld; a running child is indeterminate. Both settle with
// their v2 history.
func (p *runtimeOwner) reconcileDeliveryTool(ctx context.Context, record provider.OperationRecord, records map[string]provider.OperationRecord) error {
	refused := fault.New(fault.EvidenceIntegrity, "runtime-delivery-tool-recovery-invalid", nil)
	parentID := record.AdmissionContext().ParentOperationID
	if parentID == nil {
		return refused
	}
	parent := retainedOperationAt(records, *parentID)
	if parent == nil {
		return refused
	}
	var stored struct {
		Contract string `json:"contract_id"`
		Payload  struct {
			Binding any `json:"binding"`
		} `json:"payload"`
	}
	if json.Unmarshal(provider.OperationData(parent).ParticipantResult, &stored) != nil || stored.Contract != deliveryInvocationContract {
		return refused
	}
	invocation, err := decodeDeliveryInvocation(stored.Payload.Binding)
	if err != nil {
		return refused
	}
	entry, err := retainedDeliveryEntry(record, invocation)
	if err != nil {
		return refused
	}
	port := &deliveryToolPort{owner: p, invocation: invocation, ledger: &toolLedger{owner: p, parent: parent}, registry: newToolRegistry(),
		entries: map[string]*deliveryToolEntry{}, byAction: map[string]*deliveryToolEntry{}, decisions: map[string]runtimecontract.ToolActionDecision{}}
	outcome := toolIndeterminate
	if entry.state == toolAdmitted {
		outcome = toolWithheld
	}
	return port.settleUnknown(ctx, entry, outcome, interrupted)
}

// retainedDeliveryEntry rebuilds a port entry from a retained child claim.
// The claim must name the parent invocation.
func retainedDeliveryEntry(record provider.OperationRecord, invocation deliveryInvocation) (*deliveryToolEntry, error) {
	payload, err := toolPayload(provider.OperationData(record).ParticipantResult)
	if err != nil {
		return nil, err
	}
	var claim struct {
		Kind                         string   `json:"kind"`
		ToolCallID                   string   `json:"tool_call_id"`
		InvocationActionInstanceID   string   `json:"invocation_action_instance_id"`
		ParticipantAddress           string   `json:"participant_address"`
		EpisodeID                    string   `json:"episode_id"`
		ParticipantImplementationRef string   `json:"participant_implementation_ref"`
		ToolAffordanceAddress        string   `json:"tool_affordance_address"`
		ActionContractAddress        string   `json:"action_contract_address"`
		ObservationBoundaryAddress   string   `json:"observation_boundary_address"`
		TargetAddresses              []string `json:"target_addresses"`
		ExecutionScopeRef            string   `json:"execution_scope_ref"`
		ExecutionGeneration          int64    `json:"execution_generation"`
		Delivery                     struct {
			Ordinal   int             `json:"admission_ordinal"`
			Admission json.RawMessage `json:"admission"`
		} `json:"delivery_tool"`
	}
	if err = encodeTo(payload, &claim); err != nil {
		return nil, err
	}
	request := runtimecontract.ToolActionRequest{
		ToolCallID: claim.ToolCallID, InvocationActionInstanceID: claim.InvocationActionInstanceID, ParticipantAddress: claim.ParticipantAddress,
		EpisodeID: claim.EpisodeID, ParticipantImplementationRef: claim.ParticipantImplementationRef, ToolAffordanceAddress: claim.ToolAffordanceAddress,
		ActionContractAddress: claim.ActionContractAddress, ObservationBoundaryAddress: claim.ObservationBoundaryAddress,
		TargetAddresses: slices.Clone(claim.TargetAddresses), ExecutionScopeRef: claim.ExecutionScopeRef, ExecutionGeneration: claim.ExecutionGeneration,
	}
	if claim.Kind != toolActionContract || request.InvocationActionInstanceID != invocation.id || request.ParticipantAddress != invocation.participant ||
		request.EpisodeID != invocation.episode || request.ParticipantImplementationRef != invocation.implementation ||
		request.ExecutionScopeRef != invocation.scope || request.ExecutionGeneration != invocation.generation {
		return nil, invalidCommand()
	}
	admitted, err := runtimecontract.UnmarshalParticipantAction(claim.Delivery.Admission)
	if err != nil {
		return nil, err
	}
	id, _ := record.Receipt().OperationId.Value()
	submitted, _ := record.Receipt().SubmittedAt.Value()
	state := toolDispatched
	if value, _ := record.Status().State.Value(); value == stateAccepted {
		state = toolAdmitted
	}
	return &deliveryToolEntry{request: request, id: id, ordinal: claim.Delivery.Ordinal, admittedAt: submitted, record: record, admission: admitted, state: state}, nil
}

// recoverDeliveryTool settles one interrupted delivery tool child at
// startup and returns the committed state.
func (p *runtimeOwner) recoverDeliveryTool(ctx context.Context, record provider.OperationRecord, records map[string]provider.OperationRecord) (provider.SnapshotState, error) {
	if err := p.reconcileDeliveryTool(ctx, record, records); err != nil {
		return provider.SnapshotState{}, err
	}
	return p.loadSnapshot(ctx)
}
