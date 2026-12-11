package admission

import (
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

// DeriveControlComposition builds the versioned composition from an evaluation's
// inputs. The caller still admits the complete evaluation with trusted context.
func DeriveControlComposition(evaluation []byte, limits ingress.Limits) ([]byte, error) {
	doc, err := ingress.Parse(evaluation, limits, ingress.Object)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	switch stringAt(doc, "schema_version") {
	case "participant-control-evaluation/v1":
		result, err = deriveControlCompositionV1(doc)
	case "participant-control-evaluation/v2":
		result, err = deriveControlCompositionV2(doc)
	default:
		return nil, invalid()
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func sortedBoolKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key, present := range values {
		if present {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}
