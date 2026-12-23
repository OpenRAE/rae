package authoring

import (
	"slices"
	"strings"
)

// The participant-relationship refinements that validation keeps within what
// the endpoints hold: field, endpoint sides, participant field and purpose.
type endpointBound struct {
	sides   []string
	field   string
	purpose string
}

var endpointBounds = map[string]endpointBound{ //nolint:gochecknoglobals // A fixed table.
	scopeRefsField:         {sides: []string{sourceField, targetField}, field: "operating_scope", purpose: operatingScopeDomain},
	"authority_basis_refs": {sides: []string{sourceField}, field: "authority_anchors", purpose: authorityAnchorDomain},
}

// Complete returns the completion context and candidates for a pointer, before
// prefix filtering.
func (e *Editor) Complete(pointer []string) (string, []CompletionItem) {
	reference := pointer
	if len(pointer) > 0 && decimal(pointer[len(pointer)-1]) {
		reference = pointer[:len(pointer)-1]
	}
	if target := e.completionTarget(reference); target != "" {
		return "reference:" + target, e.referenceCompletions(target, reference, pointer)
	}
	if len(pointer) == 1 && e.parser.editor.SectionFields[pointer[0]] != nil {
		return "section:" + pointer[0], e.fieldItems(pointer[0])
	}
	if len(pointer) <= 1 {
		return "top-level", e.topLevelItems()
	}
	return "section:" + pointer[0], e.fieldItems(pointer[0])
}

// referenceCompletions returns the candidates of a reference field. An
// inventory reference offers only inventory addresses.
func (e *Editor) referenceCompletions(target string, reference, pointer []string) []CompletionItem {
	if scope, ok := e.inventoryScope(reference); ok {
		var items []CompletionItem
		for _, address := range e.inventoryCandidates(scope) {
			items = append(items, referenceItem(address, address))
		}
		return items
	}
	return e.relationshipCandidates(e.referenceItems(target, reference), pointer)
}

// topLevelItems offers each scenario field that the document does not hold.
func (e *Editor) topLevelItems() []CompletionItem {
	var items []CompletionItem
	for _, key := range e.parser.editor.TopLevelKeys {
		if _, present := e.data[key]; !present {
			items = append(items, CompletionItem{Label: key, Kind: "field", Detail: "top-level SDL key", InsertText: key + ": "})
		}
	}
	return items
}

func (e *Editor) fieldItems(section string) []CompletionItem {
	var items []CompletionItem
	for _, field := range e.parser.editor.SectionFields[section] {
		items = append(items, CompletionItem{Label: field, Kind: "field", Detail: section + " field", InsertText: field + ": "})
	}
	return items
}

func referenceItem(label, detail string) CompletionItem {
	return CompletionItem{Label: label, Kind: "reference", Detail: detail, InsertText: label}
}

func sortItems(items []CompletionItem) []CompletionItem {
	slices.SortStableFunc(items, func(a, b CompletionItem) int {
		if c := strings.Compare(a.Detail, b.Detail); c != 0 {
			return c
		}
		return strings.Compare(a.Label, b.Label)
	})
	return items
}

func decimal(token string) bool {
	if token == "" {
		return false
	}
	for _, r := range token {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// fieldTarget selects the field-purpose domain that completion and
// navigation share.
func (t editorTables) fieldTarget(path []string, field string) string {
	if len(path) >= 6 && path[0] == behaviorSection && path[2] == participantInjectDeliveriesField && path[4] == "control" && field == "evidence_refs" {
		return termTargetable
	}
	if len(path) == 4 && path[0] == nodesSection && path[2] == guestWallClockField {
		return guestWallClockTargets()[field]
	}
	target := t.FieldTargets[path[0]][field]
	switch target {
	case "derived:controller_authority_anchors":
		return authorityAnchorDomain
	case "derived:behavior-and-controller-scope":
		return "eligible:authority_scope"
	}
	return target
}

func (e *Editor) completionTarget(pointer []string) string {
	if len(pointer) < 3 {
		return ""
	}
	if _, ok := e.inventoryScope(pointer); ok {
		return termTargetable
	}
	last := pointer[len(pointer)-1]
	target := e.parser.editor.fieldTarget(pointer, last)
	switch {
	case target == "eligible:relationship_endpoint" && len(pointer) == 3:
		target = domainToken(rawEndpointPurposes(e.entry(relationshipsField, pointer[1]), pointer[2]))
	case pointer[0] == variationPointsField && e.parser.editor.VariationTargets[last] != nil:
		if slot, ok := e.parser.editor.VariationTargets[last][e.variationSlot(pointer[1])]; ok {
			target = slot
		}
	case target == "" && len(pointer) >= 4 && pointer[len(pointer)-2] == "success" && last == "conditions":
		target = "conditions"
	}
	return target
}

func (e *Editor) entry(section, name string) map[string]any {
	return object(object(e.data[section])[name])
}

// variationSlot returns the authored target slot of a variation point, even
// in an incomplete document.
func (e *Editor) variationSlot(name string) string {
	slot, _ := object(e.entry(variationPointsField, name)["target"])["slot"].(string)
	return slot
}

func (e *Editor) referenceItems(target string, pointer []string) []CompletionItem {
	if target == operatingScopeDomain {
		return e.operatingItems(pointer)
	}
	if purposes, ok := domainPurposes(target); ok {
		return e.purposeItems(purposes, target, pointer)
	}
	if target == "workflow_steps" {
		return e.workflowStepItems()
	}
	var items []CompletionItem
	for name := range object(e.data[target]) {
		if _, indexed := e.index.declarations[target+"."+name]; e.complete && !indexed {
			continue
		}
		items = append(items, referenceItem(name, target+"."+name))
	}
	return sortItems(items)
}

// purposeItems offers one preferred spelling per eligible declaration. A
// bare label is offered only when no other declaration in the purposes'
// resolution domain shares it.
func (e *Editor) purposeItems(purposes []semanticPurpose, target string, pointer []string) []CompletionItem {
	aliases := map[string][]string{}
	for alias := range e.index.aliases {
		if candidates := e.Resolve(alias, target); len(candidates) > 0 {
			aliases[alias] = candidates
		}
	}
	held, bounded := e.held(pointer)
	var items []CompletionItem
	for _, address := range sortedKeys(e.index.declarations) {
		if !eligibleReference(e.index.declarations[address], purposes) || bounded && !slices.Contains(held, address) {
			continue
		}
		items = append(items, referenceItem(preferredSpelling(aliases, address), address))
	}
	return sortItems(items)
}

func (e *Editor) operatingItems(pointer []string) []CompletionItem {
	if e.operating == nil {
		return nil
	}
	aliases := map[string][]string{}
	addresses := map[string]bool{}
	for alias, candidates := range e.operating.aliases {
		aliases[alias] = sortedKeys(candidates)
		for address := range candidates {
			addresses[address] = true
		}
	}
	held, bounded := e.held(pointer)
	var items []CompletionItem
	for _, address := range sortedKeys(addresses) {
		if bounded && !slices.Contains(held, address) {
			continue
		}
		items = append(items, referenceItem(preferredSpelling(aliases, address), address))
	}
	return sortItems(items)
}

// preferredSpelling returns the shortest alias that names only the address.
func preferredSpelling(aliases map[string][]string, address string) string {
	best := address
	for alias, candidates := range aliases {
		if len(candidates) != 1 || candidates[0] != address {
			continue
		}
		if spellingLess(alias, best) {
			best = alias
		}
	}
	return best
}

func spellingLess(a, b string) bool {
	if da, db := strings.Count(a, "."), strings.Count(b, "."); da != db {
		return da < db
	}
	if len([]rune(a)) != len([]rune(b)) {
		return len([]rune(a)) < len([]rune(b))
	}
	return a < b
}

func (e *Editor) workflowStepItems() []CompletionItem {
	var items []CompletionItem
	for workflow, raw := range object(e.data[workflowsSection]) {
		for step := range object(object(raw)["steps"]) {
			items = append(items, referenceItem(step, workflowsSection+"."+workflow+".steps."+step))
		}
	}
	slices.SortStableFunc(items, func(a, b CompletionItem) int { return strings.Compare(a.Detail, b.Detail) })
	return items
}

// held returns what a bounded refinement may name, as validation requires.
func (e *Editor) held(pointer []string) ([]string, bool) {
	if !e.complete || len(pointer) == 0 {
		return nil, false
	}
	if pointer[0] == behaviorSection {
		return e.controllerStateHeld(pointer)
	}
	return e.endpointHeld(pointer)
}

// endpointHeld intersects what each participant endpoint's own field holds.
// An endpoint that names no single participant, or holds a parameter, bounds
// nothing.
func (e *Editor) endpointHeld(pointer []string) ([]string, bool) {
	bound, ok := endpointBounds[pointer[len(pointer)-1]]
	if !ok || pointer[0] != relationshipsField {
		return nil, false
	}
	relationship := object(object(e.model[relationshipsField])[pointer[1]])
	if relationship == nil || relationship[participantField] == nil {
		return nil, false
	}
	var held []string
	bounded := false
	for _, side := range bound.sides {
		refs, single := e.participantField(text(relationship[side]), bound.field)
		if !single || slices.ContainsFunc(refs, func(ref string) bool { return variable(ref) }) {
			continue
		}
		own := e.resolveAll(refs, bound.purpose)
		if !bounded {
			held, bounded = own, true
			continue
		}
		held = intersect(held, own)
	}
	return held, bounded
}

func (e *Editor) participantField(endpoint, field string) ([]string, bool) {
	candidates := e.Resolve(endpoint, "eligible:participant_endpoint")
	if len(candidates) != 1 {
		return nil, false
	}
	found, ok := e.index.declarations[candidates[0]]
	if !ok || len(found.tokens) < 2 {
		return nil, false
	}
	return stringList(object(object(e.model[agentsSection])[found.tokens[1]])[field]), true
}

// controllerStateHeld applies the controller's authority and the
// owner/controller scope intersection.
func (e *Editor) controllerStateHeld(pointer []string) ([]string, bool) {
	if len(pointer) != 6 || pointer[2] != "mixed_control" || pointer[3] != "controller_states" {
		return nil, false
	}
	owner := object(object(e.model[behaviorSection])[pointer[1]])
	control := object(owner["mixed_control"])
	state := object(object(control["controller_states"])[pointer[4]])
	if state == nil {
		return nil, false
	}
	controllerRef := text(state["controller_ref"])
	if controllerRef == "self" {
		controllerRef = text(control["participant_ref"])
	}
	controller := object(object(e.model[agentsSection])[controllerRef])
	if controller == nil {
		return nil, false
	}
	switch pointer[5] {
	case "authority_basis_refs":
		return e.resolveAll(stringList(controller["authority_anchors"]), authorityAnchorDomain), true
	case scopeRefsField:
		ownerScope := e.resolveAll(stringList(owner["authority_scope_refs"]), "eligible:authority_scope")
		return intersect(ownerScope, e.resolveAll(stringList(controller["operating_scope"]), operatingScopeDomain)), true
	}
	return nil, false
}

func (e *Editor) resolveAll(refs []string, domain string) []string {
	seen := map[string]bool{}
	for _, ref := range refs {
		for _, address := range e.Resolve(ref, domain) {
			seen[address] = true
		}
	}
	return sortedKeys(seen)
}

func intersect(a, b []string) []string {
	var result []string
	for _, item := range a {
		if slices.Contains(b, item) {
			result = append(result, item)
		}
	}
	return result
}

func stringList(value any) []string {
	var result []string
	for _, item := range array(value) {
		if s, ok := item.(string); ok {
			result = append(result, s)
		}
	}
	return result
}
