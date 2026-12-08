package processor

import (
	"bytes"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

// ParticipantDecisionAnchorOrder checks the exact active decision cut.
// A readiness anchor returns -1 because it precedes behavior history.
func ParticipantDecisionAnchorOrder(snapshot binding.RuntimeSnapshotV1, participant string, anchor json.RawMessage, epoch int64) (int, error) {
	value, err := ingress.Parse(anchor, participantRelationLimits(), ingress.Object)
	if err != nil {
		return 0, invalidDecisionSurface()
	}
	document, _ := value.(map[string]any)
	return decisionAnchorOrder(snapshot, participant, document, epoch)
}

func decisionAnchorOrder(snapshot binding.RuntimeSnapshotV1, participant string, anchor map[string]any, epoch int64) (int, error) {
	states, _ := snapshot.ParticipantEpisodeResults.Value()
	state := states[participant]
	episode, _ := state.EpisodeId.Value()
	owner, _ := state.ParticipantAddress.Value()
	status, _ := state.Status.Value()
	sequence, _ := state.SequenceNumber.Value()
	if owner != participant || episode == "" || status != "running" || anchor["episode_id"] != episode ||
		anchor["participant_address"] != participant || epoch < 0 || decisionInteger(anchor["decision_epoch"]) != epoch {
		return 0, invalidDecisionSurface()
	}
	episodes, _ := snapshot.ParticipantEpisodeHistory.Value()
	lifecycle := episodes[participant]
	if len(lifecycle) == 0 || len(lifecycle) > decisionMaxHistory {
		return 0, invalidDecisionSurface()
	}
	start, _ := lifecycle[0].EventType.Value()
	if start != "episode_initialized" {
		return 0, invalidDecisionSurface()
	}
	lastRow := lifecycle[len(lifecycle)-1]
	last, _ := lastRow.EventType.Value()
	lastEpisode, _ := lastRow.EpisodeId.Value()
	lastSequence, _ := lastRow.SequenceNumber.Value()
	lastOwner, _ := lastRow.ParticipantAddress.Value()
	if lastEpisode != episode || lastSequence != sequence || lastOwner != participant {
		return 0, invalidDecisionSurface()
	}
	histories, _ := snapshot.ParticipantBehaviorHistory.Value()
	if len(histories[participant]) > decisionMaxHistory {
		return 0, invalidDecisionSurface()
	}
	if epoch == 0 && anchor["anchor_kind"] == "episode_readiness" && last == "episode_running" &&
		anchor["event_type"] == "episode_running" && decisionInteger(anchor["episode_sequence_number"]) == decisionInteger(sequence) {
		for _, row := range histories[participant] {
			if id, _ := row.EpisodeId.Value(); id == episode {
				return 0, invalidDecisionSurface()
			}
		}
		return -1, checkDecisionSequenceCut(anchor, lifecycle, "episode", "participant_episode_lifecycle", "control_plane_order")
	}
	return checkLiveBehaviorAnchor(snapshot, participant, episode, anchor, epoch)
}

func checkLiveBehaviorAnchor(snapshot binding.RuntimeSnapshotV1, participant, episode string, anchor map[string]any, epoch int64) (int, error) {
	if epoch <= 0 || anchor["anchor_kind"] != "behavior_event" || anchor["event_type"] != termObservationEmitted {
		return 0, invalidDecisionSurface()
	}
	histories, _ := snapshot.ParticipantBehaviorHistory.Value()
	var observed int64
	var headKind, headAction string
	current := make([]any, 0, len(histories[participant]))
	for _, row := range histories[participant] {
		if id, _ := row.EpisodeId.Value(); id != episode {
			continue
		}
		kind, _ := row.EventType.Value()
		headKind = string(kind)
		headAction, _ = row.ActionInstanceId.Value()
		if headKind == termObservationEmitted {
			observed++
		}
		current = append(current, row)
	}
	if headKind != termObservationEmitted || anchor["action_instance_id"] != headAction || observed != epoch {
		return 0, invalidDecisionSurface()
	}
	return len(current) - 1, checkDecisionSequenceCut(anchor, current, "behavior", "participant_behavior_history", "behavior_history_order")
}

func checkDecisionSequenceCut[T any](anchor map[string]any, rows []T, domain, history, order string) error {
	refs := make([]string, 0, len(rows))
	for _, row := range rows {
		ref, err := decisionEventReference(domain, row)
		if err != nil {
			return err
		}
		refs = append(refs, ref)
	}
	head := refs[len(refs)-1]
	cut := map[string]any{"cut_kind": "sequence_prefix", "history_domain": history, "order_model": order,
		"anchor_event_ref": head, "anchor_order": len(refs) - 1, "history_prefix_length": len(refs),
		"predecessor_event_refs": refs[:len(refs)-1]}
	ref, err := decisionEventReference("state-cut", cut)
	if err != nil {
		return err
	}
	cut["cut_ref"] = ref
	actual, _ := anchor["state_cut"].(map[string]any)
	if anchor["event_ref"] != head || !sameDecisionObject(cut, actual) {
		return invalidDecisionSurface()
	}
	return nil
}

func decisionEventReference(domain string, payload any) (string, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", invalidDecisionSurface()
	}
	canonical, err := canonjson.Sorted(raw, true)
	if err != nil {
		return "", invalidDecisionSurface()
	}
	return "participant-" + domain + "-event:" + digest.SHA256(canonical), nil
}

func decisionInteger(value any) int64 {
	number, ok := value.(json.Number)
	if !ok {
		return -1
	}
	out, err := number.Int64()
	if err != nil {
		return -1
	}
	return out
}

func sameDecisionObject(left, right map[string]any) bool {
	return bytes.Equal(rawJSON(left), rawJSON(right))
}
