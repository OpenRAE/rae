package control

import (
	"context"
	"encoding/json"
	"slices"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// Delivery tool refusals that the v1 port does not report.
const (
	refuseAuthorityDenied   = "authority_denied"
	refuseTemporalUnmet     = "temporal_guarantee_unsatisfied"
	deliveryToolStageAdmit  = "admit"
	deliveryToolStageDispat = "dispatch"
)

// deliveryToolOffer is one installed execution offer of the participant runtime.
type deliveryToolOffer struct {
	BindingID      string   `json:"binding_id"`
	Action         string   `json:"action_contract_address"`
	Implementation string   `json:"participant_implementation_ref"`
	Targets        []string `json:"target_addresses"`
	Digests        []string `json:"temporal_contract_digests"`
	MaxAttempts    int64    `json:"max_action_attempts"`
	MaxInFlight    int64    `json:"max_in_flight"`
}

// deliveryToolConfiguration holds the v2 claim limits and the installed offers.
type deliveryToolConfiguration struct {
	maxActions    *int64
	maxConcurrent int64
	offers        []deliveryToolOffer
}

// deliveryToolEntry is one admitted tool action of a delivery invocation.
type deliveryToolEntry struct {
	request     runtimecontract.ToolActionRequest
	evidence    admission.Fragment
	id          string
	ordinal     int
	admittedAt  string
	record      provider.OperationRecord
	interaction *executionBinding
	admission   runtimecontract.ParticipantActionRequest
	offer       deliveryToolOffer
	state       string
	settlement  string
	result      admission.Fragment
	settledAt   string
}

// deliveryToolPort is the runtime-owned tool port of one admitted delivery
// invocation. One call runs at a time; a concurrent call is refused. Every
// admission and dispatch passes the live cut, the crossing policy and the
// flow sinks. A dispatch receipt is a one-use grant.
type deliveryToolPort struct {
	owner         *runtimeOwner
	identity      Identity
	invocation    deliveryInvocation
	spec          injectDeliverySpec
	configuration *deliveryToolConfiguration
	bindings      []invocationToolBinding
	temporal      []map[string]any
	ledger        *toolLedger
	registry      *toolRegistry

	work           sync.Mutex
	mu             sync.Mutex
	closed         bool
	unresolved     bool
	ledgerFailures int
	entries        map[string]*deliveryToolEntry
	byAction       map[string]*deliveryToolEntry
	decisions      map[string]runtimecontract.ToolActionDecision
}

// newDeliveryToolPort compiles the delivery's tool relation for the selected
// implementation and the claimed limits.
func (p *runtimeOwner) newDeliveryToolPort(identity Identity, invocation deliveryInvocation, parent provider.OperationRecord) (*deliveryToolPort, error) {
	port := &deliveryToolPort{owner: p, identity: identity, invocation: invocation, ledger: &toolLedger{owner: p, parent: parent}, registry: newToolRegistry(),
		entries: map[string]*deliveryToolEntry{}, byAction: map[string]*deliveryToolEntry{}, decisions: map[string]runtimecontract.ToolActionDecision{}}
	configuration, claimed, err := deliveryToolClaim(p.target.manifest)
	if err != nil || !claimed || p.delivery == nil {
		return nil, deliveryInvocationUnavailable()
	}
	port.configuration = &configuration
	deliveries, _ := p.delivery.model.Document()["participant_inject_deliveries"].(map[string]any)
	address, _ := invocation.application.DeliveryAddress.Value()
	if err = encodeTo(deliveries[address], &port.spec); err != nil || port.spec.Participant != invocation.participant {
		return nil, deliveryInvocationUnavailable()
	}
	bindings, temporal, err := processor.ParticipantInvocationTools(p.delivery.model, port.spec.Specification, invocation.implementation, configuration.maxActions, configuration.maxConcurrent)
	if err != nil || json.Unmarshal(bindings, &port.bindings) != nil || json.Unmarshal(temporal, &port.temporal) != nil {
		return nil, deliveryInvocationUnavailable()
	}
	return port, nil
}

func (port *deliveryToolPort) Identity() runtimecontract.InvocationToolIdentity {
	invocation := port.invocation
	return runtimecontract.InvocationToolIdentity{
		InvocationActionInstanceID: invocation.id, ParticipantAddress: invocation.participant, EpisodeID: invocation.episode,
		ParticipantImplementationRef: invocation.implementation, ExecutionScopeRef: invocation.scope, ObservationPoint: "invocation:" + invocation.id,
		ExecutionGeneration: invocation.generation,
	}
}

func (port *deliveryToolPort) Closed() bool {
	port.mu.Lock()
	defer port.mu.Unlock()
	return port.closed
}

func (port *deliveryToolPort) hasUnresolvedEffects() bool {
	port.mu.Lock()
	defer port.mu.Unlock()
	return port.unresolved
}

func (port *deliveryToolPort) markUnresolved(ledgerFailure bool) {
	port.mu.Lock()
	defer port.mu.Unlock()
	port.unresolved = true
	if ledgerFailure {
		port.ledgerFailures++
	}
	port.registry.markUnresolved()
}

// call runs one port operation. A closed port or a busy port refuses. A
// refused authority maps to authority_denied, an invalid value to
// outcome_invalid and any other failure to ledger_unavailable with an
// unresolved effect.
func (port *deliveryToolPort) call(handler func() (string, error)) string {
	port.mu.Lock()
	closed := port.closed
	port.mu.Unlock()
	if closed {
		return refuseClosed
	}
	if !port.work.TryLock() {
		return refuseStateConflict
	}
	defer port.work.Unlock()
	if port.Closed() {
		return refuseClosed
	}
	refusal, err := handler()
	if err == nil {
		return refusal
	}
	category, _ := fault.CategoryOf(err)
	if category == fault.Conflict || category == fault.Authorization || category == fault.NotFound {
		return refuseAuthorityDenied
	}
	if category == fault.InvalidInput {
		return refuseOutcomeInvalid
	}
	port.markUnresolved(true)
	return refuseLedger
}

func (port *deliveryToolPort) Admit(ctx context.Context, request runtimecontract.ToolActionRequest) (runtimecontract.ToolActionDecision, error) {
	return valueFree(port.doAdmit(ctx, request))
}

func (port *deliveryToolPort) doAdmit(ctx context.Context, request runtimecontract.ToolActionRequest) (runtimecontract.ToolActionDecision, error) {
	return port.AdmitWithEvidence(ctx, request, nil)
}

func (port *deliveryToolPort) AdmitWithEvidence(ctx context.Context, request runtimecontract.ToolActionRequest, crossing admission.Fragment) (runtimecontract.ToolActionDecision, error) {
	return valueFree(port.admitWithEvidence(ctx, request, crossing))
}

func (port *deliveryToolPort) admitWithEvidence(ctx context.Context, request runtimecontract.ToolActionRequest, crossing admission.Fragment) (runtimecontract.ToolActionDecision, error) {
	if err := request.Validate(); err != nil {
		return runtimecontract.ToolActionDecision{}, err
	}
	request.TargetAddresses = slices.Clone(request.TargetAddresses)
	var decision runtimecontract.ToolActionDecision
	refusal := port.call(func() (string, error) {
		var refusal string
		var err error
		decision, refusal, err = port.admit(ctx, request, crossing)
		return refusal, err
	})
	if refusal != "" {
		return toolRefused(request.ToolCallID, refusal), nil
	}
	return decision, nil
}

func (port *deliveryToolPort) admit(ctx context.Context, request runtimecontract.ToolActionRequest, crossing admission.Fragment) (runtimecontract.ToolActionDecision, string, error) {
	if prior := port.entries[request.ToolCallID]; prior != nil {
		if !sameToolRequest(prior.request, request) || !sameEvidence(prior.evidence, crossing) {
			return runtimecontract.ToolActionDecision{}, refuseRequestConflict, nil
		}
		return port.decisions[request.ToolCallID], "", nil
	}
	binding, refusal := port.toolBinding(request)
	if refusal == "" && port.configuration.maxActions != nil && int64(len(port.entries)) >= *port.configuration.maxActions {
		refusal = refuseAdmissionLimit
	}
	if refusal == "" && port.hasUnresolvedEffects() {
		refusal = refuseUnresolved
	}
	if refusal != "" {
		return runtimecontract.ToolActionDecision{}, refusal, nil
	}
	id := toolActionID(port.invocation.id, port.invocation.episode, port.invocation.generation, request.ToolCallID)
	baseline, err := port.owner.loadSnapshot(ctx)
	if err != nil {
		return runtimecontract.ToolActionDecision{}, "", err
	}
	admitted, err := port.actionAdmission(request, binding, id, baseline)
	if err != nil {
		return runtimecontract.ToolActionDecision{}, "", err
	}
	cut, governed, state, err := port.prepareCrossing(ctx, request, admitted, crossing, deliveryToolStageAdmit)
	if err != nil || cut == nil {
		return runtimecontract.ToolActionDecision{}, refuseAuthorityDenied, err
	}
	return port.retainAdmission(ctx, request, crossing, id, *cut, governed, state)
}

func sameEvidence(left, right admission.Fragment) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return sameWire(left.Document(), right.Document())
}

// retainAdmission publishes the admitted crossing, then claims the child
// record that retains the governed admission. A retried claim keeps the
// first binding.
func (port *deliveryToolPort) retainAdmission(ctx context.Context, request runtimecontract.ToolActionRequest, crossing admission.Fragment, id string,
	cut CrossingCut, governed runtimecontract.ParticipantActionRequest, baseline provider.SnapshotState) (runtimecontract.ToolActionDecision, string, error) {
	p := port.owner
	if err := port.commitAdmissionCrossing(ctx, baseline, cut); err != nil {
		return runtimecontract.ToolActionDecision{}, "", err
	}
	if port.Closed() {
		return runtimecontract.ToolActionDecision{}, "", fault.New(fault.Conflict, "runtime-participant-delivery-invocation-closed", nil)
	}
	actual := governedToolRequest(request, governed)
	binding, refusal := port.toolBinding(actual)
	if refusal != "" {
		return runtimecontract.ToolActionDecision{}, refusal, nil
	}
	offer, _ := port.executionOffer(actual)
	attempts := int64(0)
	for _, entry := range port.entries {
		if entry.offer.BindingID == offer.BindingID {
			attempts++
		}
	}
	if attempts >= offer.MaxAttempts {
		return runtimecontract.ToolActionDecision{}, refuseAdmissionLimit, nil
	}
	wire, err := admissionWire(governed)
	if err != nil {
		return runtimecontract.ToolActionDecision{}, "", err
	}
	admittedAt := referenceTimestamp(clock.Read(p.clock))
	record, err := port.ledger.admissionRecord(id, request, admittedAt, map[string]any{keyDeliveryTool: map[string]any{keyAdmissionOrdinal: len(port.entries), keyAdmission: wire}})
	if err != nil {
		return runtimecontract.ToolActionDecision{}, "", err
	}
	if err = port.claimAdmission(ctx, id, record); err != nil {
		return runtimecontract.ToolActionDecision{}, "", err
	}
	entry := &deliveryToolEntry{request: request, evidence: crossing, id: id, ordinal: len(port.entries), admittedAt: admittedAt, record: record,
		interaction: binding.Interaction, admission: governed, offer: offer, state: toolAdmitted}
	port.entries[request.ToolCallID], port.byAction[id] = entry, entry
	decision := runtimecontract.ToolActionDecision{ToolCallID: request.ToolCallID, Admitted: true, ActionInstanceID: new(id), Binding: governed}
	port.decisions[request.ToolCallID] = decision
	return decision, "", nil
}

// claimAdmission ports the Python _retain_admission claim. A claim whose
// acknowledgement is lost is kept only when the store holds the exact
// candidate. Any other failure or a different incumbent leaves the effect
// unresolved.
func (port *deliveryToolPort) claimAdmission(ctx context.Context, id string, record provider.OperationRecord) error {
	claimed, err := port.ledger.claim(ctx, record)
	if err != nil {
		records, loadErr := storeCall(ctx, port.owner, port.owner.store.LoadRecords)
		if loadErr != nil || !provider.RecordsEqual(records[id], record) {
			port.markUnresolved(true)
			return err
		}
		claimed = records[id]
	}
	if !provider.RecordsEqual(claimed, record) {
		port.markUnresolved(false)
		return deliveryToolConflict("runtime-participant-tool-claim-binding")
	}
	return nil
}

func (port *deliveryToolPort) Dispatch(ctx context.Context, action string) (runtimecontract.ToolActionReceipt, error) {
	return valueFree(port.doDispatch(ctx, action))
}

func (port *deliveryToolPort) doDispatch(ctx context.Context, action string) (runtimecontract.ToolActionReceipt, error) {
	return port.DispatchWithEvidence(ctx, action, nil)
}

func (port *deliveryToolPort) DispatchWithEvidence(ctx context.Context, action string, temporal []admission.Fragment) (runtimecontract.ToolActionReceipt, error) {
	return valueFree(port.dispatchWithEvidence(ctx, action, temporal))
}

func (port *deliveryToolPort) dispatchWithEvidence(ctx context.Context, action string, temporal []admission.Fragment) (runtimecontract.ToolActionReceipt, error) {
	for _, proof := range temporal {
		if admission.CheckFragment(proof, admission.ParticipantTemporalEvidence) != nil {
			return runtimecontract.ToolActionReceipt{}, invalidCommand()
		}
	}
	var receipt runtimecontract.ToolActionReceipt
	refusal := port.call(func() (string, error) {
		var refusal string
		var err error
		receipt, refusal, err = port.dispatch(ctx, action, slices.Clone(temporal))
		return refusal, err
	})
	if refusal != "" {
		return toolRejected(action, refusal), nil
	}
	return receipt, nil
}

func (port *deliveryToolPort) dispatch(ctx context.Context, action string, proofs []admission.Fragment) (runtimecontract.ToolActionReceipt, string, error) {
	entry := port.byAction[action]
	if refusal := port.dispatchRefusal(entry); refusal != "" {
		return runtimecontract.ToolActionReceipt{}, refusal, nil
	}
	admitted, bound := withTemporalEvidence(entry.admission, proofs)
	if !bound {
		return runtimecontract.ToolActionReceipt{}, refuseOutcomeInvalid, nil
	}
	cut, governed, baseline, err := port.prepareCrossing(ctx, entry.request, admitted, entry.evidence, deliveryToolStageDispat)
	if err != nil || cut == nil {
		return runtimecontract.ToolActionReceipt{}, refuseAuthorityDenied, err
	}
	same, err := sameAdmission(governed, admitted)
	switch {
	case err != nil:
		return runtimecontract.ToolActionReceipt{}, "", err
	case !same:
		return runtimecontract.ToolActionReceipt{}, refuseStateConflict, nil
	}
	if invalid, timeErr := port.invalidDispatchTime(governed, baseline); timeErr != nil || invalid {
		return runtimecontract.ToolActionReceipt{}, refuseTemporalUnmet, timeErr
	}
	if !port.registry.reserve(port.invocation.id, action, entry.interaction) {
		return runtimecontract.ToolActionReceipt{}, refuseSemanticConflict, nil
	}
	return port.grantDispatch(ctx, entry, *cut, governed, baseline)
}

// withTemporalEvidence binds the admitted request again with the dispatch proofs.
//
//nolint:ireturn // The admitted request is the portable role interface of contract/runtime.
func withTemporalEvidence(admitted runtimecontract.ParticipantActionRequest, proofs []admission.Fragment) (runtimecontract.ParticipantActionRequest, bool) {
	input := admitted.Input()
	input.TemporalEvidence = proofs
	bound, err := runtimecontract.BindParticipantAction(input)
	return bound, err == nil
}

func (port *deliveryToolPort) dispatchRefusal(entry *deliveryToolEntry) string {
	switch {
	case entry == nil:
		return refuseActionUnknown
	case entry.state != toolAdmitted:
		return refuseStateConflict
	case port.hasUnresolvedEffects():
		return refuseUnresolved
	}
	total, onOffer := int64(0), int64(0)
	for _, other := range port.entries {
		if other.state == toolDispatched {
			total++
			if other.offer.BindingID == entry.offer.BindingID {
				onOffer++
			}
		}
	}
	if total >= port.configuration.maxConcurrent || onOffer >= entry.offer.MaxInFlight {
		return refuseConcurrencyLimit
	}
	return ""
}

func (port *deliveryToolPort) receipt(entry *deliveryToolEntry) runtimecontract.ToolActionReceipt {
	receipt := runtimecontract.ToolActionReceipt{ActionInstanceID: entry.id, Accepted: true, Binding: entry.admission}
	if entry.settlement != "" {
		receipt.Settlement = new(entry.settlement)
	}
	return receipt
}

func (port *deliveryToolPort) Complete(ctx context.Context, action string, outcome admission.Fragment) (runtimecontract.ToolActionReceipt, error) {
	var receipt runtimecontract.ToolActionReceipt
	refusal := port.call(func() (string, error) {
		entry := port.byAction[action]
		if entry == nil {
			return refuseActionUnknown, nil
		}
		detached := port.detachedOutcome(entry, outcome)
		switch {
		case entry.state == toolSettled:
			if entry.settlement != toolCompleted || detached == nil || !sameWire(entry.result.Document(), detached.Document()) {
				return refuseOutcomeConflict, nil
			}
		case entry.state != toolDispatched:
			return refuseStateConflict, nil
		case detached == nil:
			return refuseOutcomeInvalid, nil
		default:
			if err := port.settle(ctx, entry, toolCompleted, detached); err != nil {
				return "", err
			}
		}
		receipt = port.receipt(entry)
		return "", nil
	})
	if refusal != "" {
		return toolRejected(action, refusal), nil
	}
	return receipt, nil
}

// detachedOutcome admits a terminal consumer outcome that names this
// action, its episode and its expected observation point, and that carries
// no resource measurements.
//
//nolint:ireturn // Results are sealed admission fragments.
func (port *deliveryToolPort) detachedOutcome(entry *deliveryToolEntry, outcome admission.Fragment) admission.Fragment {
	if outcome == nil {
		return nil
	}
	document, err := transportObject(outcome.Document())
	if err != nil {
		return nil
	}
	detached, err := admission.AdmitFragment(port.owner.validator, admission.ParticipantActionResult, document, snapshotLimits())
	status, _ := document[keyStatus].(string)
	if err != nil || !slices.Contains(deliveryOutcomeStatuses(), status) ||
		document[keyEpisodeID] != port.invocation.episode || len(asList(document["resource_measurements"])) != 0 || document[keyObservationPoint] != port.observationPoint(entry) {
		return nil
	}
	input := entry.admission.Input()
	input.ActionResult = detached
	if _, err = runtimecontract.BindParticipantAction(input); err != nil {
		return nil
	}
	return detached
}

func (port *deliveryToolPort) observationPoint(entry *deliveryToolEntry) string {
	if contexts := entry.admission.Input().TemporalContexts; len(contexts) > 0 {
		if point, ok := asObject(contexts[0].Document())[keyObservationPoint].(string); ok {
			return point
		}
	}
	return "invocation:" + port.invocation.id
}

func (port *deliveryToolPort) Cancel(ctx context.Context, action string) (runtimecontract.ToolActionReceipt, error) {
	var receipt runtimecontract.ToolActionReceipt
	refusal := port.call(func() (string, error) {
		entry := port.byAction[action]
		if entry == nil {
			return refuseActionUnknown, nil
		}
		if entry.state == toolAdmitted {
			if err := port.settleUnknown(ctx, entry, toolWithheld, interrupted); err != nil {
				return "", err
			}
		}
		if entry.settlement != toolWithheld {
			return refuseStateConflict, nil
		}
		receipt = port.receipt(entry)
		return "", nil
	})
	if refusal != "" {
		return toolRejected(action, refusal), nil
	}
	return receipt, nil
}

func (port *deliveryToolPort) ReportUnknown(ctx context.Context, action, failureClass string) (runtimecontract.ToolActionReceipt, error) {
	var receipt runtimecontract.ToolActionReceipt
	refusal := port.call(func() (string, error) {
		entry := port.byAction[action]
		switch {
		case entry == nil:
			return refuseActionUnknown, nil
		case !unknownEffectClass(failureClass):
			return refuseOutcomeInvalid, nil
		case entry.state == toolDispatched:
			if err := port.settleUnknown(ctx, entry, toolIndeterminate, failureClass); err != nil {
				return "", err
			}
		}
		if entry.settlement != toolIndeterminate || asObject(entry.result.Document())[keyFailureClass] != failureClass {
			return refuseStateConflict, nil
		}
		receipt = port.receipt(entry)
		return "", nil
	})
	if refusal != "" {
		return toolRejected(action, refusal), nil
	}
	return receipt, nil
}

// finish closes admission, waits for a running call and settles every open
// child. An admitted child is withheld; a dispatched child is indeterminate.
// It then settles any retained child claim that never reached the port.
func (port *deliveryToolPort) finish(ctx context.Context) {
	port.mu.Lock()
	port.closed = true
	port.mu.Unlock()
	port.work.Lock()
	defer port.work.Unlock()
	ordered := make([]*deliveryToolEntry, 0, len(port.entries))
	for _, entry := range port.entries {
		ordered = append(ordered, entry)
	}
	slices.SortFunc(ordered, func(a, b *deliveryToolEntry) int { return a.ordinal - b.ordinal })
	for _, entry := range ordered {
		outcome := toolIndeterminate
		switch entry.state {
		case toolSettled:
			continue
		case toolAdmitted:
			outcome = toolWithheld
		}
		if err := port.settleUnknown(ctx, entry, outcome, interrupted); err != nil {
			port.markUnresolved(true)
		}
	}
	if err := port.owner.reconcileDeliveryChildren(ctx, port.invocation.id, port.byAction); err != nil {
		port.markUnresolved(true)
	}
}
