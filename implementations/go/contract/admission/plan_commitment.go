package admission

import (
	"encoding/json"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

// nativePlanCommitmentProjection applies the native plan's exclude-none
// serializer only to closed model objects. Arbitrary operation payloads and
// constraint values retain their explicit nulls.
func nativePlanCommitmentProjection(v *Validator, contract string, input any) (any, error) {
	limits := ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, invalid()
	}
	projected, err := v.low.Defaulted(contract, raw, limits)
	if err != nil {
		return nil, err
	}
	raw, err = json.Marshal(projected)
	if err != nil {
		return nil, invalid()
	}
	schemaBytes, err := v.low.Schema(contract)
	if err != nil {
		return nil, err
	}
	schema, err := ingress.Parse(schemaBytes, limits, ingress.Object)
	if err != nil {
		return nil, err
	}
	err = v.low.CheckInstances(contract, raw, limits, func(instance validation.SchemaInstance) error {
		omitPlanModelNulls(schema, projected, instance)
		return nil
	})
	if err != nil {
		return nil, err
	}
	plan := augmentationPlanProjection(projected, contract)
	source := object(at(plan, "materialization_source"))
	if source["reporting_scope"] == "all-phases" {
		delete(source, "reporting_scope")
	}
	return plan, nil
}

func omitPlanModelNulls(schema, projected any, instance validation.SchemaInstance) {
	shape, found := pointerAt(schema, strings.TrimPrefix(instance.SchemaPointer, "#"))
	if !found || at(shape, "additionalProperties") != false {
		return
	}
	selected, found := pointerAt(projected, instance.Path)
	if !found {
		return
	}
	for key, child := range object(selected) {
		if child == nil {
			delete(object(selected), key)
		}
	}
}
