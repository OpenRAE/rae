package provider

import (
	"encoding/json"
	"maps"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

// ValidateOperationTransition checks a new record or a change to an admitted record.
func ValidateOperationTransition(expected, record OperationRecord) error {
	if record == nil {
		return ErrConflict
	}
	next, _ := record.Status().State.Value()
	if expected == nil {
		if next == stateAccepted || next == stateRunning {
			return nil
		}
		return ErrConflict
	}
	if RecordsEqual(expected, record) {
		return nil
	}
	if expected.ClaimIdentity() != record.ClaimIdentity() ||
		expected.RequestFingerprint() != record.RequestFingerprint() ||
		expected.LegacyRequestCommitment() != record.LegacyRequestCommitment() ||
		!sameWire(expected.Receipt(), record.Receipt()) ||
		!maps.EqualFunc(expected.DecisionHistoryHeads(), record.DecisionHistoryHeads(), sameOptional) {
		return ErrConflict
	}
	before, after := OperationData(expected), OperationData(record)
	if !validOperationStateTransition(before, after) ||
		!recordEvidenceExtends(record.AdmissionContext(), before, after, AuditEvent{Action: participantControlKind + "_terminal"}) {
		return ErrConflict
	}
	return nil
}

// HistoryHead reads the identity of the last entry in a supported history stream.
func HistoryHead(snapshot binding.RuntimeSnapshotV1, field, stream string) (*string, error) {
	if !validText(stream, 512) {
		return nil, ErrConflict
	}
	switch field {
	case "participant_episode_history":
		return historyTail(snapshot.ParticipantEpisodeHistory, stream)
	case "participant_behavior_history":
		return historyTail(snapshot.ParticipantBehaviorHistory, stream)
	case "participant_control_history":
		return historyTail(snapshot.ParticipantControlHistory, stream)
	case "participant_crossing_history":
		return historyTail(snapshot.ParticipantCrossingHistory, stream)
	case "participant_control_evaluation_history":
		return historyTail(snapshot.ParticipantControlEvaluationHistory, stream)
	case "mixed_composition_history":
		return historyTail(snapshot.MixedCompositionHistory, stream)
	case "information_state_history":
		return historyTail(snapshot.InformationStateHistory, stream)
	case "participant_outcome_history":
		return historyTail(snapshot.ParticipantOutcomeHistory, stream)
	default:
		return nil, ErrConflict
	}
}

func historyTail[T any](field binding.Field[map[string][]T], stream string) (*string, error) {
	streams, _ := field.Value()
	entries := streams[stream]
	if len(entries) == 0 {
		return nil, nil //nolint:nilnil // An empty history has no head.
	}
	raw, err := json.Marshal(entries[len(entries)-1])
	if err != nil {
		return nil, err
	}
	return historyEntryID(raw)
}

func historyEntryID(raw json.RawMessage) (*string, error) {
	var entry struct {
		EventID      string `json:"event_id"`
		EvaluationID string `json:"evaluation_id"`
	}
	if err := json.Unmarshal(raw, &entry); err != nil {
		return nil, err
	}
	if entry.EventID != "" {
		return &entry.EventID, nil
	}
	if entry.EvaluationID != "" {
		return &entry.EvaluationID, nil
	}
	canonical, err := canonjson.Sorted(raw, true)
	if err != nil {
		return nil, err
	}
	return new(digest.SHA256(canonical)), nil
}
