package mcp

import (
	"bytes"
	"encoding/json"
	"math/big"
	"strings"
)

// arguments are the bound arguments of one tool call.
type arguments map[string]any

func (a arguments) text(name string) string { value, _ := a[name].(string); return value }
func (a arguments) flag(name string) bool   { value, _ := a[name].(bool); return value }

// property is one declared tool argument.
type property struct {
	name, kind string
	fallback   any
	required   bool
}

// The binding error codes of the reference argument model.
const (
	codeMissing     = "missing"
	codeStringType  = "string_type"
	codeBoolType    = "bool_type"
	codeBoolParsing = "bool_parsing"
)

// The text values that the reference reads as booleans, in any case.
var boolWords = map[string]bool{ //nolint:gochecknoglobals // Immutable lookup table.
	"0": false, "off": false, "f": false, "false": false, "n": false, "no": false,
	"1": true, "on": true, "t": true, "true": true, "y": true, "yes": true,
}

// bind applies the reference argument rules: required properties, schema
// defaults, lax Boolean conversion and refused undeclared properties. It returns
// nil arguments after a refusal, with the error code of each declared property.
func bind(properties []property, raw json.RawMessage) (arguments, map[string]string) {
	supplied := map[string]any{}
	if len(bytes.TrimSpace(raw)) > 0 {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if decoder.Decode(&supplied) != nil || supplied == nil {
			return nil, nil
		}
	}
	bound, codes := arguments{}, map[string]string{}
	for _, item := range properties {
		value, present := supplied[item.name]
		delete(supplied, item.name)
		if !present {
			bound[item.name] = item.fallback
			if item.required {
				codes[item.name] = codeMissing
			}
			continue
		}
		converted, code := convert(item.kind, value)
		if code != "" {
			codes[item.name] = code
		}
		bound[item.name] = converted
	}
	if len(codes) > 0 || len(supplied) > 0 {
		return nil, codes
	}
	return bound, codes
}

func convert(kind string, value any) (any, string) {
	if kind != "boolean" {
		if text, ok := value.(string); ok {
			return text, ""
		}
		return nil, codeStringType
	}
	switch typed := value.(type) {
	case bool:
		return typed, ""
	case json.Number:
		return numberBool(typed)
	case string:
		return textBool(typed)
	default:
		return nil, codeBoolType
	}
}

func textBool(text string) (any, string) {
	if value, ok := boolWords[strings.ToLower(text)]; ok {
		return value, ""
	}
	return nil, codeBoolParsing
}

func numberBool(number json.Number) (any, string) {
	value, ok := new(big.Float).SetString(number.String())
	if !ok {
		return nil, codeBoolType
	}
	// A value of 2**64 or more is outside the int64 range. The exponent check
	// keeps the integer conversion small for a short literal such as 1e9999999.
	if value.IsInf() || !value.IsInt() || value.MantExp(nil) > 64 {
		return nil, codeBoolType
	}
	whole, _ := value.Int(nil)
	switch {
	case whole.Sign() == 0:
		return false, ""
	case whole.IsInt64() && whole.Int64() == 1:
		return true, ""
	case whole.IsInt64():
		return nil, codeBoolParsing
	default:
		return nil, codeBoolType
	}
}

// argumentError renders the reference argument-error text. It names each
// refused field, its declared type and its error code, never its value.
func argumentError(tool string, properties []property, codes map[string]string) string {
	lines := make([]string, 0, len(codes))
	for _, item := range properties {
		if code, ok := codes[item.name]; ok {
			lines = append(lines, item.name+": expected "+item.kind+" ("+code+")")
		}
	}
	if len(lines) == 0 {
		lines = append(lines, "arguments do not match the tool input schema")
	}
	return "Invalid arguments for tool " + tool + ": " + strings.Join(lines, "; ")
}
