package authoring

import (
	"regexp"

	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
)

var variableTokens = regexp.MustCompile(`\$\{((?:(?:[a-z0-9][a-z0-9_-]{0,63}|__private)\.)*[a-z0-9][a-z0-9_-]{0,63})\}`)

// VariableNames returns unique token names in first-occurrence order.
// It recognizes the authoring grammar without resolving or substituting names.
func VariableNames(value string) []string { return semanticVariableNames(value) }

type referenceFields struct{ path, fields []string }

func authoredReferenceFields() []referenceFields {
	return []referenceFields{
		{[]string{behaviorSection, "*"}, []string{participantRefsField, actionRefsField, boundaryRefsField, outcomeRefsField, authorityScopeRefsField}},
		{[]string{agentsSection, "*"}, []string{"affiliations", termActions, boundariesSection, "starting_accounts", "allowed_subnets", "starting_assertions", "authority_anchors", "operating_scope"}},
		{[]string{agentsSection, "*", "initial_knowledge"}, []string{"hosts", "subnets", servicesField, accountsSection}},
		{[]string{agentsSection, "*", "interactive_access", "*"}, []string{targetRefField, "account_ref"}},
		{[]string{agentsSection, "*", controlContextField, "*"}, []string{declarationRefField}},
		{[]string{behaviorSection, "*", controlContextField, "*"}, []string{declarationRefField}},
		{[]string{behaviorSection, "*", toolAffordancesField, "*"}, []string{participantRefsField, actionRefsField, boundaryRefsField, toolRefField}},
		{[]string{behaviorSection, "*", participantInjectDeliveriesField, "*"}, []string{termParticipantRef, "inject_ref", "observation_boundary_ref", "source_item_ref", "result_item_ref", "controller_ref", "temporal_constraint_refs", evidenceRequirementRefsField, "control_authority_scope_refs", "control_evidence_refs"}},
		{[]string{behaviorSection, "*", participantInjectDeliveriesField, "*", "occurrence"}, []string{"event_ref", "script_ref", "story_ref"}},
	}
}
func authoredReferences(value, generated any) error {
	for _, rule := range authoredReferenceFields() {
		if err := referenceRecords(value, generated, rule.path, rule.fields, nil); err != nil {
			return err
		}
	}
	return nil
}

// referenceRecords refuses an authored reference to a private member. The
// refusal names the field; a declaration reference is a portable identifier.
func referenceRecords(value, generated any, path, fields, at []string) error {
	current, baseline := object(value), object(generated)
	if len(path) == 0 {
		for _, name := range fields {
			if privateReferenceAllowed(current[name], baseline[name]) {
				continue
			}
			refusal := &modelError{path: jsonpointer.FromTokens(appendPath(at, name)), cause: invalid()}
			if name == declarationRefField {
				refusal.code = identifierInvalidCode
			}
			return refusal
		}
		return nil
	}
	if path[0] != "*" {
		return referenceRecords(current[path[0]], baseline[path[0]], path[1:], fields, appendPath(at, path[0]))
	}
	for _, key := range sortedKeys(current) {
		if err := referenceRecords(current[key], baseline[key], path[1:], fields, appendPath(at, key)); err != nil {
			return err
		}
	}
	return nil
}
func privateReferenceAllowed(value, baseline any) bool {
	switch v := value.(type) {
	case string:
		return !slices.Contains(strings.Split(v, "."), privateSegment) || v == baseline
	case []any:
		previous := array(baseline)
		for i, child := range v {
			var generated any
			if i < len(previous) {
				generated = previous[i]
			}
			if !privateReferenceAllowed(child, generated) {
				return false
			}
		}
	}
	return true
}
func containsVariable(value any) bool {
	switch v := value.(type) {
	case string:
		return variableTokens.MatchString(v)
	case []any:
		return slices.ContainsFunc(v, containsVariable)
	case ordered:
		return slices.ContainsFunc(v, func(item field) bool { return containsVariable(item.value) })
	case map[string]any:
		for _, child := range v {
			if containsVariable(child) {
				return true
			}
		}
	}
	return false
}
