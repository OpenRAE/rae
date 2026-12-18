package parity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
)

func httpDescription(ctx context.Context, _ Case) (result json.RawMessage, err error) {
	handler, err := openRecordedHTTP(ctx, participantHTTPRequest{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := handler.Close(); closeErr != nil {
			err = closeErr
		}
	}()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://testserver/openapi.json", nil)
	if err != nil {
		return nil, err
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	value, err := decodeResult(response.Body.Bytes())
	if err != nil {
		return nil, err
	}
	return json.Marshal(schemaMachine(value))
}

func schemaMachine(value any) any {
	switch typed := value.(type) {
	case []any:
		rows := make([]any, len(typed))
		for i, row := range typed {
			rows[i] = schemaMachine(row)
		}
		return rows
	case map[string]any:
		result := map[string]any{}
		for key, item := range typed {
			switch key {
			case "description", "title", "summary":
				continue
			case "default", "const", "enum":
				result[key] = item
			case "properties", "$defs", "definitions", "patternProperties", "dependentSchemas":
				result[key] = namedSchemas(item)
			default:
				result[key] = schemaMachine(item)
			}
		}
		return result
	default:
		return value
	}
}

func namedSchemas(item any) any {
	named, ok := item.(map[string]any)
	if !ok {
		return schemaMachine(item)
	}
	values := map[string]any{}
	for name, schema := range named {
		values[name] = schemaMachine(schema)
	}
	return values
}
