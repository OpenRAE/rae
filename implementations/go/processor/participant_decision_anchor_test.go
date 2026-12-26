package processor

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestParticipantDecisionAnchorRequiresTheActiveObservation(t *testing.T) {
	snapshot, history := observationAnchorHistory(t)
	scope := decisionFixtureParticipant
	anchors := []map[string]any{
		observedDecisionCut(t, scope, history[:2], "attempt-1", 1),
		observedDecisionCut(t, scope, history[:4], "attempt-2", 2),
	}
	if order, err := ParticipantDecisionAnchorOrder(snapshot, scope, rawJSON(anchors[1]), 2); err != nil || order != 3 {
		t.Fatalf("active observation anchor had order %d: %v", order, err)
	}
	for _, test := range []struct {
		name   string
		anchor map[string]any
		epoch  int64
	}{
		{"previous observation", anchors[0], 1},
		{"incorrect epoch", anchors[1], 3},
		{"missing history predecessor", observedDecisionCut(t, scope, history[1:4], "attempt-2", 2), 2},
		{"wrong action instance", observedDecisionCut(t, scope, history[:4], "attempt-1", 2), 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := ParticipantDecisionAnchorOrder(snapshot, scope, rawJSON(test.anchor), test.epoch); err == nil {
				t.Fatal("accepted a different observation cut")
			}
		})
	}
}

func TestParticipantDecisionReadinessEndsWhenBehaviorHistoryStarts(t *testing.T) {
	surface, ready, _ := projectedDecisionFixture(t)
	anchor := rawJSON(decisionChild(decisionChild(surface, "assurance"), "derivation_anchor"))
	if order, err := ParticipantDecisionAnchorOrder(ready, decisionFixtureParticipant, anchor, 0); err != nil || order != -1 {
		t.Fatalf("valid readiness cut was refused at order %d: %v", order, err)
	}
	active, raw := observationAnchorHistory(t)
	history := map[string][]json.RawMessage{decisionFixtureParticipant: raw[:1]}
	if err := json.Unmarshal(rawJSON(history), &active.ParticipantBehaviorHistory); err != nil {
		t.Fatal(err)
	}
	if _, err := ParticipantDecisionAnchorOrder(active, decisionFixtureParticipant, anchor, 0); err == nil {
		t.Fatal("an episode with an action attempt reused its readiness cut")
	}
	for len(history[decisionFixtureParticipant]) <= decisionMaxHistory {
		history[decisionFixtureParticipant] = append(history[decisionFixtureParticipant], raw[0])
	}
	if err := json.Unmarshal(rawJSON(history), &active.ParticipantBehaviorHistory); err != nil {
		t.Fatal(err)
	}
	if _, err := ParticipantDecisionAnchorOrder(active, decisionFixtureParticipant, anchor, 0); err == nil {
		t.Fatal("an oversized participant history supplied an anchor")
	}
}

func observationAnchorHistory(t *testing.T) (binding.RuntimeSnapshotV1, []json.RawMessage) {
	t.Helper()
	raw, err := os.ReadFile("../contract/admission/testdata/participant-decision-runtime-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Snapshot binding.RuntimeSnapshotV1 `json:"snapshot"`
	}
	if decodeErr := json.Unmarshal(raw, &fixture); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	behavior := historicalExposureHistory(t, "evidence.delivery")
	streams, _ := behavior.ParticipantBehaviorHistory.Value()
	first := streams[decisionFixtureParticipant]
	template, err := decisionObject(rawJSON(first[1]))
	if err != nil {
		t.Fatal(err)
	}
	template["action_instance_id"] = "attempt-2"
	history := make([]json.RawMessage, 0, len(first)+1)
	for _, entry := range first {
		history = append(history, rawJSON(entry))
	}
	history = append(history, rawJSON(template))
	if err := json.Unmarshal(rawJSON(map[string]any{decisionFixtureParticipant: history}), &fixture.Snapshot.ParticipantBehaviorHistory); err != nil {
		t.Fatal(err)
	}
	return fixture.Snapshot, history
}

func observedDecisionCut(t *testing.T, participant string, rows []json.RawMessage, action string, epoch int) map[string]any {
	t.Helper()
	refs := make([]string, 0, len(rows))
	for _, row := range rows {
		ref, err := participantEventReference("behavior", row)
		if err != nil {
			t.Fatal(err)
		}
		refs = append(refs, ref)
	}
	head := refs[len(refs)-1]
	cut := map[string]any{"cut_kind": "sequence_prefix", "history_domain": "participant_behavior_history",
		"order_model": "behavior_history_order", "anchor_event_ref": head, "anchor_order": len(refs) - 1,
		"history_prefix_length": len(refs), "predecessor_event_refs": refs[:len(refs)-1]}
	ref, err := decisionEventReference("state-cut", cut)
	if err != nil {
		t.Fatal(err)
	}
	cut["cut_ref"] = ref
	return map[string]any{"anchor_kind": "behavior_event", "event_type": termObservationEmitted, "participant_address": participant,
		"episode_id": "episode-1", "action_instance_id": action, "decision_epoch": epoch, "event_ref": head, "state_cut": cut}
}
