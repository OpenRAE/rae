package control

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func (p *runtimeOwner) initialMixedComposition(snapshot binding.RuntimeSnapshotV1, operation string) (runtimecontract.ApplyResult, error) {
	installed := p.mixedRuntime
	if installed == nil {
		return runtimecontract.ApplyResult{}, schedulingUnavailable()
	}
	document, err := transportObject(snapshot)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	states, _ := document["mixed_composition_states"].(map[string]any)
	if states[installed.runID] != nil {
		return runtimecontract.ApplyResult{}, provider.ErrConflict
	}
	phaseID, _ := installed.document["initial_phase_id"].(string)
	phases, _ := installed.document["phases"].(map[string]any)
	phase, _ := phases[phaseID].(map[string]any)
	if phase == nil {
		return runtimecontract.ApplyResult{}, invalidTarget()
	}
	event := installed.mixedPhaseFields(phaseID, phase, json.Number("0"))
	event[keyEventID], event["event_kind"] = mixedEventID(operation, "initial"), "phase-activated"
	event[keyDisposition], event[keyOrderRef] = controlCommitted, "order:admitted-initial-phase"
	event[keyEvidenceRefs] = mixedEvidenceReferences(phase)
	for _, field := range []string{"predecessor_event_id", keyAllocationID, keyComponentID, keyEdgeID, keyControlEventRef, keyCrossingEventRef, keyPolicyDecisionRef, keyMappingRef} {
		event[field] = nil
	}
	event["mapping_loss_refs"], event["provenance_refs"] = []string{}, []string{}
	if states == nil {
		states = map[string]any{}
		document["mixed_composition_states"] = states
	}
	histories, _ := document["mixed_composition_history"].(map[string]any)
	if histories == nil {
		histories = map[string]any{}
		document["mixed_composition_history"] = histories
	}
	states[installed.runID] = mixedStateFromEvent(event)
	histories[installed.runID] = []any{event}
	var next binding.RuntimeSnapshotV1
	if err = encodeTo(document, &next); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if _, err = installed.state(next); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	return runtimecontract.ApplyResult{Success: true, Snapshot: next}, nil
}

func (installed *mixedRuntimeInstallation) mixedPhaseFields(phaseID string, phase map[string]any, revision json.Number) map[string]any {
	return map[string]any{keyRunID: installed.runID, keyPlanID: installed.planID, keyPlanEntryID: installed.entryID, keyProfileID: installed.document[keyProfileID], keyProfileDigest: installed.document[keyProfileDigest], keyPhaseID: phaseID, keyPhaseRevision: revision, keyActiveComponentIDs: phase[keyActiveComponentIDs], keyActiveAllocationIDs: phase[keyActiveAllocationIDs], keyActiveEdgeIDs: phase[keyActiveEdgeIDs]}
}

func mixedEvidenceReferences(record map[string]any) []string {
	refs := []string{}
	for _, row := range schedulingObjects(record["evidence_bindings"]) {
		ref, _ := row["evidence_ref"].(string)
		refs = append(refs, ref)
	}
	return refs
}

func mixedStateFromEvent(event map[string]any) map[string]any {
	state := map[string]any{}
	for _, key := range []string{keyRunID, keyPlanID, keyPlanEntryID, keyProfileID, keyProfileDigest, keyPhaseID, keyPhaseRevision, keyActiveComponentIDs, keyActiveAllocationIDs, keyActiveEdgeIDs} {
		state[key] = event[key]
	}
	state["history_head"] = event[keyEventID]
	return state
}

func (installed *mixedRuntimeInstallation) state(snapshot binding.RuntimeSnapshotV1) (map[string]any, error) {
	document, err := transportObject(snapshot)
	if err != nil {
		return nil, err
	}
	if !mixedHistoryValid(document) {
		return nil, provider.ErrConflict
	}
	states, _ := document["mixed_composition_states"].(map[string]any)
	state, _ := states[installed.runID].(map[string]any)
	if state == nil || state[keyPlanID] != installed.planID || state[keyPlanEntryID] != installed.entryID || state[keyProfileID] != installed.document[keyProfileID] || state[keyProfileDigest] != installed.document[keyProfileDigest] {
		return nil, provider.ErrConflict
	}
	phases, _ := installed.document["phases"].(map[string]any)
	phaseID, _ := state[keyPhaseID].(string)
	phase, _ := phases[phaseID].(map[string]any)
	if phase == nil {
		return nil, provider.ErrConflict
	}
	for _, key := range []string{keyActiveComponentIDs, keyActiveAllocationIDs, keyActiveEdgeIDs} {
		if !sameWire(phase[key], state[key]) {
			return nil, provider.ErrConflict
		}
	}
	return state, nil
}

func (installed *mixedRuntimeInstallation) appendEvents(snapshot binding.RuntimeSnapshotV1, events []map[string]any) (binding.RuntimeSnapshotV1, error) {
	if len(events) == 0 {
		return snapshot, provider.ErrConflict
	}
	state, err := installed.state(snapshot)
	if err != nil {
		return snapshot, err
	}
	head, _ := state["history_head"].(string)
	for _, event := range events {
		if event["predecessor_event_id"] != head {
			return snapshot, provider.ErrConflict
		}
		id, _ := event[keyEventID].(string)
		if id == "" {
			return snapshot, provider.ErrConflict
		}
		head = id
	}
	document, err := transportObject(snapshot)
	if err != nil {
		return snapshot, err
	}
	states, _ := document["mixed_composition_states"].(map[string]any)
	histories, _ := document["mixed_composition_history"].(map[string]any)
	rows, _ := histories[installed.runID].([]any)
	for _, event := range events {
		rows = append(rows, event)
	}
	histories[installed.runID] = rows
	states[installed.runID] = mixedStateFromEvent(events[len(events)-1])
	var next binding.RuntimeSnapshotV1
	if err = encodeTo(document, &next); err != nil {
		return snapshot, err
	}
	if _, err = installed.state(next); err != nil {
		return snapshot, err
	}
	return next, nil
}

func mixedHistoryKey(installed *mixedRuntimeInstallation) string {
	return "mixed_composition_history:" + installed.runID
}

// mixedEventID names one composition event of an operation.
func mixedEventID(operation, kind string) string {
	return "composition:" + operation + ":" + kind
}
