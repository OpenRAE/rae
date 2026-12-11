package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
)

const (
	formalModelKind = "model"
	formalListKind  = "list"
)

//go:embed formal_model_layout.json
var formalModelLayout []byte

type formalReprShape struct {
	Kind    string            `json:"kind"`
	Name    string            `json:"name"`
	Item    *formalReprShape  `json:"item"`
	Members map[string]string `json:"members"`
}
type formalReprField struct {
	Name       string          `json:"name"`
	Repr       bool            `json:"repr"`
	Serialized bool            `json:"serialized"`
	Shape      formalReprShape `json:"shape"`
	HasDefault bool            `json:"has_default"`
	Default    any             `json:"default"`
}
type formalReprLayout struct {
	Version int                          `json:"version"`
	Sources map[string]string            `json:"sources"`
	Models  map[string][]formalReprField `json:"models"`
}

// The metadata supplies only representation rules. Values always come from
// the native admitted model; no expected output or digest enters this path.
func formalModelString(name string, value any) (string, error) {
	var layout formalReprLayout
	if err := json.Unmarshal(formalModelLayout, &layout); err != nil || layout.Version != 1 {
		return "", errors.New("invalid formal formatting metadata")
	}
	return layout.model(name, value, false, 0)
}
func (layout formalReprLayout) model(name string, value any, repr bool, depth int) (string, error) {
	row, ok := value.(map[string]any)
	fields, present := layout.Models[name]
	if !ok || !present || depth > 128 {
		return "", errors.New("unknown formal model representation")
	}
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		if !field.Repr {
			continue
		}
		child, found := row[field.Name]
		if !found && field.HasDefault {
			child, found = field.Default, true
		}
		if !found {
			return "", fmt.Errorf("native formal model lacks %s.%s", name, field.Name)
		}
		text, err := layout.value(field.Shape, child, depth+1)
		if err != nil {
			return "", err
		}
		parts = append(parts, field.Name+"="+text)
	}
	if repr {
		return name + "(" + strings.Join(parts, ", ") + ")", nil
	}
	return strings.Join(parts, " "), nil
}
func (layout formalReprLayout) value(shape formalReprShape, value any, depth int) (string, error) {
	if depth > 128 {
		return "", errors.New("formal representation exceeds depth limit")
	}
	if value == nil {
		return "None", nil
	}
	switch shape.Kind {
	case formalModelKind:
		return layout.model(shape.Name, value, true, depth+1)
	case "enum":
		return formalEnumRepr(shape, value)
	case "dict":
		return layout.dictionaryRepr(shape, value, depth)
	case "tuple", formalListKind:
		return layout.sequenceRepr(shape, value, depth)
	case "scalar":
		return formalScalarRepr(value)
	}
	return "", errors.New("unknown formal representation shape")
}
func formalEnumRepr(shape formalReprShape, value any) (string, error) {
	text, ok := value.(string)
	member, found := shape.Members[text]
	if !ok || !found {
		return "", errors.New("unknown formal enum member")
	}
	return "<" + shape.Name + "." + member + ": " + formalPythonString(text) + ">", nil
}
func (layout formalReprLayout) dictionaryRepr(shape formalReprShape, value any, depth int) (string, error) {
	row, ok := value.(map[string]any)
	if !ok || shape.Item == nil {
		return "", errors.New("invalid formal mapping")
	}
	parts := make([]string, 0, len(row))
	for _, key := range slices.Sorted(maps.Keys(row)) {
		text, err := layout.value(*shape.Item, row[key], depth+1)
		if err != nil {
			return "", err
		}
		parts = append(parts, formalPythonString(key)+": "+text)
	}
	return "{" + strings.Join(parts, ", ") + "}", nil
}
func (layout formalReprLayout) sequenceRepr(shape formalReprShape, value any, depth int) (string, error) {
	rows, ok := value.([]any)
	if !ok || shape.Item == nil {
		return "", errors.New("invalid formal sequence")
	}
	parts := make([]string, 0, len(rows))
	for _, child := range rows {
		text, err := layout.value(*shape.Item, child, depth+1)
		if err != nil {
			return "", err
		}
		parts = append(parts, text)
	}
	if shape.Kind == formalListKind {
		return "[" + strings.Join(parts, ", ") + "]", nil
	}
	suffix := ""
	if len(parts) == 1 {
		suffix = ","
	}
	return "(" + strings.Join(parts, ", ") + suffix + ")", nil
}
func formalScalarRepr(value any) (string, error) {
	switch v := value.(type) {
	case string:
		return formalPythonString(v), nil
	case bool:
		if v {
			return "True", nil
		}
		return "False", nil
	case json.Number:
		return v.String(), nil
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64), nil
	}
	return "", errors.New("unknown formal scalar representation")
}
func formalPythonString(value string) string { return pyrepr.Quote(value) }
func formalDecodeModel(raw []byte) (map[string]any, error) {
	var value map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	err := decoder.Decode(&value)
	return value, err
}

func formalFillModel(name string, value map[string]any) (map[string]any, error) {
	var layout formalReprLayout
	if err := json.Unmarshal(formalModelLayout, &layout); err != nil {
		return nil, err
	}
	result, err := layout.fill(formalReprShape{Kind: formalModelKind, Name: name}, value, 0)
	if err != nil {
		return nil, err
	}
	model, ok := result.(map[string]any)
	if !ok {
		return nil, errors.New("formal root is not a model")
	}
	return model, nil
}

//nolint:nilnil // JSON null is a valid admitted representation value.
func (layout formalReprLayout) fill(shape formalReprShape, value any, depth int) (any, error) {
	if depth > 128 {
		return nil, errors.New("formal model exceeds depth limit")
	}
	if value == nil {
		return nil, nil
	}
	switch shape.Kind {
	case formalModelKind:
		return layout.fillModel(shape, value, depth)
	case "dict":
		return layout.fillDictionary(shape, value, depth)
	case "tuple", formalListKind:
		return layout.fillSequence(shape, value, depth)
	case "scalar", "enum":
		switch value.(type) {
		case string, bool, json.Number, float64:
			return value, nil
		}
	}
	return nil, errors.New("unknown formal model shape")
}
func (layout formalReprLayout) fillModel(shape formalReprShape, value any, depth int) (any, error) {
	row, ok := value.(map[string]any)
	fields, present := layout.Models[shape.Name]
	if !ok || !present {
		return nil, errors.New("unknown formal model shape")
	}
	result := make(map[string]any, len(fields))
	for _, field := range fields {
		if !field.Serialized {
			continue
		}
		child, found := row[field.Name]
		if !found && field.HasDefault {
			child, found = field.Default, true
		}
		if !found {
			return nil, fmt.Errorf("native formal model lacks %s.%s", shape.Name, field.Name)
		}
		filled, err := layout.fill(field.Shape, child, depth+1)
		if err != nil {
			return nil, err
		}
		result[field.Name] = filled
	}
	return result, nil
}
func (layout formalReprLayout) fillDictionary(shape formalReprShape, value any, depth int) (any, error) {
	row, ok := value.(map[string]any)
	if !ok || shape.Item == nil {
		return nil, errors.New("invalid formal mapping")
	}
	result := make(map[string]any, len(row))
	for key, child := range row {
		filled, err := layout.fill(*shape.Item, child, depth+1)
		if err != nil {
			return nil, err
		}
		result[key] = filled
	}
	return result, nil
}
func (layout formalReprLayout) fillSequence(shape formalReprShape, value any, depth int) (any, error) {
	rows, ok := value.([]any)
	if !ok || shape.Item == nil {
		return nil, errors.New("invalid formal sequence")
	}
	result := make([]any, len(rows))
	for i, child := range rows {
		filled, err := layout.fill(*shape.Item, child, depth+1)
		if err != nil {
			return nil, err
		}
		result[i] = filled
	}
	return result, nil
}
