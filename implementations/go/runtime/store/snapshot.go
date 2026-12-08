package store

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	historyFamily        = "history"
	orchestrationHistory = "orchestration_history"
)

var errBadSnapshot = fault.New(fault.InvalidInput, "runtime-store-snapshot-invalid", nil)

func historyFields() [12]string {
	return [12]string{
		orchestrationHistory, "evaluation_history", "participant_episode_history", "participant_episode_closure_records",
		"participant_behavior_history", "participant_control_history", "participant_crossing_history", "participant_control_evaluation_history",
		"mixed_composition_history", "information_state_history", "participant_outcome_history", "shared_state_history",
	}
}

type snapshotDocument map[string]json.RawMessage
type historyStreams map[string][]json.RawMessage
type historyProjection map[string]historyStreams
type storedSnapshot struct {
	Document snapshotDocument `json:"document"`
	Streams  historyIndex     `json:"streams"`
}

func newSnapshotValidator() (*admission.Validator, error) { return admission.New() }

func (s *ledger) LoadSnapshot(ctx context.Context) (binding.RuntimeSnapshotV1, error) {
	out, err := s.LoadSnapshotState(ctx)
	return out.Snapshot, err
}

func (s *ledger) LoadSnapshotState(ctx context.Context) (provider.SnapshotState, error) {
	var out provider.SnapshotState
	err := s.withState(ctx, func(rows cells, meta catalog) error {
		var err error
		out, err = loadSnapshot(ctx, rows, meta)
		return err
	})
	return out, err
}

func (s *ledger) SaveSnapshot(ctx context.Context, snapshot binding.RuntimeSnapshotV1, expectedRevision int64) (provider.SnapshotState, error) {
	var out provider.SnapshotState
	err := s.withState(ctx, func(rows cells, meta catalog) error {
		if meta.Revision != expectedRevision {
			return provider.ErrConflict
		}
		var err error
		out, err = writeSnapshot(ctx, rows, &meta, snapshot)
		if err != nil {
			return err
		}
		return writeCatalog(ctx, rows, meta)
	})
	if err != nil {
		return provider.SnapshotState{}, err
	}
	return out, nil
}

func snapshotBytes(snapshot binding.RuntimeSnapshotV1) ([]byte, error) {
	owner, err := snapshotValidator()
	if err != nil || admission.CheckPreparedSnapshot(snapshot) != nil {
		return nil, errBadSnapshot
	}
	raw, err := json.Marshal(snapshot)
	if err != nil || owner.CheckPortable("runtime-snapshot-v1", raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}) != nil {
		return nil, errBadSnapshot
	}
	return raw, nil
}

type historyMeasure struct {
	Length int    `json:"length"`
	Digest string `json:"digest"`
}
type historyIndex map[string]map[string]historyMeasure

type snapshotChange struct {
	document snapshotDocument
	history  historyProjection
	detached binding.RuntimeSnapshotV1
}

func splitSnapshot(snapshot binding.RuntimeSnapshotV1) (snapshotChange, error) {
	if admission.CheckPreparedSnapshot(snapshot) != nil {
		return snapshotChange{}, errBadSnapshot
	}
	if _, err := projectSnapshotCredentials(&snapshot); err != nil {
		return snapshotChange{}, err
	}
	raw, err := snapshotBytes(snapshot)
	if err != nil {
		return snapshotChange{}, err
	}
	var next snapshotChange
	if err := json.Unmarshal(raw, &next.detached); err != nil {
		return snapshotChange{}, errBadSnapshot
	}
	if err := json.Unmarshal(raw, &next.document); err != nil {
		return snapshotChange{}, errBadSnapshot
	}
	next.history = make(historyProjection)
	for _, field := range historyFields() {
		if data, present := next.document[field]; present {
			streams, err := parseHistory(data)
			if err != nil {
				return snapshotChange{}, err
			}
			next.history[field] = streams
			delete(next.document, field)
		}
	}
	return next, nil
}

func parseHistory(data []byte) (historyStreams, error) {
	var streams historyStreams
	if err := json.Unmarshal(data, &streams); err != nil || streams == nil {
		return nil, errBadSnapshot
	}
	for _, entries := range streams {
		if entries == nil {
			return nil, errBadSnapshot
		}
	}
	return streams, nil
}

func historyKey(field, stream string, index int) cellKey {
	return cellKey{historyFamily, digest.SHA256([]byte(field+"\x00"+stream)) + fmt.Sprintf(":%020d", index)}
}

func loadSnapshot(ctx context.Context, rows cells, meta catalog) (provider.SnapshotState, error) {
	saved, err := snapshotHeader(ctx, rows, meta)
	if err != nil {
		return provider.SnapshotState{}, err
	}
	if historyErr := restoreHistory(ctx, rows, saved); historyErr != nil {
		return provider.SnapshotState{}, historyErr
	}
	data, err := json.Marshal(saved.Document)
	if err != nil {
		return provider.SnapshotState{}, errCorruptStore
	}
	return decodeSnapshot(data, meta.Revision)
}

func decodeSnapshot(data []byte, revision int64) (provider.SnapshotState, error) {
	owner, err := snapshotValidator()
	if err != nil || owner.CheckPortable("runtime-snapshot-v1", data, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}) != nil {
		return provider.SnapshotState{}, errCorruptStore
	}
	var out binding.RuntimeSnapshotV1
	if err := json.Unmarshal(data, &out); err != nil || admission.CheckPreparedSnapshot(out) != nil {
		return provider.SnapshotState{}, errCorruptStore
	}
	if changed, projectionErr := projectSnapshotCredentials(&out); projectionErr != nil || changed {
		return provider.SnapshotState{}, errCorruptStore
	}
	return provider.SnapshotState{Snapshot: out, Revision: revision}, nil
}

func snapshotHeader(ctx context.Context, rows cells, meta catalog) (storedSnapshot, error) {
	var saved storedSnapshot
	found, err := readValue(ctx, rows, cellKey{snapshotFamily, snapshotID}, &saved)
	if err != nil {
		return storedSnapshot{}, err
	}
	if !found && meta.Revision == 0 {
		return storedSnapshot{Document: snapshotDocument{
			"schema_version": json.RawMessage(`"runtime-snapshot/v1"`), "entries": json.RawMessage(`{}`),
		}, Streams: historyIndex{}}, nil
	}
	if !found || saved.Document == nil || saved.Streams == nil || meta.Revision == 0 {
		return storedSnapshot{}, errCorruptStore
	}
	return saved, nil
}

func restoreHistory(ctx context.Context, rows cells, saved storedSnapshot) error {
	retained, err := collectHistoryRows(ctx, rows)
	if err != nil {
		return err
	}
	validCount := 0
	for _, field := range historyFields() {
		if _, duplicate := saved.Document[field]; duplicate {
			return errCorruptStore
		}
		measures, present := saved.Streams[field]
		if !present {
			continue
		}
		validCount++
		streams, err := reconstructHistory(field, measures, retained)
		if err != nil {
			return err
		}
		encoded, err := json.Marshal(streams)
		if err != nil {
			return errCorruptStore
		}
		saved.Document[field] = encoded
	}
	if validCount != len(saved.Streams) || len(retained) != 0 {
		return errCorruptStore
	}
	return nil
}

func collectHistoryRows(ctx context.Context, rows cells) (map[string]json.RawMessage, error) {
	out := make(map[string]json.RawMessage)
	remaining := 8 << 20
	err := rows.scan(ctx, historyFamily, func(id string, entry cell) error {
		if len(entry.data) > remaining || check(entry) != nil {
			return errCorruptStore
		}
		remaining -= len(entry.data)
		out[id] = json.RawMessage(entry.data)
		return nil
	})
	return out, err
}

func reconstructHistory(field string, measures map[string]historyMeasure, retained map[string]json.RawMessage) (historyStreams, error) {
	if measures == nil {
		return nil, errCorruptStore
	}
	streams := make(historyStreams, len(measures))
	for name, measure := range measures {
		entries, err := collectStream(field, name, measure, retained)
		if err != nil {
			return nil, err
		}
		streams[name] = entries
	}
	return streams, nil
}

func collectStream(field, stream string, measure historyMeasure, retained map[string]json.RawMessage) ([]json.RawMessage, error) {
	if measure.Length < 0 || measure.Length > len(retained) {
		return nil, errCorruptStore
	}
	result := make([]json.RawMessage, 0, min(measure.Length, 1024))
	for index := range measure.Length {
		key := historyKey(field, stream, index).id
		raw, found := retained[key]
		if !found {
			return nil, errCorruptStore
		}
		result = append(result, raw)
		delete(retained, key)
	}
	if historyDigest(result) != measure.Digest {
		return nil, errCorruptStore
	}
	return result, nil
}

func writeSnapshot(ctx context.Context, rows cells, meta *catalog, snapshot binding.RuntimeSnapshotV1) (provider.SnapshotState, error) {
	if meta.Revision == math.MaxInt64 {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	change, err := splitSnapshot(snapshot)
	if err != nil {
		return provider.SnapshotState{}, err
	}
	before, err := snapshotHeader(ctx, rows, *meta)
	if err != nil {
		return provider.SnapshotState{}, err
	}
	return writeSnapshotChange(ctx, rows, meta, before, change)
}

func writeSnapshotChange(ctx context.Context, rows cells, meta *catalog, before storedSnapshot, change snapshotChange) (provider.SnapshotState, error) {
	if meta.Revision == math.MaxInt64 {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	retired := retiredWorkflowStreams(before.Streams, change.history)
	if err := compareHistory(before.Streams, change.history, retired); err != nil {
		return provider.SnapshotState{}, err
	}
	if len(retired) != 0 && !workflowsRemoved(before.Document, change.document, retired) {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	if err := deleteRetiredWorkflowStreams(ctx, rows, retired); err != nil {
		return provider.SnapshotState{}, err
	}
	measures, err := writeHistory(ctx, rows, before.Streams, change.history)
	if err != nil {
		return provider.SnapshotState{}, err
	}
	if err := putValue(ctx, rows, cellKey{snapshotFamily, snapshotID}, storedSnapshot{Document: change.document, Streams: measures}); err != nil {
		return provider.SnapshotState{}, err
	}
	meta.Revision++
	return provider.SnapshotState{Snapshot: change.detached, Revision: meta.Revision}, nil
}

func matchesSnapshotProjection(snapshot storedSnapshot, proposed snapshotChange) bool {
	if len(snapshot.Streams) != len(proposed.history) {
		return false
	}
	left, leftErr := json.Marshal(snapshot.Document)
	right, rightErr := json.Marshal(proposed.document)
	if leftErr != nil || rightErr != nil || !bytes.Equal(left, right) {
		return false
	}
	for field, original := range snapshot.Streams {
		if !matchesHistoryStreams(original, proposed.history[field]) {
			return false
		}
	}
	return true
}

func matchesHistoryStreams(original map[string]historyMeasure, streams historyStreams) bool {
	if streams == nil || len(original) != len(streams) {
		return false
	}
	for name, measure := range original {
		entries, found := streams[name]
		if !found || len(entries) != measure.Length || historyDigest(entries) != measure.Digest {
			return false
		}
	}
	return true
}

func compareHistory(before historyIndex, next historyProjection, retired map[string]historyMeasure) error {
	for field, streams := range before {
		for name, cut := range streams {
			if _, retiring := retired[name]; field == orchestrationHistory && retiring {
				continue
			}
			replacement := next[field][name]
			if cut.Length < 0 || len(replacement) < cut.Length || historyDigest(replacement[:cut.Length]) != cut.Digest {
				return provider.ErrConflict
			}
		}
	}
	return nil
}

func retiredWorkflowStreams(before historyIndex, next historyProjection) map[string]historyMeasure {
	var retired map[string]historyMeasure
	for name, cut := range before[orchestrationHistory] {
		if _, kept := next[orchestrationHistory][name]; cut.Length > 0 && !kept {
			if retired == nil {
				retired = make(map[string]historyMeasure)
			}
			retired[name] = cut
		}
	}
	return retired
}

func workflowsRemoved(before, next snapshotDocument, retired map[string]historyMeasure) bool {
	var previousEntries, nextEntries, nextResults map[string]json.RawMessage
	if json.Unmarshal(before["entries"], &previousEntries) != nil || json.Unmarshal(next["entries"], &nextEntries) != nil {
		return false
	}
	if results, present := next["orchestration_results"]; present && json.Unmarshal(results, &nextResults) != nil {
		return false
	}
	for name := range retired {
		var entry struct {
			Domain       string `json:"domain"`
			ResourceType string `json:"resource_type"`
		}
		if json.Unmarshal(previousEntries[name], &entry) != nil || entry.Domain != "orchestration" || entry.ResourceType != "workflow" {
			return false
		}
		if _, present := nextEntries[name]; present {
			return false
		}
		if _, present := nextResults[name]; present {
			return false
		}
	}
	return true
}

func deleteRetiredWorkflowStreams(ctx context.Context, rows cells, retired map[string]historyMeasure) error {
	for name, measure := range retired {
		first := historyKey(orchestrationHistory, name, 0).id
		end := historyKey(orchestrationHistory, name, measure.Length).id
		count, err := rows.deleteRange(ctx, historyFamily, first, end)
		if err != nil {
			return err
		}
		if count != int64(measure.Length) {
			return errCorruptStore
		}
	}
	return nil
}

func historyDigest(entries []json.RawMessage) string {
	// Each entry has compact JSON without embedded literal newlines.
	var joined bytes.Buffer
	for _, entry := range entries {
		joined.Write(entry)
		joined.WriteByte('\n')
	}
	return digest.SHA256(joined.Bytes())
}

func writeHistory(ctx context.Context, rows cells, before historyIndex, next historyProjection) (historyIndex, error) {
	result := make(historyIndex, len(next))
	for field, streams := range next {
		measures := make(map[string]historyMeasure, len(streams))
		for name, entries := range streams {
			for index := before[field][name].Length; index < len(entries); index++ {
				key := historyKey(field, name, index)
				if _, found, err := rows.get(ctx, key); err != nil {
					return nil, err
				} else if found {
					return nil, errCorruptStore
				}
				if err := putEncoded(ctx, rows, key, entries[index]); err != nil {
					return nil, err
				}
			}
			measures[name] = historyMeasure{Length: len(entries), Digest: historyDigest(entries)}
		}
		result[field] = measures
	}
	return result, nil
}
