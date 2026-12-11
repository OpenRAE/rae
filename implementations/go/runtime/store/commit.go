package store

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"math"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type stateCut struct {
	snapshot binding.RuntimeSnapshotV1
	record   provider.OperationRecord
	event    provider.AuditEvent
	mode     provider.TerminalCommitMode
	revision int64
	heads    map[string]*string
}

func (s *ledger) CommitTerminalOperation(ctx context.Context, commit provider.TerminalCommit) (provider.SnapshotState, error) {
	if commit.Record == nil || commit.Mode != provider.SnapshotBearing && commit.Mode != provider.OperationOnly {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	event, err := terminalAudit(commit.Record, commit.Audit)
	if err != nil {
		return provider.SnapshotState{}, err
	}
	return s.commitCut(ctx, stateCut{snapshot: commit.Snapshot, record: commit.Record, event: event, mode: commit.Mode, revision: commit.ExpectedRevision})
}

func terminalAudit(record provider.OperationRecord, given *provider.AuditEvent) (provider.AuditEvent, error) {
	status := record.Status()
	state, _ := status.State.Value()
	if state == "accepted" || state == "running" {
		return provider.AuditEvent{}, provider.ErrConflict
	}
	time, _ := status.UpdatedAt.Value()
	scope := record.AdmissionContext()
	kind := scope.OperationKind
	event := provider.AuditEvent{Timestamp: time, Action: kind + "_terminal", Identity: scope.ActorID, Target: scope.TargetScope,
		OperationID: operationID(record), Reason: "operation-" + string(state), Allowed: true, Details: map[string]any{auditState: string(state)}}
	if given != nil {
		raw, err := auditBytes(*given)
		expected, _ := auditBytes(event)
		if err != nil || !bytes.Equal(raw, expected) {
			return provider.AuditEvent{}, errInvalidAudit
		}
	}
	return event, nil
}

func (s *ledger) CommitControlTransition(ctx context.Context, transition provider.Transition) (provider.SnapshotState, error) {
	return s.commitTransition(ctx, transition, map[string]*string{"participant_control_history:" + transition.ParticipantAddress: transition.ExpectedHead})
}

func (s *ledger) CommitParticipantTransition(ctx context.Context, transition provider.Transition) (provider.SnapshotState, error) {
	return s.commitTransition(ctx, transition, transition.ExpectedHistoryHeads)
}

func (s *ledger) commitTransition(ctx context.Context, transition provider.Transition, heads map[string]*string) (provider.SnapshotState, error) {
	record, event := transition.Record, transition.Audit
	if record == nil {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	updated, _ := record.Status().UpdatedAt.Value()
	if event.OperationID != operationID(record) || event.Identity != record.AdmissionContext().ActorID || event.Timestamp != updated {
		return provider.SnapshotState{}, errInvalidAudit
	}
	return s.commitCut(ctx, stateCut{snapshot: transition.Snapshot, record: record, event: event, mode: provider.SnapshotBearing,
		revision: transition.ExpectedRevision, heads: heads})
}

func (s *ledger) commitCut(ctx context.Context, cut stateCut) (provider.SnapshotState, error) {
	var out provider.SnapshotState
	err := s.withState(ctx, func(rows cells, meta catalog) error {
		var err error
		out, err = commitCut(ctx, rows, meta, cut)
		return err
	})
	if err != nil {
		return provider.SnapshotState{}, err
	}
	return out, nil
}

func commitCut(ctx context.Context, rows cells, meta catalog, cut stateCut) (provider.SnapshotState, error) {
	if !inScope(meta, cut.record.AdmissionContext()) {
		return provider.SnapshotState{}, errScopeConflict
	}
	previous, err := recordByID(ctx, rows, meta, operationID(cut.record))
	if err != nil {
		return provider.SnapshotState{}, err
	}
	retained, err := snapshotHeader(ctx, rows, meta)
	if err != nil {
		return provider.SnapshotState{}, err
	}
	proposed, err := splitSnapshot(cut.snapshot)
	if err != nil {
		return provider.SnapshotState{}, err
	}
	if provider.RecordsEqual(previous, cut.record) {
		return retryCut(ctx, rows, meta, retained, proposed, cut)
	}
	if cut.revision != meta.Revision {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	if err := validateCut(ctx, rows, retained.Streams, previous, cut); err != nil {
		return provider.SnapshotState{}, err
	}
	return publishCut(ctx, rows, meta, retained, proposed, cut)
}

func validateCut(ctx context.Context, rows cells, index historyIndex, previous provider.OperationRecord, cut stateCut) error {
	if err := matchHeads(ctx, rows, index, cut.heads); err != nil {
		return err
	}
	switch cut.event.Action {
	case "authorize_participant_action":
		return provider.ValidateInvocationTransition(previous, cut.record, cut.event)
	case "record_participant_control_realization":
		// A bound cancellation claim can become a realization only with its
		// actual audit event. Retain the immutable claim checks for this path.
		if previous == nil || !cut.event.Allowed || previous.LegacyRequestCommitment() != cut.record.LegacyRequestCommitment() ||
			!maps.EqualFunc(previous.DecisionHistoryHeads(), cut.record.DecisionHistoryHeads(), sameHead) {
			return provider.ErrConflict
		}
		return provider.ValidateInvocationTransition(previous, cut.record, cut.event)
	}
	return provider.ValidateOperationTransition(previous, cut.record)
}

func retryCut(ctx context.Context, rows cells, meta catalog, retained storedSnapshot, proposed snapshotChange, cut stateCut) (provider.SnapshotState, error) {
	revision := cut.revision
	if cut.mode == provider.SnapshotBearing {
		if revision < 0 || revision == math.MaxInt64 {
			return provider.SnapshotState{}, provider.ErrConflict
		}
		revision++
	}
	if revision != meta.Revision || !matchesSnapshotProjection(retained, proposed) {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	exact, err := exactAudit(ctx, rows, meta, cut.event, true)
	if err != nil {
		return provider.SnapshotState{}, err
	}
	if !exact {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	return provider.SnapshotState{Snapshot: proposed.detached, Revision: meta.Revision}, nil
}

func publishCut(ctx context.Context, rows cells, meta catalog, retained storedSnapshot, proposed snapshotChange, cut stateCut) (provider.SnapshotState, error) {
	state := provider.SnapshotState{Snapshot: proposed.detached, Revision: meta.Revision}
	if cut.mode == provider.SnapshotBearing {
		var err error
		state, err = writeSnapshotChange(ctx, rows, &meta, retained, proposed)
		if err != nil {
			return provider.SnapshotState{}, err
		}
	} else if !matchesSnapshotProjection(retained, proposed) {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	if err := persistRecord(ctx, rows, meta, cut.record); err != nil {
		return provider.SnapshotState{}, err
	}
	if err := appendAudit(ctx, rows, &meta, cut.event); err != nil {
		return provider.SnapshotState{}, err
	}
	return state, writeCatalog(ctx, rows, meta)
}

func matchHeads(ctx context.Context, rows cells, index historyIndex, heads map[string]*string) error {
	if len(heads) > 16384 {
		return provider.ErrConflict
	}
	for key, expected := range heads {
		field, stream, valid := strings.Cut(key, ":")
		if !valid {
			return provider.ErrConflict
		}
		head, err := retainedHistoryHead(ctx, rows, index, field, stream)
		if err != nil {
			return err
		}
		if !sameHead(head, expected) {
			return provider.ErrConflict
		}
	}
	return nil
}

func retainedHistoryHead(ctx context.Context, rows cells, index historyIndex, field, stream string) (*string, error) {
	var snapshot binding.RuntimeSnapshotV1
	measure := index[field][stream]
	if measure.Length < 0 {
		return nil, errCorruptStore
	}
	if measure.Length > 0 {
		entry, found, err := rows.get(ctx, historyKey(field, stream, measure.Length-1))
		if err != nil {
			return nil, err
		}
		if !found || check(entry) != nil {
			return nil, errCorruptStore
		}
		last := map[string]historyStreams{field: {stream: {json.RawMessage(entry.data)}}}
		wire, marshalErr := json.Marshal(last)
		if marshalErr != nil || json.Unmarshal(wire, &snapshot) != nil {
			return nil, errCorruptStore
		}
	}
	return provider.HistoryHead(snapshot, field, stream)
}

func sameHead(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
func (s *ledger) CommitInvocationTransition(ctx context.Context, expected, record provider.OperationRecord, event provider.AuditEvent) (provider.SnapshotState, error) {
	if err := provider.ValidateInvocationTransition(expected, record, event); err != nil {
		return provider.SnapshotState{}, err
	}
	var state provider.SnapshotState
	err := s.withState(ctx, func(rows cells, meta catalog) error {
		var err error
		state, err = commitInvocation(ctx, rows, meta, expected, record, event)
		return err
	})
	if err != nil {
		return provider.SnapshotState{}, err
	}
	return state, nil
}

func commitInvocation(ctx context.Context, rows cells, meta catalog, expected, record provider.OperationRecord, event provider.AuditEvent) (provider.SnapshotState, error) {
	if !inScope(meta, record.AdmissionContext()) {
		return provider.SnapshotState{}, errScopeConflict
	}
	previous, err := recordByID(ctx, rows, meta, operationID(record))
	if err != nil {
		return provider.SnapshotState{}, err
	}
	if provider.RecordsEqual(previous, record) {
		match, auditErr := exactAudit(ctx, rows, meta, event, false)
		if auditErr != nil {
			return provider.SnapshotState{}, auditErr
		}
		if match {
			return loadSnapshot(ctx, rows, meta)
		}
	}
	if !provider.RecordsEqual(previous, expected) {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	state, err := loadSnapshot(ctx, rows, meta)
	if err != nil {
		return provider.SnapshotState{}, err
	}
	if err := persistRecord(ctx, rows, meta, record); err != nil {
		return provider.SnapshotState{}, err
	}
	if err := appendAudit(ctx, rows, &meta, event); err != nil {
		return provider.SnapshotState{}, err
	}
	return state, writeCatalog(ctx, rows, meta)
}
