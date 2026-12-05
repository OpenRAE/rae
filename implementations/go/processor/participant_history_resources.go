package processor

import (
	"encoding/json"
	"math/big"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
)

// The constructors in this file read participant facts from free-form
// snapshot entry payloads with the reference conversions. They keep only the
// fields that the reference snapshot check reads.

// textList converts each item of an iterable member to text. A member that
// is not iterable has no items.
func textList(value any) []string {
	items, _ := pyrepr.Items(value)
	result := make([]string, 0, len(items))
	for _, item := range items {
		result = append(result, pyrepr.Str(item))
	}
	return result
}

// mappings returns the object items of a list member.
func mappings(value any) []map[string]any {
	items, _ := value.([]any)
	result := []map[string]any{}
	for _, item := range items {
		if mapping, ok := item.(map[string]any); ok {
			result = append(result, mapping)
		}
	}
	return result
}

// nonTextList returns the items of a list member that is not text or an
// object. Other members have no items.
func nonTextList(value any) []any {
	items, _ := value.([]any)
	return items
}

// stringSet keeps the nonempty strings of a list member.
func stringSet(value any) []string {
	result := []string{}
	for _, item := range nonTextList(value) {
		if text, ok := item.(string); ok && text != "" && !slices.Contains(result, text) {
			result = append(result, text)
		}
	}
	return result
}

func textOr(payload map[string]any, key string) string {
	value, present := payload[key]
	if !present {
		return ""
	}
	return pyrepr.Str(value)
}

// snapshotAction reads an action contract and derives its declarations from
// the authored specification.
func snapshotAction(payload map[string]any) (participantAction, error) {
	spec, _ := payload["spec"].(map[string]any)
	if spec == nil {
		spec = map[string]any{}
	}
	rawSpec, err := json.Marshal(spec)
	if err != nil {
		return participantAction{}, err
	}
	action := participantAction{
		Name: textOr(payload, "name"), Spec: rawSpec, ActionName: textOr(payload, "action_name"), SemanticVersion: textOr(payload, "semantic_version"),
		LifecycleState: textOr(payload, "lifecycle_state"), BehavioralGranularity: textOr(payload, "behavioral_granularity"),
		PreconditionClasses: textList(payload["precondition_classes"]), EffectClasses: textList(payload["effect_classes"]),
		FailureClasses: textList(payload["failure_classes"]), InteractionClasses: textList(payload["interaction_classes"]),
		SharedStateRefs: textList(payload["shared_state_refs"]),
	}
	for _, mapping := range mappings(payload["backend_failure_mappings"]) {
		action.BackendFailureMappings = append(action.BackendFailureMappings, participantFailureMapping{textOr(mapping, "backend_error_code"), textOr(mapping, "failure_class"), textOr(mapping, "diagnostic")})
	}
	action.readDeclarations(spec)
	return action, nil
}

// readDeclarations derives the precondition, effect, temporal and timing
// declarations from the authored specification.
func (output *participantAction) readDeclarations(spec map[string]any) {
	for _, item := range mappings(spec["preconditions"]) {
		if pyrepr.Truthy(item["precondition_id"]) && pyrepr.Truthy(item["precondition_class"]) {
			output.preconditions = append(output.preconditions, participantConditionDeclaration{ID: textOr(item, "precondition_id"), Class: textOr(item, "precondition_class"), SupportRefs: stringSet(item["support_refs"]), EvidenceRefs: stringSet(item["evidence_refs"])})
		}
	}
	for _, item := range mappings(spec["effects"]) {
		if pyrepr.Truthy(item["effect_id"]) && pyrepr.Truthy(item["effect_class"]) {
			output.effects = append(output.effects, participantEffectDeclaration{ID: textOr(item, "effect_id"), Class: textOr(item, "effect_class"), TargetRefs: stringSet(item["target_refs"]), EvidenceRefs: stringSet(item["evidence_refs"])})
		}
	}
	for _, item := range mappings(spec["temporal_contracts"]) {
		if pyrepr.Truthy(item["temporal_id"]) {
			output.temporal = append(output.temporal, snapshotTemporal(item))
		}
	}
	for _, item := range mappings(spec["backend_timing_disclosures"]) {
		if pyrepr.Truthy(item["disclosure_id"]) {
			output.BackendTimingDisclosures = append(output.BackendTimingDisclosures, participantTimingDisclosure{DisclosureID: textOr(item, "disclosure_id")})
		}
	}
}

func snapshotTemporal(item map[string]any) participantTemporalDeclaration {
	declaration := participantTemporalDeclaration{
		ID: textOr(item, "temporal_id"), Domain: textOr(item, "time_domain"), Authority: textOr(item, "clock_authority"),
		EventPoints: textList(item["event_points"]), BackendDisclosureRefs: textList(item["backend_disclosure_refs"]),
	}
	for _, field := range []struct {
		name   string
		target **string
	}{{"reset_boundary", &declaration.Reset}, {"replay_boundary", &declaration.Replay}} {
		if value, present := item[field.name]; present && value != nil {
			text := pyrepr.Str(value)
			*field.target = &text
		}
	}
	return declaration
}

// snapshotBoundary reads an observation boundary. The snapshot carries no
// reference aliases.
func snapshotBoundary(payload map[string]any) (participantBoundary, error) {
	spec, _ := payload["spec"].(map[string]any)
	rawSpec, err := json.Marshal(spec)
	if err != nil {
		return participantBoundary{}, err
	}
	boundary := participantBoundary{
		Name: textOr(payload, "name"), Spec: rawSpec, BoundaryName: textOr(payload, "boundary_name"), ProjectionBasis: textOr(payload, "projection_basis"),
		HiddenRefs: textList(payload["hidden_refs"]), ObservableRefs: textList(payload["observable_refs"]), EvidenceRefs: textList(payload["evidence_refs"]),
		DisclosedRefs: textList(payload["disclosed_refs"]), EvidenceOnlyRefs: textList(payload["evidence_only_refs"]),
		DiscoveredRefs: textList(payload["discovered_refs"]), InferredRefs: textList(payload["inferred_refs"]),
		ConcealedRefs: textList(payload["concealed_refs"]), DeceptiveRefs: textList(payload["deceptive_refs"]),
		RealizedViewDisclosure: textOr(payload, "realized_view_disclosure"), ReferenceAliases: map[string][]string{},
		evidenceSet: map[string]bool{}, hiddenSet: map[string]bool{},
	}
	for _, item := range mappings(payload["view_transitions"]) {
		transition, err := snapshotTransition(item)
		if err != nil {
			return participantBoundary{}, err
		}
		boundary.ViewTransitions = append(boundary.ViewTransitions, transition.raw)
		boundary.transitions = append(boundary.transitions, transition)
	}
	for _, item := range mappings(payload["view_relation_timeline"]) {
		if snapshot, ok := snapshotViewRelation(item); ok {
			boundary.ViewRelationTimeline = append(boundary.ViewRelationTimeline, snapshot)
		}
	}
	for _, ref := range boundary.EvidenceRefs {
		boundary.evidenceSet[ref] = true
	}
	for _, ref := range boundary.HiddenRefs {
		boundary.hiddenSet[ref] = true
	}
	return boundary, nil
}

// snapshotTransition reads one view transition of an observation boundary.
func snapshotTransition(item map[string]any) (compiledViewTransition, error) {
	raw, err := json.Marshal(item)
	if err != nil {
		return compiledViewTransition{}, err
	}
	transition := compiledViewTransition{
		raw: raw, informationRef: stringOr(item, "information_ref"), from: stringOr(item, "from_disposition"), to: stringOr(item, "to_disposition"),
		id: textOr(item, "transition_id"), effectiveFrom: textOr(item, "effective_from"), kind: textOr(item, "transition_kind"),
		eventType: textOr(item, "history_event_type"),
	}
	if instance, ok := item["action_instance_id"].(string); ok {
		transition.actionInstance = instance
	}
	if order, ok := item["effective_order"].(json.Number); ok && pyrepr.IsInteger(order) {
		transition.order = order
		transition.integerOrder, _ = new(big.Int).SetString(order.String(), 10)
	}
	return transition, nil
}

// snapshotViewRelation reads one view-relation timeline item. An item
// without an integer order or a relation mapping is skipped.
func snapshotViewRelation(item map[string]any) (viewSnapshot, bool) {
	order, integral := item["effective_order"].(json.Number)
	relation, mapped := valueOr(item, "view_relation", map[string]any{}).(map[string]any)
	if !integral || !pyrepr.IsInteger(order) || !mapped {
		return viewSnapshot{}, false
	}
	snapshot := viewSnapshot{EffectiveOrder: order, ViewRelation: map[string]string{}}
	for ref, disposition := range relation {
		snapshot.ViewRelation[ref] = pyrepr.Str(disposition)
	}
	return snapshot, true
}

func valueOr(payload map[string]any, key string, fallback any) any {
	if value, present := payload[key]; present {
		return value
	}
	return fallback
}

// stringOr returns a string member, or "" for an absent or other member.
func stringOr(payload map[string]any, key string) string {
	text, _ := payload[key].(string)
	return text
}
