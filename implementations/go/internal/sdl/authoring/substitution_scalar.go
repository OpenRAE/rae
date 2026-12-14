package authoring

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
)

// Numeric text must survive canonical snapshot decoding. Other scalar behavior
// remains separate from the unrelated model normalization in pythonScalar.
func substitutionScalar(value any) (string, error) {
	switch value.(type) {
	case json.Number, float64:
		raw, err := json.Marshal(value)
		if err != nil {
			return "", invalid()
		}
		canonical, err := canonjson.JCS(raw)
		if err != nil {
			return "", invalid()
		}
		// Integral floats can encode outside the canonicalizer's integer domain.
		if _, err = canonjson.JCS(canonical); err != nil {
			return "", invalid()
		}
		return string(canonical), nil
	default:
		return pythonScalar(value), nil
	}
}

func substitutionDomain(selected any, alternatives []any) error {
	if _, err := substitutionScalar(selected); err != nil {
		return err
	}
	for _, alternative := range alternatives {
		if _, err := substitutionScalar(alternative); err != nil {
			return err
		}
	}
	return nil
}
