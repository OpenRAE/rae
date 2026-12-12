package control

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const lifecycleFeature = "participant_ingress_admission"

func mixedDispatchRefused() error {
	return fault.New(fault.Conflict, "runtime-mixed-dispatch-refused", nil)
}

func mixedControllerForbidden() error {
	return fault.New(fault.Authorization, "runtime-mixed-controller-forbidden", nil)
}

// participantInstalled reports whether a participant provider can exist.
// A mixed runtime resolves its provider from the committed phase.
func (p *runtimeOwner) participantInstalled() bool {
	return componentPresent(p.target.components.Participant) || p.mixedRuntime != nil
}

// actionRuntime gives the provider for an authorized action effect. A mixed
// runtime uses only the component named by the durable attempt at the head.
// An edge attempt never calls a component provider: it admits only the
// verified native result of its portable invocation (nativeActionProvider).
//
//nolint:ireturn // The participant provider is a backend port.
func (p *runtimeOwner) actionRuntime(_ context.Context, snapshot binding.RuntimeSnapshotV1) (backend.ParticipantRuntime, error) {
	if p.mixedRuntime == nil {
		return p.target.components.Participant, nil
	}
	runtime, err := p.mixedRuntime.attemptRuntime(snapshot, "attempt")
	if err != nil {
		return nil, err
	}
	if p.mixedRuntime.headEdge(snapshot) != nil {
		return nil, mixedDispatchRefused()
	}
	return runtime, nil
}

// headEdge gives the edge of the durable attempt at the composition head.
func (installed *mixedRuntimeInstallation) headEdge(snapshot binding.RuntimeSnapshotV1) any {
	state, err := installed.state(snapshot)
	if err != nil {
		return nil
	}
	return installed.headEvent(snapshot, state)[keyEdgeID]
}

//nolint:ireturn // The participant provider is a backend port.
func (installed *mixedRuntimeInstallation) attemptRuntime(snapshot binding.RuntimeSnapshotV1, kind string) (backend.ParticipantRuntime, error) {
	state, err := installed.state(snapshot)
	if err != nil {
		return nil, mixedDispatchRefused()
	}
	attempt := installed.headEvent(snapshot, state)
	if attempt == nil || attempt["event_kind"] != kind {
		return nil, mixedDispatchRefused()
	}
	target := installed.attemptTarget(attempt)
	if target == nil || !componentPresent(target.components.Participant) {
		return nil, mixedDispatchRefused()
	}
	return target.components.Participant, nil
}

// attemptTarget resolves the component of a durable attempt fact.
func (installed *mixedRuntimeInstallation) attemptTarget(attempt map[string]any) *runtimeTarget {
	allocations, _ := installed.document["allocations"].(map[string]any)
	id, _ := attempt[keyAllocationID].(string)
	allocation, _ := allocations[id].(map[string]any)
	component, _ := attempt[keyComponentID].(string)
	if allocation == nil || allocation["provider_component_id"] != component ||
		!slices.Contains(textList(attempt[keyActiveAllocationIDs]), id) || !slices.Contains(textList(attempt[keyActiveComponentIDs]), component) {
		return nil
	}
	return installed.components[component]
}

func (installed *mixedRuntimeInstallation) headEvent(snapshot binding.RuntimeSnapshotV1, state map[string]any) map[string]any {
	document, err := transportObject(snapshot)
	if err != nil {
		return nil
	}
	histories, _ := document["mixed_composition_history"].(map[string]any)
	rows, _ := histories[installed.runID].([]any)
	if len(rows) == 0 {
		return nil
	}
	event, _ := rows[len(rows)-1].(map[string]any)
	if event == nil || event[keyEventID] != state["history_head"] {
		return nil
	}
	return event
}

func textList(value any) []string {
	var out []string
	for _, item := range anyList(value) {
		text, _ := item.(string)
		out = append(out, text)
	}
	return out
}

func anyList(value any) []any {
	switch rows := value.(type) {
	case []any:
		return rows
	case []string:
		out := make([]any, len(rows))
		for i, row := range rows {
			out[i] = row
		}
		return out
	}
	return nil
}

// activeAllocation finds the one active allocation for a target in the
// committed phase.
func (installed *mixedRuntimeInstallation) activeAllocation(state map[string]any, kinds []string, address string) []map[string]any {
	allocations, _ := installed.document["allocations"].(map[string]any)
	active := textList(state[keyActiveAllocationIDs])
	phase, _ := state[keyPhaseID].(string)
	var out []map[string]any
	for _, id := range slices.Sorted(maps.Keys(allocations)) {
		allocation, _ := allocations[id].(map[string]any)
		kind, _ := allocation["target_kind"].(string)
		if slices.Contains(active, id) && slices.Contains(kinds, kind) && allocation["target_address"] == address &&
			slices.Contains(textList(allocation["phase_ids"]), phase) {
			out = append(out, allocation)
		}
	}
	return out
}

func (installed *mixedRuntimeInstallation) oneAllocation(state map[string]any, kind, address string) (map[string]any, error) {
	matches := installed.activeAllocation(state, []string{kind}, address)
	if len(matches) != 1 {
		return nil, mixedDispatchRefused()
	}
	return matches[0], nil
}

func allocationFeatures(allocation map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, requirement := range anyList(allocation["feature_requirements"]) {
		row, _ := requirement.(map[string]any)
		feature, _ := row["feature"].(string)
		out[feature] = row
	}
	return out
}

func controllerBound(identity Identity, participant string, allocation map[string]any) bool {
	controller, _ := allocation["controller_ref"].(string)
	return controller != "" && slices.Contains(identityScopes(identity), "participant-control:"+participant+":"+controller)
}

// mixedEvent builds one runtime event from the committed state.
func mixedEvent(state map[string]any, id, kind, disposition string, fields map[string]any) map[string]any {
	event := map[string]any{
		keyEventID: id, "event_kind": kind, keyDisposition: disposition, "predecessor_event_id": state["history_head"],
		keyAllocationID: nil, keyComponentID: nil, keyEdgeID: nil, keyControlEventRef: nil, keyCrossingEventRef: nil,
		keyPolicyDecisionRef: nil, keyMappingRef: nil, "mapping_loss_refs": []string{}, "provenance_refs": []string{}, keyEvidenceRefs: []string{},
	}
	for _, key := range []string{keyRunID, keyPlanID, keyPlanEntryID, keyProfileID, keyProfileDigest, keyPhaseID, keyPhaseRevision, keyActiveComponentIDs, keyActiveAllocationIDs, keyActiveEdgeIDs} {
		event[key] = state[key]
	}
	maps.Copy(event, fields)
	return event
}

// chain links each event to its predecessor.
func chain(events ...map[string]any) []map[string]any {
	for i := 1; i < len(events); i++ {
		events[i]["predecessor_event_id"] = events[i-1][keyEventID]
	}
	return events
}

// resultEvents keep the attempt coordinates. A failure follows a failed result.
func resultEvents(state, attempt map[string]any, operation, prefix, disposition string) []map[string]any {
	fields := map[string]any{"mapping_loss_refs": []string{}}
	for _, key := range []string{keyAllocationID, keyComponentID, keyEdgeID, keyControlEventRef, keyCrossingEventRef, keyPolicyDecisionRef, keyMappingRef, keyOrderRef, keyEvidenceRefs} {
		fields[key] = attempt[key]
	}
	events := []map[string]any{mixedEvent(state, mixedEventID(operation, prefix+"result"), prefix+"result", disposition, fields)}
	if disposition == stateFailed {
		events = append(events, mixedEvent(state, mixedEventID(operation, "failure"), "failure", stateFailed, fields))
	}
	return chain(events...)
}

// appendResult records the provider outcome after the durable attempt.
func (installed *mixedRuntimeInstallation) appendResult(snapshot binding.RuntimeSnapshotV1, operation, kind, disposition string) (binding.RuntimeSnapshotV1, error) {
	state, err := installed.state(snapshot)
	if err != nil {
		return snapshot, err
	}
	attempt := installed.headEvent(snapshot, state)
	prefix := ""
	if kind == mixedLifecycleAttempt {
		prefix = "lifecycle-"
	}
	if attempt == nil || attempt["event_kind"] != kind || attempt[keyEventID] != mixedEventID(operation, kind) {
		return snapshot, provider.ErrConflict
	}
	return installed.appendEvents(snapshot, resultEvents(state, attempt, operation, prefix, disposition))
}

func (installed *mixedRuntimeInstallation) historyHead(snapshot binding.RuntimeSnapshotV1) (map[string]*string, error) {
	head, err := provider.HistoryHead(snapshot, "mixed_composition_history", installed.runID)
	if err != nil {
		return nil, err
	}
	return map[string]*string{mixedHistoryKey(installed): head}, nil
}

func operationOf(record provider.OperationRecord) string {
	id, _ := record.Receipt().OperationId.Value()
	return id
}

//nolint:ireturn // The operation record type is sealed.
func withHeads(record provider.OperationRecord, result map[string]*string) (provider.OperationRecord, error) {
	data := provider.OperationData(record)
	data.ResultHistoryHeads = result
	return provider.NewOperationRecord(data)
}

func mergedHeads(left, right map[string]*string) map[string]*string {
	out := maps.Clone(left)
	if out == nil {
		out = map[string]*string{}
	}
	maps.Copy(out, right)
	return out
}

// dispatchMixedAction commits the exact provider decision and attempt into
// the authorized crossing cut. The effect runs only after that cut is durable.
// A cross-component edge also admits its portable invocation before the
// claim. A refused admission reports refused and grants no claim.
func (p *runtimeOwner) dispatchMixedAction(ctx context.Context, baseline provider.SnapshotState, cut CrossingCut,
	action runtimecontract.ParticipantActionRequest) (CrossingCut, *mixedInvocation, bool, error) {
	installed := p.mixedRuntime
	if installed == nil {
		return cut, nil, false, nil
	}
	input, err := runtimecontract.ParticipantActionInputFor(action)
	if err != nil {
		return CrossingCut{}, nil, false, mixedDispatchRefused()
	}
	state, err := installed.state(cut.NextSnapshot)
	if err != nil {
		return CrossingCut{}, nil, false, mixedDispatchRefused()
	}
	allocation, edge, err := installed.actionAllocation(state, cut, input)
	if err != nil {
		return CrossingCut{}, nil, false, err
	}
	fields, err := mixedDecisionFields(cut, allocation)
	if err != nil {
		return CrossingCut{}, nil, false, err
	}
	var invocation *mixedInvocation
	if edge != nil {
		if invocation, err = p.prepareEdgeInvocation(ctx, baseline, cut, edge, allocation, input); err != nil || invocation == nil {
			return CrossingCut{}, nil, err == nil, err
		}
		timeBinding, _ := edge["time_binding"].(map[string]any)
		loss, _ := edge["mapping_loss"].(map[string]any)
		fields[keyEdgeID], fields[keyMappingRef], fields["mapping_loss_refs"] = edge[keyEdgeID], timeBinding["mapping_address"], []any{loss["limitation_ref"]}
	}
	operation := operationOf(cut.Record)
	decision := mixedEvent(state, mixedEventID(operation, "decision"), "decision", "permitted", fields)
	attempt := mixedEvent(state, mixedEventID(operation, "attempt"), "attempt", controlCommitted, maps.Clone(fields))
	next, err := installed.appendEvents(cut.NextSnapshot, chain(decision, attempt))
	if err != nil {
		return CrossingCut{}, nil, false, err
	}
	committed, err := installed.historyHead(next)
	if err != nil {
		return CrossingCut{}, nil, false, err
	}
	cut.Record, err = withHeads(cut.Record, mergedHeads(cut.Record.ResultHistoryHeads(), committed))
	if err == nil && invocation != nil {
		cut.Record, err = invocation.claimed(cut.Record)
	}
	if err != nil {
		return CrossingCut{}, nil, false, err
	}
	cut.NextSnapshot = next
	return cut, invocation, false, nil
}

// withMixedDecisionHead binds the composition head into the action claim.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) withMixedDecisionHead(candidate provider.OperationRecord, snapshot binding.RuntimeSnapshotV1) (provider.OperationRecord, error) {
	if p.mixedRuntime == nil {
		return candidate, nil
	}
	head, err := p.mixedRuntime.historyHead(snapshot)
	if err != nil {
		return nil, err
	}
	data := provider.OperationData(candidate)
	data.DecisionHistoryHeads = mergedHeads(data.DecisionHistoryHeads, head)
	return provider.NewOperationRecord(data)
}

// actionAllocation applies the allocation, controller and authority checks
// and selects the edge of a cross-component action.
func (installed *mixedRuntimeInstallation) actionAllocation(state map[string]any, cut CrossingCut,
	input runtimecontract.ParticipantActionInput) (map[string]any, map[string]any, error) {
	participant, err := installed.oneAllocation(state, participantDomain, input.ParticipantAddress)
	if err != nil {
		return nil, nil, err
	}
	allocation, err := installed.oneAllocation(state, "action-family", input.ActionContractAddress)
	if err != nil {
		return nil, nil, err
	}
	component, _ := allocation["provider_component_id"].(string)
	if participant["controller_ref"] != allocation["controller_ref"] || participant["routing_ref"] != allocation["routing_ref"] {
		return nil, nil, mixedDispatchRefused()
	}
	authority, _ := allocation["action_authority_ref"].(string)
	if !controllerBound(cut.Identity, input.ParticipantAddress, allocation) || !slices.Contains(cut.Intent.AuthorityBasisRefs, authority) {
		return nil, nil, mixedControllerForbidden()
	}
	target := installed.components[component]
	if !slices.Contains(textList(state[keyActiveComponentIDs]), component) || target == nil || !componentPresent(target.components.Participant) {
		return nil, nil, mixedDispatchRefused()
	}
	edge, err := installed.actionEdge(state, participant, allocation)
	if err != nil {
		return nil, nil, err
	}
	return allocation, edge, nil
}

func mixedDecisionFields(cut CrossingCut, allocation map[string]any) (map[string]any, error) {
	if cut.Decision == nil {
		return nil, mixedDispatchRefused()
	}
	decision, err := transportObject(*cut.Decision)
	if err != nil {
		return nil, mixedDispatchRefused()
	}
	occurrence, _ := decision["occurrence"].(map[string]any)
	policy, _ := occurrence["policy"].(map[string]any)
	if decision[keyEventID] == nil || policy[keyPolicyDecisionRef] == nil || policy["effective_order"] == nil {
		return nil, mixedDispatchRefused()
	}
	return map[string]any{
		keyAllocationID: allocation[keyAllocationID], keyComponentID: allocation["provider_component_id"],
		keyControlEventRef: allocation["controller_ref"], keyCrossingEventRef: decision[keyEventID],
		keyPolicyDecisionRef: policy[keyPolicyDecisionRef], keyOrderRef: fmt.Sprint("order:", policy["effective_order"]),
		keyEvidenceRefs: slices.Clone(cut.Intent.RequiredEvidenceRefs),
	}, nil
}

// finishParticipantAction settles an authorized action. A mixed runtime
// appends the provider result to the composition history in the same cut.
func (p *runtimeOwner) finishParticipantAction(ctx context.Context, authorized provider.SnapshotState, cut CrossingCut, outcome settlement) error {
	installed := p.mixedRuntime
	address := cut.Intent.ParticipantAddress
	if installed == nil {
		return p.finishParticipantTransition(ctx, authorized, cut.Record, address, behaviorHistory, outcome, nil)
	}
	before := authorized.Snapshot
	valid := func(after binding.RuntimeSnapshotV1, changed []string) bool {
		return scopedParticipantActionChange(before, after, address, changed)
	}
	final, outcome, err := installed.settleAttempt(before, operationOf(cut.Record), "attempt", outcome, valid)
	if err != nil {
		return err
	}
	prior, err := participantHistoryHeads(before, address)
	if err != nil {
		return err
	}
	heads, err := participantHistoryHeads(final, address)
	if err != nil {
		return err
	}
	return p.publishMixedTerminal(ctx, authorized, cut.Record, outcome, provider.Transition{
		ParticipantAddress: address, ExpectedHead: prior[behaviorHistory+":"+address], ExpectedHistoryHeads: prior, Snapshot: final,
	}, heads, nil)
}

// settleAttempt gives the terminal snapshot. A valid success keeps the
// provider result. A refusal keeps the authorized cut. An unknown effect
// keeps the attempt as the head, so its reservation stays.
func (installed *mixedRuntimeInstallation) settleAttempt(before binding.RuntimeSnapshotV1, operation, kind string, outcome settlement,
	valid func(binding.RuntimeSnapshotV1, []string) bool) (binding.RuntimeSnapshotV1, settlement, error) {
	result := outcome.applied
	switch {
	case result == nil:
		return before, outcome, nil
	case result.Success && valid(result.Snapshot, result.ChangedAddresses):
		final, err := installed.appendResult(result.Snapshot, operation, kind, stateSucceeded)
		return final, outcome, err
	case result.Success:
		return before, effectRefusal(stateIndeterminate, "participant-result-invalid", "The runtime refused the participant transition result."), nil
	default:
		outcome.applied = &runtimecontract.ApplyResult{Snapshot: before, Diagnostics: result.Diagnostics}
		final, err := installed.appendResult(before, operation, kind, stateFailed)
		return final, outcome, err
	}
}

// publishMixedTerminal commits the terminal record and its history cut. The
// transition carries the final snapshot.
func (p *runtimeOwner) publishMixedTerminal(ctx context.Context, authorized provider.SnapshotState, original provider.OperationRecord, outcome settlement,
	transition provider.Transition, heads map[string]*string, proof []byte) error {
	installed := p.mixedRuntime
	final := transition.Snapshot
	attempt, err := installed.historyHead(authorized.Snapshot)
	if err != nil {
		return err
	}
	result, err := installed.historyHead(final)
	if err != nil {
		return err
	}
	record, audit, err := p.terminalRecord(original, outcome)
	if err != nil {
		return err
	}
	data := provider.OperationData(record)
	data.ParticipantResult = proof
	data.ResultHistoryHeads = mergedHeads(heads, result)
	if record, err = provider.NewOperationRecord(data); err != nil {
		return err
	}
	transition.ExpectedHistoryHeads = mergedHeads(transition.ExpectedHistoryHeads, attempt)
	transition.ExpectedRevision, transition.Record, transition.Audit = authorized.Revision, record, audit
	return p.publishParticipantWrite(ctx, transition)
}

// supportPosture uses the admitted allocation capability for a mixed runtime.
func (p *runtimeOwner) supportPosture(snapshot binding.RuntimeSnapshotV1, intent CrossingIntent, resolution CrossingResolution) (string, []string) {
	if p.mixedRuntime == nil {
		return p.crossingPosture(intent, resolution)
	}
	allocation := p.mixedRuntime.policyAllocation(snapshot, intent)
	if allocation == nil {
		return policyUnsupported, nil
	}
	levels := []string{supportExact, "bounded", supportDisclosedWeak}
	requirements := allocationFeatures(allocation)
	weakest := 0
	var downgraded []string
	for _, feature := range crossingSupportFeatures(intent, resolution) {
		requirement := requirements[feature]
		level, _ := requirement["allowed_downgrade_level"].(string)
		if level == "" {
			level, _ = requirement["required_level"].(string)
		} else {
			downgraded = append(downgraded, feature)
		}
		rank := slices.Index(levels, level)
		if requirement == nil || rank < 0 {
			return policyUnsupported, nil
		}
		weakest = max(weakest, rank)
	}
	return levels[weakest], downgraded
}

// policyAllocation finds the one active allocation that governs a crossing.
func (installed *mixedRuntimeInstallation) policyAllocation(snapshot binding.RuntimeSnapshotV1, intent CrossingIntent) map[string]any {
	state, err := installed.state(snapshot)
	if err != nil {
		return nil
	}
	candidates := installed.activeAllocation(state, []string{"action-family", "observation-source", "crossing"}, intent.ActionOrProjectionRef)
	if intent.ActionOrProjectionRef == "" || len(candidates) == 0 {
		candidates = installed.activeAllocation(state, []string{participantDomain}, intent.ParticipantAddress)
	}
	if len(candidates) != 1 {
		return nil
	}
	return candidates[0]
}
