package processor

import (
	"bytes"
	"encoding/json"
	"slices"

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

// DecisionAnchorRequest selects the current decision epoch of a running episode.
type DecisionAnchorRequest struct {
	ParticipantAddress, EpisodeID string
	DecisionEpoch                 int64
	EvidenceRefs, ProvenanceRefs  []string
}

// ResolveParticipantDecisionAnchor derives the v2 anchor of the current decision
// cut from the snapshot. It adds the anchor event to the provenance references.
func ResolveParticipantDecisionAnchor(model RuntimeModel, snapshot binding.RuntimeSnapshotV1, request DecisionAnchorRequest) (json.RawMessage, error) {
	owned, err := nativeRuntimeModel(model)
	if err != nil {
		return nil, invalidDecisionSurface()
	}
	anchor, order, err := deriveDecisionAnchor(snapshot, request.ParticipantAddress, request.DecisionEpoch)
	if err != nil || anchor["episode_id"] != request.EpisodeID {
		return nil, invalidDecisionSurface()
	}
	definition := "#/$defs/ParticipantDecisionSurfaceEpisodeReadinessAnchorV2Model"
	if order >= 0 {
		definition = "#/$defs/ParticipantDecisionSurfaceBehaviorAnchorV2Model"
		projection := decisionProjection{scope: DecisionExposureScope{ParticipantAddress: request.ParticipantAddress, EpisodeID: request.EpisodeID}, order: order, v2: true}
		if _, historyErr := projection.history(owned, snapshot); historyErr != nil {
			return nil, historyErr
		}
	}
	provenance := []string{}
	for _, ref := range append(slices.Clone(request.ProvenanceRefs), decisionText(anchor, "event_ref")) {
		if !slices.Contains(provenance, ref) {
			provenance = append(provenance, ref)
		}
	}
	anchor["evidence_refs"], anchor["provenance_refs"] = slices.Clone(request.EvidenceRefs), provenance
	raw := rawJSON(anchor)
	owner, err := processorAdmissionOwner()
	if err != nil || owner.CheckModelFragment(decisionSurfaceV2, definition, raw, participantRelationLimits()) != nil {
		return nil, invalidDecisionSurface()
	}
	return raw, nil
}

func decisionAnchorOrder(snapshot binding.RuntimeSnapshotV1, participant string, anchor map[string]any, epoch int64) (int, error) {
	derived, order, err := deriveDecisionAnchor(snapshot, participant, epoch)
	if err != nil {
		return 0, err
	}
	for name, value := range derived {
		if !bytes.Equal(rawJSON(anchor[name]), rawJSON(value)) {
			return 0, invalidDecisionSurface()
		}
	}
	return order, nil
}

// deriveDecisionAnchor gives the anchor identity of the current decision cut and
// the order of its behavior event. A readiness anchor has the order -1.
func deriveDecisionAnchor(snapshot binding.RuntimeSnapshotV1, participant string, epoch int64) (map[string]any, int, error) {
	states, _ := snapshot.ParticipantEpisodeResults.Value()
	state := states[participant]
	episode, _ := state.EpisodeId.Value()
	owner, _ := state.ParticipantAddress.Value()
	status, _ := state.Status.Value()
	sequence, _ := state.SequenceNumber.Value()
	if owner != participant || episode == "" || status != "running" || epoch < 0 {
		return nil, 0, invalidDecisionSurface()
	}
	episodes, _ := snapshot.ParticipantEpisodeHistory.Value()
	lifecycle := episodes[participant]
	histories, _ := snapshot.ParticipantBehaviorHistory.Value()
	if len(lifecycle) == 0 || len(lifecycle) > decisionMaxHistory || len(histories[participant]) > decisionMaxHistory {
		return nil, 0, invalidDecisionSurface()
	}
	start, _ := lifecycle[0].EventType.Value()
	lastRow := lifecycle[len(lifecycle)-1]
	last, _ := lastRow.EventType.Value()
	lastEpisode, _ := lastRow.EpisodeId.Value()
	lastSequence, _ := lastRow.SequenceNumber.Value()
	lastOwner, _ := lastRow.ParticipantAddress.Value()
	if start != "episode_initialized" || lastEpisode != episode || lastSequence != sequence || lastOwner != participant {
		return nil, 0, invalidDecisionSurface()
	}
	anchor := map[string]any{"participant_address": participant, "episode_id": episode, "decision_epoch": epoch}
	if epoch > 0 {
		order, err := deriveBehaviorAnchor(snapshot, participant, episode, epoch, anchor)
		return anchor, order, err
	}
	for _, row := range histories[participant] {
		if id, _ := row.EpisodeId.Value(); id == episode {
			return nil, 0, invalidDecisionSurface()
		}
	}
	if last != "episode_running" {
		return nil, 0, invalidDecisionSurface()
	}
	anchor["anchor_kind"], anchor["event_type"], anchor["episode_sequence_number"] = "episode_readiness", last, sequence
	return anchor, -1, deriveSequenceCut(anchor, lifecycle, "episode", "participant_episode_lifecycle", "control_plane_order")
}

func deriveBehaviorAnchor(snapshot binding.RuntimeSnapshotV1, participant, episode string, epoch int64, anchor map[string]any) (int, error) {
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
	if headKind != termObservationEmitted || observed != epoch {
		return 0, invalidDecisionSurface()
	}
	anchor["anchor_kind"], anchor["event_type"], anchor["action_instance_id"] = "behavior_event", termObservationEmitted, headAction
	return len(current) - 1, deriveSequenceCut(anchor, current, "behavior", "participant_behavior_history", "behavior_history_order")
}

func deriveSequenceCut[T any](anchor map[string]any, rows []T, domain, history, order string) error {
	refs := make([]string, 0, len(rows))
	for _, row := range rows {
		ref, err := participantEventReference(domain, row)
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
	anchor["event_ref"], anchor["state_cut"] = head, cut
	return nil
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
