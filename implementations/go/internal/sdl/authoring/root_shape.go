package authoring

import (
	"slices"

	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// removedScoringSections were removed from the language by ADR-073.
var removedScoringSections = []string{"metrics", "evaluations", "tlos", "goals"} //nolint:gochecknoglobals // Immutable reference section list.

// admitRootShape applies the reference root refusals that come before model
// construction. A removed scoring section is refused first. Content without a
// source name cannot resolve imports, so a materialized root is the only
// content-only root that may hold them. Neither refusal names a location.
func admitRootShape(value map[string]any, name string, imported bool) error {
	if slices.ContainsFunc(removedScoringSections, func(section string) bool {
		_, present := value[section]
		return present
	}) {
		return invalid()
	}
	if _, materialized := value["materialization_provenance"]; materialized || imported || name != "" {
		return nil
	}
	if populated(value[importsField]) {
		return invalid()
	}
	return nil
}

// variableKey reports a variable placeholder in a literal mapping key, such as
// a declaration or label name. The reference refuses it without a location
// after key normalization and before shorthand expansion.
func variableKey(value any, literal bool) bool {
	switch typed := value.(type) {
	case []any:
		return slices.ContainsFunc(typed, func(item any) bool { return variableKey(item, literal) })
	case map[string]any:
		for key, item := range typed {
			if literal && variableTokens.MatchString(key) {
				return true
			}
			if variableKey(item, !literal && source.LiteralKeys(key, item)) {
				return true
			}
		}
	}
	return false
}
