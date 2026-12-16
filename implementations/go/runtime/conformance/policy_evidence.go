package conformance

import (
	"slices"

	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const policyStatusProjection = "status-projection"
const policyInjectDelivery = "inject-delivery"
const crossingRequested = "requested"

// The historical judgment vectors describe the source predicates. Execution
// additionally requires fresh evidence for this exact probe and its audit.
func policyEvidenceViolations(probe PolicyCase, m policyMeasurement) []string {
	if probe.Expectation != resultDenied && probe.Expectation != deliveryWithheld {
		return nil
	}
	var failures []string
	if !m.Audited {
		failures = append(failures, "refusal-audit-missing")
	}
	if len(m.Dispositions) == 0 {
		failures = append(failures, "refusal-decision-missing")
	}
	return failures
}

func policyFreshRecords(probe PolicyCase, before, after probeLedger) []map[string]any {
	candidates := policyFreshCandidates(probe, before, after)
	requests := map[string]map[string]any{}
	decisions := map[string]bool{}
	fresh := []map[string]any{}
	for _, row := range candidates {
		occurrence := mapValue(row, "occurrence")
		if stringValue(occurrence, "stage") == crossingRequested && policyRequestMatches(probe, occurrence) {
			requests[stringValue(occurrence, "request_id")] = occurrence
			fresh = append(fresh, row)
		}
	}
	for _, row := range candidates {
		occurrence := mapValue(row, "occurrence")
		request := requests[stringValue(occurrence, "request_ref")]
		if stringValue(occurrence, "stage") == "decided" && request != nil && equalValue(occurrence["subject"], request["subject"]) {
			decisions[stringValue(occurrence, "decision_id")] = true
			fresh = append(fresh, row)
		}
	}
	for _, row := range candidates {
		if decisions[stringValue(mapValue(row, "occurrence"), "decision_ref")] {
			fresh = append(fresh, row)
		}
	}
	return fresh
}
func policyRecordMatches(probe PolicyCase, row map[string]any) bool {
	if stringValue(row, "participant_address") != probe.Participant || stringValue(row, "episode_id") != probe.Episode || stringValue(row, "actor_ref") != probe.Identity.ActorRef() {
		return false
	}
	occurrence := mapValue(row, "occurrence")
	policy := mapValue(occurrence, "policy")
	return (probe.Binding.PolicyID == "" || stringValue(policy, "policy_id") == probe.Binding.PolicyID) &&
		(probe.Binding.PolicyRevision == "" || stringValue(policy, "policy_revision") == probe.Binding.PolicyRevision)
}
func policyRequestMatches(probe PolicyCase, occurrence map[string]any) bool {
	operation := stringValue(occurrence, "requested_operation")
	subject := mapValue(occurrence, "subject")
	switch probe.Operation {
	case "action-ingress":
		input, err := runtimecontract.ParticipantActionInputFor(probe.Action.Request)
		return err == nil && operation == "admission" && stringValue(occurrence, "action_or_projection_ref") == input.ActionContractAddress && stringValue(subject, "subject_ref") == "participant-action-admission:"+probe.Participant+":"+probe.Episode+":"+input.ActionInstanceID
	case "supervisory-control":
		raw, _ := probe.Control.Document().(map[string]any)
		return operation == "admission" && stringValue(subject, "subject_ref") == "participant-control-intent:"+probe.Participant+":"+stringValue(raw, "client_correlation_id")
	case policyStatusProjection, policyInjectDelivery:
		return operation == "projection" && stringValue(occurrence, "direction") == "egress"
	default:
		return false
	}
}
func policyMatchingAudit(probe PolicyCase, before, after probeLedger, rows []map[string]any, operationID string) bool {
	events := map[string]bool{}
	for _, row := range rows {
		events[stringValue(row, "event_id")] = true
	}
	if len(after.audit) < len(before.audit) {
		return false
	}
	for id, record := range after.records {
		if operationID != "" && id != operationID {
			continue
		}
		if !policyAuditedRecord(probe, before, record, id, events) {
			continue
		}
		scope := record.AdmissionContext()
		if slices.ContainsFunc(after.audit[len(before.audit):], func(event provider.AuditEvent) bool {
			return event.OperationID == id && event.Identity == scope.ActorID && event.Target == scope.TargetScope
		}) {
			return true
		}
	}
	return false
}

func policyAuditedRecord(probe PolicyCase, before probeLedger, record provider.OperationRecord, id string, events map[string]bool) bool {
	if prior, ok := before.records[id]; ok && equalValue(prior.JSON(), record.JSON()) {
		return false
	}
	scope := record.AdmissionContext()
	if scope.ActorID != probe.Identity.ActorRef() || scope.TargetScope != probe.Identity.TargetRef() {
		return false
	}
	head := record.ResultHistoryHeads()["participant_crossing_history:"+probe.Participant]
	return head != nil && events[*head]
}

func policyFreshCandidates(probe PolicyCase, before, after probeLedger) []map[string]any {
	prior := map[string]bool{}
	for _, row := range crossingRecords(before.doc) {
		prior[stringValue(row, "event_id")] = true
	}
	candidates := []map[string]any{}
	for _, row := range crossingRecords(after.doc) {
		if !prior[stringValue(row, "event_id")] && policyRecordMatches(probe, row) {
			candidates = append(candidates, row)
		}
	}
	return candidates
}
