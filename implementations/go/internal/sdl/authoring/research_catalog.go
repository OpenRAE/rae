package authoring

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

// ResearchCatalog exposes the model facts used by the internal research command.
type ResearchCatalog struct {
	Fields          []ResearchField              `json:"fields"`
	MappingSections []string                     `json:"mapping_sections"`
	ModuleSections  []string                     `json:"module_sections"`
	PhaseFields     map[string]map[string]string `json:"phase_fields"`
}

// ResearchField records a field's native requirement, default, and classification.
type ResearchField struct {
	Name       string `json:"name"`
	Required   bool   `json:"required"`
	HasDefault bool   `json:"has_default"`
	Default    any    `json:"default"`
	Identity   string `json:"identity"`
	Kind       string `json:"kind"`
}

// ResearchCatalog returns copies of the packaged field facts and phase constraints.
func (p *Parser) ResearchCatalog() (ResearchCatalog, error) {
	maps := declarationSections()
	result := ResearchCatalog{MappingSections: maps, ModuleSections: slices.Clone(maps), PhaseFields: p.researchPhaseFields()}
	rootLayout := p.layoutFor(authoringContract, "#")
	properties := object(p.schemas[authoringContract]["properties"])
	normalized := result.PhaseFields["normalized"]
	if len(rootLayout.Fields) != len(properties) {
		return ResearchCatalog{}, errors.New("SDL field layout differs from the packaged schema")
	}
	candidate := map[string]any{"name": "research-catalog"}
	for _, name := range rootLayout.Fields {
		schema := object(properties[name])
		field, err := researchCatalogField(name, schema, normalized[name] == "required", rootLayout.FactoryDefaults[name], maps)
		if err != nil {
			return ResearchCatalog{}, err
		}
		if field.HasDefault {
			candidate[name] = field.Default
		}
		result.Fields = append(result.Fields, field)
	}
	data, err := json.Marshal(candidate)
	if err != nil {
		return ResearchCatalog{}, err
	}
	if err := p.models.CheckPortable(authoringContract, data, ingress.Limits{MaxBytes: len(data), MaxDepth: p.limits.MaxDepth}); err != nil {
		return ResearchCatalog{}, errors.New("SDL catalog defaults fail native admission")
	}
	return result, nil
}

func researchCatalogField(name string, schema map[string]any, required bool, factory json.RawMessage, maps []string) (ResearchField, error) {
	const composition = "composition"
	const moduleField = "module"
	const realizationField = "realization"
	field := ResearchField{Name: name, Required: required, Kind: "section", Identity: "none"}
	switch name {
	case nameField:
		field.Kind, field.Identity = "metadata", "scenario_name"
	case "version", "description", "semantic_revision":
		field.Kind = "metadata"
	case moduleField:
		field.Kind, field.Identity = composition, "module.id"
	case importsField:
		field.Kind, field.Identity = composition, namespaceField
	case realizationField:
		field.Kind = composition
	case forwardingSection:
		field.Identity = termForwardingAgentID
	default:
		if slices.Contains(maps, name) {
			field.Identity = "map_key"
		}
	}
	field.Default, field.HasDefault = schema[defaultField]
	if len(factory) > 0 {
		if field.HasDefault || json.Unmarshal(factory, &field.Default) != nil {
			return ResearchField{}, errors.New("SDL field has conflicting schema and factory defaults")
		}
		field.HasDefault = true
	}
	if field.Required == field.HasDefault {
		return ResearchField{}, errors.New("SDL field requirement and default disagree")
	}
	return field, nil
}

func (p *Parser) researchPhaseFields() map[string]map[string]string {
	contracts := []struct{ phase, id string }{
		{"normalized", authoringContract},
		{"expanded", expandedContract},
		{"instantiated", instantiatedContract},
		{"materialized", materializedContract},
	}
	all := map[string]bool{}
	for _, contract := range contracts {
		for name := range object(p.schemas[contract.id]["properties"]) {
			all[name] = true
		}
	}
	result := map[string]map[string]string{}
	for _, contract := range contracts {
		schema := p.schemas[contract.id]
		properties, required := object(schema["properties"]), array(schema["required"])
		fields := make(map[string]string, len(all))
		for name := range all {
			switch {
			case properties[name] == nil:
				fields[name] = "forbidden"
			case slices.Contains(required, any(name)):
				fields[name] = "required"
			default:
				fields[name] = "optional"
			}
		}
		result[contract.phase] = fields
	}
	return result
}

// ResearchCompletionDomains returns the native editor's reference target tables.
func (p *Parser) ResearchCompletionDomains() map[string][]string {
	domains := map[string][]string{}
	for section, fields := range p.editor.FieldTargets {
		for field, target := range fields {
			domains[section+".*."+field] = []string{target}
		}
	}
	return domains
}
