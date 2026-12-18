package parity

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// A fresh receipt introduces a UUID. Validate each introduction, then normalize
// that same identity throughout the trace, keeping links to later readback.
func httpTraceComparison(raw json.RawMessage) (json.RawMessage, error) {
	value, err := decodeResult(raw)
	if err != nil {
		return nil, err
	}
	trace, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("HTTP trace is not an object")
	}
	responses, ok := trace["responses"].([]any)
	if !ok {
		return nil, errors.New("HTTP trace has no responses")
	}
	identities := map[string]string{}
	for _, raw := range responses {
		id, err := introducedReceiptID(raw)
		if err != nil {
			return nil, err
		}
		if id == "" {
			continue
		}
		if _, found := identities[id]; !found {
			identities[id] = "operation:" + strconv.Itoa(len(identities)+1)
		}
	}

	return json.Marshal(traceIdentityProjection(value, identities))
}

func introducedReceiptID(raw any) (string, error) {
	response, ok := raw.(map[string]any)
	if !ok {
		return "", errors.New("HTTP trace response is not an object")
	}
	body, ok := response["body"].(map[string]any)
	if !ok || body["schema_version"] != "runtime-operation/v1" {
		return "", nil
	}
	if _, receipt := body["accepted"]; !receipt {
		return "", nil
	}
	id, ok := body["operation_id"].(string)
	if !ok || !participantReceiptID.MatchString(id) {
		return "", errors.New("HTTP trace receipt has no version 4 UUID")
	}
	return id, nil
}

func traceIdentityProjection(value any, identities map[string]string) any {
	switch typed := value.(type) {
	case string:
		for id, label := range identities {
			typed = strings.ReplaceAll(typed, id, label)
		}
		return typed
	case []any:
		for i, item := range typed {
			typed[i] = traceIdentityProjection(item, identities)
		}
		return typed
	case map[string]any:
		for key, item := range typed {
			typed[key] = traceIdentityProjection(item, identities)
		}
		return typed
	default:
		return value
	}
}
