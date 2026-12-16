package main

import "encoding/json"

// The provider case uses the ordinary action model and the existing reusable
// handoff declaration in one source document. Compilation and public binding
// admission establish authority; no compiled payload or private owner is edited.
func observerProviderSource(input observerInput) ([]byte, error) {
	var source, controls map[string]any
	if err := observerDecode(input.Scenario, &source); err != nil {
		return nil, err
	}
	if err := observerDecode(input.ControlScenario, &controls); err != nil {
		return nil, err
	}
	specs := observerObject(source["behavior_specifications"])
	target := observerObject(specs["red-scan-behavior"])
	declarations := observerObject(controls["behavior_specifications"])
	handoff := observerObject(declarations["red-briefing"])
	if target == nil || handoff == nil || handoff["mixed_control"] == nil {
		return nil, errObservation
	}
	target["behavior_mode"], target["mixed_control"] = "mixed-control", handoff["mixed_control"]
	target["authority_scope_refs"] = handoff["authority_scope_refs"]
	agents := observerObject(source["agents"])
	sourceAgents := observerObject(controls["agents"])
	supervisor := observerObject(sourceAgents["supervisor-agent"])
	entities := observerObject(source["entities"])
	sourceEntities := observerObject(controls["entities"])
	if agents == nil || supervisor == nil || entities == nil || sourceEntities["blue-team"] == nil {
		return nil, errObservation
	}
	agents["supervisor-agent"] = supervisor
	entities["blue-team"] = sourceEntities["blue-team"]
	return json.Marshal(source)
}
