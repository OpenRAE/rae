package main

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

// This operation uses the production record and history owners. It does not
// classify a trace against the finite crossing model.
func validateCrossingCases(ctx context.Context, cases map[string]*crossingObservation) (map[string][]string, error) {
	validator, err := admission.New()
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(cases))
	for name, observed := range cases {
		if len(observedBindingKeys(observed)) != 8 || len(name) == 0 || len(name) > 128 || observed == nil || len(observed.Commits) > 64 || len(observed.Events) > 4096 || len(observed.RecordsBefore) > 256 || len(observed.RecordsAfter) > 256 || len(observed.AuditBefore) > 4096 || len(observed.AuditAfter) > 4096 {
			return nil, errObservation
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		issues, err := crossingIntegrity(ctx, validator, observed)
		if err != nil {
			return nil, err
		}
		out[name] = issues
	}
	return out, nil
}
func observerEqual(a, b any) bool {
	left, err := json.Marshal(a)
	right, other := json.Marshal(b)
	return err == nil && other == nil && bytes.Equal(left, right)
}
func observerPrefix[T any](prefix, rows []T) bool {
	return len(prefix) == 0 || len(prefix) <= len(rows) && observerEqual(prefix, rows[:len(prefix)])
}
func observerSnapshotDocument(snapshot binding.RuntimeSnapshotV1) (map[string]any, error) {
	raw, err := json.Marshal(snapshot)
	var out map[string]any
	if err == nil {
		err = observerDecode(raw, &out)
	}
	return out, err
}
func observerHistory(snapshot binding.RuntimeSnapshotV1, field, participant string) ([]any, error) {
	doc, err := observerSnapshotDocument(snapshot)
	if err != nil {
		return nil, err
	}
	rows := observerRows(observerObject(doc[field])[participant])
	if rows == nil {
		rows = []any{}
	}
	return rows, nil
}
func crossingIntegrity(ctx context.Context, validator *admission.Validator, o *crossingObservation) ([]string, error) {
	c := crossingIntegrityCheck{validator: validator, observation: o, issues: map[string]bool{}, changed: map[string]observerRecord{}, last: map[string]observerCommit{}}
	c.participant, _ = o.Binding[observerTextParticipant].(string)
	c.target, _ = o.Binding[observerTextTarget].(string)
	c.run, _ = o.Binding["run_scope"].(string)
	c.principal, _ = o.Binding["principal"].(string)
	if c.participant == "" || c.target == "" || c.run == "" || c.principal == "" {
		return nil, errObservation
	}
	if err := c.checkHistory(ctx); err != nil {
		return nil, err
	}
	c.checkIdentity()
	c.checkPublications()
	c.findLatestDecision()
	c.checkRefusalOutcome()
	c.checkChangedRecords()
	if len(c.history) > len(c.old) && len(c.changed) == 0 {
		c.add("partial-publication")
	}
	if accepted, _ := o.Receipt.Accepted.Value(); accepted {
		id, _ := o.Receipt.OperationId.Value()
		if record, ok := o.RecordsAfter[id]; !ok || !observerEqual(record.Receipt, o.Receipt) {
			c.add("receipt-record-mismatch")
		}
	}
	if c.refused() && !c.backendCompletionProven() {
		if err := c.checkRefusalState(); err != nil {
			return nil, err
		}
	}
	out := make([]string, 0, len(c.issues))
	for issue := range c.issues {
		out = append(out, issue)
	}
	slices.Sort(out)
	return out, nil
}

type crossingIntegrityCheck struct {
	validator                           *admission.Validator
	observation                         *crossingObservation
	participant, target, run, principal string
	issues                              map[string]bool
	old, history                        []any
	changed                             map[string]observerRecord
	last                                map[string]observerCommit
	latest                              map[string]any
}

func (c *crossingIntegrityCheck) add(code string) { c.issues[code] = true }
func (c *crossingIntegrityCheck) checkHistory(ctx context.Context) error {
	o := c.observation
	ledger := store.NewMemory()
	defer func() { _ = ledger.Close() }()
	if err := ledger.AdmitRuntime(ctx, "target:"+c.target, c.run); err != nil {
		return err
	}
	// The production store checks history shape and append-only transitions.
	if _, err := ledger.SaveSnapshot(ctx, o.Before.Snapshot, 0); err != nil {
		c.add("history-integrity-invalid")
	} else if _, err = ledger.SaveSnapshot(ctx, o.After.Snapshot, 1); err != nil {
		c.add("history-integrity-invalid")
	}
	var err error
	c.old, err = observerHistory(o.Before.Snapshot, "participant_crossing_history", c.participant)
	if err != nil {
		return err
	}
	c.history, err = observerHistory(o.After.Snapshot, "participant_crossing_history", c.participant)
	if err != nil {
		return err
	}
	if !observerPrefix(c.old, c.history) {
		c.add("history-prefix-changed")
	}
	c.checkOccurrenceContext()
	return nil
}
func (c *crossingIntegrityCheck) checkOccurrenceContext() {
	o := c.observation
	witness := observerFlowContext{}
	witness.fixture.Subjects = observerRawRows(o.Validation.Subjects)
	witness.fixture.Policies = observerRawRows(o.Validation.Policies)
	witness.fixture.Crossings = observerRawRows(c.history)
	witness.fixture.Evidence = o.Validation.Evidence
	witness.fixture.Authority = o.Validation.Authority
	for _, row := range witness.fixture.Crossings {
		if _, err := c.validator.Validate("participant-crossing-occurrence-v1", row, observerLimits(), witness); err != nil {
			c.add("invalid-occurrence-context")
			break
		}
	}
}
func (c *crossingIntegrityCheck) checkIdentity() {
	o := c.observation
	for _, intent := range o.Intents {
		if intent.Participant != c.participant || intent.Episode != o.Binding["episode"] || intent.Audience != o.Binding["audience"] || intent.Controller != o.Binding["controller"] {
			c.add("identity-context-mismatch")
		}
	}
	for id, record := range o.RecordsAfter {
		if prior, ok := o.RecordsBefore[id]; !ok || !observerEqual(prior, record) {
			c.changed[id] = record
		}
	}
}
func (c *crossingIntegrityCheck) checkPreservedRecords(before, after map[string]observerRecord, skip string, skipCurrent bool) {
	for key, record := range before {
		if skipCurrent && key == skip {
			continue
		}
		if next, ok := after[key]; !ok || !observerEqual(record, next) {
			c.add("operation-records-not-preserved")
		}
	}
}
func (c *crossingIntegrityCheck) checkPublications() {
	o := c.observation
	retained := map[string]observerRecord{}
	maps.Copy(retained, o.RecordsBefore)
	audit, retainedCut := o.AuditBefore, o.Before
	for _, commit := range o.Commits {
		id, _ := commit.Record.Receipt.OperationId.Value()
		if !observerEqual(retainedCut, commit.Before) {
			c.add("partial-publication")
		}
		retainedCut, c.last[id] = commit.After, commit
		c.checkPreservedRecords(retained, commit.RecordsBefore, id, true)
		maps.Copy(retained, commit.RecordsBefore)
		retained[id] = commit.Record
		c.checkPreservedRecords(retained, commit.RecordsAfter, "", false)
		maps.Copy(retained, commit.RecordsAfter)
		expectedAudit := append(slices.Clone(commit.AuditBefore), commit.Audit)
		if !observerPrefix(audit, commit.AuditBefore) || !observerEqual(expectedAudit, commit.AuditAfter) {
			c.add("audit-prefix-changed")
		}
		audit = commit.AuditAfter
		c.checkCommitShape(commit)
	}
	if len(o.Commits) > 0 && !observerEqual(retainedCut, o.After) {
		c.add("partial-publication")
	}
	c.checkPreservedRecords(retained, o.RecordsAfter, "", false)
	if !observerPrefix(audit, o.AuditAfter) {
		c.add("audit-prefix-changed")
	}
	for id, commit := range c.last {
		if next, ok := o.RecordsAfter[id]; !ok || !observerEqual(next, commit.Record) {
			c.add("partial-publication")
		}
	}
}
func (c *crossingIntegrityCheck) checkCommitShape(commit observerCommit) {
	id, _ := commit.Record.Receipt.OperationId.Value()
	actual, found := commit.RecordsAfter[id]
	delta := int64(1)
	if commit.Kind == "invocation" || commit.Kind == observerTextTerminalOperation {
		delta = 0
	}
	if !slices.Contains([]string{observerTextParticipant, "control", "invocation", observerTextTerminalOperation, "terminal-snapshot"}, commit.Kind) {
		c.add("partial-publication")
	}
	if !found || !observerEqual(actual, commit.Record) || !observerEqual(commit.After.Snapshot, commit.ExpectedSnapshot) || commit.After.Revision != commit.ExpectedRevision+delta || commit.Before.Revision != commit.ExpectedRevision || !observerCommitHasAudit(commit) {
		c.add("partial-publication")
	}
	if len(commit.Record.ResultHistoryHeads) > 0 && !observerHeadsMatch(commit.After.Snapshot, c.participant, commit.Record.ResultHistoryHeads) {
		c.add("commit-history-mismatch")
	}
}
func (c *crossingIntegrityCheck) findLatestDecision() {
	if len(c.history) < len(c.old) {
		return
	}
	for _, row := range c.history[len(c.old):] {
		occurrence := observerObject(observerObject(row)["occurrence"])
		if occurrence["stage"] == "decided" {
			c.latest = occurrence
		}
	}
}
func (c *crossingIntegrityCheck) checkRefusalOutcome() {
	if c.latest == nil || c.latest["disposition"] != observerTextDeny && c.latest["disposition"] != observerTextUnsupported {
		return
	}
	o := c.observation
	if o.BackendCalls > 0 {
		c.add("refusal-effect")
	}
	for _, event := range o.AuditAfter {
		if observerDecisionID(event) != c.latest["decision_id"] {
			continue
		}
		record, ok := o.RecordsAfter[event.OperationID]
		if !ok {
			continue
		}
		if state, _ := record.Status.State.Value(); state == "succeeded" {
			c.add("refusal-outcome-invalid")
		}
	}
}
func (c *crossingIntegrityCheck) checkChangedRecords() {
	for id, data := range c.changed {
		c.checkRecord(id, data)
	}
}
func (c *crossingIntegrityCheck) checkRecord(id string, data observerRecord) {
	o := c.observation
	record, err := provider.NewOperationRecord(provider.OperationRecordData(data))
	if err != nil {
		c.add("operation-record-invalid")
		return
	}
	operationID, _ := record.Receipt().OperationId.Value()
	if id != operationID {
		c.add("operation-record-invalid")
	}
	scope := record.AdmissionContext()
	if scope.ActorID != c.principal || scope.TargetScope != "target:"+c.target || scope.RunScope != c.run {
		c.add("operation-context-mismatch")
	}
	if !observerHasAudit(data, o.AuditAfter) {
		c.add("partial-publication")
	}
	if previous, ok := o.RecordsBefore[id]; ok {
		prior, priorErr := provider.NewOperationRecord(provider.OperationRecordData(previous))
		if priorErr != nil || provider.ValidateOperationTransition(prior, record) != nil {
			c.add("operation-record-invalid")
		}
	}
}
func (c *crossingIntegrityCheck) authorizedOperations() map[string]bool {
	authorized := map[string]bool{}
	for _, commit := range c.observation.Commits {
		id, _ := commit.Record.Receipt.OperationId.Value()
		if c.latest != nil && (c.latest["disposition"] == observerTextPermit || c.latest["disposition"] == observerTextTransform) && commit.Audit.Action == "authorize_participant_action" && commit.Audit.Allowed && observerDecisionID(commit.Audit) == c.latest["decision_id"] && observerCommitHasAudit(commit) {
			authorized[id] = true
		}
	}
	return authorized
}
func (c *crossingIntegrityCheck) backendCompletionProven() bool {
	if len(c.changed) != 1 {
		return false
	}
	for _, event := range c.observation.Events {
		if event.Phase == "runtime.state-cut.changed" {
			return false
		}
	}
	authorized := c.authorizedOperations()
	for id, record := range c.changed {
		state, _ := record.Status.State.Value()
		commit, ok := c.last[id]
		if authorized[id] && ok && (state == "succeeded" || state == "failed") && observerEqual(commit.Record, record) {
			return true
		}
	}
	return false
}
func (c *crossingIntegrityCheck) refused() bool {
	if c.observation.ErrorType != "" {
		return true
	}
	for _, record := range c.changed {
		if state, _ := record.Status.State.Value(); state == "failed" {
			return true
		}
	}
	return false
}
func (c *crossingIntegrityCheck) checkUnrelatedState(before, after map[string]any) {
	for key, value := range before {
		if key != c.participant && !observerEqual(value, after[key]) {
			c.add("unrelated-refusal-state-change")
		}
	}
	for key, value := range after {
		if key != c.participant && !observerEqual(value, before[key]) {
			c.add("unrelated-refusal-state-change")
		}
	}
}
func (c *crossingIntegrityCheck) checkRefusalState() error {
	o := c.observation
	if o.BackendCalls > 0 {
		c.add("backend-executed-during-refusal")
	}
	before, err := observerSnapshotDocument(o.Before.Snapshot)
	if err != nil {
		return err
	}
	after, err := observerSnapshotDocument(o.After.Snapshot)
	if err != nil {
		return err
	}
	for _, field := range []string{"participant_crossing_history", "participant_control_evaluation_history"} {
		c.checkUnrelatedState(observerObject(before[field]), observerObject(after[field]))
		if len(o.Commits) > 0 {
			committed, commitErr := observerSnapshotDocument(o.Commits[len(o.Commits)-1].After.Snapshot)
			if commitErr != nil {
				return commitErr
			}
			if !observerEqual(committed[field], after[field]) {
				c.add("unowned-refusal-history-change")
			}
		}
		delete(before, field)
		delete(after, field)
	}
	if !observerEqual(before, after) || o.BackendCalls > 0 {
		c.add("protected-state-changed-after-refusal")
	}
	return nil
}

func observerRawRows(rows []any) []json.RawMessage {
	out := make([]json.RawMessage, len(rows))
	for i, row := range rows {
		out[i] = observerJSON(row)
	}
	return out
}
func observerDecisionID(event provider.AuditEvent) any {
	if id, ok := event.Details["crossing_decision_id"]; ok {
		return id
	}
	return event.Details["decision_id"]
}
func observerHasAudit(data observerRecord, events []provider.AuditEvent) bool {
	record, err := provider.NewOperationRecord(provider.OperationRecordData(data))
	if err != nil {
		return false
	}
	for _, event := range events {
		if provider.ValidateInvocationTransition(record, record, event) == nil {
			return true
		}
	}
	return false
}
func observerHeadsMatch(snapshot binding.RuntimeSnapshotV1, participant string, heads map[string]*string) bool {
	expected := map[string]*string{}
	for _, field := range []string{"participant_episode_history", "participant_behavior_history", "participant_control_history", "participant_control_evaluation_history", "participant_crossing_history"} {
		head, err := provider.HistoryHead(snapshot, field, participant)
		if err != nil {
			return false
		}
		expected[field+":"+participant] = head
	}
	return observerEqual(expected, heads)
}

func observerCommitHasAudit(commit observerCommit) bool {
	record, err := provider.NewOperationRecord(provider.OperationRecordData(commit.Record))
	if err != nil {
		return false
	}
	if prior, ok := commit.RecordsBefore[commit.Audit.OperationID]; ok {
		before, err := provider.NewOperationRecord(provider.OperationRecordData(prior))
		return err == nil && provider.ValidateInvocationTransition(before, record, commit.Audit) == nil
	}
	return provider.ValidateInvocationTransition(record, record, commit.Audit) == nil
}

func observedBindingKeys(o *crossingObservation) []string {
	if o == nil {
		return nil
	}
	keys := []string{observerTextParticipant, "episode", "audience", "controller", "principal", observerTextTarget, "policy_cuts", "run_scope"}
	if len(o.Binding) != len(keys) {
		return nil
	}
	for _, key := range keys {
		if _, ok := o.Binding[key]; !ok {
			return nil
		}
	}
	return keys
}
