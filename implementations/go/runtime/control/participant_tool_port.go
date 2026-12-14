package control

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// Tool action settlements.
const (
	toolCompleted     = stateCompleted
	toolWithheld      = controlEffectWithheld
	toolIndeterminate = "indeterminate"
)

// Tool action refusals, as the portable port reports them.
const (
	refuseInactive          = "invocation_inactive"
	refuseClosed            = "invocation_closed"
	refuseMismatch          = "invocation_mismatch"
	refuseBindingUnknown    = "binding_unknown"
	refuseBindingAmbiguous  = "binding_ambiguous"
	refuseBoundaryUnbound   = "observation_boundary_unbound"
	refuseTargetUnbound     = "target_unbound"
	refuseTemporalBinding   = "temporal_binding_unsupported"
	refuseOfferMissing      = "execution_offer_missing"
	refuseOfferAmbiguous    = "execution_offer_ambiguous"
	refuseResourceGoverned  = "resource_governance_unsupported"
	refuseCrossingMediation = "crossing_mediation_unsupported"
	refuseLedger            = "ledger_unavailable"
	refuseAdmissionClosed   = "effect_admission_closed"
	refuseUnresolved        = "unresolved_effects"
	refuseSemanticConflict  = "semantic_conflict"
	refuseAdmissionLimit    = "admission_limit_exhausted"
	refuseConcurrencyLimit  = "concurrency_limit_exhausted"
	refuseRequestConflict   = "request_conflict"
	refuseActionUnknown     = "action_unknown"
	refuseStateConflict     = "state_conflict"
	refuseOutcomeInvalid    = "outcome_invalid"
	refuseOutcomeConflict   = "outcome_conflict"
)

const (
	toolAdmitted   = "admitted"
	toolDispatched = "dispatched"
	toolSettled    = "settled"
	toolIDPrefix   = "participant-tool-action-"
	interrupted    = "interrupted"
)

// unknownEffectClass reports a failure class that leaves the effect of a tool action unknown.
func unknownEffectClass(failureClass string) bool {
	return slices.Contains([]string{"timeout", "interrupted", "backend_error", stateUnknown}, failureClass)
}

// toolRegistry is the pass-wide view of dispatched hosted actions and active
// outer invocations. Unknown effects fence every later grant in the pass.
type toolRegistry struct {
	mu         sync.Mutex
	outer      map[string]*executionBinding
	active     map[string]*executionBinding
	unresolved bool
}

func newToolRegistry() *toolRegistry {
	return &toolRegistry{outer: map[string]*executionBinding{}, active: map[string]*executionBinding{}}
}

func (r *toolRegistry) isUnresolved() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.unresolved
}

func (r *toolRegistry) registerOuter(invocation string, binding *executionBinding) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.outer[invocation] = binding
}

func (r *toolRegistry) unregisterOuter(invocation string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.outer, invocation)
}

// reserve records one grant unless it conflicts with active work.
func (r *toolRegistry) reserve(invocation, action string, binding *executionBinding) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, outer := range r.outer {
		if key != invocation && interactionsConflict(binding, outer) {
			return false
		}
	}
	for _, other := range r.active {
		if interactionsConflict(binding, other) {
			return false
		}
	}
	r.active[action] = binding
	return true
}

func (r *toolRegistry) release(action string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.active, action)
}

func (r *toolRegistry) markUnresolved() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.unresolved = true
}

// executionOffer is one manifest offer that can carry a tool action.
type executionOffer struct {
	Action         string   `json:"action_contract_address"`
	Implementation string   `json:"participant_implementation_ref"`
	Targets        []string `json:"target_addresses"`
}

// toolConfiguration holds the admitted composition limits of one pass.
type toolConfiguration struct {
	maxActions    *int64
	maxConcurrent int64
	offers        []executionOffer
	crossing      bool
	registry      *toolRegistry
}

// toolEntry is one admitted tool action of an invocation.
type toolEntry struct {
	request     runtimecontract.ToolActionRequest
	id          string
	ordinal     int
	admittedAt  string
	record      provider.OperationRecord
	evidence    []string
	interaction *executionBinding
	state       string
	settlement  string
	result      admission.Fragment
	settledAt   string
}

// toolPort is the runtime-owned port for the tool actions of one outer
// invocation. It uses one leaf lock and store calls only; it never takes the
// owner's locks, so a harness can call it while the outer call waits.
type toolPort struct {
	owner         *runtimeOwner
	outer         runtimecontract.ParticipantActionInput
	episode       string
	policy        scheduledPolicy
	configuration *toolConfiguration
	ledger        *toolLedger
	stateKey      string
	priorHistory  int
	toolContexts  []admission.Fragment

	mu             sync.Mutex
	active, closed bool
	ledgerFailures int
	unresolved     bool
	entries        map[string]*toolEntry
	byAction       map[string]*toolEntry
	records        []*toolEntry
}

func (port *toolPort) Identity() runtimecontract.InvocationToolIdentity {
	return runtimecontract.InvocationToolIdentity{
		InvocationActionInstanceID: port.outer.ActionInstanceID, ParticipantAddress: port.outer.ParticipantAddress, EpisodeID: port.episode,
		ParticipantImplementationRef: port.implementation(), ExecutionScopeRef: *port.outer.ExecutionScopeRef, ObservationPoint: port.observationPoint(),
		ExecutionGeneration: *port.outer.ExecutionGeneration,
	}
}

func (port *toolPort) implementation() string {
	selection, _ := port.outer.ImplementationSelection.Document().(map[string]any)
	ref, _ := selection["manifest_ref"].(string)
	return ref
}

func (port *toolPort) observationPoint() string {
	if len(port.toolContexts) > 0 {
		if point, ok := asObject(port.toolContexts[0].Document())[keyObservationPoint].(string); ok {
			return point
		}
	}
	return "invocation:" + port.outer.ActionInstanceID
}

func (port *toolPort) Closed() bool {
	port.mu.Lock()
	defer port.mu.Unlock()
	return port.closed
}

// hasUnresolvedEffects reports unknown hosted effects in this pass.
func (port *toolPort) hasUnresolvedEffects() bool {
	port.mu.Lock()
	defer port.mu.Unlock()
	return port.unresolved || port.configuration.registry.isUnresolved()
}

// failures returns the count of closure writes that the store refused.
func (port *toolPort) failures() int {
	port.mu.Lock()
	defer port.mu.Unlock()
	return port.ledgerFailures
}

// activate opens admission as the outer dispatch begins. Tool actions are
// child claims of the open dispatch claim.
func (port *toolPort) activate(parent provider.OperationRecord) {
	port.mu.Lock()
	defer port.mu.Unlock()
	if !port.closed {
		port.ledger = &toolLedger{owner: port.owner, parent: parent}
		port.active = true
		port.configuration.registry.registerOuter(port.outer.ActionInstanceID, port.outerBinding())
	}
}

func (port *toolPort) outerBinding() *executionBinding {
	var found *executionBinding
	for i := range port.policy.Execution {
		if port.policy.Execution[i].Action == port.outer.ActionContractAddress {
			if found != nil {
				return nil
			}
			found = &port.policy.Execution[i]
		}
	}
	return found
}

func toolRefused(call, refusal string) runtimecontract.ToolActionDecision {
	return runtimecontract.ToolActionDecision{ToolCallID: call, Refusal: new(refusal)}
}

func toolRejected(action, refusal string) runtimecontract.ToolActionReceipt {
	return runtimecontract.ToolActionReceipt{ActionInstanceID: action, Refusal: new(refusal)}
}

func toolAccepted(entry *toolEntry) runtimecontract.ToolActionReceipt {
	receipt := runtimecontract.ToolActionReceipt{ActionInstanceID: entry.id, Accepted: true}
	if entry.settlement != "" {
		receipt.Settlement = new(entry.settlement)
	}
	return receipt
}

func (port *toolPort) Admit(ctx context.Context, request runtimecontract.ToolActionRequest) (runtimecontract.ToolActionDecision, error) {
	return valueFree(port.doAdmit(ctx, request))
}

func (port *toolPort) doAdmit(ctx context.Context, request runtimecontract.ToolActionRequest) (runtimecontract.ToolActionDecision, error) {
	if err := request.Validate(); err != nil {
		return runtimecontract.ToolActionDecision{}, err
	}
	request.TargetAddresses = slices.Clone(request.TargetAddresses)
	port.mu.Lock()
	defer port.mu.Unlock()
	refusal := port.lifecycleRefusal()
	var entry *toolEntry
	if refusal == "" {
		entry = port.entries[request.ToolCallID]
		switch {
		case entry != nil && !sameToolRequest(entry.request, request):
			refusal = refuseRequestConflict
		case entry == nil:
			entry, refusal = port.admitNew(ctx, request)
		}
	}
	if refusal != "" {
		return toolRefused(request.ToolCallID, refusal), nil
	}
	return runtimecontract.ToolActionDecision{ToolCallID: request.ToolCallID, Admitted: true, ActionInstanceID: new(entry.id)}, nil
}

func sameToolRequest(left, right runtimecontract.ToolActionRequest) bool {
	targets := slices.Equal(left.TargetAddresses, right.TargetAddresses)
	left.TargetAddresses, right.TargetAddresses = nil, nil
	return targets && left.ToolCallID == right.ToolCallID && sameWire(left, right)
}

func (port *toolPort) Dispatch(ctx context.Context, action string) (runtimecontract.ToolActionReceipt, error) {
	return valueFree(port.doDispatch(ctx, action))
}

func (port *toolPort) doDispatch(ctx context.Context, action string) (runtimecontract.ToolActionReceipt, error) {
	port.mu.Lock()
	defer port.mu.Unlock()
	entry, refusal := port.openEntry(action)
	if refusal == "" && entry.state != toolAdmitted {
		refusal = refuseStateConflict
	}
	if refusal == "" && port.dispatchedCount() >= port.configuration.maxConcurrent {
		refusal = refuseConcurrencyLimit
	}
	if refusal == "" {
		refusal = port.authorityRefusal(ctx)
	}
	registry := port.configuration.registry
	if refusal == "" && !registry.reserve(port.outer.ActionInstanceID, action, entry.interaction) {
		refusal = refuseSemanticConflict
	}
	if refusal != "" {
		return toolRejected(action, refusal), nil
	}
	record, err := port.ledger.dispatch(ctx, entry.record)
	if err != nil {
		registry.release(action)
		return toolRejected(action, refuseLedger), nil
	}
	entry.record, entry.state = record, toolDispatched
	return toolAccepted(entry), nil
}

func (port *toolPort) Complete(ctx context.Context, action string, outcome admission.Fragment) (runtimecontract.ToolActionReceipt, error) {
	return valueFree(port.complete(ctx, action, outcome))
}

func (port *toolPort) complete(ctx context.Context, action string, outcome admission.Fragment) (runtimecontract.ToolActionReceipt, error) {
	port.mu.Lock()
	defer port.mu.Unlock()
	entry, refusal := port.openEntry(action)
	if refusal == "" {
		refusal = port.completionRefusal(ctx, entry, outcome)
	}
	if refusal != "" {
		return toolRejected(action, refusal), nil
	}
	return toolAccepted(entry), nil
}

func (port *toolPort) Cancel(ctx context.Context, action string) (runtimecontract.ToolActionReceipt, error) {
	return valueFree(port.doCancel(ctx, action))
}

func (port *toolPort) doCancel(ctx context.Context, action string) (runtimecontract.ToolActionReceipt, error) {
	port.mu.Lock()
	defer port.mu.Unlock()
	entry, refusal := port.openEntry(action)
	if refusal == "" {
		switch {
		case entry.state == toolAdmitted:
			if !port.settleSynthesized(ctx, entry, toolWithheld, interrupted, true) {
				refusal = refuseLedger
			}
		case entry.settlement != toolWithheld:
			refusal = refuseStateConflict
		}
	}
	if refusal != "" {
		return toolRejected(action, refusal), nil
	}
	return toolAccepted(entry), nil
}

func (port *toolPort) ReportUnknown(ctx context.Context, action, failureClass string) (runtimecontract.ToolActionReceipt, error) {
	return valueFree(port.reportUnknown(ctx, action, failureClass))
}

func (port *toolPort) reportUnknown(ctx context.Context, action, failureClass string) (runtimecontract.ToolActionReceipt, error) {
	port.mu.Lock()
	defer port.mu.Unlock()
	entry, refusal := port.openEntry(action)
	if refusal == "" {
		refusal = port.unknownEffectRefusal(ctx, entry, failureClass)
	}
	if refusal != "" {
		return toolRejected(action, refusal), nil
	}
	return toolAccepted(entry), nil
}

// close stops admission and settles every open tool action. It is idempotent.
func (port *toolPort) close(ctx context.Context) []*toolEntry {
	port.mu.Lock()
	defer port.mu.Unlock()
	if port.closed {
		return port.records
	}
	port.closed = true
	port.configuration.registry.unregisterOuter(port.outer.ActionInstanceID)
	ordered := make([]*toolEntry, 0, len(port.entries))
	for _, entry := range port.entries {
		ordered = append(ordered, entry)
	}
	slices.SortFunc(ordered, func(a, b *toolEntry) int { return a.ordinal - b.ordinal })
	for _, entry := range ordered {
		switch entry.state {
		case toolAdmitted:
			port.settleSynthesized(ctx, entry, toolWithheld, interrupted, false)
		case toolDispatched:
			port.settleSynthesized(ctx, entry, toolIndeterminate, interrupted, false)
		}
	}
	port.records = ordered
	return ordered
}

func (port *toolPort) lifecycleRefusal() string {
	switch {
	case port.closed:
		return refuseClosed
	case !port.active:
		return refuseInactive
	}
	return ""
}

func (port *toolPort) openEntry(action string) (*toolEntry, string) {
	if refusal := port.lifecycleRefusal(); refusal != "" {
		return nil, refusal
	}
	entry := port.byAction[action]
	if entry == nil {
		return nil, refuseActionUnknown
	}
	return entry, ""
}

func (port *toolPort) dispatchedCount() int64 {
	count := int64(0)
	for _, entry := range port.entries {
		if entry.state == toolDispatched {
			count++
		}
	}
	return count
}

func (port *toolPort) admitNew(ctx context.Context, request runtimecontract.ToolActionRequest) (*toolEntry, string) {
	binding, refusal := port.admissionRefusal(request)
	if refusal == "" && port.configuration.maxActions != nil && int64(len(port.entries)) >= *port.configuration.maxActions {
		refusal = refuseAdmissionLimit
	}
	if refusal == "" {
		refusal = port.authorityRefusal(ctx)
	}
	if refusal != "" {
		return nil, refusal
	}
	id := toolActionID(port.outer.ActionInstanceID, port.episode, *port.outer.ExecutionGeneration, request.ToolCallID)
	admittedAt := referenceTimestamp(clock.Read(port.owner.clock))
	record, err := port.ledger.admit(ctx, id, request, admittedAt, nil)
	if err != nil {
		return nil, refuseLedger
	}
	entry := &toolEntry{request: request, id: id, ordinal: len(port.entries), admittedAt: admittedAt, record: record, evidence: binding.evidenceFor(request.ObservationBoundaryAddress), interaction: binding.Interaction, state: toolAdmitted}
	port.entries[request.ToolCallID] = entry
	port.byAction[id] = entry
	return entry, ""
}

// toolActionID derives the runtime-issued identity of one tool call inside one
// invocation. Episode and generation take part because an outer action
// identity can repeat after a shared-clock reset.
func toolActionID(invocation, episode string, generation int64, toolCall string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{invocation, episode, strconv.FormatInt(generation, 10), toolCall}, "\x00")))
	return toolIDPrefix + hex.EncodeToString(sum[:])
}

func (port *toolPort) admissionRefusal(request runtimecontract.ToolActionRequest) (*invocationToolBinding, string) {
	switch {
	case !port.matchesInvocation(request):
		return nil, refuseMismatch
	case port.policy.Profile == autonomousV3:
		return nil, refuseResourceGoverned
	case port.configuration.crossing:
		return nil, refuseCrossingMediation
	}
	var members []*invocationToolBinding
	for i := range port.policy.Tools {
		binding := &port.policy.Tools[i]
		if binding.Affordance == request.ToolAffordanceAddress && binding.Action == request.ActionContractAddress && slices.Contains(binding.Participants, request.ParticipantAddress) {
			members = append(members, binding)
		}
	}
	switch len(members) {
	case 0:
		return nil, refuseBindingUnknown
	case 1:
		return members[0], port.bindingRefusalError(request, members[0])
	default:
		return nil, refuseBindingAmbiguous
	}
}

func (port *toolPort) matchesInvocation(request runtimecontract.ToolActionRequest) bool {
	return request.ParticipantAddress == port.outer.ParticipantAddress && request.EpisodeID == port.episode &&
		request.ParticipantImplementationRef == port.implementation() && request.InvocationActionInstanceID == port.outer.ActionInstanceID &&
		request.ExecutionScopeRef == *port.outer.ExecutionScopeRef && request.ExecutionGeneration == *port.outer.ExecutionGeneration
}

func (port *toolPort) bindingRefusalError(request runtimecontract.ToolActionRequest, binding *invocationToolBinding) string {
	offers := 0
	for _, offer := range port.configuration.offers {
		if offer.Action == request.ActionContractAddress && offer.Implementation == port.implementation() && subset(request.TargetAddresses, offer.Targets) {
			offers++
		}
	}
	switch {
	case !slices.Contains(binding.Boundaries, request.ObservationBoundaryAddress):
		return refuseBoundaryUnbound
	case !subset(request.TargetAddresses, binding.Targets):
		return refuseTargetUnbound
	case binding.SharedTime:
		return refuseTemporalBinding
	case offers == 0:
		return refuseOfferMissing
	case offers > 1:
		return refuseOfferAmbiguous
	}
	return ""
}

func subset(values, set []string) bool {
	for _, value := range values {
		if !slices.Contains(set, value) {
			return false
		}
	}
	return true
}

// authorityRefusal refuses a new claim or grant unless the enclosing
// authority still admits effects.
func (port *toolPort) authorityRefusal(ctx context.Context) string {
	if port.unresolved || port.configuration.registry.isUnresolved() {
		return refuseUnresolved
	}
	switch port.ledger.refusal(ctx) {
	case "":
		return ""
	case toolAdmissionUnresolved:
		return refuseUnresolved
	case toolAuthorityFailed:
		return refuseLedger
	default:
		return refuseAdmissionClosed
	}
}

func (port *toolPort) completionRefusal(ctx context.Context, entry *toolEntry, outcome admission.Fragment) string {
	switch {
	case entry.state == toolSettled:
		if entry.settlement == toolCompleted && outcome != nil && sameWire(entry.result.Document(), outcome.Document()) {
			return ""
		}
		return refuseOutcomeConflict
	case entry.state != toolDispatched:
		return refuseStateConflict
	}
	detached := port.validOutcome(entry, outcome)
	if detached == nil {
		return refuseOutcomeInvalid
	}
	if !port.settle(ctx, entry, toolCompleted, detached, true) {
		return refuseLedger
	}
	return ""
}

func (port *toolPort) unknownEffectRefusal(ctx context.Context, entry *toolEntry, failureClass string) string {
	switch {
	case !unknownEffectClass(failureClass):
		return refuseOutcomeInvalid
	case entry.state == toolDispatched:
		if !port.settleSynthesized(ctx, entry, toolIndeterminate, failureClass, true) {
			return refuseLedger
		}
	case entry.state == toolAdmitted:
		return refuseStateConflict
	case entry.settlement != toolIndeterminate || asObject(entry.result.Document())["failure_class"] != failureClass:
		return refuseOutcomeConflict
	}
	return ""
}

// validOutcome detaches a consumer outcome and checks it against the
// admitted binding and the exposure rules.
//
//nolint:ireturn // The admitted fragment type is sealed.
func (port *toolPort) validOutcome(entry *toolEntry, outcome admission.Fragment) admission.Fragment {
	if outcome == nil {
		return nil
	}
	document, err := transportObject(outcome.Document())
	if err != nil {
		return nil
	}
	detached, err := admission.AdmitFragment(port.owner.validator, admission.ParticipantActionResult, document, snapshotLimits())
	if err != nil {
		return nil
	}
	request := entry.request
	status, _ := document[keyStatus].(string)
	if document[keyParticipantAddress] != request.ParticipantAddress || document[keyEpisodeID] != port.episode || document[keyActionInstanceID] != entry.id ||
		document[keyActionContractAddress] != request.ActionContractAddress || !slices.Contains([]string{stateSucceeded, stateFailed, statePartialSuccess, stateRejected, controlEffectWithheld}, status) ||
		len(asList(document["temporal_evidence"])) != 0 || len(asList(document["resource_measurements"])) != 0 {
		return nil
	}
	input := runtimecontract.ParticipantActionInput{
		ParticipantAddress: request.ParticipantAddress, ActionContractAddress: request.ActionContractAddress, ObservationBoundaryAddress: request.ObservationBoundaryAddress,
		ActionInstanceID: entry.id, ImplementationManifest: port.outer.ImplementationManifest, ImplementationSelection: port.outer.ImplementationSelection,
		ObservationBoundaryEvidenceRefs: slices.Clone(entry.evidence), TemporalContexts: port.toolContexts, ActionResult: detached, RequiresTerminalOutcome: true,
		TargetAddresses: slices.Clone(request.TargetAddresses), ExecutionScopeRef: new(request.ExecutionScopeRef), ExecutionGeneration: new(request.ExecutionGeneration),
		StateTransitionKind: "participant_action_admitted",
	}
	if _, err = runtimecontract.BindParticipantAction(input); err != nil {
		return nil
	}
	return detached
}

func (port *toolPort) settleSynthesized(ctx context.Context, entry *toolEntry, outcome, failureClass string, required bool) bool {
	status := stateUnknown
	if outcome == toolWithheld {
		status = controlEffectWithheld
	}
	document := map[string]any{keyStatus: status, keyParticipantAddress: entry.request.ParticipantAddress, keyEpisodeID: port.episode, keyActionInstanceID: entry.id, keyActionContractAddress: entry.request.ActionContractAddress, keyObservationPoint: port.observationPoint(), "failure_class": failureClass}
	result, err := admission.AdmitFragment(port.owner.validator, admission.ParticipantActionResult, document, snapshotLimits())
	if err != nil {
		if required {
			return false
		}
		port.ledgerFailures++
		return true
	}
	return port.settle(ctx, entry, outcome, result, required)
}

// settle commits the terminal child record, then settles in memory. A
// required write refuses on failure. Closure always settles in memory and
// counts the failure; recovery classifies the durable record.
func (port *toolPort) settle(ctx context.Context, entry *toolEntry, outcome string, result admission.Fragment, required bool) bool {
	registry := port.configuration.registry
	if outcome == toolIndeterminate {
		port.unresolved = true
		registry.markUnresolved()
	}
	record, err := port.ledger.settle(context.WithoutCancel(ctx), entry.record, outcome, result)
	if err != nil {
		if required {
			return false
		}
		port.ledgerFailures++
	} else {
		entry.record = record
	}
	entry.state, entry.settlement, entry.result = toolSettled, outcome, result
	entry.settledAt = referenceTimestamp(clock.Read(port.owner.clock))
	if outcome != toolIndeterminate {
		registry.release(entry.id)
	}
	return true
}
