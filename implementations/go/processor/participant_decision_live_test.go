package processor

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestParticipantDecisionProjectionUsesObservationsAtTheCurrentEpoch(t *testing.T) {
	surface, _, resolver := projectedDecisionFixture(t)
	snapshot, anchor := advanceDecisionFixtureToObservation(t, surface, resolver)
	var request binding.ParticipantDecisionSurfaceV2
	if err := json.Unmarshal(rawJSON(surface), &request); err != nil {
		t.Fatal(err)
	}
	where, _ := decisionChild(surface, "participant_view")["action_entries"].([]any)
	entry, _ := where[0].(map[string]any)
	model := decisionFixtureModel(decisionText(entry, "selection_shape_ref"))
	owner, err := processorAdmissionOwner()
	if err != nil {
		t.Fatal(err)
	}
	got, err := ProjectParticipantDecisionSurfaceV2(t.Context(), owner, model, snapshot, request, resolver)
	if err != nil {
		t.Fatal(err)
	}
	participantView, _ := got.ParticipantView.Value()
	if epoch, _ := participantView.DecisionEpoch.Value(); epoch.String() != "2" {
		t.Fatalf("projection returned decision epoch %v", epoch)
	}
	anchor["action_instance_id"] = "attempt-1"
	if decodeErr := json.Unmarshal(rawJSON(surface), &request); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if _, projectionErr := ProjectParticipantDecisionSurfaceV2(t.Context(), owner, model, snapshot, request, resolver); projectionErr == nil {
		t.Fatal("the current epoch accepted an anchor at the previous observation")
	}
}

func advanceDecisionFixtureToObservation(t *testing.T, surface map[string]any, resolver decisionFixtureAuthority) (binding.RuntimeSnapshotV1, map[string]any) {
	t.Helper()
	snapshot, history := observationAnchorHistory(t)
	history = liveDecisionBehaviorHistory(t, &snapshot, history)
	anchor := observedDecisionCut(t, decisionFixtureParticipant, history, "attempt-2", 2)
	anchor["evidence_refs"], anchor["provenance_refs"] = []any{"evidence.episode-running"}, []any{"provenance.runtime-control-plane", anchor["event_ref"]}
	view, assurance := decisionChild(surface, "participant_view"), decisionChild(surface, "assurance")
	view["decision_epoch"], view["observation_point"] = json.Number("2"), "participant-observation:"+decisionFixtureParticipant+":episode-1:attempt-2"
	assurance["derivation_anchor"], assurance["decision_epoch"] = anchor, json.Number("2")
	provenance, _ := assurance["provenance_refs"].([]any)
	assurance["provenance_refs"] = append(provenance, anchor["event_ref"])
	updateObservedExposureCut(t, assurance, anchor, resolver)
	return snapshot, anchor
}

func liveDecisionBehaviorHistory(t *testing.T, snapshot *binding.RuntimeSnapshotV1, source []json.RawMessage) []json.RawMessage {
	t.Helper()
	history := make([]json.RawMessage, 0, len(source)+2)
	for _, raw := range source {
		row, err := decisionObject(raw)
		if err != nil {
			t.Fatal(err)
		}
		if row["event_type"] == termObservationEmitted {
			delete(row, "details")
			transition := maps.Clone(row)
			delete(transition, "observation_boundary_address")
			delete(transition, "observation_status")
			transition["event_type"], transition["state_transition_kind"] = termStateTransitionRecorded, "status-updated"
			history = append(history, rawJSON(transition))
		}
		history = append(history, rawJSON(row))
	}
	if err := json.Unmarshal(rawJSON(map[string]any{decisionFixtureParticipant: history}), &snapshot.ParticipantBehaviorHistory); err != nil {
		t.Fatal(err)
	}
	return history
}

func updateObservedExposureCut(t *testing.T, assurance, anchor map[string]any, resolver decisionFixtureAuthority) {
	t.Helper()
	cut := decisionChild(anchor, "state_cut")["cut_ref"]
	bindings, _ := assurance["exposure_bindings"].([]any)
	for _, raw := range bindings {
		row, _ := raw.(map[string]any)
		row["decision_epoch"], row["decision_cut_ref"] = json.Number("2"), cut
		item := decisionText(row, "item_ref")
		if _, ok := resolver.items[item]; !ok {
			t.Fatalf("a reference item did not have exposure authority: %s", item)
		}
		resolver.items[item] = rawJSON(row)
	}
}
