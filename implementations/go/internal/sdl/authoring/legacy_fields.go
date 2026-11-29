package authoring

import (
	"slices"

	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
)

const (
	classificationMigrationCode = "sdl.classification-migration-required"
	identifierInvalidCode       = "sdl.identifier.invalid"
)

// removedFields names the removed fields of a model and the code of their refusal.
type removedFields struct {
	fields []string
	code   string
}

func classificationFields(fields ...string) removedFields {
	return removedFields{fields: fields, code: classificationMigrationCode}
}

// legacyModelFields names the removed fields of each model. The reference
// rejects such a model before it checks any field, and the diagnostic names
// only the model location, never the removed values.
var legacyModelFields = map[string]removedFields{ //nolint:gochecknoglobals // Immutable reference model table.
	"Entity":                           classificationFields(termVulnerabilities, "categories"),
	"Feature":                          classificationFields(termVulnerabilities),
	"Node":                             classificationFields(termVulnerabilities),
	"RuntimeApplicationRoute":          classificationFields("vulnerability_refs"),
	"ParticipantBehaviorSpecification": classificationFields("ai_offensive_behavior_refs", "defensive_behavior_refs", "offensive_behavior_refs"),
	"Scenario":                         classificationFields(termVulnerabilities),
	"ExpandedScenario":                 classificationFields(termVulnerabilities),
	"InstantiatedScenario":             classificationFields(termVulnerabilities),
	"MaterializedScenario":             classificationFields(termVulnerabilities),
	"Agent":                            {fields: []string{termEntity, "starting_conditions"}},
	"Objective":                        {fields: []string{"agent", termEntity}},
	"ObjectiveSuccess":                 {fields: []string{conditionsSection}},
	"Event":                            {fields: []string{conditionsSection}},
	"WorkflowPredicate":                {fields: []string{conditionsSection}},
}

// legacyFieldRefusal returns the refusal of a model that still holds a removed field.
func legacyFieldRefusal(model string, value map[string]any, path []string) error {
	removed, known := legacyModelFields[model]
	if !known || !slices.ContainsFunc(removed.fields, func(name string) bool {
		_, present := value[name]
		return present
	}) {
		return nil
	}
	return &modelError{path: jsonpointer.FromTokens(path), cause: invalid(), code: removed.code}
}

// modelParsedFields names the fields that a reference model parses before it
// validates any field. A parse refusal names the model, not the field.
var modelParsedFields = map[string][]string{ //nolint:gochecknoglobals // Immutable reference model table.
	"Condition": {"interval", "timeout", "retries", "start_period"},
}
