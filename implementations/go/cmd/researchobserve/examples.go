package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing/fstest"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type observedSDLExample struct {
	Document       any                         `json:"document"`
	AuthoredFields []string                    `json:"authored_fields"`
	Diagnostics    []observedExampleDiagnostic `json:"diagnostics"`
}

type observedExampleDiagnostic struct {
	Code    string `json:"code"`
	Pointer string `json:"pointer"`
	Message string `json:"message"`
}

func (request observationInput) parseSources(fields map[string]json.RawMessage) (observationInput, error) {
	expectedFields, headerErr := parseSourceFields(&request, fields)
	if headerErr != nil {
		return observationInput{}, headerErr
	}
	sourceFields, err := observationObject(fields["sources"])
	if err != nil || len(fields) != expectedFields || !observationString(fields["entry"], &request.entry) || sourceFields[request.entry] == nil {
		return observationInput{}, errors.New("example request requires an entry in the supplied source map")
	}
	request.sources = make(map[string][]byte, len(sourceFields))
	for name, value := range sourceFields {
		if !fs.ValidPath(name) || name == "." || strings.ContainsRune(name, 0) || slices.Contains(strings.Split(name, "/"), ".secrets") {
			return observationInput{}, errors.New("invalid example source path")
		}
		var data []byte
		if err := json.Unmarshal(value, &data); err != nil || data == nil {
			return observationInput{}, errors.New("example source must be Base64")
		}
		request.sources[name] = data
	}
	return request, nil
}

func parseSourceFields(request *observationInput, fields map[string]json.RawMessage) (int, error) {
	switch request.operation {
	case expExampleOp:
		return 2, nil
	case portableSDLOp:
		if !observationString(fields["kind"], &request.kind) || !slices.Contains([]string{"parse", "compile"}, request.kind) {
			return 0, errors.New("invalid portable SDL kind")
		}
		if raw, present := fields["case_id"]; present {
			if !observationString(raw, &request.caseID) {
				return 0, errors.New("invalid historical SDL case id")
			}
			return 4, nil
		}
		return 3, nil
	default:
		if !observationString(fields["kind"], &request.kind) || !slices.Contains([]string{"scenario", "fragment", "template"}, request.kind) {
			return 0, errors.New("invalid SDL example kind")
		}
		return 3, nil
	}
}

func observeExample(ctx context.Context, request observationInput) (observationOutput, error) {
	response := observationOutput{Version: 1, Operation: request.operation}
	if request.operation == expExampleOp {
		tree := fstest.MapFS{request.entry: &fstest.MapFile{Data: request.sources[request.entry]}}
		document, err := admission.LoadExperiment(tree, request.entry, nil)
		if err != nil {
			response.Refusal = modelRefusal(err, experimentExampleMessage(err, request.sources[request.entry]))
		} else {
			response.Result = struct {
				Document json.RawMessage `json:"document"`
			}{Document: document.JSON()}
		}
		return response, ctx.Err()
	}
	result, err := observeSDLExample(ctx, request)
	if err != nil {
		response.Refusal = modelRefusal(err, sdlExampleMessage(err, request.sources[request.entry]))
		for _, row := range source.Diagnostics(err) {
			response.Refusal.Diagnostics = append(response.Refusal.Diagnostics, observationDiagnostic{Code: row.Code, Pointer: row.Pointer})
		}
	} else {
		response.Result = result
	}
	return response, ctx.Err()
}

func observeSDLExample(ctx context.Context, request observationInput) (observedSDLExample, error) {
	options := source.DefaultOptions()
	options.Name = request.entry
	if request.kind == "template" {
		options.KeyScope = "literal"
	}
	document, err := source.Decode(request.sources[request.entry], options)
	if err != nil {
		return observedSDLExample{}, err
	}
	fields := append([]string{}, document.View().Keys()...)
	result := observedSDLExample{AuthoredFields: fields, Diagnostics: []observedExampleDiagnostic{}}
	if request.kind != "scenario" {
		result.Document = document.Value()
		return result, nil
	}
	scenario, err := sdl.ParseSourceWithContext(ctx, sdl.SourceContext{Root: request.entry, Sources: request.sources}, sdl.DefaultParseOptions())
	if err != nil {
		return observedSDLExample{}, err
	}
	advisories, err := sdl.Validate(scenario)
	if err != nil {
		return observedSDLExample{}, err
	}
	result.Document = scenario.Document()
	for _, row := range advisories {
		result.Diagnostics = append(result.Diagnostics, observedExampleDiagnostic{Code: row.Code, Pointer: row.Pointer, Message: row.Message})
	}
	return result, nil
}
