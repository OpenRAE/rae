package parity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

func httpTrace(ctx context.Context, c Case) (result json.RawMessage, err error) {
	var script struct {
		Requests []struct {
			participantHTTPRequest

			Save map[string]string `json:"save"`
		} `json:"requests"`
	}
	if err = json.Unmarshal(c.Files["request.json"], &script); err != nil {
		return nil, err
	}
	handler, err := openRecordedHTTP(ctx, participantHTTPRequest{})
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, handler.Close()) }()
	responses := make([]json.RawMessage, 0, len(script.Requests))
	bindings := map[string]string{}
	for _, step := range script.Requests {
		input := step.participantHTTPRequest
		for name, value := range bindings {
			input.Path = strings.ReplaceAll(input.Path, "${"+name+"}", value)
		}
		raw, err := input.requestBody(c.Files)
		if err != nil {
			return nil, err
		}
		request, err := http.NewRequestWithContext(ctx, input.Method, input.Path, bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		response, err := serveRecordedHTTP(handler, request, input)
		if err != nil {
			return nil, err
		}
		responses = append(responses, response)
		if saveErr := saveTraceBindings(response, step.Save, bindings); saveErr != nil {
			return nil, saveErr
		}
	}
	return json.Marshal(map[string]any{"responses": responses})
}

func saveTraceBindings(response json.RawMessage, save map[string]string, bindings map[string]string) error {
	if len(save) == 0 {
		return nil
	}
	value, err := decodeResult(response)
	if err != nil {
		return err
	}
	for name, pointer := range save {
		text, err := tracePointerText(value, pointer)
		if err != nil {
			return err
		}
		bindings[name] = text
	}
	return nil
}

func tracePointerText(value any, pointer string) (string, error) {
	for component := range strings.SplitSeq(strings.Trim(pointer, "/"), "/") {
		fields, ok := value.(map[string]any)
		if !ok {
			return "", errors.New("HTTP trace binding path is absent")
		}
		value = fields[component]
	}
	text, ok := value.(string)
	if !ok {
		return "", errors.New("HTTP trace binding is not text")
	}
	return text, nil
}
