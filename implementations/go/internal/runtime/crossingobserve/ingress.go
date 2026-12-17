package main

import (
	"encoding/json"
	"errors"
	"reflect"
)

func checkObservationShape(value any) error {
	cases, ok := value.(map[string]any)
	if !ok || len(cases) < 1 || len(cases) > 64 {
		return errors.New("invalid-observation-inventory")
	}
	shape := reflect.TypeFor[observation]()
	for id, value := range cases {
		row, valid := value.(map[string]any)
		if !valid || id == "" || len(id) > 256 || len(row) != shape.NumField() {
			return errors.New("invalid-observation-shape")
		}
		if err := checkObservationFields(row, shape); err != nil {
			return err
		}
		if err := checkBindingShape(row["binding"]); err != nil {
			return err
		}
	}
	return nil
}
func checkObservationFields(row map[string]any, shape reflect.Type) error {
	for field := range shape.Fields() {
		value, exists := row[field.Tag.Get("json")]
		if !exists {
			return errors.New("missing-observation-field")
		}
		if err := checkObservationScalar(value, field.Type.Kind()); err != nil {
			return err
		}
	}
	return nil
}
func checkBindingShape(value any) error {
	binding, ok := value.(map[string]any)
	if !ok || len(binding) != 8 {
		return errors.New("invalid-runtime-binding")
	}
	for _, key := range []string{"participant", "episode", "audience", "controller", "principal", "target", "run_scope"} {
		text, valid := binding[key].(string)
		if !valid || text == "" {
			return errors.New("invalid-runtime-coordinate")
		}
	}
	cuts, ok := binding["policy_cuts"].([]any)
	if !ok || len(cuts) != 2 {
		return errors.New("invalid-policy-cuts")
	}
	left, a := cuts[0].(string)
	right, b := cuts[1].(string)
	if !a || !b || left == "" || right == "" || left == right {
		return errors.New("invalid-policy-cuts")
	}
	return nil
}

func checkObservationScalar(value any, kind reflect.Kind) error {
	if kind == reflect.Bool {
		if _, ok := value.(bool); !ok {
			return errors.New("invalid-observation-boolean")
		}
	}
	if kind == reflect.String {
		if _, ok := value.(string); !ok {
			return errors.New("invalid-observation-string")
		}
	}
	if kind == reflect.Int || kind == reflect.Int64 {
		number, ok := value.(json.Number)
		if !ok {
			return errors.New("invalid-observation-number")
		}
		if _, err := number.Int64(); err != nil {
			return errors.New("invalid-observation-integer")
		}
	}
	return nil
}
