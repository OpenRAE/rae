package main

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// observerRecord preserves the provider's sealed wire representation, including
// omission of absent raw carriers. The public detached struct alone cannot
// distinguish an absent raw carrier from a JSON null after a round trip.
type observerRecord provider.OperationRecordData

func (r observerRecord) MarshalJSON() ([]byte, error) {
	record, err := provider.NewOperationRecord(provider.OperationRecordData(r))
	if err != nil {
		return nil, err
	}
	return record.JSON(), nil
}
func (r *observerRecord) UnmarshalJSON(raw []byte) error {
	record, err := provider.DecodeOperationRecord(raw)
	if err != nil {
		return err
	}
	*r = observerRecord(provider.OperationData(record))
	return nil
}

type observerCommit struct {
	Kind string `json:"Kind"`

	Before           provider.SnapshotState    `json:"Before"`
	After            provider.SnapshotState    `json:"After"`
	ExpectedRevision int64                     `json:"ExpectedRevision"`
	ExpectedSnapshot binding.RuntimeSnapshotV1 `json:"ExpectedSnapshot"`
	Record           observerRecord            `json:"Record"`
	Audit            provider.AuditEvent       `json:"Audit"`
	RecordsBefore    map[string]observerRecord `json:"RecordsBefore"`
	RecordsAfter     map[string]observerRecord `json:"RecordsAfter"`
	AuditBefore      []provider.AuditEvent     `json:"AuditBefore"`
	AuditAfter       []provider.AuditEvent     `json:"AuditAfter"`
}
type observationStore struct {
	provider.AtomicStore

	mu         sync.Mutex
	commits    []observerCommit
	incomplete bool
}

func (s *observationStore) CommitParticipantTransition(ctx context.Context, t provider.Transition) (provider.SnapshotState, error) {
	return s.commit(ctx, observerTextParticipant, t.ExpectedRevision, t.Snapshot, t.Record, t.Audit, func() (provider.SnapshotState, error) { return s.AtomicStore.CommitParticipantTransition(ctx, t) })
}
func (s *observationStore) CommitControlTransition(ctx context.Context, t provider.Transition) (provider.SnapshotState, error) {
	return s.commit(ctx, "control", t.ExpectedRevision, t.Snapshot, t.Record, t.Audit, func() (provider.SnapshotState, error) { return s.AtomicStore.CommitControlTransition(ctx, t) })
}
func (s *observationStore) CommitTerminalOperation(ctx context.Context, t provider.TerminalCommit) (provider.SnapshotState, error) {
	if t.Record == nil {
		return s.AtomicStore.CommitTerminalOperation(ctx, t)
	}
	status := t.Record.Status()
	state, _ := status.State.Value()
	updated, _ := status.UpdatedAt.Value()
	id, _ := t.Record.Receipt().OperationId.Value()
	scope := t.Record.AdmissionContext()
	event := provider.AuditEvent{Timestamp: updated, Action: scope.OperationKind + "_terminal", Identity: scope.ActorID, Target: scope.TargetScope, OperationID: id, Reason: "operation-" + string(state), Allowed: true, Details: map[string]any{"state": string(state)}}
	if t.Audit != nil {
		event = *t.Audit
	}
	kind := observerTextTerminalOperation
	if t.Mode == provider.SnapshotBearing {
		kind = "terminal-snapshot"
	}
	return s.commit(ctx, kind, t.ExpectedRevision, t.Snapshot, t.Record, event, func() (provider.SnapshotState, error) { return s.AtomicStore.CommitTerminalOperation(ctx, t) })
}
func (s *observationStore) CommitInvocationTransition(ctx context.Context, before, record provider.OperationRecord, audit provider.AuditEvent) (provider.SnapshotState, error) {
	cut, err := s.LoadSnapshotState(ctx)
	if err != nil {
		return s.AtomicStore.CommitInvocationTransition(ctx, before, record, audit)
	}
	return s.commit(ctx, "invocation", cut.Revision, cut.Snapshot, record, audit, func() (provider.SnapshotState, error) {
		return s.AtomicStore.CommitInvocationTransition(ctx, before, record, audit)
	})
}
func (s *observationStore) commit(ctx context.Context, kind string, revision int64, snapshot binding.RuntimeSnapshotV1, record provider.OperationRecord, audit provider.AuditEvent, invoke func() (provider.SnapshotState, error)) (provider.SnapshotState, error) {
	before, beforeErr := s.LoadSnapshotState(ctx)
	recordsBefore, recordsErr := s.LoadRecords(ctx)
	auditBefore, auditErr := s.ReadAudit(ctx)
	expectedSnapshot, snapshotErr := observerCopy(snapshot)
	expectedAudit, expectedAuditErr := observerCopy(audit)
	expectedRecord, expectedRecordErr := observerCopy(observerRecord(provider.OperationData(record)))
	after, err := invoke()
	returned := after
	collection, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	var readbackErr error
	if err != nil {
		after, readbackErr = s.LoadSnapshotState(collection)
	}
	recordsAfter, afterRecordsErr := s.LoadRecords(collection)
	auditAfter, afterAuditErr := s.ReadAudit(collection)
	// A failed acknowledgment can follow a durable commit. Keep its actual
	// readback without changing the result that the runtime receives.
	if err != nil && readbackErr == nil && beforeErr == nil && recordsErr == nil && auditErr == nil && afterRecordsErr == nil && afterAuditErr == nil && observerEqual(before, after) && observerEqual(observerRecords(recordsBefore), observerRecords(recordsAfter)) && observerEqual(auditBefore, auditAfter) {
		return returned, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if readbackErr != nil || snapshotErr != nil || expectedAuditErr != nil || expectedRecordErr != nil || beforeErr != nil || recordsErr != nil || auditErr != nil || afterRecordsErr != nil || afterAuditErr != nil || len(s.commits) >= 64 {
		s.incomplete = true
		return returned, err
	}
	s.commits = append(s.commits, observerCommit{kind, before, after, revision, expectedSnapshot, expectedRecord, expectedAudit, observerRecords(recordsBefore), observerRecords(recordsAfter), auditBefore, auditAfter})
	return returned, err
}
func observerRecords(records map[string]provider.OperationRecord) map[string]observerRecord {
	out := make(map[string]observerRecord, len(records))
	for id, record := range records {
		out[id] = observerRecord(provider.OperationData(record))
	}
	return out
}
func (s *observationStore) commitSnapshot() (int, []observerCommit, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.commits), append([]observerCommit{}, s.commits...), !s.incomplete
}

//nolint:ireturn // The generic copy preserves its caller-owned value type.
func observerCopy[T any](value T) (T, error) {
	raw, err := json.Marshal(value)
	var out T
	if err == nil {
		err = observerDecode(raw, &out)
	}
	return out, err
}
