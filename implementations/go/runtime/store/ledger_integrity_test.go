package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	ledgerTestTarget = "target:stub"
	ledgerTestRun    = "run:default"
	ledgerTestID     = "f4a89026-2e45-429a-9655-1e178c8c76b4"
	ledgerTestStamp  = "2026-01-01T00:00:00Z"
)

func openTestMemoryLedger(t *testing.T) (*ledger, *memory) {
	t.Helper()
	store, ok := NewMemory().(*ledger)
	if !ok {
		t.Fatal("memory constructor returned a different store")
	}
	engine, ok := store.engine.(*memory)
	if !ok {
		t.Fatal("memory constructor returned a different engine")
	}
	if err := store.AdmitRuntime(t.Context(), ledgerTestTarget, ledgerTestRun); err != nil {
		t.Fatal(err)
	}
	return store, engine
}

//nolint:ireturn // The fixture uses the sealed provider record.
func ledgerTestRecord(t *testing.T, run, state, key string) provider.OperationRecord {
	t.Helper()
	commitment := digest.SHA256([]byte("ledger fixture"))
	common := `"context":{"actor_id":"operator","authorization_scope":["role:operator"],"operation_kind":"provisioning",` +
		`"parent_operation_id":null,"request_commitment":"` + commitment + `","run_scope":"` + run + `","target_scope":"` + ledgerTestTarget + `"},` +
		`"diagnostics":[],"domain":"provisioning","operation_id":"` + ledgerTestID + `","schema_version":"runtime-operation/v1","submitted_at":"` + ledgerTestStamp + `"`
	input := provider.OperationRecordData{IdempotencyKey: key, RequestFingerprint: commitment}
	if err := json.Unmarshal([]byte(`{"accepted":true,`+common+`}`), &input.Receipt); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"changed_addresses":[],`+common+`,"state":"`+state+`","updated_at":"`+ledgerTestStamp+`"}`), &input.Status); err != nil {
		t.Fatal(err)
	}
	record, err := provider.NewOperationRecord(input)
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func expectStoreError(t *testing.T, actual, expected error) {
	t.Helper()
	if !errors.Is(actual, expected) {
		t.Fatalf("store error = %v, want %v", actual, expected)
	}
}

func ledgerTestAudit() provider.AuditEvent {
	return provider.AuditEvent{Target: ledgerTestTarget, Action: "invoke", Identity: "operator", Timestamp: ledgerTestStamp, OperationID: ledgerTestID, Allowed: true}
}

func TestStoreRecordAdmissionAndTransition(t *testing.T) {
	store, _ := openTestMemoryLedger(t)
	ctx := t.Context()
	before := ledgerTestRecord(t, ledgerTestRun, "running", "")
	after := ledgerTestRecord(t, ledgerTestRun, "succeeded", "")
	foreign := ledgerTestRecord(t, "run:other", "running", "")
	otherScope := foreign.AdmissionContext()
	_, err := store.FindByIdempotency(ctx, "retry", &otherScope)
	expectStoreError(t, err, errScopeConflict)
	_, err = store.FindByIdempotency(ctx, "retry", nil)
	expectStoreError(t, err, errInvalidScope)
	expectStoreError(t, store.SaveRecord(ctx, nil), provider.ErrConflict)
	expectStoreError(t, store.SaveRecord(ctx, foreign), errScopeConflict)
	expectStoreError(t, store.SaveRecord(ctx, before), nil)
	expectStoreError(t, store.SaveRecord(ctx, before), nil)
	_, err = store.ClaimRecord(ctx, nil, provider.ClaimOptions{})
	expectStoreError(t, err, provider.ErrConflict)
	replay, err := store.ClaimRecord(ctx, before, provider.ClaimOptions{})
	if err != nil || !provider.RecordsEqual(replay, before) {
		t.Fatalf("operation ID replay returned %v", err)
	}
	_, err = store.ClaimRecord(ctx, after, provider.ClaimOptions{})
	expectStoreError(t, err, provider.ErrConflict)
	expectStoreError(t, store.SaveRecord(ctx, after), nil)
	expectStoreError(t, store.SaveRecord(ctx, before), provider.ErrConflict)
}

func TestStoreTerminalRefusalPreservesState(t *testing.T) {
	store, _ := openTestMemoryLedger(t)
	ctx := t.Context()
	before := ledgerTestRecord(t, ledgerTestRun, "running", "terminal")
	after := ledgerTestRecord(t, ledgerTestRun, "succeeded", "terminal")
	foreign := ledgerTestRecord(t, "run:other", "succeeded", "terminal")
	expectStoreError(t, store.SaveRecord(ctx, before), nil)
	var different binding.RuntimeSnapshotV1
	if err := different.Metadata.UnmarshalJSON([]byte(`{"sequence":2}`)); err != nil {
		t.Fatal(err)
	}
	audit := ledgerTestAudit()
	for _, test := range []struct {
		name   string
		input  provider.TerminalCommit
		result error
	}{
		{"missing record", provider.TerminalCommit{Mode: provider.SnapshotBearing}, provider.ErrConflict},
		{"nonterminal record", provider.TerminalCommit{Record: before, Mode: provider.SnapshotBearing}, provider.ErrConflict},
		{"unbound audit", provider.TerminalCommit{Record: after, Audit: &audit, Mode: provider.SnapshotBearing}, errInvalidAudit},
		{"foreign scope", provider.TerminalCommit{Record: foreign, Mode: provider.SnapshotBearing}, errScopeConflict},
		{"operation-only snapshot change", provider.TerminalCommit{Record: after, Snapshot: different, Mode: provider.OperationOnly}, provider.ErrConflict},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := store.CommitTerminalOperation(t.Context(), test.input)
			expectStoreError(t, err, test.result)
			assertLedgerCut(t, store, before, 0, 0)
		})
	}
	state, err := store.LoadSnapshotState(ctx)
	expectStoreError(t, err, nil)
	accepted := provider.TerminalCommit{Record: after, Snapshot: state.Snapshot, Mode: provider.OperationOnly}
	_, err = store.CommitTerminalOperation(ctx, accepted)
	expectStoreError(t, err, nil)
	_, err = store.CommitTerminalOperation(ctx, accepted)
	expectStoreError(t, err, nil)
	accepted.Snapshot = different
	_, err = store.CommitTerminalOperation(ctx, accepted)
	expectStoreError(t, err, provider.ErrConflict)
	assertLedgerCut(t, store, after, 0, 1)
}

func assertLedgerCut(t *testing.T, store provider.AtomicStore, record provider.OperationRecord, revision int64, notes int) {
	t.Helper()
	state, err := store.LoadSnapshotState(t.Context())
	if err != nil || state.Revision != revision {
		t.Fatalf("snapshot revision = %d, %v, want %d", state.Revision, err, revision)
	}
	records, err := store.LoadRecords(t.Context())
	if err != nil || len(records) != 1 || !provider.RecordsEqual(records[operationID(record)], record) {
		t.Fatalf("retained operation changed: %v", err)
	}
	events, err := store.ReadAudit(t.Context())
	if err != nil || len(events) != notes {
		t.Fatalf("audit count = %d, %v, want %d", len(events), err, notes)
	}
}

func TestStoreRefusesDamagedOperationIndex(t *testing.T) {
	for _, name := range []string{"missing claim", "missing operation", "wrong key", "damaged record", "duplicate claim"} {
		t.Run(name, func(t *testing.T) {
			store, engine := openTestMemoryLedger(t)
			record := ledgerTestRecord(t, ledgerTestRun, "running", "known")
			expectStoreError(t, store.SaveRecord(t.Context(), record), nil)
			claim := claimKey(record.ClaimIdentity())
			operation := cellKey{recordFamily, ledgerTestID}
			damageOperationIndex(t, engine, name, operation, claim)
			_, err := store.LoadRecords(t.Context())
			expectStoreError(t, err, errCorruptStore)
			if name == "missing operation" || name == "wrong key" || name == "damaged record" {
				scope := record.AdmissionContext()
				_, err = store.FindByIdempotency(t.Context(), "known", &scope)
				expectStoreError(t, err, errCorruptStore)
			}
		})
	}
}

func damageOperationIndex(t *testing.T, engine *memory, name string, operation, claim cellKey) {
	t.Helper()
	switch name {
	case "missing claim":
		delete(engine.data, claim)
	case "missing operation":
		delete(engine.data, operation)
	case "wrong key":
		engine.data[claim] = sealTestRow(t, `{"operation":"absent"}`)
	case "damaged record":
		engine.data[operation] = sealTestRow(t, `{"unknown":true}`)
	case "duplicate claim":
		raw := engine.data[operation].data
		const duplicate = "4a2d4d47-1314-4a05-87c9-1c255738a534"
		engine.data[cellKey{recordFamily, duplicate}] = sealTestRow(t, string(bytes.ReplaceAll(raw, []byte(ledgerTestID), []byte(duplicate))))
	}
}

func sealTestRow(t *testing.T, body string) cell {
	t.Helper()
	row, err := encode([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func TestMemoryLedgerRefusesCanceledAndUnownedWrites(t *testing.T) {
	store, engine := openTestMemoryLedger(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	expectStoreError(t, store.AppendAudit(ctx, ledgerTestAudit()), context.Canceled)
	ctx, cancel = context.WithCancel(t.Context())
	key := cellKey{decisionFamily, "uncommitted"}
	err := engine.transact(ctx, func(rows cells) error {
		cancel()
		return rows.put(ctx, key, sealTestRow(t, `{}`))
	})
	expectStoreError(t, err, context.Canceled)
	if _, exists := engine.data[key]; exists {
		t.Fatal("canceled transaction persisted a row")
	}
	meta := catalog{Version: formatVersion, Target: ledgerTestTarget, Run: ledgerTestRun, Generation: maxGeneration, AuditSequence: math.MaxInt64}
	storeTestCatalog(t, engine, meta)
	_, err = store.AdmitExecutionGeneration(t.Context())
	expectStoreError(t, err, provider.ErrConflict)
	expectStoreError(t, store.AppendAudit(t.Context(), ledgerTestAudit()), provider.ErrConflict)
	expectStoreError(t, store.Close(), nil)
	expectStoreError(t, store.AppendAudit(t.Context(), ledgerTestAudit()), errOwnerRequired)
}

func storeTestCatalog(t *testing.T, engine *memory, meta catalog) {
	t.Helper()
	ctx := t.Context()
	err := engine.transact(ctx, func(rows cells) error { return writeCatalog(ctx, rows, meta) })
	expectStoreError(t, err, nil)
}

func TestStoreAuditDetailsMatchTheAction(t *testing.T) {
	store, _ := openTestMemoryLedger(t)
	for _, test := range []struct {
		action  string
		details map[string]any
		valid   bool
	}{
		{"invoke_admission", map[string]any{"diagnostic_codes": []string{"runtime.invalid-input"}, "diagnostics_truncated": true}, true},
		{"invoke_admission", map[string]any{"diagnostic_codes": []any{"runtime.invalid-input", 3}}, false},
		{"invoke_admission", map[string]any{"diagnostic_codes": "invalid"}, false},
		{"invoke_admission", map[string]any{"diagnostics_truncated": "true"}, false},
		{"invoke", map[string]any{"count": int64(2)}, true},
		{"invoke", map[string]any{"count": json.Number("3")}, true},
		{"invoke", map[string]any{"count": json.Number("3.5")}, false},
		{"record_participant_control_realization", map[string]any{"control_disposition": "deny", "control_selection_id": ""}, true},
		{"record_participant_control_realization", map[string]any{"control_disposition": "eligible", "control_selection_id": ""}, false},
		{"record_participant_control", map[string]any{"kind": "proposal", "event_id": "event:one"}, true},
		{"record_participant_crossing", map[string]any{"flow_final_disposition": "stale", "flow_sink_decision_id": "", "crossing_disposition": "deny"}, true},
		{"record_participant_crossing", map[string]any{"flow_final_disposition": "permit", "flow_sink_decision_id": ""}, false},
		{"dispatch_participant_control_effects", map[string]any{"count": 1}, false},
		{"dispatch_participant_control_effects", map[string]any{"participant_address": "participants.red"}, true},
		{"dispatch_participant_control_effects", map[string]any{"participant_address": "participants.red..hidden"}, false},
		{"invoke", map[string]any{"participant_address": "participants.red"}, false},
	} {
		event := ledgerTestAudit()
		event.Action, event.Details = test.action, test.details
		want := errInvalidAudit
		if test.valid {
			want = nil
		}
		expectStoreError(t, store.AppendAudit(t.Context(), event), want)
	}
	events, err := store.ReadAudit(t.Context())
	if err != nil || len(events) != 7 {
		t.Fatalf("audit count = %d, %v, want seven valid events", len(events), err)
	}
}

func TestStoreAuditBoundsAndScope(t *testing.T) {
	store, engine := openTestMemoryLedger(t)
	for _, test := range []struct {
		name   string
		mutate func(*provider.AuditEvent)
		want   error
	}{
		{"foreign target", func(e *provider.AuditEvent) { e.Target = "target:foreign" }, errScopeConflict},
		{"missing actor", func(e *provider.AuditEvent) { e.Identity = "" }, errInvalidAudit},
		{"control character", func(e *provider.AuditEvent) { e.Reason = "bad\nreason" }, errInvalidAudit},
		{"too many diagnostic codes", func(e *provider.AuditEvent) {
			e.Action = "invoke_admission"
			e.Details = map[string]any{"diagnostic_codes": make([]string, 33)}
		}, errInvalidAudit},
		{"oversized audit details", func(e *provider.AuditEvent) {
			codes := make([]string, 32)
			for i := range codes {
				codes[i] = strings.Repeat("x", 256)
			}
			e.Action = "invoke_admission"
			e.Details = map[string]any{"diagnostic_codes": codes}
		}, errInvalidAudit},
	} {
		t.Run(test.name, func(t *testing.T) {
			event := ledgerTestAudit()
			test.mutate(&event)
			expectStoreError(t, store.AppendAudit(t.Context(), event), test.want)
		})
	}
	engine.data[auditKey(1)] = sealTestRow(t, `{}`)
	expectStoreError(t, store.AppendAudit(t.Context(), ledgerTestAudit()), errCorruptStore)
}

func TestStoreRejectsDamagedAuditSequence(t *testing.T) {
	for _, name := range []string{"missing row", "wrong coordinate", "foreign scope", "invalid event", "wrong digest"} {
		t.Run(name, func(t *testing.T) {
			store, engine := openTestMemoryLedger(t)
			event := ledgerTestAudit()
			expectStoreError(t, store.AppendAudit(t.Context(), event), nil)
			row := auditKey(1)
			switch name {
			case "missing row":
				delete(engine.data, row)
			case "wrong coordinate":
				engine.data[auditKey(2)] = engine.data[row]
				delete(engine.data, row)
			case "foreign scope":
				event.Target = "target:foreign"
				body, err := json.Marshal(event)
				expectStoreError(t, err, nil)
				engine.data[row] = sealTestRow(t, string(body))
			case "invalid event":
				event.Details = map[string]any{"unknown": "fixture"}
				body, err := json.Marshal(event)
				expectStoreError(t, err, nil)
				engine.data[row] = sealTestRow(t, string(body))
			case "wrong digest":
				engine.data[row] = cell{data: engine.data[row].data}
			}
			_, err := store.ReadAudit(t.Context())
			expectStoreError(t, err, errCorruptStore)
		})
	}
}

func TestStoreSnapshotRejectsInconsistentHistory(t *testing.T) {
	for _, name := range []string{"missing header", "missing row", "orphan row", "different contents", "repeated history field"} {
		t.Run(name, func(t *testing.T) {
			store, engine := openTestMemoryLedger(t)
			const stream = "orchestration.workflow.flow"
			const body = `{"event_type":"workflow_started","timestamp":"` + ledgerTestStamp + `","origin":"runtime","invocation_id":"run"}`
			state, err := store.LoadSnapshotState(t.Context())
			expectStoreError(t, err, nil)
			expectStoreError(t, state.Snapshot.OrchestrationHistory.UnmarshalJSON([]byte(`{"`+stream+`":[`+body+`]}`)), nil)
			_, err = store.SaveSnapshot(t.Context(), state.Snapshot, 0)
			expectStoreError(t, err, nil)
			damageSnapshotHistory(t, engine, name, stream)
			_, err = store.LoadSnapshotState(t.Context())
			expectStoreError(t, err, errCorruptStore)
		})
	}
}

func damageSnapshotHistory(t *testing.T, engine *memory, defect, stream string) {
	t.Helper()
	headerKey := cellKey{snapshotFamily, snapshotID}
	rowKey := historyKey(orchestrationHistory, stream, 0)
	switch defect {
	case "missing header":
		delete(engine.data, headerKey)
	case "missing row":
		delete(engine.data, rowKey)
	case "orphan row":
		engine.data[historyKey(orchestrationHistory, stream, 1)] = engine.data[rowKey]
	case "different contents":
		engine.data[rowKey] = sealTestRow(t, `{"event_type":"different"}`)
	case "repeated history field":
		var header storedSnapshot
		expectStoreError(t, decodeValue(engine.data[headerKey], &header), nil)
		header.Document[orchestrationHistory] = json.RawMessage(`{}`)
		ctx := t.Context()
		err := engine.transact(ctx, func(rows cells) error { return putValue(ctx, rows, headerKey, header) })
		expectStoreError(t, err, nil)
	}
}

var errFixtureWrite = errors.New("fixture write failed")

type refusingWriteStorage struct {
	storage

	family string
}

func (s refusingWriteStorage) transact(ctx context.Context, apply func(cells) error) error {
	return s.storage.transact(ctx, func(rows cells) error {
		return apply(refusingWriteCells{cells: rows, family: s.family})
	})
}

type refusingWriteCells struct {
	cells

	family string
}

func (rows refusingWriteCells) put(ctx context.Context, key cellKey, row cell) error {
	if key.family == rows.family {
		return errFixtureWrite
	}
	return rows.cells.put(ctx, key, row)
}

func TestStoreTerminalTransactionRollsBackAfterEachWriteFailure(t *testing.T) {
	for _, family := range []string{historyFamily, snapshotFamily, recordFamily, operationChangeFamily, auditFamily, metaFamily} {
		t.Run(family, func(t *testing.T) {
			store, engine := openTestMemoryLedger(t)
			before := ledgerTestRecord(t, ledgerTestRun, "running", "commit")
			after := ledgerTestRecord(t, ledgerTestRun, "succeeded", "commit")
			expectStoreError(t, store.SaveRecord(t.Context(), before), nil)
			changes, err := store.LoadOperationChanges(t.Context(), nil)
			expectStoreError(t, err, nil)
			state, err := store.LoadSnapshotState(t.Context())
			expectStoreError(t, err, nil)
			const event = `{"event_type":"workflow_started","timestamp":"` + ledgerTestStamp + `","origin":"runtime","invocation_id":"run"}`
			expectStoreError(t, state.Snapshot.OrchestrationHistory.UnmarshalJSON([]byte(`{"orchestration.workflow.flow":[`+event+`]}`)), nil)
			input := provider.TerminalCommit{Record: after, Snapshot: state.Snapshot, Mode: provider.SnapshotBearing}
			store.engine = refusingWriteStorage{storage: engine, family: family}
			_, err = store.CommitTerminalOperation(t.Context(), input)
			expectStoreError(t, err, errFixtureWrite)
			assertLedgerCut(t, store, before, 0, 0)
			rolledBack, err := store.LoadOperationChanges(t.Context(), &changes.Cursor)
			if err != nil || rolledBack.Cursor != changes.Cursor || len(rolledBack.Records) != 0 {
				t.Fatalf("uncommitted write appeared in the operation changes: %+v, %v", rolledBack, err)
			}
			store.engine = engine
			_, err = store.CommitTerminalOperation(t.Context(), input)
			expectStoreError(t, err, nil)
			assertLedgerCut(t, store, after, 1, 1)
		})
	}
}

func TestStoreDoesNotStopAdmissionWhenItsAuditWriteFails(t *testing.T) {
	store, engine := openTestMemoryLedger(t)
	store.engine = refusingWriteStorage{storage: engine, family: auditFamily}
	expectStoreError(t, store.StopEffectAdmission(t.Context(), ledgerTestAudit()), errFixtureWrite)
	stopped, err := store.EffectAdmissionStopped(t.Context())
	if err != nil || stopped {
		t.Fatalf("failed stop changed effect admission: %t, %v", stopped, err)
	}
	store.engine = engine
	expectStoreError(t, store.StopEffectAdmission(t.Context(), ledgerTestAudit()), nil)
	stopped, err = store.EffectAdmissionStopped(t.Context())
	if err != nil || !stopped {
		t.Fatalf("successful stop did not persist: %t, %v", stopped, err)
	}
}

func TestStoreRefusesChangedAndUnsupportedCatalogs(t *testing.T) {
	cases := []struct {
		name   string
		change func(*testing.T, *memory, cellKey, catalog)
		want   error
	}{
		{"missing", func(_ *testing.T, m *memory, key cellKey, _ catalog) { delete(m.data, key) }, errCorruptStore},
		{"changed scope", testCatalogMutation(func(meta *catalog) { meta.Run = "run:other" }), errCorruptStore},
		{"unsupported version", testCatalogMutation(func(meta *catalog) { meta.Version++ }), errUnsupportedFormat},
		{"negative revision", testCatalogMutation(func(meta *catalog) { meta.Revision = -1 }), errCorruptStore},
		{"noncanonical data", func(t *testing.T, m *memory, key cellKey, _ catalog) {
			t.Helper()
			m.data[key] = sealTestRow(t, " "+string(m.data[key].data))
		}, errCorruptStore},
		{"unknown field", func(t *testing.T, m *memory, key cellKey, _ catalog) {
			t.Helper()
			m.data[key] = sealTestRow(t, `{"unknown":true}`)
		}, errCorruptStore},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			store, engine := openTestMemoryLedger(t)
			key := cellKey{metaFamily, metaID}
			var meta catalog
			expectStoreError(t, decodeValue(engine.data[key], &meta), nil)
			test.change(t, engine, key, meta)
			_, err := store.LoadSnapshotState(t.Context())
			expectStoreError(t, err, test.want)
		})
	}
}

func testCatalogMutation(mutate func(*catalog)) func(*testing.T, *memory, cellKey, catalog) {
	return func(t *testing.T, engine *memory, _ cellKey, meta catalog) {
		t.Helper()
		mutate(&meta)
		storeTestCatalog(t, engine, meta)
	}
}

func TestStoreRefusesTransitionWithMismatchedHistoryHeads(t *testing.T) {
	store, _ := openTestMemoryLedger(t)
	ctx := t.Context()
	before := ledgerTestRecord(t, ledgerTestRun, "running", "control")
	after := ledgerTestRecord(t, ledgerTestRun, "succeeded", "control")
	expectStoreError(t, store.SaveRecord(ctx, before), nil)
	audit := ledgerTestAudit()
	_, err := store.CommitParticipantTransition(ctx, provider.Transition{})
	expectStoreError(t, err, provider.ErrConflict)
	_, err = store.CommitParticipantTransition(ctx, provider.Transition{Record: after})
	expectStoreError(t, err, errInvalidAudit)
	state, err := store.LoadSnapshotState(ctx)
	expectStoreError(t, err, nil)
	transition := provider.Transition{Record: after, Audit: audit, Snapshot: state.Snapshot,
		ParticipantAddress: "participant.red", ExpectedHead: new("event:stale")}
	_, err = store.CommitControlTransition(ctx, transition)
	expectStoreError(t, err, provider.ErrConflict)
	for _, key := range []string{"no-separator", "unknown:participant.red"} {
		transition.ExpectedHistoryHeads = map[string]*string{key: nil}
		_, err = store.CommitParticipantTransition(ctx, transition)
		expectStoreError(t, err, provider.ErrConflict)
	}
	audit.Target = "target:foreign"
	_, err = store.CommitInvocationTransition(ctx, before, after, audit)
	expectStoreError(t, err, provider.ErrConflict)
	assertLedgerCut(t, store, before, 0, 0)
}

func TestStoreCommitsOnlyAgainstTheRetainedControlHistoryHead(t *testing.T) {
	store, engine := openTestMemoryLedger(t)
	ctx := t.Context()
	const stream = "participant.red"
	const field = "participant_control_history"
	raw, err := os.ReadFile("../../../../contracts/fixtures/participant-runtime/participant-control-occurrence-v1/valid/proposal.json")
	expectStoreError(t, err, nil)
	wire, err := json.Marshal(map[string][]json.RawMessage{stream: {raw}})
	expectStoreError(t, err, nil)
	state, err := store.LoadSnapshotState(ctx)
	expectStoreError(t, err, nil)
	expectStoreError(t, state.Snapshot.ParticipantControlHistory.UnmarshalJSON(wire), nil)
	state, err = store.SaveSnapshot(ctx, state.Snapshot, 0)
	expectStoreError(t, err, nil)
	head, err := provider.HistoryHead(state.Snapshot, field, stream)
	if err != nil || head == nil {
		t.Fatalf("control history fixture has no head: %v", err)
	}
	before := ledgerTestRecord(t, ledgerTestRun, "running", "control")
	after := ledgerTestRecord(t, ledgerTestRun, "succeeded", "control")
	expectStoreError(t, store.SaveRecord(ctx, before), nil)
	transition := provider.Transition{Record: after, Audit: ledgerTestAudit(), Snapshot: state.Snapshot,
		ParticipantAddress: stream, ExpectedHead: head, ExpectedRevision: state.Revision}
	key := historyKey(field, stream, 0)
	retained := engine.data[key]
	delete(engine.data, key)
	_, err = store.CommitControlTransition(ctx, transition)
	expectStoreError(t, err, errCorruptStore)
	engine.data[key] = retained
	_, err = store.CommitControlTransition(ctx, transition)
	expectStoreError(t, err, nil)
	assertLedgerCut(t, store, after, state.Revision+1, 1)
}

func TestStoreRejectsMissingAndMiskeyedRuntimeDecisions(t *testing.T) {
	store, engine := openTestMemoryLedger(t)
	_, err := store.ClaimRuntimeDecision(t.Context(), nil)
	expectStoreError(t, err, provider.ErrConflict)
	key := cellKey{decisionFamily, "fixture"}
	engine.data[key] = cell{data: []byte(`{}`)}
	_, err = store.LoadRuntimeDecisions(t.Context())
	expectStoreError(t, err, errCorruptStore)
	engine.data[key] = sealTestRow(t, `{"schema_version":"unknown"}`)
	_, err = store.LoadRuntimeDecisions(t.Context())
	expectStoreError(t, err, errCorruptStore)
	delete(engine.data, key)
	decision := batchFixtureDecision(t, "valid-decision", "retained")
	wrote, err := store.ClaimRuntimeDecision(t.Context(), decision)
	if err != nil || !wrote {
		t.Fatalf("valid decision claim = %t, %v", wrote, err)
	}
	decisions, err := store.LoadRuntimeDecisions(t.Context())
	if err != nil || len(decisions) != 1 || provider.ValidateIdenticalDecision(decisions[0], decision) != nil {
		t.Fatalf("valid decision failed readback under its own key: %v", err)
	}
	original := cellKey{decisionFamily, decision.ID()}
	engine.data[key] = engine.data[original]
	delete(engine.data, original)
	_, err = store.LoadRuntimeDecisions(t.Context())
	expectStoreError(t, err, errCorruptStore)
}

var errFixtureRead = errors.New("fixture read failed")

type refusingReadStorage struct {
	storage

	family string
}

func (s refusingReadStorage) transact(ctx context.Context, apply func(cells) error) error {
	return s.storage.transact(ctx, func(rows cells) error {
		return apply(refusingReadCells{cells: rows, family: s.family})
	})
}

type refusingReadCells struct {
	cells

	family string
}

func (rows refusingReadCells) get(ctx context.Context, key cellKey) (cell, bool, error) {
	if key.family == rows.family {
		return cell{}, false, errFixtureRead
	}
	return rows.cells.get(ctx, key)
}

func (rows refusingReadCells) scan(ctx context.Context, family string, visit func(string, cell) error) error {
	if family == rows.family {
		return errFixtureRead
	}
	return rows.cells.scan(ctx, family, visit)
}

func TestStorePreservesStateWhenTransactionReadsFail(t *testing.T) {
	for _, family := range []string{metaFamily, recordFamily, snapshotFamily, historyFamily, auditFamily, claimFamily} {
		t.Run(family, func(t *testing.T) {
			store, engine := openTestMemoryLedger(t)
			before := ledgerTestRecord(t, ledgerTestRun, "running", "known")
			after := ledgerTestRecord(t, ledgerTestRun, "succeeded", "known")
			expectStoreError(t, store.SaveRecord(t.Context(), before), nil)
			state, err := store.LoadSnapshotState(t.Context())
			expectStoreError(t, err, nil)
			input := provider.TerminalCommit{Record: after, Snapshot: state.Snapshot, Mode: provider.SnapshotBearing}
			store.engine = refusingReadStorage{storage: engine, family: family}
			checkFailedLedgerReads(t, store, input, before, family)
			store.engine = engine
			assertLedgerCut(t, store, before, 0, 0)
		})
	}
}

func checkFailedLedgerReads(t *testing.T, store provider.AtomicStore, cut provider.TerminalCommit, before provider.OperationRecord, family string) {
	t.Helper()
	ctx := t.Context()
	var err error
	switch family {
	case metaFamily:
		_, err = store.LoadSnapshotState(ctx)
	case recordFamily:
		expectStoreError(t, store.SaveRecord(ctx, before), errFixtureRead)
		_, err = store.CommitTerminalOperation(ctx, cut)
	case snapshotFamily:
		_, err = store.SaveSnapshot(ctx, cut.Snapshot, 0)
		expectStoreError(t, err, errFixtureRead)
		_, err = store.CommitTerminalOperation(ctx, cut)
	case historyFamily:
		_, err = store.LoadSnapshotState(ctx)
	case auditFamily:
		_, err = store.ReadAudit(ctx)
	case claimFamily:
		_, err = store.ClaimRecord(ctx, before, provider.ClaimOptions{})
		expectStoreError(t, err, errFixtureRead)
		_, err = store.CommitTerminalOperation(ctx, cut)
	}
	expectStoreError(t, err, errFixtureRead)
}

func TestStoreCannotChangeHistoryInAnOperationOnlyCommit(t *testing.T) {
	store, engine := openTestMemoryLedger(t)
	ctx := t.Context()
	const history = `{"orchestration.workflow.flow":[{"event_type":"workflow_started","timestamp":"` + ledgerTestStamp + `","origin":"runtime","invocation_id":"run"}]}`
	state, err := store.LoadSnapshotState(ctx)
	expectStoreError(t, err, nil)
	expectStoreError(t, state.Snapshot.OrchestrationHistory.UnmarshalJSON([]byte(history)), nil)
	state, err = store.SaveSnapshot(ctx, state.Snapshot, 0)
	expectStoreError(t, err, nil)
	before := ledgerTestRecord(t, ledgerTestRun, "running", "history")
	after := ledgerTestRecord(t, ledgerTestRun, "succeeded", "history")
	expectStoreError(t, store.SaveRecord(ctx, before), nil)
	const document = `{"schema_version":"runtime-snapshot/v1","entries":{}`
	for _, change := range []string{
		document + `}`,
		document + `,"orchestration_history":{}}`,
		document + `,"orchestration_history":{"orchestration.workflow.flow":[{"event_type":"workflow_stopped","timestamp":"` + ledgerTestStamp + `"}]}}`,
	} {
		var snapshot binding.RuntimeSnapshotV1
		expectStoreError(t, json.Unmarshal([]byte(change), &snapshot), nil)
		_, commitErr := store.CommitTerminalOperation(ctx, provider.TerminalCommit{
			Snapshot: snapshot, Record: after, Mode: provider.OperationOnly, ExpectedRevision: state.Revision,
		})
		expectStoreError(t, commitErr, provider.ErrConflict)
		assertLedgerCut(t, store, before, state.Revision, 0)
	}
	_, err = store.SaveSnapshot(ctx, binding.RuntimeSnapshotV1{}, state.Revision)
	expectStoreError(t, err, provider.ErrConflict)

	store.engine = refusingReadStorage{storage: engine, family: historyFamily}
	settled, err := store.CommitTerminalOperation(ctx, provider.TerminalCommit{
		Snapshot: state.Snapshot, Record: after, Mode: provider.OperationOnly, ExpectedRevision: state.Revision,
	})
	expectStoreError(t, err, nil)
	if settled.Revision != state.Revision {
		t.Fatal("an operation-only commit advanced the snapshot")
	}
	store.engine = engine
	assertLedgerCut(t, store, after, state.Revision, 1)
}

func TestStoreRejectsMalformedSnapshotAndUnprojectedRetainedCredentials(t *testing.T) {
	store, engine := openTestMemoryLedger(t)
	ctx := t.Context()
	for _, input := range []string{
		`{"schema_version":"unknown"}`,
		`{"entries":{"provision.account.fixture":{"resource_type":"account-placement","payload":{"spec":{"credential_bindings":"invalid"}}}}}`,
	} {
		var snapshot binding.RuntimeSnapshotV1
		expectStoreError(t, json.Unmarshal([]byte(input), &snapshot), nil)
		_, err := store.SaveSnapshot(ctx, snapshot, 0)
		expectStoreError(t, err, errBadSnapshot)
	}
	state, err := store.LoadSnapshotState(ctx)
	expectStoreError(t, err, nil)
	_, err = store.SaveSnapshot(ctx, state.Snapshot, 0)
	expectStoreError(t, err, nil)
	key := cellKey{snapshotFamily, snapshotID}
	var header storedSnapshot
	expectStoreError(t, decodeValue(engine.data[key], &header), nil)
	header.Document["entries"] = json.RawMessage(`{"provision.account.fixture":{"address":"provision.account.fixture","domain":"provisioning",` +
		`"resource_type":"account-placement","payload":{"spec":{"credential_bindings":[{"credential_id":"login",` +
		`"purpose":"primary-authentication","auth_method":"password","material":{"classification":"secret_fixture","value":"test material"}}]}}}}`)
	expectStoreError(t, engine.transact(ctx, func(rows cells) error { return putValue(ctx, rows, key, header) }), nil)
	_, err = store.LoadSnapshotState(ctx)
	expectStoreError(t, err, errCorruptStore)
}
