package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

func sdlExampleMessage(err error, raw []byte) string {
	rows := source.Diagnostics(err)
	var keys []string
	for _, row := range rows {
		switch row.Code {
		case "sdl.explicit_tag":
			return "Explicit YAML tags are not valid sdl-yaml/v1 authoring syntax."
		case "sdl.directive":
			return "YAML directives are not valid sdl-yaml/v1 authoring syntax."
		case "sdl.mapping_key_conflict", "sdl.noncanonical_merge":
			keys = append(keys, exampleMappingMessage(row))
		}
	}
	if len(keys) > 0 {
		return "SDL mapping-key validation failed:\n  " + strings.Join(keys, "\n  ")
	}
	if len(rows) == 1 && rows[0].Code == "sdl.model.invalid" {
		if reason := exampleConditionInterval(rows[0].Pointer, raw); reason != "" {
			return "SDL model validation failed at " + rows[0].Pointer + ": " + reason
		}
	}
	return err.Error()
}

func exampleMappingMessage(row source.Diagnostic) string {
	message := "YAML merge keys are migration syntax, not canonical sdl-yaml/v1."
	if row.Code == "sdl.mapping_key_conflict" && len(row.AuthoredKeys) == 2 {
		first, current := row.AuthoredKeys[0], row.AuthoredKeys[1]
		if first == current {
			message = fmt.Sprintf("Duplicate mapping key '%s'.", current)
		} else {
			segments := witnessPointer(row.Pointer)
			canonical := ""
			if len(segments) > 0 {
				canonical = segments[len(segments)-1]
			}
			message = fmt.Sprintf("Structural field keys '%s' and '%s' both address '%s'.", first, current, canonical)
		}
	}
	pointer := row.Pointer
	if pointer == "" {
		pointer = "/"
	}
	start := row.Range.Start
	message = fmt.Sprintf("[%s] %s at line %d, column %d: %s", row.Code, pointer, start.Line, start.Column, message)
	if related := row.Related; related != nil {
		message += fmt.Sprintf(" First declaration at line %d, column %d.", related.Start.Line, related.Start.Column)
	}
	return message
}

func exampleConditionInterval(pointer string, raw []byte) string {
	segments := witnessPointer(pointer)
	if len(segments) != 2 || segments[0] != "conditions" {
		return ""
	}
	document, err := source.Decode(raw, source.DefaultOptions())
	if err != nil {
		return ""
	}
	value := document.View().Child(segments[0]).Child(segments[1]).Child("interval")
	if _, quoted := value.Scalar(); quoted {
		return "interval must be an integer"
	}
	return ""
}

func experimentExampleMessage(err error, raw []byte) string {
	pointers := validation.InstancePointers(err)
	details, decodeErr := source.Decode(raw, source.DefaultOptions())
	if decodeErr != nil {
		return err.Error()
	}
	if len(pointers) == 0 {
		if issues := experimentExampleRootIssues(details.View()); len(issues) != 0 {
			return experimentContractMessage(issues)
		}
		return err.Error()
	}
	undeclared := validation.UndeclaredPointers(err)
	view := details.Value()
	issues := make([]string, 0, min(len(pointers), 8))
	for _, pointer := range pointers[:cap(issues)] {
		code := witnessFailureType(view, witnessPointer(pointer), slices.Contains(undeclared, pointer), false)
		issues = append(issues, pointer+": "+code)
	}
	return experimentContractMessage(issues)
}

func experimentExampleRootIssues(view source.View) []string {
	if view.Kind() != "mapping" {
		return nil
	}
	schemas, err := validation.New(nil)
	if err != nil {
		return nil
	}
	raw, err := schemas.Schema("experiment-authoring-input-v1")
	if err != nil {
		return nil
	}
	var schema struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil
	}
	keys := view.Keys()
	var issues []string
	for _, field := range schema.Required {
		if !slices.Contains(keys, field) {
			issues = append(issues, "/"+field+": missing")
		}
	}
	escape := strings.NewReplacer("~", "~0", "/", "~1")
	for _, field := range keys {
		if _, known := schema.Properties[field]; !known {
			issues = append(issues, "/"+escape.Replace(field)+": extra_forbidden")
		}
	}
	return issues
}

func experimentContractMessage(issues []string) string {
	return "Experiment spec contract validation failed:\n" + strings.Join(issues[:min(len(issues), 8)], "\n")
}
