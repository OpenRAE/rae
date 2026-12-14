package main

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// The retained fingerprint hashes the reference diagnostic's JSON rendering
// as a string. Native diagnostics remain the authority for the refusal.
func formalDiagnosticProjection(parseErr error, request observationInput) (string, string, error) {
	if semantic, ok := errors.AsType[diagnostic.Error](parseErr); ok && semantic.Code() == "sdl-semantic-invalid" {
		return formalSemanticDiagnostic(semantic.Diagnostics())
	}
	rows := source.Diagnostics(parseErr)
	if len(rows) == 1 && rows[0].Code == "sdl.model.invalid" && strings.Count(rows[0].Pointer, "/") == 1 {
		return formalUnknownField(rows[0].Pointer, request.entry)
	}
	return "", "", errors.New("formal parse diagnostic has no retained compatibility projection")
}
func formalSemanticDiagnostic(rows []diagnostic.Diagnostic) (string, string, error) {
	parts := make([]string, 0, len(rows))
	for _, row := range rows {
		part, err := formalJSONString(row.Message)
		if err != nil {
			return "", "", err
		}
		parts = append(parts, part)
	}
	return "SDLValidationError", "[" + strings.Join(parts, ", ") + "]", nil
}
func formalUnknownField(pointer, entry string) (string, string, error) {
	parser, err := authoring.New(source.DefaultLimits())
	if err != nil {
		return "", "", err
	}
	catalog, err := parser.ResearchCatalog()
	if err != nil {
		return "", "", err
	}
	for _, field := range catalog.Fields {
		if pointer == "/"+field.Name {
			return "", "", errors.New("formal parse diagnostic has no retained compatibility projection")
		}
	}
	message := "<repo>/" + entry + ": SDL model validation failed at " + pointer + ": Extra inputs are not permitted"
	payload, err := formalJSONString(message)
	return "SDLParseError", payload, err
}

func formalJSONString(value string) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	raw, err = canonjson.Sorted(raw, false)
	return string(raw), err
}

// These empty members were omitted by the retained reference fingerprint.
// Keep every nonempty value and every other compiled member unchanged.
func legacyFormalCompilation(compiled map[string]any) {
	for _, name := range []string{"safe_states", "participant_episode_policies"} {
		empty := compiled[name] == nil
		switch value := compiled[name].(type) {
		case []any:
			empty = len(value) == 0
		case map[string]any:
			empty = len(value) == 0
		}
		if empty {
			delete(compiled, name)
		}
	}
	if specifications, ok := compiled["behavior_specifications"].(map[string]any); ok {
		for _, value := range specifications {
			if specification, ok := value.(map[string]any); ok && specification["episode_policy_address"] == "" {
				delete(specification, "episode_policy_address")
			}
		}
	}
}
