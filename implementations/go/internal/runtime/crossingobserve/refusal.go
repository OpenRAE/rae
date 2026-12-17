package main

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func refusalIntegrity(o observation, before, after map[string]any, added []any, changed map[string]provider.OperationRecord) []string {
	issues := []string{}
	decision := latestCrossingDecision(added)
	issues = append(issues, refusedDecisionIntegrity(o, decision, changed)...)
	proven := provenAuthorization(o, decision, changed)
	refused := o.ErrorType != nil
	for _, record := range changed {
		state, _ := record.Status().State.Value()
		if state == termFailed {
			refused = true
		}
	}
	if !proven && refused {
		if o.BackendCalls > 0 {
			issues = append(issues, "backend-executed-during-refusal")
		}
		issues = append(issues, protectedRefusalState(o, before, after)...)
	}
	return issues
}
func auditDecision(event auditEvent) any {
	if value := event.Details["crossing_decision_id"]; value != nil {
		return value
	}
	return event.Details[termDecisionID]
}

func provenAuthorization(o observation, decision map[string]any, changed map[string]provider.OperationRecord) bool {
	if len(changed) != 1 || decision[termDisposition] != termPermit && decision[termDisposition] != "transform" {
		return false
	}
	if slices.ContainsFunc(o.Events, func(e runtimeEvent) bool { return e.Label == "runtime.state-cut.changed" }) {
		return false
	}
	for _, commit := range o.Commits {
		if commit.ExpectedAudit.Action != "authorize_participant_action" || !commit.ExpectedAudit.Allowed || auditDecision(commit.ExpectedAudit) != decision[termDecisionID] || !same(commit.Record, commit.ExpectedRecord) || !slices.ContainsFunc(commit.Audit, func(e auditEvent) bool { return same(e, commit.ExpectedAudit) }) {
			continue
		}
		record, err := provider.DecodeOperationRecord(commit.Record)
		if err != nil {
			continue
		}
		id, _ := record.Receipt().OperationId.Value()
		actual := changed[id]
		if actual == nil {
			continue
		}
		state, _ := actual.Status().State.Value()
		if state != "succeeded" && state != termFailed {
			continue
		}
		return latestCommittedRecord(o.Commits, id, actual)
	}
	return false
}

func initialState(o observation, before map[string]any, records map[string]provider.OperationRecord) (map[string]any, []string) {
	if o.BeforePolicyCut == nil || !boundPolicyCut(o.Binding.PolicyCuts, *o.BeforePolicyCut) {
		return nil, []string{"initial-cut-unmapped"}
	}
	cut := "p0"
	if *o.BeforePolicyCut != o.Binding.PolicyCuts[0] {
		cut = "p1"
	}
	initial := map[string]any{"phase": "idle", "cut": cut, "intent": nil, "gate": "unresolved", "capability": "unresolved", "decision": "none", "delivery": "none", "head": "h0", "last": nil}
	history := crossingRows(before, o.Binding.Participant)
	if len(history) == 0 {
		return initial, []string{}
	}
	if len(history) != 2 || child(child(history[0])[termOccurrence])[termStage] != "requested" || child(child(history[1])[termOccurrence])[termStage] != "decided" {
		return nil, []string{termInitialStateUnmapped}
	}
	request := child(history[0])
	detail := child(child(history[1])[termOccurrence])
	disposition := detail[termDisposition]
	policy := child(detail["policy"])["decision_cut_ref"]
	if disposition != termDeny && disposition != termUnsupported || !boundPolicyCut(o.Binding.PolicyCuts, policy) {
		return nil, []string{termInitialStateUnmapped}
	}
	owner := refusedOwner(o, detail, records)
	if owner == nil {
		return nil, []string{termInitialStateUnmapped}
	}
	var snapshot binding.RuntimeSnapshotV1
	if json.Unmarshal(o.Before, &snapshot) != nil || !same(owner.ResultHistoryHeads(), historyHeads(snapshot, o.Binding.Participant)) {
		return nil, []string{termInitialStateUnmapped}
	}
	if !retainedIdentityMatches(o, request, detail) {
		return nil, []string{termInitialStateUnmapped}
	}
	recorded := "p0"
	if policy != o.Binding.PolicyCuts[0] {
		recorded = "p1"
	}
	gate, capability := retainedGates(detail)
	initial["phase"], initial["intent"], initial["gate"], initial["capability"], initial["decision"], initial["delivery"], initial["head"], initial["last"] = "terminal", []any{"request-0", o.InputClass, recorded, "fresh"}, gate, capability, disposition, "withheld", "h1", []any{"request-0", recorded, disposition}
	return initial, []string{}
}

func historyHeads(snapshot binding.RuntimeSnapshotV1, participant string) map[string]*string {
	heads := map[string]*string{}
	for _, field := range []string{"participant_episode_history", "participant_behavior_history", termParticipantControlHistory, termParticipantCrossingHistory, "participant_control_evaluation_history"} {
		head, err := provider.HistoryHead(snapshot, field, participant)
		if err != nil {
			return nil
		}
		heads[field+":"+participant] = head
	}
	return heads
}

func latestCrossingDecision(added []any) map[string]any {
	var decision map[string]any
	for _, a := range slices.Backward(added) {
		detail := child(child(a)[termOccurrence])
		if detail[termStage] == "decided" {
			decision = detail
			break
		}
	}
	return decision
}

func refusedDecisionIntegrity(o observation, decision map[string]any, changed map[string]provider.OperationRecord) []string {
	issues := []string{}

	if decision[termDisposition] != termDeny && decision[termDisposition] != termUnsupported {
		return issues
	}
	{
		if o.BackendCalls > 0 {
			issues = append(issues, "refusal-effect")
		}
		for _, event := range o.Audit {
			if auditDecision(event) != decision[termDecisionID] {
				continue
			}
			{
				if record := changed[event.OperationID]; record != nil {
					state, _ := record.Status().State.Value()
					if state == "succeeded" {
						issues = append(issues, "refusal-outcome-invalid")
					}
				}
			}
		}
	}
	return issues
}

func protectedRefusalState(o observation, before, after map[string]any) []string {
	issues := []string{}

	before, after = maps.Clone(before), maps.Clone(after)
	for _, field := range []string{termParticipantCrossingHistory, "participant_control_evaluation_history"} {
		issues = append(issues, refusalHistory(o, before, after, field)...)
		delete(before, field)
		delete(after, field)
	}
	if !same(before, after) || o.BackendCalls > 0 {
		issues = append(issues, "protected-state-changed-after-refusal")
	}
	return issues
}

func refusalHistory(o observation, before, after map[string]any, field string) []string {
	issues := []string{}
	old, next := child(before[field]), child(after[field])
	keys := map[string]bool{}
	for k := range old {
		keys[k] = true
	}
	for k := range next {
		keys[k] = true
	}
	for key := range keys {
		if key != o.Binding.Participant && !same(old[key], next[key]) {
			issues = append(issues, "unrelated-refusal-state-change")
		}
	}
	if len(o.Commits) > 0 {
		last := object(o.Commits[len(o.Commits)-1].Snapshot)
		if !same(last[field], after[field]) {
			issues = append(issues, "unowned-refusal-history-change")
		}
	}
	return issues
}

func latestCommittedRecord(commits []commitWire, id string, actual provider.OperationRecord) bool {
	for _, v := range slices.Backward(commits) {
		last, err := provider.DecodeOperationRecord(v.Record)
		if err != nil {
			continue
		}
		lastID, _ := last.Receipt().OperationId.Value()
		if lastID == id {
			return provider.RecordsEqual(last, actual)
		}
	}
	return false
}

//nolint:ireturn // Only the native provider decoder can supply the sealed operation record.
func refusedOwner(o observation, detail map[string]any, records map[string]provider.OperationRecord) provider.OperationRecord {
	owners := map[string]bool{}
	for _, event := range o.AuditBefore {
		nativeProjection := event.Action == "record_participant_crossing" && !event.Allowed && auditDecision(event) == nil
		if auditDecision(event) == detail[termDecisionID] || nativeProjection {
			owners[event.OperationID] = true
		}
	}
	var owner provider.OperationRecord
	count := 0
	for id := range owners {
		if record := records[id]; record != nil {
			owner = record
			count++
		}
	}
	if count != 1 {
		return nil
	}
	status, _ := owner.Status().State.Value()
	scope := owner.AdmissionContext()
	if status != termFailed || scope.ActorID != o.Binding.Principal || scope.TargetScope != "target:"+o.Binding.Target || scope.RunScope != o.Binding.RunScope || !hasAudit(owner, o.AuditBefore, nil) {
		return nil
	}
	return owner
}

func retainedGates(detail map[string]any) (string, string) {
	gate, capability := termPermit, "supported"
	for key, value := range child(detail["gates"]) {
		if key == "backend_support" {
			if value != termPermit {
				capability = termUnsupported
			}
		} else if value == termDeny {
			gate = termDeny
		}
	}
	return gate, capability
}

func retainedIdentityMatches(o observation, request, detail map[string]any) bool {
	return request["participant_address"] == o.Binding.Participant && request["episode_id"] == o.Binding.Episode && detail["audience_scope_ref"] == o.Binding.Audience && detail["controller_ref"] == o.Binding.Controller
}

func boundPolicyCut(cuts [2]string, value any) bool { return value == cuts[0] || value == cuts[1] }
