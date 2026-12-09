package store

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestPostgreSQLReopensParticipantHistoryAndOperationChanges(t *testing.T) {
	config := postgresConfig(t)
	expectStoreError(t, InitializePostgreSQL(t.Context(), config, fixturePassword), nil)
	t.Cleanup(func() { removePostgresFixture(t, config) })
	var expected provider.SnapshotState
	var previous, cursor uint64
	settled := ledgerTestRecord(t, ledgerTestRun, "succeeded", "history-reopen")
	if !t.Run("write", func(t *testing.T) {
		connection := openPostgresFixture(t, config)
		ctx := t.Context()
		expectStoreError(t, connection.AdmitRuntime(ctx, ledgerTestTarget, ledgerTestRun), nil)
		state, err := connection.LoadSnapshotState(ctx)
		expectStoreError(t, err, nil)
		history := postgresParticipantEvaluationFixture(t)
		setPostgresParticipantEvaluations(t, &state, history[:1])
		state, err = connection.SaveSnapshot(ctx, state.Snapshot, state.Revision)
		expectStoreError(t, err, nil)
		running := ledgerTestRecord(t, ledgerTestRun, "running", "history-reopen")
		expectStoreError(t, connection.SaveRecord(ctx, running), nil)
		cut, err := connection.LoadOperationChanges(ctx, nil)
		expectStoreError(t, err, nil)
		previous = cut.Cursor

		next, err := connection.CommitTerminalOperation(ctx, provider.TerminalCommit{
			Record: settled, Snapshot: state.Snapshot, Mode: provider.OperationOnly, ExpectedRevision: state.Revision,
		})
		expectStoreError(t, err, nil)
		if next.Revision != state.Revision {
			t.Fatal("operation-only settlement advanced the snapshot")
		}
		cursor = checkChangedOperation(t, connection, previous, settled)
		setPostgresParticipantEvaluations(t, &state, history)
		expected, err = connection.SaveSnapshot(ctx, state.Snapshot, state.Revision)
		expectStoreError(t, err, nil)
	}) {
		return
	}
	t.Run("reopen", func(t *testing.T) {
		connection := openPostgresFixture(t, config)
		ctx := t.Context()
		expectStoreError(t, connection.AdmitRuntime(ctx, ledgerTestTarget, ledgerTestRun), nil)
		reopened, err := connection.LoadSnapshotState(ctx)
		expectStoreError(t, err, nil)
		before, err := json.Marshal(expected.Snapshot)
		expectStoreError(t, err, nil)
		after, err := json.Marshal(reopened.Snapshot)
		expectStoreError(t, err, nil)
		if reopened.Revision != expected.Revision || !bytes.Equal(before, after) {
			t.Fatal("reopen changed the appended participant evaluation history")
		}
		changes, err := connection.LoadOperationChanges(ctx, &previous)
		expectStoreError(t, err, nil)
		if changes.Reset || changes.Cursor != cursor || changes.SnapshotRevision == nil || *changes.SnapshotRevision != reopened.Revision ||
			len(changes.Records) != 1 || !provider.RecordsEqual(changes.Records[operationID(settled)], settled) {
			t.Fatal("reopen lost the operation-only settlement or attached it to the wrong snapshot")
		}
	})
}

func postgresParticipantEvaluationFixture(t *testing.T) []json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile("../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v1/valid/teaching-inject.json")
	expectStoreError(t, err, nil)
	var next map[string]json.RawMessage
	expectStoreError(t, json.Unmarshal(raw, &next), nil)
	next["evaluation_id"] = json.RawMessage(`"evaluation-2"`)
	encoded, err := json.Marshal(next)
	expectStoreError(t, err, nil)
	return []json.RawMessage{raw, encoded}
}

func setPostgresParticipantEvaluations(t *testing.T, state *provider.SnapshotState, history []json.RawMessage) {
	t.Helper()
	raw, err := json.Marshal(map[string][]json.RawMessage{"participants.student": history})
	expectStoreError(t, err, nil)
	expectStoreError(t, state.Snapshot.ParticipantControlEvaluationHistory.UnmarshalJSON(raw), nil)
}
