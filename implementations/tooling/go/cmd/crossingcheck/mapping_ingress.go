package main

import (
	"encoding/json"
	"reflect"
)

func checkMappingCaseShapes(doc map[string]any) error {
	cases, ok := doc["cases"].(map[string]any)
	if !ok || len(cases) < 1 || len(cases) > 64 {
		return invalid("invalid-mapping-case-inventory")
	}
	shape := reflect.TypeFor[nativeObservation]()
	for id, value := range cases {
		row, valid := value.(map[string]any)
		if !valid || id == "" || len(id) > 256 || len(row) != shape.NumField() {
			return invalid("invalid-mapping-case-shape")
		}
		if err := checkMappingCaseFields(row, shape); err != nil {
			return err
		}
	}
	return nil
}
func checkMappingCaseFields(row map[string]any, shape reflect.Type) error {
	for field := range shape.Fields() {
		value, exists := row[field.Tag.Get("json")]
		if !exists {
			return invalid("missing-mapping-case-field")
		}
		if err := checkMappingScalar(value, field.Type.Kind()); err != nil {
			return err
		}
	}
	return nil
}

func checkMappingScalar(value any, kind reflect.Kind) error {
	if kind == reflect.Bool {
		if _, ok := value.(bool); !ok {
			return invalid("invalid-mapping-boolean")
		}
	}
	if kind == reflect.String {
		if _, ok := value.(string); !ok {
			return invalid("invalid-mapping-string")
		}
	}
	if kind == reflect.Int {
		number, ok := value.(json.Number)
		if !ok {
			return invalid("invalid-mapping-integer")
		}
		if _, err := number.Int64(); err != nil {
			return invalid("invalid-mapping-integer")
		}
	}
	return nil
}
