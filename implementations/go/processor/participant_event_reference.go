package processor

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
)

const (
	eventFieldEvidence      = "evidence"
	eventFieldStart         = "start"
	eventFieldEnd           = "end"
	eventFieldEvidenceRefs  = "evidence_refs"
	eventFieldDiagnostics   = "diagnostics"
	eventFieldResetBoundary = "reset_boundary"
	eventFieldPreconditions = "preconditions"
	eventFieldEffects       = "effects"
)

// eventShape states how one part of a history event enters its reference.
// The reference covers the complete event, so a missing optional member and
// its explicit default have the same reference.
type eventShape struct {
	nulls, lists []string              // Members that are always present.
	sparse       []string              // Members that are absent when they are null or empty.
	excluded     []string              // Published members that the reference does not cover.
	defaults     map[string]any        // Members that are absent when they have this value.
	children     map[string]eventShape // Shapes of nested objects or lists of objects.
}

func behaviorEventShape() eventShape {
	coordinate := eventShape{defaults: map[string]any{"segment": json.Number("0"), "microstep": json.Number("0")}}
	execution := eventShape{sparse: []string{"bound_start"}, children: map[string]eventShape{
		"bound_start": coordinate, "bound_end": coordinate,
		"binding": {
			sparse:   []string{"backend_disclosure_refs", "condition_precondition_id", "observation_boundary_address", eventFieldStart},
			defaults: map[string]any{"profile": "participant-shared-time/v1"},
			children: map[string]eventShape{eventFieldStart: coordinate, eventFieldEnd: coordinate},
		},
	}}
	evidence := eventShape{
		sparse:   []string{"condition_precondition_id", "coordinate", "coverage", "event_point"},
		defaults: map[string]any{"evidence_mode": "event"},
		children: map[string]eventShape{"context": execution, "coordinate": coordinate,
			"coverage": {children: map[string]eventShape{eventFieldStart: coordinate, eventFieldEnd: coordinate}}},
	}
	return eventShape{
		nulls: []string{"action_contract_address", "observation_boundary_address", "observation_status", "actor_provenance", "lifecycle_phase",
			"phase_realization", "admission_disposition", "operation_ref", "operation_state", "state_transition_kind", "post_state_digest",
			"joint_action_set_id", "realized_order", "interaction_class", "interaction_ref", "action_result"},
		lists:    []string{"shared_state_refs", "attribution_edges", "outcome_interpretations", "temporal_contexts"},
		sparse:   []string{"temporal_assessments"},
		excluded: []string{"activity_provenance", "invocation_tool_context"},
		children: map[string]eventShape{
			"details": {sparse: []string{termVisibleRefs, termDisclosedRefs, eventFieldEvidenceRefs}},
			"action_result": {
				nulls: []string{"failure_class"}, lists: []string{eventFieldPreconditions, eventFieldEffects, "observations", eventFieldEvidenceRefs, eventFieldDiagnostics},
				sparse: []string{"temporal_evidence", "resource_measurements"},
				children: map[string]eventShape{
					eventFieldPreconditions: {lists: []string{"support_refs", eventFieldEvidenceRefs, eventFieldDiagnostics}},
					eventFieldEffects:       {lists: []string{"target_refs", eventFieldEvidenceRefs, eventFieldDiagnostics}},
					"temporal_evidence":     evidence,
				},
			},
			"attribution_edges": {nulls: []string{"interpretation_rule_ref"}, children: map[string]eventShape{"ordering_basis": {lists: []string{"ordered_event_refs"}}}},
			"outcome_interpretations": {lists: []string{eventFieldDiagnostics}, children: map[string]eventShape{
				"source_bindings": {lists: []string{eventFieldEvidenceRefs, "provenance_refs", eventFieldDiagnostics}},
				"target_bindings": {nulls: []string{"governance_ref"}, lists: []string{eventFieldDiagnostics}},
			}},
			"temporal_contexts": {nulls: []string{eventFieldResetBoundary, "replay_boundary"}, lists: []string{"backend_disclosure_refs"},
				sparse: []string{"shared_time"}, children: map[string]eventShape{"shared_time": execution}},
			"temporal_assessments": {sparse: []string{eventFieldEvidence}, children: map[string]eventShape{"context": execution, eventFieldEvidence: evidence}},
		},
	}
}

func episodeEventShape() eventShape {
	return eventShape{nulls: []string{"terminal_reason", "control_action"}}
}

func (shape eventShape) apply(source map[string]any) map[string]any {
	document := shape.completed(source)
	maps.DeleteFunc(document, shape.omits)
	for name, child := range shape.children {
		switch value := document[name].(type) {
		case map[string]any:
			document[name] = child.apply(value)
		case []any:
			document[name] = child.applyRows(value)
		}
	}
	return document
}

func (shape eventShape) completed(source map[string]any) map[string]any {
	document := maps.Clone(source)
	for _, name := range shape.nulls {
		if _, present := document[name]; !present {
			document[name] = nil
		}
	}
	for _, name := range shape.lists {
		if document[name] == nil {
			document[name] = []any{}
		}
	}
	return document
}

func (shape eventShape) omits(name string, value any) bool {
	if slices.Contains(shape.excluded, name) {
		return true
	}
	if fallback, known := shape.defaults[name]; known && value == fallback {
		return true
	}
	list, isList := value.([]any)
	return slices.Contains(shape.sparse, name) && (value == nil || isList && len(list) == 0)
}

func (shape eventShape) applyRows(rows []any) []any {
	result := make([]any, len(rows))
	for index, row := range rows {
		result[index] = row
		if object, ok := row.(map[string]any); ok {
			result[index] = shape.apply(object)
		}
	}
	return result
}

// participantEventReference identifies one event of a decision cut by its complete content.
func participantEventReference(domain string, event any) (string, error) {
	document, err := decisionObject(rawJSON(event))
	if err != nil {
		return "", err
	}
	shape := episodeEventShape()
	if domain == "behavior" {
		shape = behaviorEventShape()
	}
	document = shape.apply(document)
	if document["details"] == nil {
		document["details"] = map[string]any{}
	}
	return decisionEventReference(domain, document)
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
