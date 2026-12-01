package authoring

import (
	"encoding/json"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

func shorthands(value map[string]any, hints map[string][]string) error {
	expandSources(value, false, false)
	infrastructure := object(value[infrastructureField])
	for key, item := range infrastructure {
		if _, ok := item.(json.Number); ok || variable(item) {
			infrastructure[key] = map[string]any{countField: item}
		}
	}
	for name, item := range object(value[nodesSection]) {
		if err := nodeShorthands(object(item), name, hints); err != nil {
			return err
		}
	}
	return nil
}
func nodeShorthands(node map[string]any, name string, hints map[string][]string) error {
	roles := object(node["roles"])
	for name, role := range roles {
		if value, ok := role.(string); ok {
			roles[name] = map[string]any{"username": value}
		}
	}
	for _, field := range []string{featuresSection, conditionsSection, injectsSection} {
		if names, ok := node[field].([]any); ok {
			mapped, order, err := namedShorthand(names)
			if err != nil {
				return err
			}
			node[field] = mapped
			hints[jsonpointer.FromTokens([]string{nodesSection, name, field})] = order
		}
	}
	return nil
}
func namedShorthand(names []any) (map[string]any, []string, error) {
	mapped := map[string]any{}
	order := make([]string, 0, len(names))
	for _, raw := range names {
		name, ok := raw.(string)
		if !ok {
			return nil, nil, invalid()
		}
		if _, present := mapped[name]; !present {
			order = append(order, name)
		}
		mapped[name] = ""
	}
	return mapped, order, nil
}
func migrateVM(value map[string]any, document *source.Document, policy, name string) ([]source.Diagnostic, error) {
	for _, raw := range array(object(value["realization"])["constraints"]) {
		if _, present := object(raw)["provenance"]; present {
			return nil, invalid()
		}
	}
	nodes := object(value[nodesSection])
	legacy := legacyVMNodes(nodes, document)
	diagnostics := legacyVMFindings(legacy, document, policy, name)
	if len(legacy) > 0 && policy != termAccept {
		// Strict source reports every legacy node before any migration.
		return nil, &sourceLocatedModelError{cause: invalid(), findings: diagnostics}
	}
	for _, key := range legacy {
		realization, err := vmRealization(value)
		if err != nil {
			return nil, err
		}
		if err = addVMConstraint(realization, "/nodes/"+jsonpointer.EscapeToken(key)); err != nil {
			return nil, err
		}
		object(nodes[key])[termType] = computeType
	}
	return diagnostics, nil
}

// legacyVMNodes returns the authored names of the legacy vm nodes, in source order.
func legacyVMNodes(nodes map[string]any, document *source.Document) []string {
	var legacy []string
	for _, key := range document.View().Child(nodesSection).Keys() {
		if strings.EqualFold(text(object(nodes[key])[termType]), "vm") {
			legacy = append(legacy, key)
		}
	}
	return legacy
}

// legacyVMFindings locates each legacy vm type. Accepted migration reports warnings.
func legacyVMFindings(legacy []string, document *source.Document, policy, name string) []source.Diagnostic {
	severity := "warning"
	if policy != termAccept {
		severity = termError
	}
	diagnostics := make([]source.Diagnostic, 0, len(legacy))
	for _, key := range legacy {
		span, ok := document.View().Child(nodesSection).Child(key).Child(termType).Range()
		if !ok {
			span = source.Range{Start: source.Position{Line: 1, Column: 1}, End: source.Position{Line: 1, Column: 1}}
		}
		diagnostics = append(diagnostics, source.Diagnostic{Code: "sdl.legacy_node_type_vm", Pointer: "/nodes/" + jsonpointer.EscapeToken(key) + "/type", Range: span, Severity: severity, Source: name})
	}
	return diagnostics
}
func vmRealization(value map[string]any) (map[string]any, error) {
	realization := object(value["realization"])
	if realization == nil {
		if _, present := value["realization"]; present {
			return nil, invalid()
		}
		realization = map[string]any{}
		value["realization"] = realization
	}
	if raw, present := realization["constraints"]; present {
		if _, ok := raw.([]any); !ok {
			return nil, invalid()
		}
	}
	return realization, nil
}
func addVMConstraint(realization map[string]any, pointer string) error {
	for _, raw := range array(realization["constraints"]) {
		constraint := object(raw)
		if constraint[fieldPointerField] == pointer && constraint["concern"] == "compute-substrate" && len(array(constraint[namespaceField])) == 0 {
			return invalid()
		}
	}
	realization["constraints"] = append(array(realization["constraints"]), map[string]any{fieldPointerField: pointer, "concern": "compute-substrate", "posture": exactTerm, termDomain: map[string]any{kindField: exactTerm, valueField: "virtual-machine"}, "provenance": "legacy-node-type-vm"})
	return nil
}

// sourceReference reports a section whose source fields are plain
// references, not packages.
func sourceReference(key string) bool {
	switch key {
	case "relationships", "agents", importsField, "runtime":
		return true
	default:
		return false
	}
}

// expandSources expands each package source shorthand, "name", to its
// mapping with any version, outside the sections where source is a reference.
func expandSources(value any, literal, skip bool) {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			expandSources(item, literal, skip)
		}
	case map[string]any:
		for key, item := range typed {
			switch {
			case literal:
				expandSources(item, false, skip)
			case key == sourceField && !skip:
				if name, ok := item.(string); ok {
					typed[key] = map[string]any{nameField: name, versionField: "*"}
				}
			default:
				expandSources(item, source.LiteralKeys(key, item), skip || sourceReference(key))
			}
		}
	}
}
