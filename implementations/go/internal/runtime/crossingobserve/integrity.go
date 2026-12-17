package main

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

func same(left, right any) bool {
	a, err := json.Marshal(left)
	if err != nil {
		return false
	}
	b, err := json.Marshal(right)
	if err != nil {
		return false
	}
	a, err = canonjson.Sorted(a, true)
	if err != nil {
		return false
	}
	b, err = canonjson.Sorted(b, true)
	return err == nil && bytes.Equal(a, b)
}
func object(raw []byte) map[string]any {
	v, err := ingress.Parse(raw, ingress.Limits{MaxBytes: 16 << 20, MaxDepth: 32}, ingress.Object)
	if err != nil {
		return nil
	}
	doc, _ := v.(map[string]any)
	return doc
}
func child(v any) map[string]any { doc, _ := v.(map[string]any); return doc }
func list(v any) []any           { rows, _ := v.([]any); return rows }
func crossingRows(snapshot map[string]any, participant string) []any {
	return list(child(snapshot[termParticipantCrossingHistory])[participant])
}
func rowsBytes(rows []any) [][]byte {
	result := make([][]byte, 0, len(rows))
	for _, row := range rows {
		raw, err := json.Marshal(row)
		if err != nil {
			return nil
		}
		result = append(result, raw)
	}
	return result
}

func observe(ctx context.Context, o observation) (nativeReport, error) {
	validator, err := admission.New()
	if err != nil {
		return nativeReport{}, err
	}
	before, after := object(o.Before), object(o.After)
	issues := []string{}
	carrierIssues := []string{}
	issues = append(issues, snapshotIntegrity(validator, o)...)
	issues = append(issues, historyIntegrity(before, after)...)
	old, history := crossingRows(before, o.Binding.Participant), crossingRows(after, o.Binding.Participant)
	if !prefix(old, history) {
		issues = append(issues, "history-prefix-changed")
	}
	issues = append(issues, occurrenceIntegrity(validator, o, history)...)
	if !same(before[termParticipantControlHistory], after[termParticipantControlHistory]) {
		carrierIssues = append(carrierIssues, "control-change-outside-carrier")
	}
	beforeRecords, beforeInvalid := decodeRecords(o.RecordsBefore)
	afterRecords, afterInvalid := decodeRecords(o.RecordsAfter)
	if beforeInvalid || afterInvalid {
		issues = append(issues, termOperationRecordInvalid)
	}
	issues = append(issues, recordIntegrity(ctx, o, beforeRecords, afterRecords, validator)...)
	changed, added, outcomes := recordChanges(beforeRecords, afterRecords)
	if added > 1 {
		carrierIssues = append(carrierIssues, "additional-operation-outside-carrier")
	}
	if len(history) > len(old) && len(changed) == 0 {
		issues = append(issues, termPartialPublication)
	}
	issues = append(issues, refusalIntegrity(o, before, after, history[lenPrefix(old, history):], changed)...)
	initial, initialIssues := initialState(o, before, beforeRecords)
	slices.Sort(issues)
	issues = slices.Compact(issues)
	slices.Sort(outcomes)
	entry := o.EntryPoint
	if entry == "" {
		entry = "admit_participant_action"
	}
	return nativeReport{CarrierIssues: carrierIssues, Binding: o.Binding, InputClass: o.InputClass, Cut: o.Cut, Events: o.Events, Issues: issues, Initial: initial, InitialIssues: initialIssues, Timed: o.Timed, EntryPoint: entry, FinalSink: o.FinalSink, Configuration: o.Configuration, Revisions: [2]int64{o.BeforeRevision, o.AfterRevision}, WitnessCount: o.WitnessCount, BackendCalls: o.BackendCalls, ErrorType: o.ErrorType, CrossingAdded: len(history) - len(old), RecordsAdded: added, Outcomes: outcomes}, ctx.Err()
}

func prefix(before, after []any) bool {
	if len(before) == 0 {
		return true
	}
	return len(after) >= len(before) && same(before, after[:min(len(before), len(after))])
}
func lenPrefix(before, after []any) int { return min(len(before), len(after)) }
func historyIntegrity(before, after map[string]any) []string {
	for field, raw := range before {
		if !strings.HasSuffix(field, "_history") {
			continue
		}
		streams := child(raw)
		newStreams := child(after[field])
		for stream, rows := range streams {
			if !prefix(list(rows), list(newStreams[stream])) {
				return []string{termHistoryIntegrityInvalid}
			}
		}
	}
	return nil
}

func decodeRecords(wire map[string]json.RawMessage) (map[string]provider.OperationRecord, bool) {
	records := map[string]provider.OperationRecord{}
	bad := false
	for id, raw := range wire {
		record, err := provider.DecodeOperationRecord(raw)
		if err != nil {
			bad = true
			continue
		}
		operationID, _ := record.Receipt().OperationId.Value()
		if operationID != id {
			bad = true
			continue
		}
		records[id] = record
	}
	return records, bad
}

func recordIntegrity(ctx context.Context, o observation, before, after map[string]provider.OperationRecord, validator *admission.Validator) []string {
	issues := []string{}
	retained := maps.Clone(o.RecordsBefore)
	if retained == nil {
		retained = map[string]json.RawMessage{}
	}
	audit := o.AuditBefore
	last := map[string]provider.OperationRecord{}
	for _, commit := range o.Commits {
		var found []string
		retained, audit, last, found = checkCommit(commit, retained, audit, last, before, o.Binding.Participant)
		issues = append(issues, found...)
	}
	for id, raw := range retained {
		if !same(raw, o.RecordsAfter[id]) {
			issues = append(issues, "operation-records-not-preserved")
		}
	}
	if !auditPrefix(audit, o.Audit) {
		issues = append(issues, "audit-prefix-changed")
	}
	for id, record := range last {
		if !provider.RecordsEqual(record, after[id]) {
			issues = append(issues, termPartialPublication)
		}
	}
	issues = append(issues, changedRecordIntegrity(o, before, after)...)
	issues = append(issues, auditSyntax(ctx, o)...)
	issues = append(issues, receiptIntegrity(o, after, validator)...)
	return issues
}

func auditPrefix(before, after []auditEvent) bool {
	if len(before) == 0 {
		return true
	}
	return len(after) >= len(before) && same(before, after[:min(len(before), len(after))])
}
func hasAudit(record provider.OperationRecord, events []auditEvent, previous provider.OperationRecord) bool {
	if previous == nil {
		previous = record
	}
	for _, event := range events {
		if provider.ValidateInvocationTransition(previous, record, event) == nil {
			return true
		}
	}
	return false
}

func snapshotIntegrity(validator *admission.Validator, o observation) []string {
	issues := []string{}
	limits := ingress.Limits{MaxBytes: 16 << 20, MaxDepth: 32}
	var snapshot binding.RuntimeSnapshotV1
	for _, raw := range []json.RawMessage{o.Before, o.After} {
		if json.Unmarshal(raw, &snapshot) != nil || admission.CheckPreparedSnapshot(snapshot) != nil || validator.CheckPortable("runtime-snapshot-v1", raw, limits) != nil || runtimecontract.CheckSnapshotResults(raw) != nil {
			issues = append(issues, termHistoryIntegrityInvalid)
		}
	}
	return issues
}

func occurrenceIntegrity(validator *admission.Validator, o observation, history []any) []string {
	limits := ingress.Limits{MaxBytes: 16 << 20, MaxDepth: 32}
	issues := []string{}
	context := o.Context
	context.Rows = rowsBytes(history)
	for _, raw := range context.Rows {
		if _, err := validator.Validate("participant-crossing-occurrence-v1", raw, limits, context); err != nil {
			issues = append(issues, "invalid-occurrence-context")
			break
		}
	}
	for _, intent := range o.Intents {
		if intent.ParticipantAddress != o.Binding.Participant || intent.EpisodeID != o.Binding.Episode || intent.AudienceScopeRef != o.Binding.Audience || intent.ControllerRef != o.Binding.Controller {
			issues = append(issues, "identity-context-mismatch")
		}
	}
	return issues
}

func recordChanges(beforeRecords, afterRecords map[string]provider.OperationRecord) (map[string]provider.OperationRecord, int, []string) {
	changed := map[string]provider.OperationRecord{}
	added := 0
	outcomes := []string{}
	for id, record := range afterRecords {
		if _, exists := beforeRecords[id]; !exists {
			added++
		}
		if !provider.RecordsEqual(beforeRecords[id], record) {
			changed[id] = record
			state, _ := record.Status().State.Value()
			outcomes = append(outcomes, string(state))
		}
	}
	return changed, added, outcomes
}

func checkCommit(commit commitWire, retained map[string]json.RawMessage, audit []auditEvent, last, before map[string]provider.OperationRecord, participant string) (map[string]json.RawMessage, []auditEvent, map[string]provider.OperationRecord, []string) {
	issues := []string{}

	record, err := provider.DecodeOperationRecord(commit.Record)
	expected, expectedErr := provider.DecodeOperationRecord(commit.ExpectedRecord)
	if err != nil || expectedErr != nil {
		issues = append(issues, termOperationRecordInvalid)
		return retained, audit, last, issues
	}
	id, _ := record.Receipt().OperationId.Value()
	expectedID, _ := expected.Receipt().OperationId.Value()
	retained[expectedID] = commit.ExpectedRecord
	for key, raw := range retained {
		if !same(raw, commit.Records[key]) {
			issues = append(issues, "operation-records-not-preserved")
		}
	}
	maps.Copy(retained, commit.Records)
	if !auditPrefix(audit, commit.AuditBefore) || !same(commit.Audit, append(slices.Clone(commit.AuditBefore), commit.ExpectedAudit)) {
		issues = append(issues, "audit-prefix-changed")
	}
	audit = commit.Audit
	if !same(commit.Snapshot, commit.ExpectedSnapshot) || !provider.RecordsEqual(record, expected) || !slices.ContainsFunc(commit.Audit, func(e auditEvent) bool { return same(e, commit.ExpectedAudit) }) || commit.Revision != commit.ExpectedRevision+1 {
		issues = append(issues, termPartialPublication)
	}
	last[id] = record
	issues = append(issues, commitHeads(commit.Snapshot, record, participant)...)
	if !hasAudit(record, commit.Audit, before[id]) {
		issues = append(issues, termPartialPublication)
	}
	return retained, audit, last, issues
}

func commitHeads(raw json.RawMessage, record provider.OperationRecord, participant string) []string {
	var snapshot binding.RuntimeSnapshotV1
	if json.Unmarshal(raw, &snapshot) != nil {
		return []string{termHistoryIntegrityInvalid}
	}
	actual := record.ResultHistoryHeads()
	if len(actual) == 0 {
		return nil
	}
	expected := historyHeads(snapshot, participant)
	if expected == nil || !same(actual, expected) {
		return []string{"commit-history-mismatch"}
	}
	return nil
}

func changedRecordIntegrity(o observation, before, after map[string]provider.OperationRecord) []string {
	issues := []string{}
	for id, record := range after {
		if provider.RecordsEqual(record, before[id]) {
			continue
		}
		scope := record.AdmissionContext()
		if scope.ActorID != o.Binding.Principal || scope.TargetScope != "target:"+o.Binding.Target || scope.RunScope != o.Binding.RunScope {
			issues = append(issues, "operation-context-mismatch")
		}
		if before[id] != nil && provider.ValidateOperationTransition(before[id], record) != nil {
			issues = append(issues, termOperationRecordInvalid)
		}
		if !hasAudit(record, o.Audit, before[id]) {
			issues = append(issues, termPartialPublication)
		}
	}
	return issues
}

func auditSyntax(ctx context.Context, o observation) []string {
	issues := []string{}
	// The native store owns audit syntax. No copied allowlist is used here.
	ledger := store.NewMemory()
	defer func() { _ = ledger.Close() }()
	if err := ledger.AdmitRuntime(ctx, "target:"+o.Binding.Target, o.Binding.RunScope); err != nil {
		issues = append(issues, "operation-context-mismatch")
	} else {
		for _, event := range o.Audit {
			if ledger.AppendAudit(ctx, event) != nil {
				issues = append(issues, termPartialPublication)
			}
		}
	}
	return issues
}

func receiptIntegrity(o observation, after map[string]provider.OperationRecord, validator *admission.Validator) []string {
	issues := []string{}
	if len(o.Result) > 0 && string(o.Result) != "null" {
		var receipt binding.OperationReceiptV1
		if validator.CheckPortable("operation-receipt-v1", o.Result, snapshotLimits()) != nil || json.Unmarshal(o.Result, &receipt) != nil {
			issues = append(issues, "receipt-record-mismatch")
		} else {
			id, _ := receipt.OperationId.Value()
			accepted, _ := receipt.Accepted.Value()
			if accepted && (after[id] == nil || !same(receipt, after[id].Receipt())) {
				issues = append(issues, "receipt-record-mismatch")
			}
		}
	}
	return issues
}
