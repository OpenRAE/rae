package runtime

import (
	"encoding/json"
	"maps"
)

const (
	modelCarrier      = "carrier"
	modelContext      = "context"
	modelBinding      = "binding"
	modelCoordinate   = "coordinate"
	modelCoverage     = "coverage"
	modelProof        = "proof"
	modelAssessment   = "assessment"
	modelResult       = "result"
	modelPrecondition = "precondition"
	modelEffect       = "effect"

	memberEvidenceRefs     = "evidence_refs"
	memberEvidence         = "evidence"
	memberEffects          = "effects"
	memberPreconditions    = "preconditions"
	memberDiagnostics      = "diagnostics"
	memberTemporalEvidence = "temporal_evidence"
	memberStart            = "start"
	memberEnd              = "end"
)

// modelShape names the published defaults of one participant model, the
// members that its full projection holds as null, the member that it omits
// when empty, and its nested models.
type modelShape struct {
	defaults  map[string]any
	nulls     []string
	omitEmpty string
	children  map[string]string
}

// participantModel returns the shape of one published participant model.
// The published models omit defaults on the wire. Their full projection
// holds every default except the members that it omits when empty or null.
func participantModel(name string) modelShape {
	switch name {
	case modelCarrier:
		return modelShape{defaults: map[string]any{"backend_disclosure_refs": []any{}}, nulls: []string{"reset_boundary", "replay_boundary"},
			children: map[string]string{"shared_time": modelContext}}
	case modelContext:
		return modelShape{nulls: []string{"bound_start"},
			children: map[string]string{modelBinding: modelBinding, "submitted_at": modelCoordinate, "bound_start": modelCoordinate, "bound_end": modelCoordinate}}
	case modelBinding:
		return modelShape{defaults: map[string]any{"profile": "participant-shared-time/v1", "backend_disclosure_refs": []any{}},
			children: map[string]string{memberStart: modelCoordinate, memberEnd: modelCoordinate}}
	case modelCoordinate:
		return modelShape{defaults: map[string]any{"segment": json.Number("0"), "microstep": json.Number("0")}}
	case modelCoverage:
		return modelShape{children: map[string]string{memberStart: modelCoordinate, memberEnd: modelCoordinate}}
	case modelProof:
		return modelShape{defaults: map[string]any{"evidence_mode": "event", modelCoverage: []any{}}, nulls: []string{"event_point", modelCoordinate, "condition_precondition_id"},
			children: map[string]string{modelContext: modelContext, modelCoordinate: modelCoordinate, modelCoverage: modelCoverage}}
	case modelAssessment:
		return modelShape{defaults: map[string]any{memberEvidence: []any{}}, children: map[string]string{modelContext: modelContext, memberEvidence: modelProof}}
	case modelResult:
		return modelShape{defaults: map[string]any{memberPreconditions: []any{}, memberEffects: []any{}, "observations": []any{}, "resource_measurements": []any{},
			memberEvidenceRefs: []any{}, memberDiagnostics: []any{}}, nulls: []string{"failure_class"}, omitEmpty: memberTemporalEvidence,
			children: map[string]string{memberPreconditions: modelPrecondition, memberEffects: modelEffect, memberTemporalEvidence: modelProof}}
	case modelPrecondition:
		return modelShape{defaults: map[string]any{"support_refs": []any{}, memberEvidenceRefs: []any{}, memberDiagnostics: []any{}}}
	case modelEffect:
		return modelShape{defaults: map[string]any{"target_refs": []any{}, memberEvidenceRefs: []any{}, memberDiagnostics: []any{}}}
	default:
		return modelShape{}
	}
}

// ParticipantModelOmitsEmpty reports whether the full projection of the named
// participant model omits the member when it is null or an empty list.
func ParticipantModelOmitsEmpty(model, key string, member any) bool {
	items, list := member.([]any)
	return participantModel(model).omitEmpty == key && (member == nil || list && len(items) == 0)
}

// ParticipantModelWireForm returns the wire form of one value of the named participant
// model: it omits absent members and members equal to their published
// default. The model names are carrier, context, binding, coordinate,
// coverage, proof, assessment, result, precondition and effect.
func ParticipantModelWireForm(model string, value any) any {
	switch typed := value.(type) {
	case []any:
		items := make([]any, len(typed))
		for i, item := range typed {
			items[i] = ParticipantModelWireForm(model, item)
		}
		return items
	case map[string]any:
		shape := participantModel(model)
		result := map[string]any{}
		for key, member := range typed {
			if fallback, known := shape.defaults[key]; member == nil || known && sameJSON(member, fallback) || ParticipantModelOmitsEmpty(model, key, member) {
				continue
			}
			if child := shape.children[key]; child != "" {
				member = ParticipantModelWireForm(child, member)
			}
			result[key] = member
		}
		return result
	default:
		return value
	}
}

// modelDefaults returns the full projection of one value of the named
// participant model.
func modelDefaults(model string, value any) any {
	switch typed := value.(type) {
	case []any:
		items := make([]any, len(typed))
		for i, item := range typed {
			items[i] = modelDefaults(model, item)
		}
		return items
	case map[string]any:
		return objectDefaults(model, typed)
	default:
		return value
	}
}

// objectDefaults returns the full projection of one object of the named
// participant model.
func objectDefaults(model string, value map[string]any) map[string]any {
	shape := participantModel(model)
	result := maps.Clone(value)
	for key, fallback := range shape.defaults {
		if _, present := result[key]; !present {
			result[key] = fallback
		}
	}
	for _, key := range shape.nulls {
		if _, present := result[key]; !present {
			result[key] = nil
		}
	}
	for key, member := range result {
		if ParticipantModelOmitsEmpty(model, key, member) {
			delete(result, key)
		} else if child := shape.children[key]; child != "" && member != nil {
			result[key] = modelDefaults(child, member)
		}
	}
	return result
}

func sameJSON(left, right any) bool {
	a, leftErr := json.Marshal(left)
	b, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && string(a) == string(b)
}

// NormalizeParticipantBehaviorEvent fills the reference model defaults of one
// participant behavior history event in place. Members with a conditional
// omission keep that omission. The result is the event form that history
// digests read.
func NormalizeParticipantBehaviorEvent(event map[string]any) {
	for _, key := range []string{"action_contract_address", "observation_boundary_address", "observation_status", "actor_provenance", "lifecycle_phase",
		"phase_realization", "admission_disposition", "operation_ref", "operation_state", "state_transition_kind", "post_state_digest",
		"joint_action_set_id", "realized_order", "interaction_class", "interaction_ref", "action_result", "activity_provenance"} {
		if _, exists := event[key]; !exists {
			event[key] = nil
		}
	}
	for _, key := range []string{"shared_state_refs", "attribution_edges", "outcome_interpretations", "temporal_contexts"} {
		if _, exists := event[key]; !exists {
			event[key] = []any{}
		}
	}
	details, _ := event["details"].(map[string]any)
	if details == nil {
		details = map[string]any{}
		event["details"] = details
	}
	for _, key := range []string{"disclosed_refs", memberEvidenceRefs, "visible_refs"} {
		if _, exists := details[key]; !exists {
			details[key] = []any{}
		}
	}
	if outcome, ok := event["action_result"].(map[string]any); ok {
		event["action_result"] = modelDefaults(modelResult, outcome)
	}
	if contexts, ok := event["temporal_contexts"].([]any); ok {
		event["temporal_contexts"] = modelDefaults(modelCarrier, contexts)
	}
	if assessments, ok := event["temporal_assessments"].([]any); ok {
		event["temporal_assessments"] = modelDefaults(modelAssessment, assessments)
	}
}
