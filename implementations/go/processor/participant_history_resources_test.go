package processor

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestSnapshotActionReadsTheDeclarationsOfItsSpecification(t *testing.T) {
	payload := map[string]any{
		"name": "probe", "action_name": "probe",
		"spec": map[string]any{
			"preconditions": []any{
				map[string]any{"precondition_id": "ready", "precondition_class": "state", "support_refs": []any{"a", "a", "", 3, "b"}, "evidence_refs": "text"},
				map[string]any{"precondition_id": "", "precondition_class": "state"},
			},
			"effects": []any{
				map[string]any{"effect_id": "changed", "effect_class": "state", "target_refs": []any{"target"}},
				map[string]any{"effect_id": "changed"},
			},
			"temporal_contracts": []any{
				map[string]any{"temporal_id": "window", "time_domain": "scenario_time", "clock_authority": "time.clock.c", "event_points": []any{"submit"}, "reset_boundary": "segment", "replay_boundary": nil},
				map[string]any{"temporal_id": ""},
			},
			"backend_timing_disclosures": []any{map[string]any{"disclosure_id": "latency"}, map[string]any{}, "text"},
		},
	}
	action, err := snapshotAction(payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(action.preconditions) != 1 || !slices.Equal(action.preconditions[0].SupportRefs, []string{"a", "b"}) || len(action.preconditions[0].EvidenceRefs) != 0 {
		t.Fatalf("preconditions = %+v", action.preconditions)
	}
	if len(action.effects) != 1 || !slices.Equal(action.effects[0].TargetRefs, []string{"target"}) {
		t.Fatalf("effects = %+v", action.effects)
	}
	if len(action.temporal) != 1 {
		t.Fatalf("temporal = %+v", action.temporal)
	}
	temporal := action.temporal[0]
	if temporal.Reset == nil || *temporal.Reset != "segment" || temporal.Replay != nil || temporal.Domain != "scenario_time" {
		t.Fatalf("temporal = %+v", temporal)
	}
	if len(action.BackendTimingDisclosures) != 1 || action.BackendTimingDisclosures[0].DisclosureID != "latency" {
		t.Fatalf("disclosures = %+v", action.BackendTimingDisclosures)
	}
}

func TestParticipantEpisodeTerminalNamesEachTerminalEvent(t *testing.T) {
	for event, want := range map[string]string{"episode_completed": "completed", "episode_timed_out": "timed_out", "episode_truncated": "truncated", "episode_interrupted": "interrupted", "episode_started": ""} {
		if got := participantEpisodeTerminal(event); got != want {
			t.Fatalf("participantEpisodeTerminal(%s) = %q, want %q", event, got, want)
		}
	}
}

func TestParticipantResultMeasurementsNeedDistinctBudgetStates(t *testing.T) {
	for raw, want := range map[string]bool{
		`{"resource_measurements":[{"budget_state_ref":"a"},{"budget_state_ref":"b"}]}`: true,
		`{"resource_measurements":[{"budget_state_ref":"a"},{"budget_state_ref":"a"}]}`: false,
		`{"resource_measurements":[{"budget_state_ref":""}]}`:                           false,
	} {
		var result participantActionResult
		if err := json.Unmarshal([]byte(raw), &result); err != nil {
			t.Fatal(err)
		}
		if result.resourceMeasurementsValid() != want {
			t.Fatalf("%s valid = %v, want %v", raw, !want, want)
		}
	}
}

func TestAutonomousConcurrencyNeedsBoundedSupportAndALimit(t *testing.T) {
	four := json.Number("4")
	if gaps := autonomousConcurrencyGaps("2", autonomousCapabilities{SupportsBoundedConcurrency: true, MaxConcurrentActions: &four}); len(gaps) != 0 {
		t.Fatalf("supported concurrency has gaps %v", gaps)
	}
	if gaps := autonomousConcurrencyGaps("2", autonomousCapabilities{}); len(gaps) != 2 || !strings.HasSuffix(gaps[1], "None") {
		t.Fatalf("unsupported concurrency gaps = %v", gaps)
	}
	if gaps := autonomousConcurrencyGaps("5", autonomousCapabilities{SupportsBoundedConcurrency: true, MaxConcurrentActions: &four}); len(gaps) != 1 || !strings.HasSuffix(gaps[0], "4") {
		t.Fatalf("concurrency above the limit gaps = %v", gaps)
	}
}
