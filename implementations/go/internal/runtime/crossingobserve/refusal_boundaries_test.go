package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

func TestRetainedRefusalRequiresCompleteStartingEvidence(t *testing.T) {
	base, err := recordStatus(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	base.Before, base.BeforeRevision = base.After, base.AfterRevision
	base.RecordsBefore, base.AuditBefore, base.Commits = base.RecordsAfter, base.Audit, nil
	for _, kind := range []string{"unbound cut", "new current cut", "reordered cut binding", "partial history", "permitted decision", "foreign policy", "unbound heads", "foreign identity", "foreign owner"} {
		t.Run(kind, func(t *testing.T) {
			checkRetainedRefusalBoundary(t, base, kind)
		})
	}
}

func checkRetainedRefusalBoundary(t *testing.T, base observation, kind string) {
	t.Helper()
	var o observation
	if err := json.Unmarshal(nativeJSON(t, base), &o); err != nil {
		t.Fatal(err)
	}
	before := object(o.Before)
	rows := crossingRows(before, o.Binding.Participant)
	switch kind {
	case "unbound cut":
		o.BeforePolicyCut = nil
	case "new current cut":
		o.BeforePolicyCut = new("cut:new")
	case "reordered cut binding":
		o.Binding.PolicyCuts = [2]string{"cut:new", "cut:old"}
	case "partial history":
		before[termParticipantCrossingHistory] = map[string]any{o.Binding.Participant: rows[:1]}
	case "permitted decision":
		child(child(rows[1])[termOccurrence])[termDisposition] = termPermit
	case "foreign policy":
		child(child(child(rows[1])[termOccurrence])["policy"])["decision_cut_ref"] = "foreign"
	case "unbound heads":
		o.Before = json.RawMessage(`{}`)
	case "foreign identity":
		child(rows[0])["episode_id"] = "episode:foreign"
	case "foreign owner":
		o.Binding.Principal = "foreign"
	}
	records, bad := decodeRecords(o.RecordsBefore)
	if bad {
		t.Fatal("fixture record admission failed")
	}
	initial, gaps := initialState(o, before, records)
	if kind == "new current cut" || kind == "reordered cut binding" {
		if initial == nil || initial["cut"] != "p1" || len(gaps) != 0 {
			t.Fatal("current cut did not remain distinct from the retained decision", initial, gaps)
		}
	} else if initial != nil || len(gaps) == 0 {
		t.Fatal("incomplete starting evidence became a known state", initial, gaps)
	}
}

func TestAuthorizationRequiresAnOwnedTerminalCommit(t *testing.T) {
	base := committedObservation(t)
	event := base.Commits[0].ExpectedAudit
	event.Action, event.Allowed, event.Details = "authorize_participant_action", true, map[string]any{termDecisionID: "decision:one"}
	base.Commits[0].ExpectedAudit, base.Commits[0].Audit = event, []auditEvent{event}
	const id = "f4a89026-2e45-429a-9655-1e178c8c76b4"
	for _, kind := range []string{"missing audit", "malformed record", "foreign owner", "running result", "later malformed commit"} {
		t.Run(kind, func(t *testing.T) {
			checkAuthorizationBoundary(t, base, kind)
		})
	}
	if latestCommittedRecord([]commitWire{{Record: json.RawMessage(`{}`)}}, id, nativeRecord(t, id, "failed")) {
		t.Fatal("malformed latest record was certified")
	}
	denial := map[string]any{termDisposition: termDeny, termDecisionID: "decision:one"}
	base.BackendCalls, base.Audit = 1, []auditEvent{event}
	base.Audit[0].OperationID = id
	issues := refusedDecisionIntegrity(base, denial, map[string]provider.OperationRecord{id: nativeRecord(t, id, "succeeded")})
	for _, want := range []string{"refusal-effect", "refusal-outcome-invalid"} {
		if !slices.Contains(issues, want) {
			t.Fatal("denial hid an effect or successful outcome", issues)
		}
	}
	before, after := object(base.Before), object(base.After)
	before[termParticipantCrossingHistory] = map[string]any{"participants.other": []any{}}
	after[termParticipantCrossingHistory] = map[string]any{"participants.other": []any{map[string]any{}}}
	issues = refusalHistory(base, before, after, termParticipantCrossingHistory)
	if !slices.Contains(issues, "unowned-refusal-history-change") {
		t.Fatal("uncommitted refusal history was hidden", issues)
	}
}

var errRecordingIO = errors.New("synthetic recording I/O failure")

type recordingFailureStore struct {
	provider.AtomicStore

	failure string
	audits  int
}

func checkAuthorizationBoundary(t *testing.T, base observation, kind string) {
	t.Helper()
	const id = "f4a89026-2e45-429a-9655-1e178c8c76b4"
	decision := map[string]any{termDisposition: termPermit, termDecisionID: "decision:one"}
	var o observation
	if err := json.Unmarshal(nativeJSON(t, base), &o); err != nil {
		t.Fatal(err)
	}
	changed, bad := decodeRecords(o.RecordsAfter)
	if bad {
		t.Fatal("fixture record admission failed")
	}
	switch kind {
	case "missing audit":
		o.Commits[0].Audit = nil
	case "malformed record":
		o.Commits[0].Record, o.Commits[0].ExpectedRecord = json.RawMessage(`{}`), json.RawMessage(`{}`)
	case "foreign owner":
		delete(changed, id)
		changed["foreign"] = nativeRecord(t, "68e77781-6e9a-4468-a042-80c0f1cb953b", "failed")
	case "running result":
		changed[id] = nativeRecord(t, id, "running")
	case "later malformed commit":
		o.Commits = []commitWire{{Record: json.RawMessage(`{}`)}}
	}
	if provenAuthorization(o, decision, changed) {
		t.Fatal("unowned authorization certified a backend effect")
	}
}

func (s *recordingFailureStore) ReadAudit(ctx context.Context) ([]auditEvent, error) {
	s.audits++
	if s.failure == "first audit" && s.audits == 1 || s.failure == "second audit" && s.audits == 2 {
		return nil, errRecordingIO
	}
	return s.AtomicStore.ReadAudit(ctx)
}
func (s *recordingFailureStore) LoadSnapshotState(ctx context.Context) (provider.SnapshotState, error) {
	if s.failure == "snapshot" {
		return provider.SnapshotState{}, errRecordingIO
	}
	return s.AtomicStore.LoadSnapshotState(ctx)
}
func (s *recordingFailureStore) LoadRecords(ctx context.Context) (map[string]provider.OperationRecord, error) {
	if s.failure == "records" {
		return nil, errRecordingIO
	}
	return s.AtomicStore.LoadRecords(ctx)
}
func (s *recordingFailureStore) CommitParticipantTransition(ctx context.Context, c provider.Transition) (provider.SnapshotState, error) {
	if s.failure == "commit" {
		return provider.SnapshotState{}, errRecordingIO
	}
	return s.AtomicStore.CommitParticipantTransition(ctx, c)
}

func TestRecorderPublishesNoCommitEvidenceAfterStoreFailure(t *testing.T) {
	base := committedObservation(t)
	for _, kind := range []string{"first audit", "second audit", "records", "commit", "snapshot"} {
		t.Run(kind, func(t *testing.T) { checkRecorderFailure(t, base, kind) })
	}
}

func checkRecorderFailure(t *testing.T, base observation, kind string) {
	t.Helper()
	var snapshot binding.RuntimeSnapshotV1
	if err := json.Unmarshal(base.Before, &snapshot); err != nil {
		t.Fatal(err)
	}
	const id = "f4a89026-2e45-429a-9655-1e178c8c76b4"
	failed := nativeRecord(t, id, "failed")
	memory := store.NewMemory()
	t.Cleanup(func() { _ = memory.Close() })
	if err := memory.AdmitRuntime(t.Context(), "target:stub", "run:default"); err != nil {
		t.Fatal(err)
	}
	if _, err := memory.ClaimRecord(t.Context(), nativeRecord(t, id, "running"), provider.ClaimOptions{}); err != nil {
		t.Fatal(err)
	}
	fault := &recordingFailureStore{AtomicStore: memory, failure: kind}
	recorder := &recordingStore{AtomicStore: fault}
	if kind != "snapshot" {
		_, err := recorder.CommitParticipantTransition(t.Context(), provider.Transition{ParticipantAddress: recordParticipant, Snapshot: snapshot, Record: failed, Audit: base.Audit[0]})
		if !errors.Is(err, errRecordingIO) || len(recorder.commits) != 0 {
			t.Fatal("store failure became complete commit evidence", kind, err, recorder.commits)
		}
	}
	if kind == "snapshot" || kind == "records" || kind == "first audit" {
		fault.audits = 0
		if _, err := recordBaseline(t.Context(), recorder); !errors.Is(err, errRecordingIO) {
			t.Fatal("baseline suppressed store failure", err)
		}
	}
}

func TestEvidenceComparisonRejectsUnencodableValues(t *testing.T) {
	for _, pair := range [][2]any{{make(chan int), nil}, {nil, make(chan int)}, {json.Number("1e9999"), nil}} {
		if same(pair[0], pair[1]) {
			t.Fatal("unencodable evidence compared equal")
		}
	}
	if object([]byte("invalid")) != nil || rowsBytes([]any{make(chan int)}) != nil {
		t.Fatal("malformed evidence decoded")
	}
	if _, bad := decodeRecords(maps.Clone(map[string]json.RawMessage{"foreign": json.RawMessage(`{}`)})); !bad {
		t.Fatal("malformed operation record accepted")
	}
}
