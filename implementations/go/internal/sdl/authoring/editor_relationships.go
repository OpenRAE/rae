package authoring

import (
	"errors"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// relationshipCandidates keeps the relationship field candidates that the
// semantic owners admit. Only the edited relationship changes in a trial; an
// incomplete document applies the endpoint and policy rules only.
func (e *Editor) relationshipCandidates(items []CompletionItem, pointer []string) []CompletionItem {
	if len(pointer) < 3 || pointer[0] != relationshipsField {
		return items
	}
	relationship, ok := object(e.data[relationshipsField])[pointer[1]].(map[string]any)
	if !ok {
		return items
	}
	var baseline map[string]bool
	if e.complete {
		baseline, _ = e.parser.semanticFindings(e.data, e.hints, e.source)
	}
	kept := items[:0:0]
	for _, item := range items {
		if e.candidateAllowed(item, pointer, relationship, baseline) {
			kept = append(kept, item)
		}
	}
	return kept
}

func (e *Editor) candidateAllowed(item CompletionItem, pointer []string, relationship map[string]any, baseline map[string]bool) bool {
	last := pointer[len(pointer)-1]
	if (last == sourceField || last == targetField) && !e.endpointAllowed(item.Detail, last, relationship) {
		return false
	}
	if !e.policyScopeAllowed(item.Detail, pointer, relationship) {
		return false
	}
	if found, ok := e.index.declarations[item.Detail]; !e.complete && ok && len(found.tokens) == 0 {
		return true
	}
	if !e.complete {
		return true
	}
	candidate, decided, allowed := e.candidateData(pointer, item.Label)
	if decided {
		return allowed
	}
	findings, valid := e.parser.semanticFindings(candidate, e.hints, e.source)
	if !valid {
		return false
	}
	for finding := range findings {
		if !baseline[finding] {
			return false
		}
	}
	return true
}

// candidateData returns the document with one relationship field set to the
// candidate, or the decision when no trial is needed.
func (e *Editor) candidateData(pointer []string, label string) (map[string]any, bool, bool) {
	data := object(cloneTree(e.data))
	owner := any(object(object(data[relationshipsField])[pointer[1]]))
	for _, token := range pointer[2 : len(pointer)-1] {
		switch typed := owner.(type) {
		case []any:
			position, ok := listPosition(token)
			if !ok || position >= len(typed) {
				return nil, true, true
			}
			owner = typed[position]
		case map[string]any:
			owner = typed[token]
		default:
			return nil, true, true
		}
	}
	token := pointer[len(pointer)-1]
	switch typed := owner.(type) {
	case []any:
		position, ok := listPosition(token)
		if !ok {
			return nil, true, true
		}
		if position > len(typed) {
			return nil, true, false
		}
		// A list owner is reached only through its parent, so write back below.
		return e.listCandidate(data, pointer, typed, position, label)
	case map[string]any:
		if _, isList := typed[token].([]any); isList {
			typed[token] = []any{label}
		} else {
			typed[token] = label
		}
		return data, false, false
	default:
		return nil, true, true
	}
}

func (e *Editor) listCandidate(data map[string]any, pointer []string, list []any, position int, label string) (map[string]any, bool, bool) {
	if position == len(list) {
		list = append(list, label)
	} else {
		list[position] = label
	}
	parent := any(object(object(data[relationshipsField])[pointer[1]]))
	tokens := pointer[2 : len(pointer)-1]
	for i, token := range tokens {
		mapping, ok := parent.(map[string]any)
		if !ok {
			return nil, true, true
		}
		if i == len(tokens)-1 {
			mapping[token] = list
			return data, false, false
		}
		parent = mapping[token]
	}
	return nil, true, true
}

func listPosition(token string) (int, bool) {
	if !decimal(token) || len(token) > 9 {
		return 0, false
	}
	position, err := strconv.Atoi(token)
	return position, err == nil
}

// semanticFindings returns the semantic finding texts of a document, and
// false when the document does not validate structurally.
func (p *Parser) semanticFindings(value map[string]any, hints map[string][]string, parsed *source.Document) (map[string]bool, bool) {
	encoded, modelData, err := p.construct(object(cloneTree(value)), authoringContract, hints, parsed)
	if err != nil {
		return nil, false
	}
	document := &Document{contract: authoringContract, data: encoded, modelData: modelData, source: parsed, compositionValue: object(cloneTree(value))}
	findings := map[string]bool{}
	_, _, err = p.Validate(document)
	if carrier, ok := errors.AsType[*semanticError](err); ok {
		for _, finding := range carrier.findings {
			findings[finding.Message] = true
		}
	} else if err != nil {
		return nil, false
	}
	return findings, true
}

// endpointAllowed applies the relationship type and node rules of one side.
func (e *Editor) endpointAllowed(address, side string, relationship map[string]any) bool {
	found, ok := e.index.declarations[address]
	if !ok {
		return false
	}
	opposite := targetField
	if side == targetField {
		opposite = sourceField
	}
	peer := ""
	if matches := e.Resolve(text(relationship[opposite]), "eligible:relationship_endpoint"); len(matches) == 1 {
		peer = matches[0]
	}
	kind := relationshipKind(relationship)
	if kind == participantField && peer == address && e.index.declarations[peer].collisionKind == agentsSection {
		return false
	}
	if kind == forestTrustsType && peer == address {
		return false
	}
	return e.nodeEndpointAllowed(found.tokens, side, kind)
}

func (e *Editor) nodeEndpointAllowed(tokens []string, side, kind string) bool {
	if !e.complete || len(tokens) < 2 {
		return true
	}
	node := object(object(e.model[nodesSection])[tokens[1]])
	if (kind == domainControllerType || kind == joinsDomainType) && side == sourceField {
		return node != nil && node[termType] == computeType
	}
	if kind != placedOnCarrierType {
		return true
	}
	if node == nil || node[termType] != computeType {
		return false
	}
	return side != targetField || normalizedEnum(text(node["endpoint_persona"])) == "carrier"
}

// policyScopeAllowed limits participant scope refinements to what the active
// controller states of the selected control specification allow.
func (e *Editor) policyScopeAllowed(address string, pointer []string, relationship map[string]any) bool {
	field := pointer[len(pointer)-1]
	if decimal(field) {
		field = pointer[len(pointer)-2]
	}
	detail, ok := relationship[participantField].(map[string]any)
	if field != scopeRefsField || !ok || !e.complete {
		return true
	}
	specification, found := e.sectionEntry(behaviorSection, text(detail["control_specification_ref"]))
	if !found {
		return true
	}
	control := object(specification["mixed_control"])
	source, sourceOK := e.participantName(text(relationship[sourceField]))
	target, targetOK := e.participantName(text(relationship[targetField]))
	if control == nil || !sourceOK || !targetOK {
		return true
	}
	controlled, controller := target, source
	if detail["kind"] == "delegation" {
		controlled, controller = source, target
	}
	if text(control["participant_ref"]) != controlled {
		return false
	}
	var refs []string
	for _, raw := range object(control["controller_states"]) {
		state := object(raw)
		if text(state["controller_ref"]) == controller && text(state["authority_status"]) == "active" {
			refs = append(refs, stringList(state[scopeRefsField])...)
		}
	}
	return slices.Contains(e.resolveAll(refs, operatingScopeDomain), address)
}

// sectionEntry resolves a section reference by name or qualified name.
func (e *Editor) sectionEntry(section, ref string) (map[string]any, bool) {
	entries := object(e.model[section])
	if entry, ok := entries[ref].(map[string]any); ok {
		return entry, true
	}
	if name, qualified := cutPrefix(ref, section+"."); qualified {
		entry, ok := entries[name].(map[string]any)
		return entry, ok
	}
	return nil, false
}

func (e *Editor) participantName(endpoint string) (string, bool) {
	matches := e.Resolve(endpoint, "eligible:participant_endpoint")
	if len(matches) != 1 {
		return "", false
	}
	found, ok := e.index.declarations[matches[0]]
	if !ok || len(found.tokens) < 2 {
		return "", false
	}
	return found.tokens[1], true
}

func cutPrefix(value, prefix string) (string, bool) {
	if len(value) > len(prefix) && value[:len(prefix)] == prefix {
		return value[len(prefix):], true
	}
	return "", false
}
