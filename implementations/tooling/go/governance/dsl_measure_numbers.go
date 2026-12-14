package governance

import (
	"encoding/json"
	"math/big"
	"slices"
)

// Keep integer observations exact until a floating-point observation requires
// promotion, as in the frozen Python count aggregation.
func dslMeasureSum(values []any) any {
	integer := new(big.Int)
	var sum float64
	floating := false
	for _, raw := range values {
		if value, ok := raw.(json.Number); ok && !floating {
			term, _ := new(big.Int).SetString(string(value), 10)
			integer.Add(integer, term)
			continue
		}
		if !floating {
			sum, _ = new(big.Float).SetInt(integer).Float64()
			floating = true
		}
		value, _ := dslNumber(raw)
		sum += value
	}
	if floating {
		return sum
	}
	return json.Number(integer.String())
}

func dslMeasureMedian(values []any) float64 {
	numbers := make([]float64, len(values))
	for i, value := range values {
		numbers[i], _ = dslNumber(value)
	}
	slices.Sort(numbers)
	middle := len(numbers) / 2
	if len(numbers)%2 == 0 {
		return (numbers[middle-1] + numbers[middle]) / 2
	}
	return numbers[middle]
}
