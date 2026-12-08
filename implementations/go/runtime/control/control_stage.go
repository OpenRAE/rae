package control

import (
	"context"
	"maps"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type controlStageCut struct {
	installed                ControlInstallation
	request                  admission.Fragment
	origin                   provider.OperationRecord
	document                 map[string]any
	contextDigest            string
	bindings, providerStates map[string]map[string]any
	slots                    map[string]map[string]any
	required                 map[string]bool
	support                  []any
	outputs                  map[string]controlStageOutput
	resultIDs                map[string]bool
	priorEffects             *controlContinuationEvidence
}

type controlStageOutput struct {
	call, result map[string]any
	admitted     admission.Fragment
	loss         map[string]any
}

func (s *controlStageCut) orderedSlots() ([]string, error) {
	applicability := controlChild(s.document, "applicability")
	applicable := controlStringSet(applicability["applicable_slot_ids"])
	selection := controlChild(s.document, "selection")
	rows := controlList(selection["slots"])
	var pending []string
	for _, row := range rows {
		slot, _ := row.(map[string]any)
		id := controlText(slot, keySlotID)
		if applicable[id] {
			pending = append(pending, id)
		}
	}
	if len(pending) != len(applicable) {
		return nil, invalidCommand()
	}
	return sortControlStages(pending, s.slots, s.required)
}

func sortControlStages(input []string, slots map[string]map[string]any, required map[string]bool) ([]string, error) {
	remaining, dependents, queue := controlStageGraph(input, slots)
	mandatory, optional := make([]string, 0, len(required)), []string{}
	for i := 0; i < len(queue); i++ {
		id := queue[i]
		if required[id] {
			mandatory = append(mandatory, id)
		} else {
			optional = append(optional, id)
		}
		for _, after := range dependents[id] {
			remaining[after]--
			if remaining[after] == 0 {
				queue = append(queue, after)
			}
		}
	}
	if len(queue) != len(input) || len(mandatory) != len(required) {
		return nil, invalidCommand()
	}
	return append(mandatory, optional...), nil
}

func controlStageGraph(input []string, slots map[string]map[string]any) (map[string]int, map[string][]string, []string) {
	remaining := make(map[string]int, len(input))
	dependents := map[string][]string{}
	queue := make([]string, 0, len(input))
	for _, id := range input {
		deps := controlList(slots[id]["dependencies"])
		remaining[id] = len(deps)
		if len(deps) == 0 {
			queue = append(queue, id)
		}
		for _, value := range deps {
			dep, _ := value.(map[string]any)
			parent := controlText(dep, keySlotID)
			dependents[parent] = append(dependents[parent], id)
		}
	}
	return remaining, dependents, queue
}

func (p *runtimeOwner) evaluateControlStages(ctx context.Context, s *controlStageCut) ([]controlStageOutput, error) {
	ids, err := s.orderedSlots()
	if err != nil {
		return nil, err
	}
	rows := make([]controlStageOutput, 0, len(ids))
	for _, id := range ids {
		stage, err := p.evaluateControlStage(ctx, s, id)
		if err != nil {
			return nil, err
		}
		resultID := controlText(stage.result, keyResultID)
		if s.resultIDs[resultID] {
			return nil, invalidCommand()
		}
		s.resultIDs[resultID], s.outputs[id] = true, stage
		rows = append(rows, stage)
	}
	return rows, nil
}

func (p *runtimeOwner) evaluateControlStage(ctx context.Context, s *controlStageCut, id string) (controlStageOutput, error) {
	stage, ready, err := p.controlStageInvocation(ctx, s, id)
	if err != nil {
		return controlStageOutput{}, err
	}
	result, reason := p.resolveControlStage(ctx, s, stage, id, ready)
	var loss map[string]any
	if !s.required[id] {
		result, loss, reason = normalizeControlAdvice(s, id, stage, result, reason)
	}
	if result == nil {
		result, err = controlAbsentStage(stage, id, s.bindings[controlText(stage, keyInstanceID)], reason)
		if err != nil {
			return controlStageOutput{}, err
		}
	}
	if loss != nil {
		loss["evidence"] = result["evidence"]
		loss["evaluated_basis"], loss["rule_outcome"] = []any{}, nil
	}
	sealed, err := admission.AdmitFragment(p.validator, admission.ParticipantControlStageResult, result, snapshotLimits())
	if err != nil {
		return controlStageOutput{}, err
	}
	return controlStageOutput{call: stage, result: result, admitted: sealed, loss: loss}, nil
}

func (p *runtimeOwner) controlStageInvocation(ctx context.Context, s *controlStageCut, id string) (map[string]any, bool, error) {
	slot, stage := s.slots[id], s.installed.Stages[id]
	instance := controlText(slot, keyInstanceID)
	binding := s.bindings[instance]
	bindingDigest, err := commitmentOf(binding)
	if err != nil {
		return nil, false, err
	}
	predecessors, inputs, ready, err := controlStagePredecessors(s, slot)
	if err != nil {
		return nil, false, err
	}
	start := controlChild(s.document, keyContext)
	key, err := commitmentOf([]any{controlChild(start, "crossing")[keyReference], start["attempt"], id})
	if err != nil {
		return nil, false, err
	}
	projection, err := p.resolveStageProjection(ctx, s, id, predecessors)
	if err != nil {
		projection, ready = stage.UnavailableProjection, false
	}
	state := map[string]any{"scope": binding["state_scope"], "state": s.providerStates[instance]["state"], "source": controlCommitted, "predecessor_invocation_id": nil}
	if stage.StatePredecessorSlotID != nil {
		prior := s.outputs[*stage.StatePredecessorSlotID]
		if prior.result["next_provider_state"] != nil {
			state["state"], state["source"], state["predecessor_invocation_id"] = prior.result["next_provider_state"], "tentative", prior.call[keyInvocationID]
		} else {
			ready = false
		}
	}
	call := map[string]any{keyInvocationID: "stage:" + key, keyInstanceID: instance, "requested_slot_ids": []any{id},
		keyBindingDigest: bindingDigest, keyContextDigest: s.contextDigest, "predecessor_inputs": inputs, "state_input": state, "projection": projection.Document()}
	return call, ready, nil
}

//nolint:ireturn // Only an admitted artifact reference can disclose a stage projection.
func (p *runtimeOwner) resolveStageProjection(ctx context.Context, s *controlStageCut, id string, predecessors []admission.Fragment) (admission.Fragment, error) {
	return boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (admission.Fragment, error) {
		projection, err := s.installed.ResolverV2.Projection(ctx, s.request, id, predecessors)
		if err != nil || admission.CheckFragment(projection, admission.ControlArtifactReference) != nil {
			return nil, provider.ErrConflict
		}
		value, _ := projection.Document().(map[string]any)
		if value[keyKind] != projectionOperation {
			return nil, provider.ErrConflict
		}
		return projection, nil
	})
}

func controlStagePredecessors(s *controlStageCut, slot map[string]any) ([]admission.Fragment, []any, bool, error) {
	predecessors := []admission.Fragment{}
	bindings := []any{}
	ready := true
	for _, value := range controlList(slot["dependencies"]) {
		dep, _ := value.(map[string]any)
		id := controlText(dep, keySlotID)
		prior := s.outputs[id]
		digest, err := controlStageResultDigest(prior.result)
		if err != nil {
			return nil, nil, false, err
		}
		predecessors = append(predecessors, prior.admitted)
		bindings = append(bindings, map[string]any{keySlotID: id, keyKind: dep[keyKind], keyResultID: prior.result[keyResultID], "result_digest": digest})
		ready = ready && controlStageSatisfied(prior.result)
	}
	return predecessors, bindings, ready, nil
}

func (p *runtimeOwner) resolveControlStage(ctx context.Context, s *controlStageCut, call map[string]any, id string, ready bool) (map[string]any, string) {
	if reason := controlStageSupportFailure(s, id); reason != "" {
		return nil, reason
	}
	if !ready {
		return nil, controlMissing
	}
	invocation, err := admission.AdmitFragment(p.validator, admission.ParticipantControlInvocation, call, snapshotLimits())
	if err != nil {
		return nil, stateFailed
	}
	instance := controlText(call, keyInstanceID)
	service := s.installed.ProvidersV2[instance]
	returned, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) ([]admission.Fragment, error) {
		return service.ResolveStage(ctx, invocation)
	})
	if err != nil || len(returned) > 1 {
		return nil, stateFailed
	}
	if len(returned) == 0 {
		return nil, controlMissing
	}
	return p.checkControlStageOutput(ctx, s, call, id, returned[0])
}

func (p *runtimeOwner) checkControlStageOutput(ctx context.Context, s *controlStageCut, call map[string]any, id string, value admission.Fragment) (map[string]any, string) {
	if admission.CheckFragment(value, admission.ParticipantControlStageResult) != nil || admission.CheckFragmentBudget([]admission.Fragment{value}, maxControlEvaluationBytes) != nil {
		return nil, stateFailed
	}
	row, _ := value.Document().(map[string]any)
	digest, err := commitmentOf(call)
	if err != nil || !controlResultMatchesStage(row, call, s.slots[id], digest) || row["next_provider_state"] != nil && s.installed.Stages[id].CommitOn == nil {
		return nil, stateFailed
	}
	if _, present := row["rule_outcome"]; !present {
		row["rule_outcome"] = nil
	}
	if _, present := row["evaluated_basis"]; !present {
		row["evaluated_basis"] = []any{}
	}
	if effect := controlChild(row, keyPayload); effect[keyKind] == controlEffectKind {
		draft := controlEvaluation{Version: controlEvaluationV2Wire, origin: s.origin, request: s.request, resolver: s.installed.ResolverV2}
		participant := controlText(controlChild(s.document, keyContext), keyParticipantAddress)
		if _, err := p.bindControlEffect(ctx, draft, participant, effect); err != nil {
			return nil, policyUnsupported
		}
	}
	return row, ""
}

func controlResultMatchesStage(row, call, slot map[string]any, digest string) bool {
	for _, field := range []string{keyBindingDigest, keyContextDigest, keyInstanceID} {
		if row[field] != call[field] {
			return false
		}
	}
	kind := slot[keyKind]
	payload := controlChild(row, keyPayload)
	return row[keySlotID] == slot[keySlotID] && row["invocation_digest"] == digest && (payload == nil || payload[keyKind] == kind) &&
		(row["rule_outcome"] != "not-triggered" || kind == controlEffectKind)
}

func controlAbsentStage(call map[string]any, id string, binding map[string]any, status string) (map[string]any, error) {
	key, err := commitmentOf([]any{call[keyInvocationID], id})
	if err != nil {
		return nil, err
	}
	digest, err := commitmentOf(call)
	if err != nil {
		return nil, err
	}
	return map[string]any{keyResultID: "absent:" + key, keySlotID: id, keyInstanceID: call[keyInstanceID], keyBindingDigest: call[keyBindingDigest],
		keyContextDigest: call[keyContextDigest], "invocation_digest": digest, keyStatus: status, keyPayload: nil,
		"evidence": binding["evidence"], "next_provider_state": nil, "rule_outcome": nil, "evaluated_basis": []any{}}, nil
}

func normalizeControlAdvice(s *controlStageCut, id string, call, result map[string]any, reason string) (map[string]any, map[string]any, string) {
	switch {
	case s.resultIDs[controlText(result, keyResultID)]:
		reason = "malformed"
	case result != nil && !controlStageSatisfied(result):
		reason = controlText(result, keyStatus)
		if reason == controlResolved {
			reason = stateFailed
		}
	case result["next_provider_state"] != nil && controlCompetingStages(s, id, call):
		reason = "conflict"
	}
	if reason == "" {
		return result, nil, ""
	}
	loss := map[string]any{keySlotID: id, keyReason: reason}
	if result != nil {
		identity := availableControlAdviceID(s, call, controlText(result, keyResultID))
		result[keyResultID], result[keyStatus], result[keyPayload], result["next_provider_state"] = identity, stateFailed, nil, nil
		result["rule_outcome"], result["evaluated_basis"] = nil, []any{}
	}

	return result, loss, stateFailed
}

func availableControlAdviceID(s *controlStageCut, call map[string]any, original string) string {
	if !s.resultIDs[original] {
		return original
	}
	key, _ := commitmentOf(call)
	for index := 0; index <= len(s.resultIDs); index++ {
		candidate := "lost:" + key + ":" + strconv.Itoa(index)
		if !s.resultIDs[candidate] {
			return candidate
		}
	}
	return ""
}

func controlCompetingStages(s *controlStageCut, id string, call map[string]any) bool {
	applicability := controlChild(s.document, "applicability")
	scope := controlChild(call, "state_input")["scope"]
	for other := range controlStringSet(applicability["applicable_slot_ids"]) {
		instance := controlText(s.slots[other], keyInstanceID)
		if other != id && s.installed.Stages[other].CommitOn != nil && sameWire(scope, s.bindings[instance]["state_scope"]) {
			return true
		}
	}
	return false
}

func controlStageSatisfied(result map[string]any) bool {
	if result[keyStatus] != controlResolved {
		return false
	}
	payload := controlChild(result, keyPayload)
	if payload["domain"] == "owner-ifc/rev1" {
		return payload["sink_disposition"] == policyPermit
	}
	return result["rule_outcome"] == "not-triggered" || payload != nil && (payload[keyKind] != decisionKind || payload[keyDisposition] == policyPermit)
}

func controlStageResultDigest(result map[string]any) (string, error) {
	effect := controlChild(result, keyPayload)
	if effect[keyKind] != controlEffectKind {
		return commitmentOf(result)
	}
	target := controlChild(effect, "target")
	if target[keyKind] == string(InjectEffect) && target["world_request"] == nil {
		result, effect, target = maps.Clone(result), maps.Clone(effect), maps.Clone(target)
		delete(target, "world_request")
		effect["target"], result[keyPayload] = target, effect
	}
	return commitmentOf(result)
}

func controlStringSet(value any) map[string]bool {
	out := map[string]bool{}
	for _, entry := range controlList(value) {
		if str, ok := entry.(string); ok {
			out[str] = true
		}
	}
	return out
}

func controlIndexedRows(value any, field string) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, entry := range controlList(value) {
		row, _ := entry.(map[string]any)
		out[controlText(row, field)] = row
	}
	return out
}

func controlStageSupportFailure(s *controlStageCut, id string) string {
	if !s.required[id] {
		return ""
	}
	instance := controlText(s.slots[id], keyInstanceID)
	causes := map[string]bool{}
	for _, entry := range s.support {
		support, _ := entry.(map[string]any)
		if support[keyInstanceID] != instance || !controlSupportAppliesToStage(s, support, id) {
			continue
		}
		causes[controlStageSupportCause(s, support, instance)] = true
	}
	for _, reason := range []string{"stale", policyUnsupported, controlWeakened, stateFailed} {
		if causes[reason] {
			return reason
		}
	}
	return ""
}

func controlStageSupportCause(s *controlStageCut, support map[string]any, instance string) string {
	effective := controlChild(support, "effective_support")
	if slices.Contains([]string{"exact", "bounded-compatible", "disclosed-weak-compatible"}, controlText(support, "relation")) {
		obligations := controlIndexedRows(controlChild(s.document, "selection")["obligations"], "obligation_id")
		promise := controlIndexedRows(obligations[controlText(support, "obligation_id")]["admitted_support"], keyInstanceID)[instance]
		if promise != nil && !controlStagePromisePreserved(promise, effective) {
			return controlWeakened
		}
		return ""
	}
	status := controlText(effective, keyStatus)
	if slices.Contains([]string{"stale", policyUnsupported, controlWeakened}, status) {
		return status
	}
	if effective["effective_level"] == policyUnsupported {
		return policyUnsupported
	}
	if status == controlResolved {
		return controlWeakened
	}
	return stateFailed
}

func controlStagePromisePreserved(promise, observed map[string]any) bool {
	if observed[keyStatus] != controlResolved {
		return false
	}
	for _, field := range []string{keyInstanceID, "feature", keyDeclarationRef, "declared_level", "effective_level", "installation", "constraints", "limitations"} {
		if !sameWire(promise[field], observed[field]) {
			return false
		}
	}
	for _, evidence := range controlList(promise["evidence"]) {
		if !slices.ContainsFunc(controlList(observed["evidence"]), func(item any) bool { return sameWire(item, evidence) }) {
			return false
		}
	}
	return true
}

func controlSupportAppliesToStage(s *controlStageCut, support map[string]any, id string) bool {
	if support["obligation_id"] == "input:"+id {
		return true
	}
	coverage := controlIndexedRows(controlChild(s.document, "applicability")["coverage"], "obligation_id")
	return controlStringSet(coverage[controlText(support, "obligation_id")]["slot_ids"])[id]
}
