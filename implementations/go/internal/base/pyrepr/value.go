package pyrepr

import (
	"encoding/json"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// The functions in this file reproduce the conversions that the reference
// applies to free-form JSON values: truth value, text form, integer
// conversion and iteration. Values come from encoding/json with UseNumber.

// Truthy returns the truth value of a JSON value.
func Truthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case json.Number:
		number, ok := new(big.Float).SetString(typed.String())
		return !ok || number.Sign() != 0
	case []any:
		return len(typed) > 0
	case map[string]any:
		return len(typed) > 0
	default:
		return true
	}
}

// Str returns the text form of a JSON value: a string stays itself, and
// other values take their reference representation.
func Str(value any) string {
	if typed, ok := value.(string); ok {
		return typed
	}
	return Repr(value)
}

// Repr returns the reference representation of a JSON value.
func Repr(value any) string {
	switch typed := value.(type) {
	case nil:
		return "None"
	case bool:
		if typed {
			return "True"
		}
		return "False"
	case string:
		return Quote(typed)
	case json.Number:
		return numberText(typed)
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			items = append(items, Repr(item))
		}
		return "[" + strings.Join(items, ", ") + "]"
	case map[string]any:
		items := make([]string, 0, len(typed))
		for _, key := range sortedKeys(typed) {
			items = append(items, Quote(key)+": "+Repr(typed[key]))
		}
		return "{" + strings.Join(items, ", ") + "}"
	default:
		return ""
	}
}

// numberText returns the reference text of a JSON number: an integer keeps
// its digits and a float takes the shortest round-trip form.
func numberText(number json.Number) string {
	if IsInteger(number) {
		value, ok := new(big.Int).SetString(number.String(), 10)
		if ok {
			return value.String()
		}
	}
	value, err := strconv.ParseFloat(number.String(), 64)
	if math.IsInf(value, -1) {
		return "-inf"
	}
	if err != nil || math.IsInf(value, 0) {
		return "inf"
	}
	return floatText(value)
}

// floatText returns the shortest round-trip form with the reference
// exponent rules: positional for exponents from -4 to 15.
func floatText(value float64) string {
	if value == math.Trunc(value) && math.Abs(value) < 1e16 {
		return strconv.FormatFloat(value, 'f', 1, 64)
	}
	scientific := strconv.FormatFloat(value, 'e', -1, 64)
	mantissa, exponentText, _ := strings.Cut(scientific, "e")
	exponent, _ := strconv.Atoi(exponentText)
	if exponent >= -4 && exponent < 16 {
		return strconv.FormatFloat(value, 'f', -1, 64)
	}
	sign := "+"
	if exponent < 0 {
		sign, exponent = "-", -exponent
	}
	return mantissa + "e" + sign + leftPad(strconv.Itoa(exponent))
}

func leftPad(digits string) string {
	if len(digits) < 2 {
		return "0" + digits
	}
	return digits
}

// IsInteger reports whether a JSON number has no fraction or exponent.
func IsInteger(number json.Number) bool {
	return !strings.ContainsAny(number.String(), ".eE")
}

// Int converts a JSON value as the reference int() does. It reports
// false when the conversion fails.
func Int(value any) (*big.Int, bool) {
	switch typed := value.(type) {
	case bool:
		if typed {
			return big.NewInt(1), true
		}
		return big.NewInt(0), true
	case json.Number:
		if IsInteger(typed) {
			return new(big.Int).SetString(typed.String(), 10)
		}
		parsed, err := strconv.ParseFloat(typed.String(), 64)
		if err != nil || math.IsInf(parsed, 0) || math.IsNaN(parsed) {
			return nil, false
		}
		truncated, _ := big.NewFloat(math.Trunc(parsed)).Int(nil)
		return truncated, true
	case string:
		return parseInt(typed)
	default:
		return nil, false
	}
}

// parseInt parses decimal text as the reference int() does: surrounding
// whitespace, one optional sign, and decimal digits of any script with
// single underscores between digits.
func parseInt(text string) (*big.Int, bool) {
	trimmed := strings.TrimFunc(text, unicode.IsSpace)
	sign := ""
	if rest, found := strings.CutPrefix(trimmed, "-"); found {
		sign, trimmed = "-", rest
	} else {
		trimmed = strings.TrimPrefix(trimmed, "+")
	}
	digits := make([]byte, 0, len(trimmed))
	underscore := true
	for _, character := range trimmed {
		if character == '_' && !underscore {
			underscore = true
			continue
		}
		digit, ok := asciiDigit(character)
		if !ok {
			return nil, false
		}
		digits = append(digits, digit)
		underscore = false
	}
	if len(digits) == 0 || underscore {
		return nil, false
	}
	return new(big.Int).SetString(sign+string(digits), 10)
}

// asciiDigit returns the ASCII digit of a Unicode decimal digit. Decimal
// digit ranges hold whole runs of ten, from zero to nine.
func asciiDigit(character rune) (byte, bool) {
	if !unicode.Is(unicode.Nd, character) {
		return 0, false
	}
	value := int64(character)
	for _, span := range unicode.Nd.R16 {
		if value >= int64(span.Lo) && value <= int64(span.Hi) {
			return "0123456789"[(value-int64(span.Lo))%10], true
		}
	}
	for _, span := range unicode.Nd.R32 {
		if value >= int64(span.Lo) && value <= int64(span.Hi) {
			return "0123456789"[(value-int64(span.Lo))%10], true
		}
	}
	return 0, false
}

// Items returns the items of an iterable JSON value: the characters of a
// string, the elements of a list or the keys of an object. It reports false
// for a value that is not iterable.
func Items(value any) ([]any, bool) {
	switch typed := value.(type) {
	case string:
		result := []any{}
		for _, character := range typed {
			result = append(result, string(character))
		}
		return result, true
	case []any:
		return typed, true
	case map[string]any:
		result := []any{}
		for _, key := range sortedKeys(typed) {
			result = append(result, key)
		}
		return result, true
	default:
		return nil, false
	}
}

func sortedKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
