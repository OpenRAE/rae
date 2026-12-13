package control

import (
	"encoding/json"
	"slices"
)

const (
	maxMixedHistoryEvents = 4096
	mixedPhaseActivated   = "phase-activated"
	mixedPhaseTransition  = "phase-transition"
	mixedLifecycleAttempt = "lifecycle-attempt"
	mixedDeliveryStage    = "delivery"
	mixedObservationStage = "observation"
)

func mixedActionFactKinds() []string {
	return []string{"decision", "attempt", "result", mixedDeliveryStage, mixedObservationStage, "weakening"}
}

func mixedLifecycleFactKinds() []string {
	return []string{"lifecycle-decision", mixedLifecycleAttempt, "lifecycle-result"}
}

func mixedIdentityKeys() []string {
	return []string{keyPlanID, keyPlanEntryID, keyProfileID, keyProfileDigest}
}

func mixedMembershipKeys() []string {
	return []string{keyPhaseRevision, keyPhaseID, keyActiveComponentIDs, keyActiveAllocationIDs, keyActiveEdgeIDs}
}

func mixedStateFoldKeys() []string {
	return []string{keyRunID, keyPlanID, keyPlanEntryID, keyProfileID, keyProfileDigest, keyPhaseID, keyPhaseRevision, keyActiveComponentIDs, keyActiveAllocationIDs, keyActiveEdgeIDs}
}

// mixedHistoryValid reports whether every composition state of a snapshot
// document folds from a valid, bounded event chain with the same run
// identity. It applies the rules of the Python mixed runtime history.
func mixedHistoryValid(document map[string]any) bool {
	states, _ := document["mixed_composition_states"].(map[string]any)
	histories, _ := document["mixed_composition_history"].(map[string]any)
	if len(states) != len(histories) {
		return false
	}
	for runID, state := range states {
		rows, found := histories[runID].([]any)
		if !found || len(rows) == 0 || len(rows) > maxMixedHistoryEvents {
			return false
		}
		record, _ := state.(map[string]any)
		chain := schedulingObjects(rows)
		if record == nil || len(chain) != len(rows) || !mixedChainValid(runID, record, chain) {
			return false
		}
	}
	return true
}

func mixedChainValid(runID string, state map[string]any, chain []map[string]any) bool {
	if state[keyRunID] != runID || chain[0]["event_kind"] != mixedPhaseActivated {
		return false
	}
	seen := map[any]bool{}
	for index, event := range chain {
		if event[keyRunID] != runID || seen[event[keyEventID]] || !mixedEventValid(event) {
			return false
		}
		seen[event[keyEventID]] = true
		if index > 0 && !mixedTransitionValid(chain[index-1], event) {
			return false
		}
	}
	last := chain[len(chain)-1]
	for _, key := range mixedStateFoldKeys() {
		if !sameWire(state[key], last[key]) {
			return false
		}
	}
	return state["history_head"] == last[keyEventID]
}

func mixedTransitionValid(previous, current map[string]any) bool {
	if current["predecessor_event_id"] != previous[keyEventID] {
		return false
	}
	for _, key := range mixedIdentityKeys() {
		if !sameWire(current[key], previous[key]) {
			return false
		}
	}
	if current["event_kind"] == mixedPhaseTransition {
		before, beforeOK := mixedRevision(previous)
		after, afterOK := mixedRevision(current)
		return beforeOK && afterOK && after == before+1
	}
	for _, key := range mixedMembershipKeys() {
		if !sameWire(current[key], previous[key]) {
			return false
		}
	}
	return true
}

func mixedRevision(event map[string]any) (int64, bool) {
	number, _ := event[keyPhaseRevision].(json.Number)
	value, err := number.Int64()
	return value, err == nil && value >= 0
}

// mixedEventValid applies the model rules of one composition event:
// unique membership, chain position, coordination identity and mapping
// identity.
func mixedEventValid(event map[string]any) bool {
	for _, key := range []string{keyActiveComponentIDs, keyActiveAllocationIDs, keyActiveEdgeIDs} {
		if !uniqueStrings(event[key]) {
			return false
		}
	}
	return mixedPositionValid(event) && mixedCoordinationValid(event) && mixedMappingValid(event)
}

func uniqueStrings(value any) bool {
	items, _ := value.([]any)
	seen := make(map[any]bool, len(items))
	for _, item := range items {
		if seen[item] {
			return false
		}
		seen[item] = true
	}
	return true
}

func mixedPositionValid(event map[string]any) bool {
	predecessor := event["predecessor_event_id"]
	if event["event_kind"] != mixedPhaseActivated {
		return predecessor != nil
	}
	revision, ok := mixedRevision(event)
	return ok && revision == 0 && predecessor == nil
}

func mixedCoordinationValid(event map[string]any) bool {
	action := []string{keyAllocationID, keyComponentID, keyControlEventRef, keyCrossingEventRef, keyPolicyDecisionRef}
	lifecycle := []string{keyAllocationID, keyComponentID, keyControlEventRef}
	kind, _ := event["event_kind"].(string)
	switch {
	case slices.Contains(mixedActionFactKinds(), kind):
		return allPresent(event, action)
	case slices.Contains(mixedLifecycleFactKinds(), kind):
		return allPresent(event, lifecycle) && event[keyCrossingEventRef] == nil && event[keyPolicyDecisionRef] == nil
	case kind == "failure":
		if event[keyCrossingEventRef] != nil || event[keyPolicyDecisionRef] != nil {
			return allPresent(event, action)
		}
		if event[keyAllocationID] != nil || event[keyComponentID] != nil {
			return allPresent(event, lifecycle)
		}
	}
	return true
}

func allPresent(event map[string]any, keys []string) bool {
	return !slices.ContainsFunc(keys, func(key string) bool { return event[key] == nil })
}

func mixedMappingValid(event map[string]any) bool {
	losses, _ := event["mapping_loss_refs"].([]any)
	if event[keyEdgeID] == nil && (event[keyMappingRef] != nil || len(losses) > 0) {
		return false
	}
	if event[keyEdgeID] != nil && event[keyMappingRef] == nil {
		return false
	}
	return event["event_kind"] != "weakening" || len(losses) > 0
}
