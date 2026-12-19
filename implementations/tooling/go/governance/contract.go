package governance

import (
	"encoding/json"
	"math"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

// validateContract composes the canonical schema and model-semantic owners.
// It never replaces semantic admission with generic JSON Schema validation.
func (c *checker) validateContract(id string, data []byte) (validation.Value, error) {
	validator, err := c.contractValidator()
	if err != nil {
		return validation.Value{}, err
	}
	return validator.Validate(id, data, referenceLimits(), nil)
}

// contractValidator compiles the published contracts once for each checker.
func (c *checker) contractValidator() (*admission.Validator, error) {
	if c.contracts == nil {
		validator, err := admission.New()
		if err != nil {
			return nil, err
		}
		c.contracts = validator
	}
	return c.contracts, nil
}

// referenceLimits has no byte ceiling, as the reference readers have none.
// Default annotations may enlarge a model, so the admission budget must not
// equal its input length.
func referenceLimits() ingress.Limits {
	return ingress.Limits{MaxBytes: math.MaxInt, MaxDepth: 65000}
}

func canonicalJSON(value any, ascii bool) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return canonjson.Sorted(data, ascii)
}
