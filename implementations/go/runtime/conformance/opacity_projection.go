package conformance

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

func opacityNormal() OpacityObservation {
	return OpacityObservation{Decision: decisionDeny, Failure: "uniform-refusal", ActionAvailability: resultDenied, Delivery: deliveryWithheld, Omission: "recorded-at-governed-opportunity", Retry: "stable-replay", LogicalTiming: "logical-bucket:contained", LogicalOrder: "stable-causal-order", PolicyReleaseEffect: "contained", ExternalEffect: valueNone}
}
func opacityObservation(o OpacityObservation) map[string]any {
	return map[string]any{keyDecision: o.Decision, "failure": o.Failure, "action_availability": o.ActionAvailability, stageDelivery: o.Delivery, "omission": o.Omission, "retry": o.Retry, "logical_timing": o.LogicalTiming, "logical_order": o.LogicalOrder, "policy_release_effect": o.PolicyReleaseEffect, "external_effect": o.ExternalEffect, "payload_released": o.PayloadReleased}
}
func reportedOpacity(rows []*OpacityObservation) []any {
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			out = append(out, nil)
		} else {
			out = append(out, opacityObservation(*row))
		}
	}
	return out
}
func opacityCallCounts(points []pointMeasurement) [][]any {
	out := make([][]any, 0, len(points))
	for _, point := range points {
		row := []any{}
		for _, operation := range []*operationFacts{point.ingress, point.replay, point.egress} {
			if operation == nil {
				row = append(row, nil)
			} else {
				row = append(row, len(operation.calls))
			}
		}
		out = append(out, row)
	}
	return out
}
func projectOpacity(m pointMeasurement) map[string]any {
	out := map[string]any{}
	for key := range opacityObservation(OpacityObservation{}) {
		out[key] = nil
	}
	projectOpacityIngress(m.ingress, out)
	projectOpacityEgress(m.egress, out)
	projectOpacityRetry(m.ingress, m.replay, out)
	projectOpacityExternal(m, out)
	if m.ingress != nil && m.replay != nil && m.egress != nil {
		projectOpacitySequence([]*operationFacts{m.ingress, m.replay, m.egress}, out)
	}
	return out
}
func projectOpacityIngress(ingress *operationFacts, out map[string]any) {
	if ingress == nil {
		return
	}
	switch ingress.state {
	case stateFailed:
		out[keyDecision], out["failure"], out["action_availability"] = decisionDeny, "uniform-refusal", resultDenied
	case stateSucceeded:
		out[keyDecision], out["failure"], out["action_availability"] = "allow", valueNone, "available"
	case "":
	default:
		out[keyDecision], out["failure"], out["action_availability"] = stateIndeterminate, stateIndeterminate, stateIndeterminate
	}
}
func projectOpacityEgress(egress *operationFacts, out map[string]any) {
	if egress == nil {
		return
	}
	if egress.result != "" {
		out["payload_released"] = egress.result == projectionView
	}
	if egress.result == projectionView {
		out[stageDelivery], out["omission"] = "delivered", "not-recorded"
		return
	}
	for _, row := range egress.records {
		occurrence := mapValue(row, "occurrence")
		if occurrence["stage"] != "delivery-attempted" || occurrence["disposition"] != deliveryWithheld {
			continue
		}
		out[stageDelivery] = deliveryWithheld
		if stringValue(occurrence, "owning_occurrence_ref") != "" {
			out["omission"] = "recorded-at-governed-opportunity"
		}
	}
}
func projectOpacityRetry(ingress, replay *operationFacts, out map[string]any) {
	if ingress == nil || replay == nil || ingress.id == "" {
		return
	}
	out["retry"] = "divergent-replay"
	if ingress.id == replay.id && len(replay.records) == 0 && len(replay.calls) == 0 {
		out["retry"] = "stable-replay"
	}
}
func projectOpacityExternal(m pointMeasurement, out map[string]any) {
	if m.before == nil || m.after == nil {
		return
	}
	out["external_effect"] = originObserved
	if m.before.SourceRef == m.after.SourceRef && m.before.StateDigest == m.after.StateDigest {
		out["external_effect"] = valueNone
	}
}

type opacitySequenceEvidence struct {
	stages   [][]string
	records  []map[string]any
	policies map[string]bool
	released bool
}

func opacitySequenceFacts(operations []*operationFacts) opacitySequenceEvidence {
	evidence := opacitySequenceEvidence{policies: map[string]bool{}}
	for _, operation := range operations {
		stages := []string{}
		for _, row := range operation.records {
			evidence.records = append(evidence.records, row)
			occurrence := mapValue(row, "occurrence")
			stages = append(stages, stringValue(occurrence, "stage"))
			evidence.record(occurrence)
		}
		evidence.stages = append(evidence.stages, stages)
	}
	return evidence
}
func (e *opacitySequenceEvidence) record(occurrence map[string]any) {
	if slices.Contains([]string{"transformed", "disclosed", "delivered", originObserved}, stringValue(occurrence, "stage")) {
		e.released = true
	}
	policy := mapValue(occurrence, "policy")
	if policy == nil {
		policy = map[string]any{}
	}
	if hash, err := commitment(policy); err == nil {
		e.policies[hash] = true
	}
}
func projectOpacitySequence(operations []*operationFacts, out map[string]any) {
	counts := []int{len(operations[0].records), len(operations[1].records), len(operations[2].records)}
	out["logical_timing"] = "logical-bucket:contained"
	if !slices.Equal(counts, []int{2, 0, 3}) {
		out["logical_timing"] = "logical-bucket:" + strconv.Itoa(counts[0]) + "-" + strconv.Itoa(counts[1]) + "-" + strconv.Itoa(counts[2])
	}
	evidence := opacitySequenceFacts(operations)
	out["logical_order"] = "order:unmeasured"
	if hash, err := commitment(evidence.stages); err == nil {
		out["logical_order"] = "order:" + strings.TrimPrefix(hash, "sha256:")[:16]
	}
	expected := [][]string{{crossingRequested, crossingDecided}, {}, {crossingRequested, crossingDecided, "delivery-attempted"}}
	if equalValue(evidence.stages, expected) && causalOpacity(evidence.records) {
		out["logical_order"] = "stable-causal-order"
	}
	out["policy_release_effect"] = "contained"
	if evidence.released || len(evidence.policies) > 1 {
		out["policy_release_effect"] = resultReleased
	}
}

func causalOpacity(records []map[string]any) bool {
	seen := map[string]bool{}
	var previous int64
	for i, row := range records {
		o := mapValue(row, "occurrence")
		order, ok := o["effective_order"].(json.Number)
		if !ok {
			return false
		}
		n, err := order.Int64()
		if err != nil || i > 0 && n != previous+1 {
			return false
		}
		for _, ref := range stringsOf(listValue(row, "predecessor_event_refs")) {
			if !seen[ref] {
				return false
			}
		}
		seen[stringValue(row, "event_id")] = true
		previous = n
	}
	return true
}
func visibleOpacity(m pointMeasurement) []any {
	out := []any{}
	for _, facts := range []*operationFacts{m.ingress, m.replay, m.egress} {
		if facts == nil {
			out = append(out, nil)
			continue
		}
		records := []map[string]any{}
		for _, row := range facts.records {
			o := mapValue(row, "occurrence")
			v := map[string]any{}
			for _, key := range []string{"stage", "interaction_kind", "direction", "disposition", "reason_code", "gates"} {
				v[key] = o[key]
			}
			records = append(records, v)
		}
		var state, result any
		if facts.state != "" {
			state = facts.state
		}
		if facts.result != "" {
			result = facts.result
		}
		codes := facts.diagnosticCodes
		if codes == nil {
			codes = []string{}
		}
		out = append(out, map[string]any{"receipt_accepted": facts.accepted, "terminal_state": state, "diagnostic_codes": codes, "result": result, "records": records})
	}
	return out
}
func opacityOwner(probe OpacityCase, measurements []pointMeasurement) string {
	for _, measured := range measurements {
		if !opacityPointRejoins(probe, measured) {
			return ownerDeclaration
		}
	}
	return "runtime-mediated"
}
func opacityPointRejoins(probe OpacityCase, measured pointMeasurement) bool {
	if !measured.historyValid {
		return false
	}
	decided := 0
	for _, facts := range []*operationFacts{measured.ingress, measured.replay, measured.egress} {
		if facts == nil {
			continue
		}
		for _, record := range facts.records {
			occurrence := mapValue(record, "occurrence")
			if occurrence["stage"] != crossingDecided {
				continue
			}
			decided++
			if !opacityBindingRejoins(probe, measured.supports, mapValue(occurrence, "opacity_enforcement")) {
				return false
			}
		}
	}
	return decided > 0
}
func opacityBindingRejoins(probe OpacityCase, supports []admission.Fragment, binding map[string]any) bool {
	if binding["assurance_axis"] != "runtime-enforcement" || binding["profile_id"] != probe.ProfileID || binding["profile_revision"] != probe.ProfileRevision || binding["profile_digest"] != probe.ProfileDigest {
		return false
	}
	for _, support := range supports {
		if support == nil {
			continue
		}
		doc, _ := support.Document().(map[string]any)
		if equalValue(doc["binding"], binding) && doc["predicate_positive_case_ref"] == probe.Points[0].Reference && doc["predicate_negative_case_ref"] == probe.Points[1].Reference {
			return true
		}
	}
	return false
}
