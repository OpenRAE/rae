package parity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// mcpRegistry reads the tool list from a session of the production adapter.
func mcpRegistry(ctx context.Context, _ Case) (json.RawMessage, error) {
	server, err := mcpServer()
	if err != nil {
		return nil, err
	}
	requests := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"parity","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	}, "\n") + "\n"
	var output bytes.Buffer
	if err = server.Serve(ctx, io.NopCloser(strings.NewReader(requests)), &output); err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(&output)
	var initialized, listed struct {
		Result struct {
			Tools []map[string]any `json:"tools"`
		} `json:"result"`
	}
	if err = errors.Join(decoder.Decode(&initialized), decoder.Decode(&listed)); err != nil {
		return nil, err
	}
	tools := map[string]any{}
	for _, tool := range listed.Result.Tools {
		name, _ := tool[parameterNameKey].(string)
		if _, duplicate := tools[name]; name == "" || duplicate {
			return nil, errors.New("the tool list has an absent or repeated name")
		}
		tools[name] = schemaMachine(tool)
	}
	return json.Marshal(map[string]any{"tools": tools})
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
