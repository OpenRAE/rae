package authoring

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
)

const (
	guestWallClockField = "guest_wall_clock"
	clockRefField       = "clock_ref"
	mappingRefField     = "mapping_ref"
	clocksSection       = "clocks"
	originField         = "origin"
	timeMappingsSection = "time_domain_mappings"
	offsetTicksField    = "offset_ticks"
	unixEpoch           = "unix"
	wallClockKind       = "wall_clock"
	backendAuthority    = "backend"
)

// guestWallClockTargets returns the section that each binding field references.
func guestWallClockTargets() map[string]string {
	return map[string]string{clockRefField: clocksSection, mappingRefField: timeMappingsSection}
}

type guestWallClockBinding struct {
	Clock   string  `json:"clock_ref"`
	Mapping *string `json:"mapping_ref"`
}

func (m *semanticModel) checkGuestWallClocks(c *semanticCollector) {
	selected := map[string]*string{}
	for _, node := range m.nodes {
		var binding *guestWallClockBinding
		raw := fieldValue(fieldValue(m.transport.Nodes)[node.name].GuestWallClock)
		// Construction has already checked the shape of a present binding.
		if len(raw) == 0 || json.Unmarshal(raw, &binding) != nil || binding == nil {
			continue
		}
		field, problem := m.guestWallClockProblem(*binding)
		if problem == "" {
			mapping, known := selected[binding.Clock]
			if !known {
				selected[binding.Clock] = binding.Mapping
			} else if !sameOptionalText(mapping, binding.Mapping) {
				field, problem = mappingRefField, fmt.Sprintf("all nodes following clock '%s' must select the same mapping", binding.Clock)
			}
		}
		if problem == "" {
			continue
		}
		finding := c.finding(semanticOwner{nodesSection, node.name}, fmt.Sprintf("nodes.%s.%s.%s %s", node.name, guestWallClockField, field, problem), termError)
		finding.Pointer = jsonpointer.FromTokens([]string{nodesSection, node.name, guestWallClockField, field})
		c.errors = append(c.errors, finding)
	}
}

// guestWallClockProblem returns the first field that refuses a binding.
func (m *semanticModel) guestWallClockProblem(binding guestWallClockBinding) (string, string) {
	clock, declared := fieldValue(m.transport.Clocks)[binding.Clock]
	if !declared {
		return clockRefField, fmt.Sprintf("'%s' does not reference a declared clock", binding.Clock)
	}
	domain, known := fieldValue(m.transport.TimeDomains)[fieldValue(clock.TimeDomainRef)]
	if known && fieldValue(domain.Epoch) != unixEpoch {
		return clockRefField, fmt.Sprintf("'%s' must use a Unix time domain", binding.Clock)
	}
	if string(fieldValue(clock.AuthorityKind)) == runtimeField {
		return clockRefField, fmt.Sprintf("'%s' has runtime authority, which is unavailable at guest boot", binding.Clock)
	}
	if binding.Mapping == nil {
		return mappingRefField, ""
	}
	return mappingRefField, m.guestWallClockMappingProblem(*binding.Mapping, fieldValue(clock.TimeDomainRef), string(fieldValue(clock.AuthorityKind)))
}

func (m *semanticModel) guestWallClockMappingProblem(name, domain, authority string) string {
	mapping, declared := fieldValue(m.transport.TimeDomainMappings)[name]
	if !declared {
		return fmt.Sprintf("'%s' does not reference a declared time domain mapping", name)
	}
	if authority != backendAuthority {
		return fmt.Sprintf("'%s' requires a clock with backend authority", name)
	}
	source, known := fieldValue(m.transport.TimeDomains)[fieldValue(mapping.SourceDomainRef)]
	if fieldValue(mapping.TargetDomainRef) != domain || known && string(fieldValue(source.Kind)) != wallClockKind {
		return fmt.Sprintf("'%s' must map from a Unix wall clock domain to the selected clock's domain", name)
	}
	return ""
}

func sameOptionalText(left, right *string) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

// timeMappingOffsetMessages checks each bound offset before substitution, so a
// refusal names the variable and not only the concrete field. Variable
// resolution has already refused a value outside the portable numeric domain.
func timeMappingOffsetMessages(value map[string]any, order map[string][]string, values map[string]any) []string {
	messages := []string{}
	mappings := object(value[timeMappingsSection])
	for _, name := range orderedKeys(mappings, order["/"+timeMappingsSection]) {
		token, isText := object(mappings[name])[offsetTicksField].(string)
		if !isText || !variable(token) {
			continue
		}
		reference := token[2 : len(token)-1]
		offset, bound := values[reference]
		if !bound {
			continue
		}
		path := fmt.Sprintf("%s.%s.%s", timeMappingsSection, name, offsetTicksField)
		if !variableType(offset, integerType) {
			messages = append(messages, fmt.Sprintf("%s requires an integer from variable '%s'.", path, reference))
		}
	}
	return messages
}

// variableIdentity gives the module namespace parts of a variable without the
// private symbol marker.
func variableIdentity(name string) []string {
	return slices.DeleteFunc(strings.Split(name, "."), func(part string) bool { return part == privateSegment })
}

func variableReference(name string) []any {
	parts := variableIdentity(name)
	result := make([]any, len(parts))
	for i, part := range parts {
		result[i] = part
	}
	return result
}

// placeImportedBindings moves each qualified root binding to the import record
// that owns its namespace. The record keeps the local parameter name.
func placeImportedBindings(provenance map[string]any) error {
	root, imported := []any{}, map[string][]any{}
	for _, raw := range array(provenance[termBindings]) {
		binding := object(raw)
		parts := array(binding[variationParameterKind])
		if len(parts) < 2 {
			root = append(root, raw)
			continue
		}
		namespace := parameterIdentity(stringItems(parts[:len(parts)-1]))
		local := map[string]any{variationParameterKind: parts[len(parts)-1:], originField: binding["origin"], valueField: binding[valueField]}
		imported[namespace] = append(imported[namespace], local)
	}
	records := []any{}
	for _, raw := range array(provenance[importsField]) {
		record := object(raw)
		namespace := parameterIdentity(stringItems(array(record[namespaceField])))
		if rows := imported[namespace]; len(rows) != 0 {
			record = maps.Clone(record)
			record[termBindings] = slices.Concat(array(record[termBindings]), rows)
			delete(imported, namespace)
		}
		records = append(records, record)
	}
	if len(imported) != 0 {
		return instantiationRefusal("A qualified variable binding has no matching import provenance.")
	}
	provenance[termBindings], provenance[importsField] = root, records
	return nil
}
