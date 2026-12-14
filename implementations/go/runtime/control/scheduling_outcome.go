package control

import (
	"fmt"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

func schedulingOutcomeHistory(before, after binding.RuntimeSnapshotV1, input runtimecontract.ParticipantActionInput, episode string, outcome map[string]any) bool {
	prior, _ := before.ParticipantBehaviorHistory.Value()
	histories, _ := after.ParticipantBehaviorHistory.Value()
	old, events := prior[input.ParticipantAddress], histories[input.ParticipantAddress]
	if len(events) != len(old)+3 {
		return false
	}
	expectedTemporal := []map[string]any{}
	for _, fragment := range input.TemporalContexts {
		document, err := transportObject(fragment.Document())
		if err != nil {
			return false
		}
		normalizeSchedulingTemporalContext(document)
		expectedTemporal = append(expectedTemporal, document)
	}
	for i, kind := range []string{eventActionAttempted, "state_transition_recorded", "observation_emitted"} {
		event, err := transportObject(events[len(old)+i])
		if err != nil || !outcomeEventMatches(event, kind, input, episode, expectedTemporal) {
			return false
		}
		if i == 0 && !attemptProvenanceMatches(event, input) {
			return false
		}
		if i == 2 && !observedOutcomeMatches(event, input, outcome) {
			return false
		}
	}
	return true
}

// outcomeEventMatches checks the kind, identity and temporal contexts of one
// appended behavior event.
func outcomeEventMatches(event map[string]any, kind string, input runtimecontract.ParticipantActionInput, episode string, expectedTemporal []map[string]any) bool {
	if event[keyEventType] != kind || event[keyParticipantAddress] != input.ParticipantAddress || event[keyEpisodeID] != episode || event[keyActionInstanceID] != input.ActionInstanceID || event[keyActionContractAddress] != input.ActionContractAddress {
		return false
	}
	temporal := schedulingObjects(event["temporal_contexts"])
	if temporal == nil {
		temporal = []map[string]any{}
	}
	for _, context := range temporal {
		normalizeSchedulingTemporalContext(context)
	}
	return sameWire(temporal, expectedTemporal)
}

// attemptProvenanceMatches checks that the attempt names the selected implementation.
func attemptProvenanceMatches(event map[string]any, input runtimecontract.ParticipantActionInput) bool {
	selection, _ := input.ImplementationSelection.Document().(map[string]any)
	identity, _ := selection["implementation_identity"].(map[string]any)
	actor := fmt.Sprintf("participant-implementation:%s@%s", identity["name"], identity["version"])
	return event["actor_provenance"] == actor
}

// observedOutcomeMatches checks that the terminal observation carries the
// action outcome at the observation boundary of the input.
func observedOutcomeMatches(event map[string]any, input runtimecontract.ParticipantActionInput, outcome map[string]any) bool {
	observed, ok := event["action_result"].(map[string]any)
	if !ok || event[keyObservationBoundaryAddress] != input.ObservationBoundaryAddress || event["observation_status"] != observationTerminal {
		return false
	}
	expected, err := transportObject(outcome)
	if err != nil {
		return false
	}
	normalizeSchedulingActionOutcome(observed)
	normalizeSchedulingActionOutcome(expected)
	return sameWire(withoutDefaults("result", observed), withoutDefaults("result", expected))
}

func normalizeSchedulingTemporalContext(document map[string]any) {
	if _, present := document[keyBackendDisclosureRefs]; !present {
		document[keyBackendDisclosureRefs] = []any{}
	}
	for _, key := range []string{keyResetBoundary, keyReplayBoundary} {
		if _, present := document[key]; !present {
			document[key] = nil
		}
	}
}

func normalizeSchedulingActionOutcome(outcome map[string]any) {
	if _, present := outcome["failure_class"]; !present {
		outcome["failure_class"] = nil
	}
	for _, key := range []string{"preconditions", keyEffects, "observations", "resource_measurements", keyEvidenceRefs, keyDiagnostics} {
		if _, present := outcome[key]; !present {
			outcome[key] = []any{}
		}
	}
	if emptyOmitted("result", "temporal_evidence", outcome["temporal_evidence"]) {
		delete(outcome, "temporal_evidence")
	}
}
