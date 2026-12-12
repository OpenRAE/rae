package runtime

import (
	"encoding/json"
	"errors"
	"math"
	"testing"
)

const (
	outcomeParticipant = "participant.behavior.red-agent"
	outcomeEpisode     = "episode-1"
)

func outcomeEventDocument(edit func(event, result map[string]any)) map[string]any {
	result := map[string]any{
		"participant_address": outcomeParticipant, "episode_id": outcomeEpisode, "action_instance_id": "action-1",
		"action_contract_address": "participant.action-contract.probe", "observation_point": "point-1", "status": "succeeded",
	}
	event := map[string]any{
		"participant_address": outcomeParticipant, "episode_id": outcomeEpisode, "event_type": "observation_emitted",
		"action_instance_id": "action-1", "action_contract_address": "participant.action-contract.probe", "action_result": result,
	}
	if edit != nil {
		edit(event, result)
	}
	return event
}

func TestParticipantOutcomeRulesNeedAnObjectWithLocalCriteria(t *testing.T) {
	for name, rule := range map[string]string{
		"not JSON":              "{",
		"null":                  "null",
		"source binding scalar": `{"source_bindings":[7]}`,
		"target binding scalar": `{"target_bindings":["target"]}`,
		"no local outcome":      `{"sources":[]}`,
		"no criteria":           `{"local_outcome":{"category":"goal","criteria":[]}}`,
		"wrong member type":     `{"local_outcome":"goal"}`,
	} {
		if _, _, err := normalizedOutcomeRule(json.RawMessage(rule)); !errors.Is(err, errOutcome) {
			t.Fatalf("%s: error = %v", name, err)
		}
		if _, err := ProjectParticipantOutcome(json.RawMessage(rule), nil, outcomeParticipant, outcomeEpisode, nil); err == nil {
			t.Fatalf("%s: the projection accepted the rule", name)
		}
	}
	if _, err := commitment(math.NaN()); !errors.Is(err, errOutcome) {
		t.Fatalf("an unencodable value has a commitment: %v", err)
	}
}

func TestParticipantOutcomeHistoryEventsMustBindTheParticipantAndAction(t *testing.T) {
	for name, history := range map[string][]json.RawMessage{
		"not JSON":   {json.RawMessage("{")},
		"null event": {json.RawMessage("null")},
		"not object": {json.RawMessage(`["event"]`)},
	} {
		if _, err := ParticipantBehaviorHistoryDigest(history); err == nil {
			t.Fatalf("%s: the history has a digest", name)
		}
		if _, err := ProjectParticipantOutcome(json.RawMessage(`{}`), history, outcomeParticipant, outcomeEpisode, nil); err == nil {
			t.Fatalf("%s: the projection accepted the history", name)
		}
	}
	for name, test := range map[string]struct {
		event map[string]any
		empty bool
	}{
		"foreign participant": {event: outcomeEventDocument(func(event, _ map[string]any) { event["participant_address"] = "participant.behavior.blue-agent" })},
		"foreign result":      {event: outcomeEventDocument(func(_, result map[string]any) { result["episode_id"] = "episode-2" })},
		"other action":        {event: outcomeEventDocument(func(_, result map[string]any) { result["action_instance_id"] = "action-2" })},
		"result wrong type":   {event: outcomeEventDocument(func(event, _ map[string]any) { event["action_result"] = "result" })},
		"other episode":       {event: outcomeEventDocument(func(event, _ map[string]any) { event["episode_id"] = "episode-2" }), empty: true},
		"no result":           {event: outcomeEventDocument(func(event, _ map[string]any) { delete(event, "action_result") }), empty: true},
	} {
		observation, err := outcomeObservationOf(test.event, outcomeParticipant, outcomeEpisode)
		if test.empty != (err == nil && observation == nil) || !test.empty && err == nil {
			t.Fatalf("%s: observation=%v err=%v", name, observation, err)
		}
	}
	twice := []map[string]any{outcomeEventDocument(nil), outcomeEventDocument(func(event, result map[string]any) {
		event["action_instance_id"], result["action_instance_id"] = "action-2", "action-2"
	})}
	if _, err := outcomeObservations(twice, outcomeParticipant, outcomeEpisode); !errors.Is(err, errOutcome) {
		t.Fatalf("two observations at one point were accepted: %v", err)
	}
	observations, err := outcomeObservations(twice[:1], outcomeParticipant, outcomeEpisode)
	if err != nil || len(observations) != 1 || observations[0].ref.ObservationPoint != "point-1" {
		t.Fatalf("one observation was not resolved: %v", err)
	}
}

func TestParticipantOutcomeRevisionsExtendTheirPredecessor(t *testing.T) {
	first := outcomeReport{EventID: "event-1", Revision: 1, Rule: "rule", RuleDigest: "digest", CutLength: 2, Excluded: []string{"point-1"}}
	if requireOutcomePredecessor(first, nil) != nil {
		t.Fatal("the first revision was refused")
	}
	next := first
	next.EventID, next.Revision, next.Predecessor = "event-2", 2, new("event-1")
	if requireOutcomePredecessor(next, &first) != nil {
		t.Fatal("the next revision was refused")
	}
	for name, change := range map[string]func(*outcomeReport){
		"skipped revision":  func(report *outcomeReport) { report.Revision = 3 },
		"other predecessor": func(report *outcomeReport) { report.Predecessor = new("event-9") },
		"no predecessor":    func(report *outcomeReport) { report.Predecessor = nil },
		"other rule":        func(report *outcomeReport) { report.Rule = "other" },
		"shorter cut":       func(report *outcomeReport) { report.CutLength = 1 },
		"exclusion dropped": func(report *outcomeReport) { report.Excluded = nil },
	} {
		changed := next
		change(&changed)
		if !errors.Is(requireOutcomePredecessor(changed, &first), errOutcome) {
			t.Fatalf("%s was accepted", name)
		}
	}
	if !errors.Is(replayOutcomeReport(outcomeReport{CutLength: 3}, nil), errOutcome) {
		t.Fatal("a cut beyond the history was replayed")
	}
	if CheckParticipantOutcomeHistory([]byte("{")) == nil {
		t.Fatal("an unreadable snapshot was accepted")
	}
	if CheckParticipantOutcomeHistory([]byte(`{"participant_behavior_history":{"p":["event"]},"participant_outcome_history":{"p":[]}}`)) == nil {
		t.Fatal("an unreadable behavior history was accepted")
	}
}
