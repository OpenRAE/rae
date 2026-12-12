package control

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type crossingRecoveryCut struct {
	decision, result *string
}

func (p *runtimeOwner) validateRestoredCrossings(ctx context.Context, snapshot binding.RuntimeSnapshotV1, records map[string]provider.OperationRecord) error {
	cuts, err := p.crossingRecoveryCuts(snapshot, records)
	if err != nil {
		return err
	}
	histories, _ := snapshot.ParticipantCrossingHistory.Value()
	if len(histories) == 0 && len(cuts) == 0 {
		return nil
	}
	committed := make(map[string][]json.RawMessage, len(histories))
	for participant, rows := range histories {
		eventIDs := make([]string, len(rows))
		for i, row := range rows {
			eventIDs[i], _ = row.EventId.Value()
			owner, _ := row.ParticipantAddress.Value()
			if owner != participant || !validReference(eventIDs[i]) {
				return crossingHistoryUnverified()
			}
		}
		var streamErr error
		committed[participant], streamErr = restoredCrossingStream(p, participant, rows, eventIDs, cuts[participant])
		if streamErr != nil {
			return streamErr
		}
		delete(cuts, participant)
	}
	for _, missing := range cuts {
		if _, cutErr := restoredCrossingPrefix(nil, missing); cutErr != nil {
			return cutErr
		}
	}
	return p.validateCommittedCrossingStreams(ctx, snapshot, committed)
}

func (p *runtimeOwner) validateCommittedCrossingStreams(ctx context.Context, snapshot binding.RuntimeSnapshotV1, committed map[string][]json.RawMessage) error {
	if err := setField(&snapshot.ParticipantCrossingHistory, committed); err != nil {
		return crossingHistoryUnverified()
	}
	for participant, history := range committed {
		if err := p.validateCrossingHistory(ctx, snapshot, participant, history, false); err != nil {
			return crossingHistoryUnverified()
		}
	}
	return nil
}

func restoredCrossingStream[T any](p *runtimeOwner, participant string, rows []T, ids []string, cuts []crossingRecoveryCut) ([]json.RawMessage, error) {
	if !address.Valid(participant) || len(rows) > maxCrossingHistory {
		return nil, crossingHistoryUnverified()
	}
	prefix, err := restoredCrossingPrefix(ids, cuts)
	if err != nil {
		return nil, err
	}
	raw, err := appendCrossingRows(make([]json.RawMessage, 0, len(rows)), rows)
	if err != nil {
		return nil, crossingHistoryUnverified()
	}
	for _, row := range raw[prefix:] {
		if p.validator.CheckPortable(crossingContract, row, snapshotLimits()) != nil {
			return nil, crossingHistoryUnverified()
		}
	}
	for _, row := range raw[:prefix] {
		var envelope struct {
			Occurrence struct {
				OpacityEnforcement *struct {
					ProfileID string `json:"profile_id"`
				} `json:"opacity_enforcement"`
			} `json:"occurrence"`
		}
		if json.Unmarshal(row, &envelope) != nil || envelope.Occurrence.OpacityEnforcement != nil && envelope.Occurrence.OpacityEnforcement.ProfileID != runtimeOpacityProfile {
			return nil, crossingHistoryUnverified()
		}
	}
	return raw[:prefix], nil
}

func (p *runtimeOwner) crossingRecoveryCuts(snapshot binding.RuntimeSnapshotV1, records map[string]provider.OperationRecord) (map[string][]crossingRecoveryCut, error) {
	cuts := make(map[string][]crossingRecoveryCut)
	for _, record := range records {
		decisions := p.interruptedCrossingHeads(snapshot, record)
		if decisions == nil {
			continue
		}
		count := 0
		results := record.ResultHistoryHeads()
		for key, head := range decisions {
			if participant, valid := strings.CutPrefix(key, crossingHistory+":"); valid {
				if !address.Valid(participant) {
					return nil, crossingHistoryUnverified()
				}
				cuts[participant] = append(cuts[participant], crossingRecoveryCut{decision: head, result: results[key]})
				count++
			}
		}
		if count == 0 {
			return nil, crossingHistoryUnverified()
		}
	}
	return cuts, nil
}

func (p *runtimeOwner) interruptedCrossingHeads(snapshot binding.RuntimeSnapshotV1, record provider.OperationRecord) map[string]*string {
	kind := record.AdmissionContext().OperationKind
	state, _ := record.Status().State.Value()
	if (kind != participantActionKind && kind != participantCrossingKind) || (state != stateRunning && state != stateIndeterminate) {
		return nil
	}
	if !p.mixedStageRecoveryRequired(snapshot, record) {
		return nil
	}
	return record.DecisionHistoryHeads()
}

func restoredCrossingPrefix(ids []string, cuts []crossingRecoveryCut) (int, error) {
	prefix, live := len(ids), ""
	if len(ids) != 0 {
		live = ids[len(ids)-1]
	}
	for _, cut := range cuts {
		result := ""
		if cut.result != nil {
			result = *cut.result
		}
		if live != result {
			return 0, crossingHistoryUnverified()
		}
		if cut.decision == nil {
			prefix = 0
			continue
		}
		match := slices.Index(ids, *cut.decision)
		if match < 0 || slices.Contains(ids[match+1:], *cut.decision) {
			return 0, crossingHistoryUnverified()
		}
		prefix = min(prefix, match+1)
	}
	return prefix, nil
}

func crossingHistoryUnverified() error {
	return fault.New(fault.EvidenceIntegrity, "runtime-crossing-history-unverified", nil)
}
