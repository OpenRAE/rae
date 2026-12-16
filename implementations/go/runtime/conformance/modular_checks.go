package conformance

import (
	"encoding/json"
	"slices"
	"strings"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func evaluationParent(e map[string]any) string {
	return stringValue(mapValue(mapValue(e, "commit"), "receipt"), "ref")
}
func parentEvaluations(m *modularMeasurement) []map[string]any {
	out := []map[string]any{}
	for _, e := range m.evaluations {
		if slices.Contains(m.parentIDs, evaluationParent(e)) {
			out = append(out, e)
		}
	}
	return out
}
func objectRows(value []any) []map[string]any {
	rows := make([]map[string]any, 0, len(value))
	for _, item := range value {
		if row, ok := item.(map[string]any); ok {
			rows = append(rows, row)
		}
	}
	return rows
}
func composition(e map[string]any) string {
	return stringValue(mapValue(e, "composition"), "disposition")
}
func modularNegativeCause(probe ModularCase, m *modularMeasurement) bool {
	switch probe.Obligation {
	case modularStrictDenial:
		return modularNegativeStrictDenial(probe, m)

	case modularAuthority:
		return modularNegativeAuthority(probe, m)

	case modularStaleCut:
		return modularNegativeStaleCut(probe, m)

	case modularMandatoryCoverage:
		return modularNegativeMandatoryCoverage(probe, m)

	case modularConflict:
		return modularNegativeConflict(probe, m)

	case modularIntegrity:
		return modularNegativeIntegrity(probe, m)
	}
	return false
}
func coverageMissing(request map[string]any) bool {
	coverage := map[string]bool{}
	for _, item := range objectRows(listValue(mapValue(request, "applicability"), "coverage")) {
		if item["status"] == "unresolved" {
			return true
		}
		coverage[stringValue(item, "obligation_id")] = true
	}
	for _, item := range objectRows(listValue(mapValue(request, "selection"), "obligations")) {
		if !coverage[stringValue(item, "obligation_id")] {
			return true
		}
	}
	return false
}
func modularChecks(probe ModularCase, m *modularMeasurement) bool {
	compositions := []string{}
	for _, e := range parentEvaluations(m) {
		disposition := composition(e)
		compositions = append(compositions, disposition)
		if disposition == compositionEligible && !modularParentSucceeded(m, evaluationParent(e)) {
			return false
		}
	}
	if !slices.Equal(compositions, probe.ExpectedCompositions) || !equalValue(modularExpectedCounts(probe.ExpectedCalls), m.counts.snapshot()) || !equalValue(nonNilStringMap(probe.ExpectedEffects), m.outcomes) || !m.duplicateStable || len(m.residual) > 0 {
		return false
	}
	if !slices.ContainsFunc(probe.Steps, func(step ModularStep) bool { return !step.Reopen }) {
		return false
	}
	if slices.Contains([]string{modularMandatoryCoverage, modularStrictDenial, modularAuthority, modularStaleCut, modularConflict, modularIntegrity}, probe.Obligation) {
		blocked := m.refusals > 0 || len(m.parentStates) > 0 && !slices.Contains(m.parentStates, stateSucceeded)
		if !blocked || len(m.counts.snapshot()) > 0 || mapHasValue(m.outcomes, "applied") || !modularNegativeCause(probe, m) {
			return false
		}
		m.refusalCauses = append(m.refusalCauses, probe.Obligation)
	}
	if kind, present := strings.CutPrefix(probe.Obligation, "effect:"); present {
		return modularEffectChecks(kind, m)
	}
	return modularObligationHolds(probe.Obligation, m)
}
func recordState(record provider.OperationRecord) string {
	state, _ := record.Status().State.Value()
	return string(state)
}
func mapHasValue(input map[string]string, value string) bool {
	for _, candidate := range input {
		if candidate == value {
			return true
		}
	}
	return false
}
func modularObligationHolds(obligation string, m *modularMeasurement) bool {
	switch obligation {
	case "duplicate":
		return modularObligationDuplicate(obligation, m)

	case episodeRestart:
		return modularObligationRestart(obligation, m)

	case "optional-failure":
		return modularObligationOptionalFailure(obligation, m)

	case "phase-decision":
		return modularObligationPhaseDecision(obligation, m)

	case "trigger-bound":
		return modularObligationTriggerBound(obligation, m)

	case "final-sink":
		return modularObligationFinalSink(obligation, m)

	case modularAuthoredRecovery:
		return modularObligationAuthoredRecovery(obligation, m)

	case modularApplicableSubset, modularDependency, modularSupportStrength, modularPermissiveInfluence, modularNonIFC:
		return modularObligationApplicableSubset(obligation, m)

	default:
		return true
	}
}
func evaluationObligationHolds(obligation string, e map[string]any, m *modularMeasurement) bool {
	request := mapValue(e, "request")
	switch obligation {
	case modularApplicableSubset:
		app := mapValue(request, "applicability")
		selection := mapValue(request, "selection")
		return len(listValue(app, "applicable_slot_ids")) < len(listValue(selection, "slots")) && len(listValue(app, "coverage")) == len(listValue(selection, "obligations"))
	case modularDependency:
		return slices.ContainsFunc(objectRows(listValue(e, "invocations")), func(i map[string]any) bool { return len(listValue(i, "predecessor_inputs")) > 0 })
	case modularSupportStrength:
		return len(listValue(e, "support")) > 0
	case modularPermissiveInfluence:
		return composition(e) == compositionEligible && slices.Contains(m.parentStates, stateSucceeded) && slices.ContainsFunc(objectRows(listValue(e, "results")), func(result map[string]any) bool { return mapValue(result, "payload")["kind"] == "ifc-fact" })
	case modularNonIFC:
		has := false
		for _, result := range objectRows(listValue(e, "results")) {
			if payload := mapValue(result, "payload"); payload != nil {
				if payload["kind"] == "ifc-fact" {
					return false
				}
				has = true
			}
		}
		return has
	}
	return false
}
func modularArtifacts(probe ModularCase, m *modularMeasurement) map[string]string {
	out := map[string]string{}
	pin := func(key string, value any) {
		if digest, err := commitment(value); err == nil {
			out[key] = digest
		}
	}
	if m.snapshotDigest != "" {
		out["snapshot"] = m.snapshotDigest
		if digest, err := m.ledgerDigest(); err == nil {
			out["ledger"] = digest
		}
	}
	if m.invocationDigest != "" {
		out["invocations"] = m.invocationDigest
	}
	modularSelectionArtifacts(probe, pin)
	if len(m.evaluations) > 0 {
		effects := []any{}
		for _, e := range m.evaluations {
			effects = append(effects, listValue(mapValue(e, "effect_plan"), "effects")...)
		}
		pin("effects", effects)
		pin("evaluations", m.evaluations)
		for label, field := range map[string]string{"cut": "state_cut", "policy": "policy", "run": "run", "trigger": "trigger"} {
			values := []any{}
			for _, e := range m.evaluations {
				values = append(values, mapValue(mapValue(e, "request"), "context")[field])
			}
			pin(label, values)
		}
	}
	return out
}
func modularSupport(evaluations []map[string]any) []map[string]any {
	out := []map[string]any{}
	for _, e := range evaluations {
		for _, support := range objectRows(listValue(e, "support")) {
			obligation, _ := commitment(support["obligation_id"])
			constraints, _ := commitment(support["required_constraints"])
			out = append(out, map[string]any{"obligation_digest": obligation, "required_strength": support["required_strength"], "constraints_digest": constraints, "effective_level": mapValue(support, "effective_support")["effective_level"], "relation": support["relation"]})
		}
	}
	return out
}

func stringNumber(value any) int64 {
	number, ok := value.(json.Number)
	if !ok {
		return 0
	}
	n, err := number.Int64()
	if err != nil {
		return 0
	}
	return n
}
func participantPayload(record provider.OperationRecord) map[string]any {
	raw := provider.OperationData(record).ParticipantResult
	var retained map[string]any
	if json.Unmarshal(raw, &retained) != nil {
		return nil
	}
	return mapValue(retained, "payload")
}
func modularEffectChecks(kind string, m *modularMeasurement) bool {
	return modularEffectEvidenceChecks(kind, m, modularOwnerRecords(m.records))
}
func modularEffectEvidenceChecks(kind string, m *modularMeasurement, records map[string]modularOwnerRecord) bool {
	if len(m.outcomes) == 0 {
		return false
	}
	effects := modularEffects(m.evaluations)
	observations := map[string]portable.ModularOwnerObservation{}
	for _, observation := range m.observations {
		if _, duplicate := observations[observation.EffectID]; duplicate {
			return false
		}
		observations[observation.EffectID] = observation
	}
	observedKind := false
	for id, disposition := range m.outcomes {
		observedKind = observedKind || mapValue(effects[id], "target")["kind"] == kind
		if !modularOwnerHolds(kind, id, disposition, observations[id], records) {
			return false
		}
	}
	return observedKind && (kind != "inject" || m.counts.snapshot()["operation_provider.start_operation"] > 0)
}
func modularEffects(evaluations []map[string]any) map[string]map[string]any {
	effects := map[string]map[string]any{}
	for _, e := range evaluations {
		for _, effect := range objectRows(listValue(mapValue(e, "effect_plan"), "effects")) {
			effects[stringValue(effect, "effect_id")] = effect
		}
	}
	return effects
}
func modularOwnerHolds(kind, id, disposition string, observed portable.ModularOwnerObservation, records map[string]modularOwnerRecord) bool {
	if observed.EffectID != id || observed.Disposition != disposition || len(observed.EvidenceRefs) == 0 {
		return false
	}
	owner, present := records[observed.ReceiptRef]
	if !present {
		return false
	}
	if disposition == "applied" && owner.state != stateSucceeded {
		return false
	}
	if kind == "inject" && disposition == "applied" && !owner.inject {
		return false
	}
	for _, claim := range records {
		if modularOwnerClaimMatches(id, disposition, observed.ReceiptRef, owner, claim) {
			return true
		}
	}
	return false
}
func modularOwnerClaimMatches(id, disposition, receipt string, owner, claim modularOwnerRecord) bool {
	if claim.payload["effect_id"] != id || claim.payload["disposition"] != disposition || mapValue(claim.payload, "receipt")["ref"] != receipt {
		return false
	}
	return owner.parent != nil && *owner.parent == claim.id
}

type modularOwnerRecord struct {
	id, state string
	parent    *string
	payload   map[string]any
	inject    bool
	hasResult bool
}

func modularOwnerRecords(records map[string]provider.OperationRecord) map[string]modularOwnerRecord {
	out := make(map[string]modularOwnerRecord, len(records))
	for key, record := range records {
		id, _ := record.Receipt().OperationId.Value()
		out[key] = modularOwnerRecord{id: id, state: recordState(record), parent: record.AdmissionContext().ParentOperationID, payload: participantPayload(record), inject: provider.OperationData(record).Inject != nil, hasResult: len(provider.OperationData(record).ParticipantResult) > 0}
	}
	return out
}

func modularParentSucceeded(m *modularMeasurement, id string) bool {
	record := m.records[id]
	return record != nil && recordState(record) == stateSucceeded
}
func modularNegativeStrictDenial(_ ModularCase, m *modularMeasurement) bool {
	for _, e := range parentEvaluations(m) {
		if !slices.Contains([]string{decisionDeny, decisionWithhold}, composition(e)) {
			continue
		}
		for _, result := range objectRows(listValue(e, "results")) {
			payload := mapValue(result, "payload")
			if payload["kind"] == keyDecision && slices.Contains([]string{decisionDeny, decisionWithhold}, stringValue(payload, "disposition")) {
				return true
			}
		}
	}
	return false
}
func modularNegativeAuthority(probe ModularCase, m *modularMeasurement) bool {
	for _, event := range m.audit {
		if !event.Allowed && event.Action == "dispatch_participant_control_effects" && event.Target == probe.Participant {
			return true
		}
	}
	return false
}
func modularNegativeStaleCut(_ ModularCase, m *modularMeasurement) bool {
	for _, event := range m.audit {
		if event.Reason == "control-stale-cut" && slices.Contains(m.parentIDs, event.OperationID) {
			return true
		}
	}
	return false
}
func modularNegativeMandatoryCoverage(_ ModularCase, m *modularMeasurement) bool {
	for _, resolved := range m.resolutions {
		if !slices.Contains(m.parentIDs, resolved.parent) {
			continue
		}
		if resolved.request != nil && coverageMissing(resolved.request) {
			return true
		}
		if resolved.request == nil && slices.ContainsFunc(m.audit, func(event provider.AuditEvent) bool {
			return event.OperationID == resolved.parent && event.Reason == "control-context-invalid"
		}) {
			return true
		}
	}
	return false
}
func modularNegativeConflict(_ ModularCase, m *modularMeasurement) bool {
	for _, e := range parentEvaluations(m) {
		if composition(e) == modularConflict {
			return true
		}
		decisions := []string{}
		for _, result := range objectRows(listValue(e, "results")) {
			payload := mapValue(result, "payload")
			if payload["kind"] == keyDecision {
				decisions = append(decisions, stringValue(payload, "disposition"))
			}
		}
		if slices.Contains(decisions, "permit") && slices.Contains(decisions, decisionDeny) {
			return true
		}
	}
	return false
}
func modularNegativeIntegrity(_ ModularCase, m *modularMeasurement) bool {
	for _, e := range parentEvaluations(m) {
		if composition(e) == stateFailed && modularIntegrityFailed(e, m.integritySlots) {
			return true
		}
	}
	return false
}
func modularIntegrityFailed(e map[string]any, slots map[string]bool) bool {
	request := mapValue(e, "request")
	required := stringsOf(listValue(mapValue(request, "applicability"), "required_slot_ids"))
	digest, err := commitment(mapValue(request, "context"))
	if err != nil {
		return false
	}
	for _, result := range objectRows(listValue(e, "results")) {
		slot := stringValue(result, "slot_id")
		if result["status"] == stateFailed && slices.Contains(required, slot) && slots[digest+":"+slot] {
			return true
		}
	}
	return false
}
func modularObligationDuplicate(_ string, m *modularMeasurement) bool {
	return m.exactReplays > 0 && m.duplicateStable && len(m.evaluations) > 0
}
func modularObligationRestart(_ string, m *modularMeasurement) bool {
	return m.reopened && m.replayedAfterReopen && modularObligationHolds("duplicate", m)
}
func modularObligationOptionalFailure(_ string, m *modularMeasurement) bool {
	if len(m.parentStates) == 0 || slices.ContainsFunc(m.parentStates, func(state string) bool { return state != stateSucceeded }) {
		return false
	}
	return slices.ContainsFunc(m.evaluations, func(e map[string]any) bool {
		return len(listValue(e, "lost_advice")) > 0 && composition(e) == compositionEligible
	})
}
func modularObligationPhaseDecision(_ string, m *modularMeasurement) bool {
	return !slices.Contains(m.parentStates, stateSucceeded) && len(m.parentStates) > 0 && m.counts.snapshot()["participant_runtime.admit_action"] == 0 && slices.ContainsFunc(m.evaluations, func(e map[string]any) bool { return len(listValue(mapValue(e, "effect_plan"), "effects")) > 0 })
}
func modularObligationTriggerBound(_ string, m *modularMeasurement) bool {
	return len(m.evaluations) > 1 && m.duplicateStable && slices.ContainsFunc(m.evaluations, func(e map[string]any) bool {
		context := mapValue(mapValue(e, "request"), "context")
		return stringNumber(context["effects_consumed"]) > 0 || len(listValue(context, "rule_firings")) > 0
	})
}
func modularObligationFinalSink(_ string, m *modularMeasurement) bool {
	return modularFinalSinkEvidence(m, modularOwnerRecords(m.records))
}
func modularFinalSinkEvidence(m *modularMeasurement, records map[string]modularOwnerRecord) bool {
	if m.refusals == 0 {
		return false
	}
	for _, event := range m.audit {
		if !slices.Contains([]string{decisionDeny, supportUnsupported, "stale", "unresolved"}, stringValue(event.Details, "flow_final_disposition")) {
			continue
		}
		record, present := records[event.OperationID]
		if present && record.state == stateFailed && !record.hasResult {
			return true
		}
	}
	return false
}
func modularObligationAuthoredRecovery(_ string, _ *modularMeasurement) bool {
	return false
}
func modularObligationApplicableSubset(obligation string, m *modularMeasurement) bool {
	for _, e := range m.evaluations {
		if evaluationObligationHolds(obligation, e, m) {
			return true
		}
	}
	return false
}

func modularExpectedCounts(input map[string]int) map[string]int {
	result := make(map[string]int, len(input))
	for name, count := range input {
		if count != 0 {
			result[name] = count
		}
	}
	return result
}

func modularSelectionArtifacts(probe ModularCase, pin func(string, any)) {
	if probe.Installation != nil {
		selection := document(json.RawMessage(probe.Installation.Selection.JSON()))
		pin("selection", selection)
		pin("apparatus", selection["apparatus"])
		for label, field := range map[string]string{"profiles": "profiles", "mechanisms": "mechanism", keyImplementation: keyImplementation, "configuration": "configuration_digest", modularAuthority: modularAuthority, "memory": "memory_scope"} {
			values := []any{}
			for _, bound := range objectRows(listValue(selection, "bindings")) {
				values = append(values, bound[field])
			}
			pin(label, values)
		}
	}
}
