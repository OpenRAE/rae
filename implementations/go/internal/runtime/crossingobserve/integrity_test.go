package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"

	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

func nativeObservation(t *testing.T) observation {
	t.Helper()
	ledger := store.NewMemory()
	defer func() { _ = ledger.Close() }()
	if err := ledger.AdmitRuntime(t.Context(), "target:stub", "run:default"); err != nil {
		t.Fatal(err)
	}
	state, err := ledger.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(state.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return observation{Binding: runtimeBinding{Participant: "participants.agent", Episode: "episode:one", Audience: "audience:one", Controller: "controller:one", Principal: "operator", Target: "stub", RunScope: "run:default", PolicyCuts: [2]string{"cut:old", "cut:new"}}, Before: raw, After: raw, BeforePolicyCut: new("cut:old"), InputClass: "plain", Cut: "p0", RecordsBefore: map[string]json.RawMessage{}, RecordsAfter: map[string]json.RawMessage{}, Events: []runtimeEvent{}, Intents: []intentWire{}, Commits: []commitWire{}, Audit: []auditEvent{}, AuditBefore: []auditEvent{}}
}

//nolint:ireturn // The fixture uses the provider-owned sealed operation record.
func nativeRecord(t *testing.T, id, state string) provider.OperationRecord {
	t.Helper()
	const commitment = "sha256:eff763cf90d618b6436c05aaf5ba3f0efa332cd9700313d19405be1e29e49afc"
	context := `{"actor_id":"operator","authorization_scope":["role:operator"],"operation_kind":"participant-crossing","parent_operation_id":null,"request_commitment":"` + commitment + `","run_scope":"run:default","target_scope":"target:stub"}`
	receipt := fmt.Sprintf(`{"accepted":true,"context":%s,"diagnostics":[],"domain":"participant","operation_id":%q,"schema_version":"runtime-operation/v1","submitted_at":"2026-01-01T00:00:00Z"}`, context, id)
	status := fmt.Sprintf(`{"context":%s,"changed_addresses":[],"diagnostics":[],"domain":"participant","operation_id":%q,"schema_version":"runtime-operation/v1","state":%q,"submitted_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}`, context, id, state)
	if state == "failed" {
		status = strings.Replace(status, `"diagnostics":[]`, `"diagnostics":[{"address":"/state","code":"runtime.control-plane.operation-failed","domain":"runtime","message":"Operation completed with a known failure.","severity":"error"}]`, 1)
	}
	input := provider.OperationRecordData{RequestFingerprint: commitment, IdempotencyKey: id}
	if err := json.Unmarshal([]byte(receipt), &input.Receipt); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(status), &input.Status); err != nil {
		t.Fatal(err)
	}
	record, err := provider.NewOperationRecord(input)
	if err != nil {
		t.Fatalf("native fixture %s: %v", state, err)
	}
	return record
}

func committedObservation(t *testing.T) observation {
	t.Helper()
	o := nativeObservation(t)
	ledger := store.NewMemory()
	defer func() { _ = ledger.Close() }()
	if err := ledger.AdmitRuntime(t.Context(), "target:stub", "run:default"); err != nil {
		t.Fatal(err)
	}
	const id = "f4a89026-2e45-429a-9655-1e178c8c76b4"
	running, failed := nativeRecord(t, id, "running"), nativeRecord(t, id, "failed")
	if _, err := ledger.ClaimRecord(t.Context(), running, provider.ClaimOptions{}); err != nil {
		t.Fatal(err)
	}
	var snapshot binding.RuntimeSnapshotV1
	if err := json.Unmarshal(o.Before, &snapshot); err != nil {
		t.Fatal(err)
	}
	cut, err := ledger.CommitTerminalOperation(t.Context(), provider.TerminalCommit{Snapshot: snapshot, Record: failed, Mode: provider.SnapshotBearing, ExpectedRevision: 0})
	if err != nil {
		t.Fatal(err)
	}
	audit, err := ledger.ReadAudit(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(audit) != 1 {
		t.Fatal("wrong native audit")
	}
	o.RecordsBefore[id] = running.JSON()
	o.RecordsAfter[id] = failed.JSON()
	o.Audit = audit
	o.AfterRevision = cut.Revision
	o.Commits = []commitWire{{Snapshot: o.After, ExpectedSnapshot: o.After, Record: failed.JSON(), ExpectedRecord: failed.JSON(), ExpectedAudit: audit[0], Audit: audit, AuditBefore: []auditEvent{}, Records: maps.Clone(o.RecordsAfter), ExpectedRevision: 0, Revision: 1}}
	o.Result, err = json.Marshal(failed.Receipt())
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestNativeObservationChecksRealAtomicCommit(t *testing.T) {
	o := committedObservation(t)
	report, err := observe(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Issues) != 0 {
		t.Fatal("native atomic cut was refused", report.Issues)
	}
	for _, fault := range []string{"revision", "snapshot", "record", "audit", "receipt"} {
		t.Run(fault, func(t *testing.T) {
			bad := committedObservation(t)
			switch fault {
			case "revision":
				bad.Commits[0].Revision++
			case "snapshot":
				bad.Commits[0].Snapshot = json.RawMessage(`{"metadata":{"changed":true}}`)
			case "record":
				bad.Commits[0].Record = bad.RecordsBefore["f4a89026-2e45-429a-9655-1e178c8c76b4"]
			case "audit":
				bad.Commits[0].Audit = []auditEvent{}
			case "receipt":
				bad.Result = json.RawMessage(`{"accepted":true,"operation_id":"foreign"}`)
			}
			r, err := observe(t.Context(), bad)
			if err != nil {
				t.Fatal(err)
			}
			want := "partial-publication"
			if fault == "receipt" {
				want = "receipt-record-mismatch"
			}
			if !slices.Contains(r.Issues, want) {
				t.Fatal("atomic defect was hidden", fault, r.Issues)
			}
		})
	}
}

func TestNativeRefusalPreservesRetainedRecordsAndAuditAtEveryBoundary(t *testing.T) {
	for _, where := range []string{"commit", "readback", "store"} {
		for _, fault := range []string{"record", "audit"} {
			t.Run(where+"/"+fault, func(t *testing.T) {
				checkRetainedEvidenceFault(t, where, fault)
			})
		}
	}
}

func TestNativeObservationUsesCurrentStoreAndPreservesUnknowns(t *testing.T) {
	o := nativeObservation(t)
	report, err := observe(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Issues) != 0 || report.Initial == nil {
		t.Fatal("valid empty store was refused", report.Issues)
	}
	o.After = json.RawMessage(`{"participant_crossing_history":{"participants.other":[{}]}}`)
	o.ErrorType = new("ConflictError")
	o.BackendCalls = 1
	report, err = observe(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"history-integrity-invalid", "backend-executed-during-refusal", "protected-state-changed-after-refusal"} {
		if !slices.Contains(report.Issues, code) {
			t.Fatal("lost runtime safety finding", code, report.Issues)
		}
	}
}

func TestNativeObservationDetectsPreservationAndIdentityFaults(t *testing.T) {
	for _, fault := range []string{"operation", "audit", "identity", "history"} {
		t.Run(fault, func(t *testing.T) {
			o := nativeObservation(t)
			switch fault {
			case "operation":
				o.RecordsBefore["retained"] = json.RawMessage(`{}`)
			case "audit":
				o.AuditBefore = []auditEvent{{Action: "retained"}}
			case "identity":
				o.Intents = []intentWire{{ParticipantAddress: "participants.other"}}
			case "history":
				o.Before = json.RawMessage(`{"participant_control_evaluation_history":{"participants.agent":[{}]}}`)
			}
			r, err := observe(t.Context(), o)
			if err != nil {
				t.Fatal(err)
			}
			expected := map[string]string{"operation": "operation-records-not-preserved", "audit": "audit-prefix-changed", "identity": "identity-context-mismatch", "history": "history-integrity-invalid"}[fault]
			if !slices.Contains(r.Issues, expected) {
				t.Fatal("missing integrity finding", expected, r.Issues)
			}
		})
	}
}

func checkRetainedEvidenceFault(t *testing.T, where, fault string) {
	t.Helper()
	o := committedObservation(t)
	const prior = "4a2d4d47-1314-4a05-87c9-1c255738a534"
	record := nativeRecord(t, prior, "running")
	o.RecordsBefore[prior] = record.JSON()
	o.RecordsAfter[prior] = record.JSON()
	o.Commits[0].Records[prior] = record.JSON()
	old := auditEvent{Timestamp: "2026-01-01T00:00:00Z", Action: "participant-crossing_terminal", Identity: "operator", Target: "target:stub", OperationID: prior, Reason: "operation-failed", Allowed: true, Details: map[string]any{"state": "failed"}}
	o.AuditBefore = []auditEvent{old}
	o.Commits[0].AuditBefore = []auditEvent{old}
	o.Commits[0].Audit = append([]auditEvent{old}, o.Commits[0].Audit...)
	o.Audit = append([]auditEvent{old}, o.Audit...)
	corruptRetainedEvidence(&o, where, fault, prior)
	r, err := observe(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	want := "operation-records-not-preserved"
	if fault == "audit" {
		want = "audit-prefix-changed"
	}
	if !slices.Contains(r.Issues, want) {
		t.Fatal("retained evidence was lost", r.Issues)
	}
}

func corruptRetainedEvidence(o *observation, where, fault, prior string) {
	switch {
	case fault == "record" && where == "commit":
		delete(o.Commits[0].Records, prior)
	case fault == "record":
		delete(o.RecordsAfter, prior)
	case where == "commit":
		o.Commits[0].AuditBefore = []auditEvent{}
	default:
		o.Audit = o.Audit[1:]
	}
}

func TestNativeObservationRejectsIncompleteRefusalReceipt(t *testing.T) {
	o := nativeObservation(t)
	o.Result = json.RawMessage(`{"accepted":false}`)
	report, err := observe(t.Context(), o)
	if err != nil || !slices.Contains(report.Issues, "receipt-record-mismatch") {
		t.Fatal("invalid refusal receipt was ignored", report.Issues, err)
	}
}

func TestNativeProvenAuthorizationPreservesBackendFailureAndLostAcknowledgement(t *testing.T) {
	o := committedObservation(t)
	o.BackendCalls = 1
	o.ErrorType = new("ConflictError")
	decision := map[string]any{"stage": "decided", "disposition": "permit", "decision_id": "decision:one"}
	added := []any{map[string]any{"occurrence": decision}}
	event := o.Commits[0].ExpectedAudit
	event.Action, event.Allowed = "authorize_participant_action", true
	event.Details = map[string]any{"crossing_decision_id": "decision:one"}
	o.Commits[0].ExpectedAudit = event
	o.Commits[0].Audit = []auditEvent{event}
	records, bad := decodeRecords(o.RecordsAfter)
	if bad {
		t.Fatal("native record failed to decode")
	}
	before, after := object(o.Before), object(o.After)
	after["metadata"] = map[string]any{"backend_failure": true}
	if !provenAuthorization(o, decision, records) || len(refusalIntegrity(o, before, after, added, records)) != 0 {
		t.Fatal("proven backend failure or lost acknowledgement became a refusal")
	}
	o.Events = []runtimeEvent{{Label: "runtime.state-cut.changed"}}
	if provenAuthorization(o, decision, records) || !slices.Contains(refusalIntegrity(o, before, after, added, records), "backend-executed-during-refusal") {
		t.Fatal("a stale cut hid backend execution")
	}
}

func TestNativeCommitHeadsRequireTheCompleteBoundParticipant(t *testing.T) {
	for _, kind := range []string{"complete", "missing", "foreign", "empty"} {
		t.Run(kind, func(t *testing.T) { checkCommitHeadBinding(t, kind) })
	}
}
func checkCommitHeadBinding(t *testing.T, kind string) {
	t.Helper()
	o := committedObservation(t)
	var snapshot binding.RuntimeSnapshotV1
	if err := json.Unmarshal(o.After, &snapshot); err != nil {
		t.Fatal(err)
	}
	heads := historyHeads(snapshot, o.Binding.Participant)
	switch kind {
	case "missing":
		delete(heads, "participant_control_history:"+o.Binding.Participant)
	case "foreign":
		heads = historyHeads(snapshot, "participants.other")
	case "empty":
		heads = nil
	}
	const id = "f4a89026-2e45-429a-9655-1e178c8c76b4"
	record, err := provider.DecodeOperationRecord(o.RecordsAfter[id])
	if err != nil {
		t.Fatal(err)
	}
	data := provider.OperationData(record)
	data.ResultHistoryHeads = heads
	record, err = provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	wire := record.JSON()
	o.RecordsAfter[id] = wire
	o.Commits[0].Record = wire
	o.Commits[0].ExpectedRecord = wire
	o.Commits[0].Records[id] = wire
	report, err := observe(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	mismatched := slices.Contains(report.Issues, "commit-history-mismatch")
	if mismatched != (kind == "missing" || kind == "foreign") {
		t.Fatal("commit head completeness or participant binding was lost", kind, report.Issues)
	}
}
