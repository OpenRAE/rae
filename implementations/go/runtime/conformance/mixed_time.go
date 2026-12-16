package conformance

import (
	"encoding/json"
	"math/big"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func mixedBindingDigest(declaration binding.MixedBackendExecutionBindingV1) (string, error) {
	schemas, err := liveSchemas()
	if err != nil {
		return "", err
	}
	raw, err := admittedBytes(declaration)
	if err != nil {
		return "", err
	}
	defaulted, err := schemas.Defaulted("mixed-backend-execution-binding-v1", raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64})
	if err != nil {
		return "", err
	}
	return commitment(defaulted)
}
func mixedTimeModel(configuration MixedConfiguration, required map[string]any) (map[string]any, error) {
	if configuration.Installation.Context == nil {
		return nil, invalid()
	}
	model := configuration.Installation.Context.MixedCompositionSnapshot().TimeModels[stringValue(required, "time_model_ref")]
	doc := document(json.RawMessage(model.JSON()))
	if doc == nil {
		return nil, invalid()
	}
	return doc, nil
}
func rational(value any) (*big.Rat, bool) {
	number, ok := value.(json.Number)
	if !ok {
		return nil, false
	}
	out, ok := new(big.Rat).SetString(string(number))
	return out, ok
}
func mixedMappedTick(model, required, source map[string]any) (*big.Rat, error) {
	mapping := mapValue(mapValue(model, "mappings"), stringValue(required, "mapping_ref"))
	scale := mapValue(mapping, "scale")
	tick, tok := rational(source["tick"])
	numerator, nok := rational(scale["numerator"])
	denominator, dok := rational(scale["denominator"])
	offset, ook := rational(mapping["offset_ticks"])
	if !tok || !nok || !dok || !ook || denominator.Sign() <= 0 || numerator.Sign() <= 0 {
		return nil, invalid()
	}
	return new(big.Rat).Add(new(big.Rat).Mul(tick, new(big.Rat).Quo(numerator, denominator)), offset), nil
}
func mixedCutComparison(configuration MixedConfiguration, required, state map[string]any) (string, error) {
	model, err := mixedTimeModel(configuration, required)
	if err != nil {
		return "", err
	}
	clocks := mapValue(state, "clocks")
	source := mapValue(mapValue(clocks, stringValue(required, "source_clock_address")), "coordinate")
	destination := mapValue(mapValue(clocks, stringValue(required, "destination_clock_address")), "coordinate")
	if source == nil || destination == nil {
		return "", invalid()
	}
	if !equalValue(source["segment"], destination["segment"]) {
		return timeIncomparable, nil
	}
	mapped, err := mixedMappedTick(model, required, source)
	if err != nil {
		return "", err
	}
	target, ok := rational(destination["tick"])
	if !ok {
		return "", invalid()
	}
	comparison := mapped.Cmp(target)
	if comparison < 0 || comparison == 0 && stringNumber(source["microstep"]) <= stringNumber(destination["microstep"]) {
		return "ordered", nil
	}
	return timeIncomparable, nil
}
func mixedRequestedTime(c mixedCaseDef, configuration MixedConfiguration, required map[string]any, nominal binding.TimeRuntimeStateV1) (binding.TimeRuntimeStateV1, bool, error) {
	model, err := mixedTimeModel(configuration, required)
	if err != nil {
		return binding.TimeRuntimeStateV1{}, false, err
	}
	state := document(nominal)
	clocks := mapValue(state, "clocks")
	source := mapValue(mapValue(clocks, stringValue(required, "source_clock_address")), "coordinate")
	destination := mapValue(mapValue(clocks, stringValue(required, "destination_clock_address")), "coordinate")
	if source == nil || destination == nil {
		return binding.TimeRuntimeStateV1{}, false, invalid()
	}
	address := stringValue(required, "destination_clock_address")
	kind := executionReset
	discriminating := false
	coordinate := map[string]any{"segment": json.Number(strconv.FormatInt(stringNumber(destination["segment"])+1, 10)), "tick": json.Number("0"), "microstep": json.Number("0")}
	if c.timeVariant == "mapped-past-destination" {
		tick, tickErr := mixedPastDestinationTick(model, required, source, destination)
		if tickErr != nil {
			return binding.TimeRuntimeStateV1{}, false, tickErr
		}
		discriminating = tick <= stringNumber(destination["tick"])
		coordinate = map[string]any{"segment": source["segment"], "tick": json.Number(strconv.FormatInt(tick, 10)), "microstep": json.Number("0")}
		address = stringValue(required, "source_clock_address")
		kind = "advance"
	}
	clock := mapValue(clocks, address)
	history := listValue(clock, "history")
	if len(history) == 0 {
		return binding.TimeRuntimeStateV1{}, false, invalid()
	}
	last, ok := history[len(history)-1].(map[string]any)
	if !ok {
		return binding.TimeRuntimeStateV1{}, false, invalid()
	}
	sequence := json.Number(strconv.FormatInt(stringNumber(last["sequence"])+1, 10))
	event := map[string]any{"sequence": sequence, "kind": kind, "previous": last["resulting"], "resulting": coordinate, "resulting_state": last["resulting_state"]}
	clock["history"] = append(history, event)
	clock["coordinate"] = coordinate
	clock["sequence"] = sequence
	clock["state"] = last["resulting_state"]
	raw, err := admittedBytes(state)
	if err != nil {
		return binding.TimeRuntimeStateV1{}, false, err
	}
	owner, err := liveAdmission()
	if err != nil {
		return binding.TimeRuntimeStateV1{}, false, err
	}
	if err = owner.CheckPortable("time-runtime-state-v1", raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}); err != nil {
		return binding.TimeRuntimeStateV1{}, false, err
	}
	var result binding.TimeRuntimeStateV1
	if err = json.Unmarshal(raw, &result); err != nil {
		return result, false, err
	}
	comparison, err := mixedCutComparison(configuration, required, state)
	if err != nil || comparison != timeIncomparable {
		return result, false, invalid()
	}
	return result, discriminating, nil
}

func mixedPastDestinationTick(model, required, source, destination map[string]any) (int64, error) {
	mapping := mapValue(mapValue(model, "mappings"), stringValue(required, "mapping_ref"))
	scale := mapValue(mapping, "scale")
	target, tok := rational(destination["tick"])
	offset, ook := rational(mapping["offset_ticks"])
	numerator, nok := rational(scale["numerator"])
	denominator, dok := rational(scale["denominator"])
	if !tok || !ook || !nok || !dok || numerator.Sign() <= 0 || denominator.Sign() <= 0 {
		return 0, invalid()
	}
	threshold := new(big.Rat).Quo(new(big.Rat).Mul(new(big.Rat).Sub(target, offset), denominator), numerator)
	floor := new(big.Int).Div(threshold.Num(), threshold.Denom())
	floor.Add(floor, big.NewInt(1))
	minimum := new(big.Int).Add(big.NewInt(stringNumber(source["tick"])), big.NewInt(1))
	if floor.Cmp(minimum) < 0 {
		floor = minimum
	}
	if !floor.IsInt64() || floor.Int64() > 1<<53-1 {
		return 0, invalid()
	}
	return floor.Int64(), nil
}
