package authoring

import (
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// QualifiedSection returns the section of a qualified symbol, or false for a
// bare symbol.
func QualifiedSection(symbol string) (string, bool) {
	parts := strings.Split(symbol, ".")
	if len(parts) < 2 || slices.Contains(parts, "") {
		return "", false
	}
	return parts[0], true
}

// SymbolSpellings returns the spellings that can name the symbol's
// declarations, plus the bare member name of a variation member.
func (e *Editor) SymbolSpellings(symbol string) []string {
	spellings := e.Spellings(symbol)
	parts := strings.Split(symbol, ".")
	if len(parts) >= 4 && parts[0] == variationPointsField && (parts[len(parts)-2] == "alternatives" || parts[len(parts)-2] == "members") {
		if bare := parts[len(parts)-1]; !slices.Contains(spellings, bare) {
			spellings = append(spellings, bare)
		}
	}
	return spellings
}

// Admits reports whether a value at a source path is an occurrence of a
// qualified symbol. A purpose-bearing field admits a value only when it
// resolves to exactly the symbol's declaration; a section-typed field admits
// a spelling within its own section.
func (e *Editor) Admits(symbol string, path []string, mappingKey bool, value string, spellings []string) bool {
	section, qualified := QualifiedSection(symbol)
	if !qualified {
		return slices.Contains(spellings, value)
	}
	address := ""
	if _, ok := e.index.declarations[symbol]; ok {
		address = symbol
	}
	if scope, scoped := e.inventoryScope(path); scoped && (address == "" || !e.inventoryAdmits(address, scope)) {
		return false
	}
	target := e.pathTarget(path, mappingKey)
	if target == operatingScopeDomain {
		candidates := e.Resolve(value, target)
		return address != "" && len(candidates) == 1 && candidates[0] == address
	}
	if _, purposeful := domainPurposes(target); !purposeful || target == "" {
		return target == section && slices.Contains(spellings, value)
	}
	candidates := e.Resolve(value, target)
	return address != "" && len(candidates) == 1 && candidates[0] == address
}

// pathTarget selects the reference domain of a source path, as completion does.
func (e *Editor) pathTarget(path []string, mappingKey bool) string {
	if len(path) < 3 {
		return ""
	}
	if _, scoped := e.inventoryScope(path); scoped {
		return termTargetable
	}
	field := path[len(path)-1]
	if mappingKey || decimal(field) {
		field = path[len(path)-2]
	}
	target := e.parser.editor.fieldTarget(path, field)
	switch {
	case target == "eligible:relationship_endpoint" && len(path) == 3:
		target = domainToken(rawEndpointPurposes(e.entry(relationshipsField, path[1]), path[2]))
	case path[0] == variationPointsField && e.parser.editor.VariationTargets[field] != nil:
		if slot, ok := e.parser.editor.VariationTargets[field][e.variationSlot(path[1])]; ok {
			target = slot
		}
	}
	if target != "" {
		return target
	}
	if path[0] == variationPointsField && field == "members" {
		return variationPointsField
	}
	if len(path) >= 4 && path[len(path)-2] == "success" && field == assertionsSection {
		return field
	}
	return ""
}

// SectionFields returns the scenario section fields in model order.
func (p *Parser) SectionFields() []string { return slices.Clone(p.editor.Sections) }

// Keys returns the keys of the normalized mapping at a path in authored
// order. Keys that shorthand expansion added follow in sorted order.
func (e *Editor) Keys(path []string) []string {
	value, cursor, ok := e.valueAt(path)
	mapping, isMap := value.(map[string]any)
	if !ok || !isMap {
		return nil
	}
	var keys []string
	for _, key := range authoredOrder(cursor) {
		if _, present := mapping[key]; present && !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	for _, key := range sortedKeys(mapping) {
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

// valueAt returns the normalized value and the source cursor at a path.
func (e *Editor) valueAt(path []string) (any, source.View, bool) {
	var value any = e.data
	cursor := source.View{}
	if e.source != nil {
		cursor = e.source.View()
	}
	for _, token := range path {
		switch typed := value.(type) {
		case map[string]any:
			value = typed[token]
		case []any:
			position, ok := listPosition(token)
			if !ok || position >= len(typed) {
				return nil, source.View{}, false
			}
			value = typed[position]
		default:
			return nil, source.View{}, false
		}
		cursor = cursor.Child(token)
	}
	return value, cursor, true
}

// authoredOrder returns the authored keys of a mapping, or the names of a
// list shorthand, in source order.
func authoredOrder(cursor source.View) []string {
	order := cursor.Keys()
	if order != nil {
		return order
	}
	for _, item := range cursor.Elements() {
		if name, scalar := item.Scalar(); scalar || name != "" {
			order = append(order, name)
		}
	}
	return order
}
