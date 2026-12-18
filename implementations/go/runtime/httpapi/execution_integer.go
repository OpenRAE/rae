package httpapi

import (
	"encoding/json"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// executionInteger follows the reference execution-control model's lax integer
// conversion. Other request models, such as runtime progress, remain strict.
func executionInteger(value any, minimum int64) (json.Number, bool) {
	var integer *big.Int
	switch number := value.(type) {
	case bool:
		integer = new(big.Int)
		if number {
			integer.SetInt64(1)
		}
	case string:
		text := strings.TrimSpace(number)
		// Pydantic accepts underscores in integer strings and a decimal suffix of
		// zeroes, but rejects exponent strings and underscores in decimal strings.
		if !regexp.MustCompile(`^[+-]?(?:[0-9](?:_?[0-9])*|[0-9]+\.0+)$`).MatchString(text) {
			return "", false
		}
		text, _, _ = strings.Cut(text, ".")
		integer, _ = new(big.Int).SetString(strings.ReplaceAll(text, "_", ""), 10)
	case json.Number:
		integer = executionJSONInteger(number)
	default:
		return "", false
	}
	if integer == nil || integer.Cmp(big.NewInt(minimum)) < 0 {
		return "", false
	}
	return json.Number(integer.String()), true
}

func executionJSONInteger(number json.Number) *big.Int {
	if !strings.ContainsAny(number.String(), ".eE") {
		integer, _ := new(big.Int).SetString(number.String(), 10)
		return integer
	}
	// The reference JSON decoder uses IEEE 754 floats for decimal and exponent
	// tokens. Check integrality after the same conversion, without truncation.
	value, err := strconv.ParseFloat(number.String(), 64)
	if err != nil || math.IsInf(value, 0) || math.IsNaN(value) || math.Trunc(value) != value {
		return nil
	}
	integer, _ := new(big.Float).SetFloat64(value).Int(nil)
	return integer
}
