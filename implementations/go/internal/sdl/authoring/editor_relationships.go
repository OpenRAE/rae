package authoring

import (
	"slices"
	"strconv"
)

// relationshipCandidates keeps the relationship field candidates that the
// semantic owners admit. Only the edited relationship changes in a trial. An
// incomplete document runs its rules and trials on the entries that validate
// alone, as the reference does with its partial scenario.
func (e *Editor) relationshipCandidates(items []CompletionItem, pointer []string) []CompletionItem {
	if len(pointer) < 3 || pointer[0] != relationshipsField {
		return items
	}
	relationship, ok := object(e.data[relationshipsField])[pointer[1]].(map[string]any)
	if !ok {
		return items
	}
	kept := items[:0:0]
	for _, item := range items {
		if e.candidateAllowed(item, pointer, relationship) {
			kept = append(kept, item)
		}
	}
	return kept
}

func (e *Editor) candidateAllowed(item CompletionItem, pointer []string, relationship map[string]any) bool {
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
	if e.trial == nil {
		return true
	}
	candidate, decided, allowed := e.candidateData(pointer, item.Label)
	if decided {
		return allowed
	}
	findings, valid := e.candidateFindings(candidate, pointer[1])
	if !valid {
		return false
	}
	baseline := e.trialBaseline().findings
	for finding := range findings {
		if !baseline[finding] {
			return false
		}
	}
	return true
}

// candidateData returns the trial data with one relationship field set to the
// candidate, or the decision when no trial is needed. A relationship that is
// not in the trial data is an incomplete field, so it admits the candidate.
func (e *Editor) candidateData(pointer []string, label string) (map[string]any, bool, bool) {
	data := object(cloneTree(e.trial))
	relationship, ok := object(data[relationshipsField])[pointer[1]].(map[string]any)
	if !ok {
		return nil, true, true
	}
	owner, found := fieldOwner(relationship, pointer[2:len(pointer)-1])
	if !found {
		return nil, true, true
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

// fieldOwner walks from a relationship to the owner of the edited field. An
// owner that is not there is an incomplete field.
func fieldOwner(relationship map[string]any, tokens []string) (any, bool) {
	owner := any(relationship)
	for _, token := range tokens {
		switch typed := owner.(type) {
		case []any:
			position, ok := listPosition(token)
			if !ok || position >= len(typed) {
				return nil, false
			}
			owner = typed[position]
		case map[string]any:
			owner = typed[token]
		default:
			return nil, false
		}
	}
	return owner, true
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
	return e.nodeEndpointAllowed(found.tokens, side, kind, peer)
}

// nodeEndpointAllowed applies the node attribute rules of topology and carrier
// placement to a candidate node. They need the typed nodes of the trial model.
func (e *Editor) nodeEndpointAllowed(tokens []string, side, kind, peer string) bool {
	if e.trial == nil || len(tokens) < 2 {
		return true
	}
	name := tokens[1]
	node := object(object(e.model[nodesSection])[name])
	if (kind == domainControllerType || kind == joinsDomainType) && side == sourceField {
		return node != nil && node[termType] == computeType
	}
	if kind != placedOnCarrierType {
		return true
	}
	if !placementNodeAllowed(node, side) {
		return false
	}
	found, ok := e.index.declarations[peer]
	if !ok || found.collisionKind != termNode || len(found.tokens) < 2 {
		return true
	}
	source, target := name, found.tokens[1]
	if side == targetField {
		source, target = target, name
	}
	return e.placementContextAllowed(source, target)
}

// placementNodeAllowed is the compute and carrier rule of placement validation.
func placementNodeAllowed(node map[string]any, side string) bool {
	if node == nil || node[termType] != computeType {
		return false
	}
	return side != targetField || normalizedEnum(text(node["endpoint_persona"])) == "carrier"
}

// placementContextAllowed applies the placement bindings of semantic
// validation to one candidate placement with known endpoints.
func (e *Editor) placementContextAllowed(source, target string) bool {
	if source == target || !placementNodeAllowed(object(object(e.model[nodesSection])[target]), targetField) {
		return false
	}
	cells := e.nodeCells()
	left, right := cells[source], cells[target]
	return left == "" || right == "" || left == right
}

// nodeCells maps each node to its deployment cell. A node that a later cell
// also lists keeps its first cell, as the cell index of validation does.
func (e *Editor) nodeCells() map[string]string {
	cells := map[string]string{}
	entries := object(e.model[deploymentCellsField])
	for _, cell := range e.Keys([]string{deploymentCellsField}) {
		for _, ref := range stringList(object(entries[cell])["node_refs"]) {
			node, ok := e.sectionName(nodesSection, ref)
			if _, placed := cells[node]; ok && !placed {
				cells[node] = cell
			}
		}
	}
	return cells
}

// policyScopeAllowed limits participant scope refinements to what the active
// controller states of the selected control specification allow.
func (e *Editor) policyScopeAllowed(address string, pointer []string, relationship map[string]any) bool {
	field := pointer[len(pointer)-1]
	if decimal(field) {
		field = pointer[len(pointer)-2]
	}
	detail, ok := relationship[participantField].(map[string]any)
	if field != scopeRefsField || !ok || e.trial == nil {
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
	name, ok := e.sectionName(section, ref)
	if !ok {
		return nil, false
	}
	entry, ok := object(e.model[section])[name].(map[string]any)
	return entry, ok
}

// sectionName resolves a section reference by name or qualified name to the
// name of a model entry.
func (e *Editor) sectionName(section, ref string) (string, bool) {
	entries := object(e.model[section])
	if _, ok := entries[ref]; ok {
		return ref, true
	}
	if name, qualified := cutPrefix(ref, section+"."); qualified {
		if _, ok := entries[name]; ok {
			return name, true
		}
	}
	return "", false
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
