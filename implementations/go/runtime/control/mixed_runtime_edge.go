package control

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// actionEdge selects the one active edge from the participant component to
// the action component in the committed phase. A same-component action has
// no edge.
func (installed *mixedRuntimeInstallation) actionEdge(state, participant, allocation map[string]any) (map[string]any, error) {
	source, _ := participant["provider_component_id"].(string)
	target, _ := allocation["provider_component_id"].(string)
	if source == target {
		return nil, nil //nolint:nilnil // A same-component allocation has no edge.
	}
	edges, _ := installed.document["edges"].(map[string]any)
	active := textList(state[keyActiveEdgeIDs])
	phase, _ := state[keyPhaseID].(string)
	var found []map[string]any
	for _, id := range slices.Sorted(maps.Keys(edges)) {
		edge, _ := edges[id].(map[string]any)
		if slices.Contains(active, id) && edge["source_component_id"] == source && edge["target_component_id"] == target &&
			slices.Contains(textList(edge["phase_ids"]), phase) {
			found = append(found, edge)
		}
	}
	if len(found) != 1 {
		return nil, mixedDispatchRefused()
	}
	return found[0], nil
}

// edgeBackend gives the portable installation pinned to the admitted edge.
func (installed *mixedRuntimeInstallation) edgeBackend(edgeID any) *mixedRuntimeBackend {
	for _, id := range slices.Sorted(maps.Keys(installed.backends)) {
		native := installed.backends[id]
		if subject, _ := mixedSubject(native); subject["kind"] == edgeKind && subject[keyEdgeID] == edgeID {
			return native
		}
	}
	return nil
}

// normalizedFragment admits one crossing fragment so that the edge and the
// crossing compare in the same normalized form. An explicit null member
// equals an absent optional member.
func (p *runtimeOwner) normalizedFragment(kind admission.FragmentProfile, value any) (any, bool) {
	fragment, err := admission.AdmitFragment(p.validator, kind, value, snapshotLimits())
	if err != nil {
		return nil, false
	}
	return withoutNullMembers(fragment.Document()), true
}

func withoutNullMembers(document any) any {
	object, ok := document.(map[string]any)
	if !ok {
		return document
	}
	out := map[string]any{}
	for key, value := range object {
		if value != nil {
			out[key] = value
		}
	}
	return out
}

// requireEdgeCrossing joins the admitted edge to the live crossing and to the
// permitted final-sink decision of that crossing.
func (p *runtimeOwner) requireEdgeCrossing(edge map[string]any, cut CrossingCut, input runtimecontract.ParticipantActionInput) error {
	if cut.Decision == nil {
		return mixedDispatchRefused()
	}
	decision, err := transportObject(*cut.Decision)
	if err != nil {
		return mixedDispatchRefused()
	}
	occurrence, _ := decision["occurrence"].(map[string]any)
	decisionID, _ := cut.Audit.Details["flow_sink_decision_id"].(string)
	if cut.Audit.Details["flow_final_disposition"] != policyPermit || decisionID == "" {
		return mixedDispatchRefused()
	}
	edgeSubject, subjectOK := p.normalizedFragment(admission.CrossingSubject, edge["crossing_subject"])
	occurrenceSubject, occurrenceOK := p.normalizedFragment(admission.CrossingSubject, occurrence["subject"])
	edgePolicy, policyOK := p.normalizedFragment(admission.CrossingPolicy, edge["policy"])
	occurrencePolicy, occurrencePolicyOK := p.normalizedFragment(admission.CrossingPolicy, occurrence["policy"])
	if !subjectOK || !occurrenceOK || !policyOK || !occurrencePolicyOK {
		return mixedDispatchRefused()
	}
	authority := textList(occurrence["authority_basis_refs"])
	audience, controller := edge["audience_scope_ref"], edge["controller_ref"]
	if !sameWire(edgeSubject, withoutNullMembers(cut.GovernedSubject.Document())) || !sameWire(edgeSubject, occurrenceSubject) ||
		audience != cut.Intent.AudienceScopeRef || audience != occurrence["audience_scope_ref"] || !sameWire(edgePolicy, occurrencePolicy) ||
		controller != cut.Intent.ControllerRef || controller != occurrence["controller_ref"] ||
		cut.Intent.ActionOrProjectionRef != input.ActionContractAddress {
		return mixedDispatchRefused()
	}
	for _, ref := range []any{edge["authority_ref"], edge["disclosure_authority_ref"]} {
		text, _ := ref.(string)
		if !slices.Contains(authority, text) {
			return mixedDispatchRefused()
		}
	}
	return nil
}

// prepareEdgeInvocation admits the portable edge invocation before the claim.
// A refusal grants no claim and starts no effect.
func (p *runtimeOwner) prepareEdgeInvocation(ctx context.Context, baseline provider.SnapshotState, cut CrossingCut, edge, allocation map[string]any,
	input runtimecontract.ParticipantActionInput) (*mixedInvocation, error) {
	if err := p.requireEdgeCrossing(edge, cut, input); err != nil {
		return nil, err
	}
	native := p.mixedRuntime.edgeBackend(edge[keyEdgeID])
	if native == nil {
		// An edge has no executable binding without its portable installation.
		return nil, mixedDispatchRefused()
	}
	subject, _ := mixedSubject(native)
	if subject[keyParticipantAddress] != input.ParticipantAddress || subject["destination_action_address"] != input.ActionContractAddress ||
		subject["owner_allocation_id"] != allocation[keyAllocationID] {
		return nil, mixedDispatchRefused()
	}
	invocation, err := p.prepareMixedInvocation(ctx, native, cut.Identity, cut.Record, baseline)
	if err != nil {
		return nil, nil //nolint:nilerr,nilnil // A refused admission is the audited refusal before the claim.
	}
	return invocation, nil
}

// claimed gives the record that carries the consumed, reserved invocation.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func (m *mixedInvocation) claimed(record provider.OperationRecord) (provider.OperationRecord, error) {
	data := provider.OperationData(record)
	ledger := m.ledger
	ledger.Consumed = true
	data.Invocation = &ledger
	return provider.NewOperationRecord(data)
}

// rejectMixedAdmission refuses an action whose mixed admission failed. The
// receipt is not stored. The refusal is audited.
func (p *runtimeOwner) rejectMixedAdmission(ctx context.Context, candidate provider.OperationRecord) (binding.OperationReceiptV1, error) {
	receipt := candidate.Receipt()
	finding := portableDiagnostic{"runtime.control-plane.backend-admission-refused", runtimeDomain, "/runtime.control-plane",
		"Mixed backend operation admission could not be established.", severityError}
	if err := setField(&receipt.Accepted, false); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if err := setField(&receipt.Diagnostics, []portableDiagnostic{finding}); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	scope := candidate.AdmissionContext()
	operation, _ := receipt.OperationId.Value()
	event := provider.AuditEvent{Timestamp: referenceTimestamp(clock.Read(p.clock)), Action: scope.OperationKind + "_admission",
		Identity: scope.ActorID, Target: scope.TargetScope, OperationID: operation, Reason: "operation-admission-denied",
		Details: map[string]any{"diagnostic_codes": []string{finding.Code}}}
	if _, err := storeCall(ctx, p, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, p.store.AppendAudit(ctx, event)
	}); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return receipt, nil
}

// nativeActionRuntime gives the verified native result of a portable edge. It
// never calls a component provider.
type nativeActionRuntime struct{ result runtimecontract.ApplyResult }

// nativeActionProvider resolves the verified native result for the edge
// attempt at the composition head. Any other head refuses.
func (p *runtimeOwner) nativeActionProvider(native runtimecontract.ApplyResult) actionProvider {
	return func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (backend.ParticipantRuntime, error) {
		if p.mixedRuntime == nil {
			return nil, mixedDispatchRefused()
		}
		if _, err := p.mixedRuntime.attemptRuntime(snapshot, "attempt"); err != nil || p.mixedRuntime.headEdge(snapshot) == nil {
			return nil, mixedDispatchRefused()
		}
		return nativeActionRuntime{result: native}, nil
	}
}

func (r nativeActionRuntime) AdmitAction(context.Context, runtimecontract.ParticipantActionRequest, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	out := r.result
	snapshot, err := isolatedSnapshot(out.Snapshot)
	out.Snapshot = snapshot
	out.ChangedAddresses = slices.Clone(out.ChangedAddresses)
	out.Diagnostics = slices.Clone(out.Diagnostics)
	return out, err
}

func (nativeActionRuntime) Initialize(context.Context, runtimecontract.EpisodeInitializeRequest, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{}, mixedDispatchRefused()
}

func (nativeActionRuntime) Reset(context.Context, runtimecontract.EpisodeResetRequest, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{}, mixedDispatchRefused()
}

func (nativeActionRuntime) Restart(context.Context, runtimecontract.EpisodeRestartRequest, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{}, mixedDispatchRefused()
}

func (nativeActionRuntime) Terminate(context.Context, runtimecontract.EpisodeTerminateRequest, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{}, mixedDispatchRefused()
}

func (nativeActionRuntime) Status(context.Context) (map[string]any, error) {
	return nil, mixedDispatchRefused()
}

func (nativeActionRuntime) Results(context.Context) (map[string]map[string]any, error) {
	return nil, mixedDispatchRefused()
}

func (nativeActionRuntime) History(context.Context) (map[string][]map[string]any, error) {
	return nil, mixedDispatchRefused()
}

// resultReference gives the native result artifact of the proposed outcome,
// or its residual state.
func (m *mixedInvocation) resultReference() *resultArtifact {
	if m.outcome == nil {
		return nil
	}
	body, _ := m.outcome.Message.Value()
	var message struct {
		Result  *resultArtifact `json:"result"`
		Effects struct {
			Residual *resultArtifact `json:"residual_state"`
		} `json:"effects"`
	}
	if json.Unmarshal(body, &message) != nil {
		return nil
	}
	if message.Result != nil {
		return message.Result
	}
	return message.Effects.Residual
}

// runMixedAction runs the portable edge invocation and admits its verified
// native result through the participant action boundary. A native result
// that does not verify leaves the invocation indeterminate and reserved.
func (p *runtimeOwner) runMixedAction(ctx context.Context, predecessor binding.RuntimeSnapshotV1, effect effectRequest, address string,
	m *mixedInvocation) *runtimecontract.ApplyResult {
	p.runMixedInvocation(ctx, m)
	reference := m.resultReference()
	if m.effectsVerified && reference != nil {
		result, err := p.validatedNativeAction(ctx, predecessor, effect, address, m, *reference)
		if err == nil {
			m.nativeValidated = true
			return &result
		}
		m.state, m.release = stateIndeterminate, nil
		return nil
	}
	if m.state == stateSucceeded {
		m.state, m.release = stateIndeterminate, nil
	}
	return nil
}

func (p *runtimeOwner) validatedNativeAction(ctx context.Context, predecessor binding.RuntimeSnapshotV1, effect effectRequest, address string,
	m *mixedInvocation, reference resultArtifact) (runtimecontract.ApplyResult, error) {
	if m.outcome == nil || reference.Contract != "runtime-snapshot-v1" {
		return runtimecontract.ApplyResult{}, mixedEvidenceInvalid()
	}
	native, err := mixedCall(ctx, p, m, execution.Effect, p.supervision.Observation, false, func(ctx context.Context) (runtimecontract.ApplyResult, error) {
		return resolveNativeResult(ctx, m, predecessor)
	})
	if err != nil || !matchesSnapshotDigest(native.Snapshot, reference.Digest) {
		return runtimecontract.ApplyResult{}, mixedEvidenceInvalid()
	}
	// The native result passes the same participant action boundary as a
	// component result, bound to the governed carrier of this invocation.
	_, _, apply, err := p.participantActionVia(m.action, p.nativeActionProvider(native))
	if err != nil {
		return runtimecontract.ApplyResult{}, mixedEvidenceInvalid()
	}
	proposal, err := mixedCall(ctx, p, m, execution.Effect, p.supervision.Observation, false, func(ctx context.Context) (runtimecontract.ApplyResult, error) {
		snapshot, isolateErr := isolatedSnapshot(predecessor)
		if isolateErr != nil {
			return runtimecontract.ApplyResult{}, isolateErr
		}
		return apply(ctx, snapshot)
	})
	if err != nil {
		return runtimecontract.ApplyResult{}, mixedEvidenceInvalid()
	}
	result := p.admitEffectOutcome(ctx, predecessor, effect, proposal).applied
	if !nativeResultAdmitted(predecessor, result, address, reference, m) {
		return runtimecontract.ApplyResult{}, mixedEvidenceInvalid()
	}
	return *result, nil
}

// resolveNativeResult resolves the native result from detached provider
// evidence on an isolated predecessor.
func resolveNativeResult(ctx context.Context, m *mixedInvocation, predecessor binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	request, response, err := detachProviderEvidence(m.request, *m.outcome)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	snapshot, err := isolatedSnapshot(predecessor)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	return m.native.evidence.ResolveResult(ctx, request, response, snapshot)
}

// nativeResultAdmitted reports whether the admitted result changes only the
// participant, matches the referenced snapshot and agrees with a success.
func nativeResultAdmitted(predecessor binding.RuntimeSnapshotV1, result *runtimecontract.ApplyResult, address string, reference resultArtifact, m *mixedInvocation) bool {
	if result == nil || !matchesSnapshotDigest(result.Snapshot, reference.Digest) || m.state == stateSucceeded && !result.Success {
		return false
	}
	return !result.Success || scopedParticipantActionChange(predecessor, result.Snapshot, address, result.ChangedAddresses)
}

func matchesSnapshotDigest(snapshot binding.RuntimeSnapshotV1, digest string) bool {
	document, err := transportObject(snapshot)
	if err != nil {
		return false
	}
	actual, err := commitmentOf(document)
	return err == nil && actual == digest
}

// finishMixedAction commits the terminal edge cut: the verified native
// result, the result fact and each confirmed stage. The invocation keeps its
// reservation unless a fully validated or undispatched release exists.
func (p *runtimeOwner) finishMixedAction(ctx context.Context, authorized provider.SnapshotState, cut CrossingCut, m *mixedInvocation,
	result *runtimecontract.ApplyResult) error {
	current, err := p.currentMixed(ctx, m)
	if err != nil {
		return err
	}
	address := cut.Intent.ParticipantAddress
	outcome := settlement{state: m.state, release: m.release}
	final := authorized.Snapshot
	if result != nil {
		final, outcome.applied = result.Snapshot, result
	}
	if final, err = p.mixedRuntime.appendEdgeEvents(final, operationOf(cut.Record), m); err != nil {
		return err
	}
	prior, err := participantHistoryHeads(authorized.Snapshot, address)
	if err != nil {
		return err
	}
	heads, err := participantHistoryHeads(final, address)
	if err != nil {
		return err
	}
	return p.publishMixedTerminal(ctx, authorized, current, outcome, provider.Transition{
		ParticipantAddress: address, ExpectedHead: prior[behaviorHistory+":"+address], ExpectedHistoryHeads: prior, Snapshot: final,
	}, heads, nil)
}

// appendEdgeEvents records the edge result and each confirmed stage after
// the durable attempt. Delivery and observation need a verified native result.
func (installed *mixedRuntimeInstallation) appendEdgeEvents(snapshot binding.RuntimeSnapshotV1, operation string, m *mixedInvocation) (binding.RuntimeSnapshotV1, error) {
	state, err := installed.state(snapshot)
	if err != nil {
		return snapshot, err
	}
	attempt := installed.headEvent(snapshot, state)
	if attempt == nil || attempt[keyEventID] != mixedEventID(operation, "attempt") {
		return snapshot, provider.ErrConflict
	}
	fields := map[string]any{}
	for _, key := range []string{keyAllocationID, keyComponentID, keyEdgeID, keyControlEventRef, keyCrossingEventRef, keyPolicyDecisionRef, keyMappingRef, keyOrderRef} {
		fields[key] = attempt[key]
	}
	stages := map[string]map[string]any{}
	for _, report := range m.ledger.MixedReports {
		stage := mixedStage(report)
		kind, _ := stage["stage"].(string)
		stages[kind] = stage
	}
	if grant := stages["time-grant"]; grant != nil && m.postTime != nil {
		fields[keyOrderRef] = grant[keyOrderRef]
	}
	fields["mapping_loss_refs"] = []string{}
	evidence := []string{}
	if report := stages[executionPhase]; report != nil {
		fields["mapping_loss_refs"] = textList(report["mapping_loss_refs"])
		evidence = uniqueRefs(textList(report[keyEvidenceRefs]), textList(report["cessation_evidence_refs"]))
	}
	disposition := map[string]string{stateSucceeded: stateSucceeded, stateFailed: stateFailed}[m.state]
	if disposition == "" {
		disposition = stateIndeterminate
	}
	event := func(kind, disposition string, refs []string) map[string]any {
		row := maps.Clone(fields)
		row[keyEvidenceRefs] = refs
		return mixedEvent(state, mixedEventID(operation, kind), kind, disposition, row)
	}
	events := []map[string]any{event("result", disposition, evidence)}
	if delivery := stages["delivery"]; m.nativeValidated && delivery != nil {
		events = append(events, event("delivery", stateSucceeded, textList(delivery[keyEvidenceRefs])))
	}
	if observation := stages["observation"]; m.nativeValidated && observation != nil {
		events = append(events, event("observation", controlCommitted, textList(observation[keyEvidenceRefs])))
	}
	return installed.appendEvents(snapshot, chain(events...))
}
