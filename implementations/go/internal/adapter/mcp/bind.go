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
// defaults, lax boolean conversion and ignored unknown properties. It returns
// the error code of each refused property, in schema order.
func bind(properties []property, raw json.RawMessage) (arguments, []string, map[string]string) {
	supplied := map[string]any{}
	if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		decoder := json.NewDecoder(bytes.NewReader(trimmed))
		decoder.UseNumber()
		if decoder.Decode(&supplied) != nil || supplied == nil {
			return nil, nil, nil
		}
	}
	bound := arguments{}
	codes := map[string]string{}
	var refused []string
	for _, item := range properties {
		value, present := supplied[item.name]
		if !present {
			if item.required {
				refused, codes[item.name] = append(refused, item.name), codeMissing
				continue
			}
			bound[item.name] = item.fallback
			continue
		}
		converted, code := convert(item.kind, value)
		if code != "" {
			refused, codes[item.name] = append(refused, item.name), code
			continue
		}
		bound[item.name] = converted
	}
	return bound, refused, codes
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

// textBool applies the reference pre-parse: text that is JSON for an object,
// an array or null takes that value, so it is not a boolean.
func textBool(text string) (any, string) {
	var decoded any
	if json.Unmarshal([]byte(text), &decoded) == nil {
		switch decoded.(type) {
		case nil, map[string]any, []any:
			return nil, codeBoolType
		}
	}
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
func argumentError(tool string, properties []property, refused []string, codes map[string]string) string {
	if len(refused) == 0 {
		return "Invalid arguments for tool " + tool + ": arguments do not match the tool input schema"
	}
	lines := make([]string, 0, len(refused))
	for _, item := range properties {
		if code, ok := codes[item.name]; ok {
			lines = append(lines, item.name+": expected "+item.kind+" ("+code+")")
		}
	}
	return "Invalid arguments for tool " + tool + ": " + strings.Join(lines, "; ")
}
