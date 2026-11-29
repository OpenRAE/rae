package parity

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"go.yaml.in/yaml/v3"

	"github.com/OpenRAE/rae/implementations/go/internal/app/authoring"
)

// mcpRelease is the frozen recording's release version. Version selection is
// an application input, not authoring semantics.
const mcpRelease = "12.0.0"

type mcpArguments map[string]any

func (a mcpArguments) text(name string) string { value, _ := a[name].(string); return value }
func (a mcpArguments) flag(name string) bool   { value, _ := a[name].(bool); return value }

type mcpTool func(context.Context, *authoring.Service, mcpArguments) (string, error)

// mcpTools binds each recorded tool to its one application service.
func mcpTools() map[string]mcpTool {
	return map[string]mcpTool{
		"raes_tool_surface": func(_ context.Context, s *authoring.Service, _ mcpArguments) (string, error) {
			return s.ToolSurface(), nil
		},
		"raes_agent_guidance": func(_ context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.AgentGuidance(a.text("audience"))
		},
		"raes_intended_use_profiles": func(_ context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.IntendedUseProfiles(a.text("profile_id"))
		},
		"raes_reference_manifests": func(_ context.Context, s *authoring.Service, _ mcpArguments) (string, error) {
			return s.ReferenceManifests()
		},
		"sdl_overview": func(_ context.Context, s *authoring.Service, _ mcpArguments) (string, error) {
			return s.Overview(), nil
		},
		"sdl_section_reference": func(_ context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.SectionReference(a.text("section"))
		},
		"sdl_get_example": func(_ context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.Example(a.text("name"))
		},
		"sdl_parser_reference": func(_ context.Context, s *authoring.Service, _ mcpArguments) (string, error) {
			return s.ParserReference()
		},
		"sdl_validation_reference": func(_ context.Context, s *authoring.Service, _ mcpArguments) (string, error) {
			return s.ValidationReference()
		},
		"sdl_parse": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.Parse(ctx, a.text("sdl_content"), a.flag("semantic_validation"), a.flag("accept_migration_syntax"))
		},
		"sdl_validate": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.Validate(ctx, a.text("sdl_content"), a.flag("structural_only"), a.flag("accept_migration_syntax"))
		},
		"sdl_validate_section": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.ValidateSection(ctx, a.text("section"), a.text("section_yaml"), a.text("context_yaml"))
		},
		"sdl_scaffold": func(_ context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.Scaffold(a.text("complexity"), a.text("scenario_name"), a.text("description")), nil
		},
		"sdl_instantiate": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.Instantiate(ctx, a.text("sdl_content"), a.text("parameters_json"))
		},
		"sdl_compile": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.Compile(ctx, a.text("sdl_content"), a.text("parameters_json"), a.flag("accept_migration_syntax"))
		},
		"sdl_plan": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.Plan(ctx, a.text("sdl_content"), a.text("parameters_json"))
		},
		"sdl_design_assessment": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.DesignAssessment(ctx, a.text("sdl_content"), a.text("parameters_json"))
		},
		"sdl_claims_assessment": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.ClaimsAssessment(ctx, a.text("sdl_content"), a.text("parameters_json"))
		},
		"sdl_summarize": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.Summarize(ctx, a.text("sdl_content"))
		},
		"sdl_list_elements": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.ListElements(ctx, a.text("sdl_content"), a.text("section"))
		},
		"sdl_get_element": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.Element(ctx, a.text("sdl_content"), a.text("element_name"))
		},
		"sdl_check_references": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.CheckReferences(ctx, a.text("sdl_content"), a.text("element_name"))
		},
		"sdl_diagram": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.Diagram(ctx, a.text("sdl_content"))
		},
		"sdl_completions": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.Completions(ctx, a.text("sdl_content"), a.text("cursor_path"), a.text("prefix"))
		},
		"sdl_references": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.References(ctx, a.text("sdl_content"), a.text("symbol"))
		},
		"sdl_format": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.Format(ctx, a.text("sdl_content"))
		},
		"sdl_diagnostics": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.Diagnostics(ctx, a.text("sdl_content"), a.flag("semantic_validation"))
		},
		"sdl_apply_edit": func(ctx context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.ApplyEdit(ctx, a.text("sdl_content"), a.text("operation"), a.text("pointer"), a.text("value_json"))
		},
		"experiment_validate": func(_ context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.ExperimentValidate(a.text("spec_content"))
		},
		"experiment_scaffold": func(_ context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.ExperimentScaffold(a.text("complexity"), a.text("spec_id"), a.text("task_ref_id")), nil
		},
		"experiment_get_example": func(_ context.Context, s *authoring.Service, a mcpArguments) (string, error) {
			return s.ExperimentExample(a.text("name"))
		},
	}
}

type mcpSchema struct {
	InputSchema struct {
		Properties map[string]struct {
			Type    string `json:"type"`
			Default any    `json:"default"`
		} `json:"properties"`
		Required []string `json:"required"`
	} `json:"inputSchema"`
}

// mcpRegistry reads the recorded tool schemas, which bind arguments as the
// reference transport does.
var mcpRegistry = sync.OnceValues(func() (map[string]mcpSchema, error) { //nolint:gochecknoglobals // Immutable recorded input, loaded once.
	matches, err := filepath.Glob("testdata/cases/mcp-schema/registry/*.json")
	if err != nil || len(matches) != 1 {
		return nil, errors.New("mcp runner: missing recorded tool registry")
	}
	raw, err := os.ReadFile(matches[0])
	if err != nil {
		return nil, err
	}
	var recorded struct {
		Result struct {
			Tools map[string]mcpSchema `json:"tools"`
		} `json:"result"`
	}
	if err = json.Unmarshal(raw, &recorded); err != nil {
		return nil, err
	}
	return recorded.Result.Tools, nil
})

var mcpService = sync.OnceValues(func() (*authoring.Service, error) { //nolint:gochecknoglobals // An immutable owner loaded once.
	return authoring.New(authoring.Options{Release: mcpRelease})
})

func mcpRunner(name string, tool mcpTool) Runner {
	return func(ctx context.Context, c Case) (json.RawMessage, error) {
		service, err := mcpService()
		if err != nil {
			return nil, err
		}
		registry, err := mcpRegistry()
		if err != nil {
			return nil, err
		}
		arguments, ok := bindMCP(registry[name], c.Files["arguments.json"])
		if !ok {
			return json.Marshal(map[string]any{termIsError: true})
		}
		output, err := tool(ctx, service, arguments)
		if err != nil {
			// The reference boundary returns a fixed error result for an unexpected failure.
			return json.Marshal(map[string]any{termIsError: true})
		}
		text := machineText(output)
		return json.Marshal(map[string]any{"content": []any{map[string]any{"type": termText, termText: text}}, termIsError: false, "structured_content": map[string]any{"result": text}})
	}
}

// bindMCP applies schema defaults and type checks to recorded arguments.
func bindMCP(schema mcpSchema, raw []byte) (mcpArguments, bool) {
	var supplied map[string]any
	if json.Unmarshal(raw, &supplied) != nil {
		return nil, false
	}
	bound := mcpArguments{}
	for _, name := range schema.InputSchema.Required {
		if _, present := supplied[name]; !present {
			return nil, false
		}
	}
	for name, property := range schema.InputSchema.Properties {
		value, present := supplied[name]
		if !present {
			value = property.Default
		}
		switch property.Type {
		case "string":
			if _, ok := value.(string); !ok {
				return nil, false
			}
		case "boolean":
			if _, ok := value.(bool); !ok {
				return nil, false
			}
		}
		bound[name] = value
	}
	return bound, true
}

// machineText mirrors the recorder: JSON text is projected, YAML text keeps a
// mapping or sequence, and other text has no machine-readable value. The
// recorder used YAML 1.1, so plain boolean words resolve to booleans.
func machineText(text string) any {
	var decoded any
	if json.Unmarshal([]byte(text), &decoded) == nil {
		return machinePayload(decoded, false)
	}
	var value any
	if yaml.Unmarshal([]byte(text), &value) != nil {
		return nil
	}
	switch value.(type) {
	case map[string]any, []any:
		return yaml11(value)
	default:
		return nil
	}
}

// yaml11 applies the YAML 1.1 boolean words that YAML 1.2 reads as text.
func yaml11(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, item := range typed {
			typed[key] = yaml11(item)
		}
	case []any:
		for i, item := range typed {
			typed[i] = yaml11(item)
		}
	case string:
		switch typed {
		case "yes", "Yes", "YES", "on", "On", "ON", "y", "Y":
			return true
		case "no", "No", "NO", "off", "Off", "OFF", "n", "N":
			return false
		}
	}
	return value
}
