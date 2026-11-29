package authoring

import (
	"slices"
	"strings"
)

const childInventorySlot = "nodes.runtime.network_detection_engines.rule_sources"

// inventoryScope is a structural variation choice that names runtime records
// of one owner.
type inventoryScope struct{ owner, slot string }

// inventoryScope returns the owner-scoped inventory of a variation path.
func (e *Editor) inventoryScope(path []string) (inventoryScope, bool) {
	for len(path) > 0 && decimal(path[len(path)-1]) {
		path = path[:len(path)-1]
	}
	if len(path) < 5 || path[0] != variationPointsField {
		return inventoryScope{}, false
	}
	target := object(e.entry(variationPointsField, path[1])["target"])
	owner, named := target["owner"].(string)
	if target["kind"] != "structural" || !named {
		return inventoryScope{}, false
	}
	slot := ""
	switch {
	case path[len(path)-1] == termReferences:
		slot, _ = target["slot"].(string)
	case len(path) >= 6 && path[len(path)-2] == "inventory":
		slot = path[len(path)-1]
	}
	if !runtimeInventorySlot(slot) && (slot != childInventorySlot || path[len(path)-1] != termReferences) {
		return inventoryScope{}, false
	}
	return inventoryScope{owner: owner, slot: slot}, true
}

// inventoryCandidates returns the runtime records that a scope may choose.
func (e *Editor) inventoryCandidates(scope inventoryScope) []string {
	var result []string
	if scope.slot == childInventorySlot {
		owner, ok := e.childOwner(scope.owner)
		if !ok {
			return nil
		}
		for address, entry := range e.index.declarations {
			if entry.parent == owner && entry.kind == "network_detection_engines.rule_sources" {
				result = append(result, address)
			}
		}
		return sortedKeys(setOf(result))
	}
	node, ok := e.ownerNode(scope.owner)
	if !ok {
		return nil
	}
	collection := strings.TrimPrefix(scope.slot, "nodes.runtime.")
	for address, entry := range e.index.declarations {
		if len(entry.tokens) == 6 && entry.tokens[0] == nodesSection && entry.tokens[1] == node && entry.tokens[2] == runtimeField && entry.tokens[3] == collection {
			result = append(result, address)
		}
	}
	return sortedKeys(setOf(result))
}

// inventoryAdmits reports whether an address is a choice of the scope.
func (e *Editor) inventoryAdmits(address string, scope inventoryScope) bool {
	return slices.Contains(e.inventoryCandidates(scope), address)
}

func (e *Editor) ownerNode(ref string) (string, bool) {
	name, count := "", 0
	for _, entry := range e.index.aliases[ref] {
		if entry.collisionKind == termNode && len(entry.tokens) == 2 {
			name = entry.tokens[1]
			count++
		}
	}
	return name, count == 1
}

func (e *Editor) childOwner(ref string) (string, bool) {
	owner, count := "", 0
	for address, entry := range e.index.aliases[ref] {
		if len(entry.tokens) == 6 && entry.tokens[0] == nodesSection && entry.tokens[2] == runtimeField && entry.tokens[3] == termNetworkDetectionEngines {
			owner = address
			count++
		}
	}
	return owner, count == 1
}

func setOf(items []string) map[string]bool {
	result := make(map[string]bool, len(items))
	for _, item := range items {
		result[item] = true
	}
	return result
}
