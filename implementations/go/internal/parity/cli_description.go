package parity

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/command/authoring"
	"github.com/OpenRAE/rae/implementations/go/runtime/command"
)

// cliDescription projects native parser declarations into the recorder's
// framework-neutral parameter facts plus its retained Click type labels.
// It never reads a Case's expected result.
func cliDescription(_ context.Context, _ Case) (json.RawMessage, error) {
	registry := map[string][]map[string]any{}
	for _, leaf := range command.Commands() {
		for i := range len(leaf.Path) {
			group := strings.Join(leaf.Path[:i], " ")
			if _, ok := registry[group]; !ok {
				registry[group] = []map[string]any{}
			}
		}
		path := strings.Join(leaf.Path, " ")
		parameters := make([]map[string]any, len(leaf.Parameters))
		for i, p := range leaf.Parameters {
			parameters[i] = recordedParameter(p)
		}
		registry[path] = parameters
	}
	return json.Marshal(map[string]any{"commands": registry})
}

func recordedParameter(p authoring.Parameter) map[string]any {
	options := append([]string{}, p.Options...)
	kind := "option"
	if len(options) == 0 {
		kind = "argument"
		options = []string{p.Name}
	}
	result := map[string]any{parameterNameKey: p.Name, "opts": options, "secondary_opts": []string{}, "param_type_name": kind,
		"required": p.Required, "default": p.Default, "nargs": 1, "multiple": p.Multiple, "envvar": nil, "type": recordedParameterType(p)}
	if kind == "option" {
		var flagValue any
		if p.Kind == booleanParameter {
			flagValue = true
		}
		result["is_flag"], result["flag_value"], result["count"], result["hidden"] = p.Kind == booleanParameter, flagValue, false, false
	}
	return result
}

func recordedParameterType(p authoring.Parameter) map[string]any {
	switch p.Kind {
	case booleanParameter:
		return map[string]any{parameterNameKey: booleanParameter, parameterTypeKey: "Bool"}
	case "path":
		return map[string]any{parameterNameKey: "path", parameterTypeKey: "TyperPath", "allow_dash": false, "dir_okay": true, "file_okay": true, "exists": p.Existing, "readable": true, "writable": false}
	case "choice":
		return map[string]any{parameterNameKey: "choice", parameterTypeKey: "TyperChoice", "choices": p.Choices, "case_sensitive": p.Name != "log_level"}
	default:
		return map[string]any{parameterNameKey: "text", parameterTypeKey: "String"}
	}
}
