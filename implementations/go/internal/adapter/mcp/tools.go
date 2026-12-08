package mcp

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/internal/app/authoring"
)

// handler calls the one authoring service of a tool with bound arguments.
type handler func(context.Context, *authoring.Service, arguments) (string, error)

func constant(text func(*authoring.Service) string) handler {
	return func(_ context.Context, s *authoring.Service, _ arguments) (string, error) { return text(s), nil }
}

// handlers binds each tool name to its service.
func handlers() map[string]handler {
	return map[string]handler{
		"raes_tool_surface": constant((*authoring.Service).ToolSurface),
		"sdl_overview":      constant((*authoring.Service).Overview),
		"raes_reference_manifests": func(_ context.Context, s *authoring.Service, _ arguments) (string, error) {
			return s.ReferenceManifests()
		},
		"sdl_parser_reference": func(_ context.Context, s *authoring.Service, _ arguments) (string, error) { return s.ParserReference() },
		"sdl_validation_reference": func(_ context.Context, s *authoring.Service, _ arguments) (string, error) {
			return s.ValidationReference()
		},
		"raes_agent_guidance": func(_ context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.AgentGuidance(a.text("audience"))
		},
		"raes_intended_use_profiles": func(_ context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.IntendedUseProfiles(a.text("profile_id"))
		},
		"sdl_section_reference": func(_ context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.SectionReference(a.text("section"))
		},
		"sdl_get_example": func(_ context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.Example(a.text("name"))
		},
		"sdl_parse": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.Parse(ctx, a.text("sdl_content"), a.flag("semantic_validation"), a.flag("accept_migration_syntax"))
		},
		"sdl_validate": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.Validate(ctx, a.text("sdl_content"), a.flag("structural_only"), a.flag("accept_migration_syntax"))
		},
		"sdl_validate_section": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.ValidateSection(ctx, a.text("section"), a.text("section_yaml"), a.text("context_yaml"))
		},
		"sdl_scaffold": func(_ context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.Scaffold(a.text("complexity"), a.text("scenario_name"), a.text("description")), nil
		},
		"sdl_instantiate": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.Instantiate(ctx, a.text("sdl_content"), a.text("parameters_json"))
		},
		"sdl_compile": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.Compile(ctx, a.text("sdl_content"), a.text("parameters_json"), a.flag("accept_migration_syntax"))
		},
		"sdl_plan": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.Plan(ctx, a.text("sdl_content"), a.text("parameters_json"))
		},
		"sdl_design_assessment": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.DesignAssessment(ctx, a.text("sdl_content"), a.text("parameters_json"))
		},
		"sdl_claims_assessment": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.ClaimsAssessment(ctx, a.text("sdl_content"), a.text("parameters_json"))
		},
		"sdl_summarize": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.Summarize(ctx, a.text("sdl_content"))
		},
		"sdl_list_elements": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.ListElements(ctx, a.text("sdl_content"), a.text("section"))
		},
		"sdl_get_element": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.Element(ctx, a.text("sdl_content"), a.text("element_name"))
		},
		"sdl_check_references": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.CheckReferences(ctx, a.text("sdl_content"), a.text("element_name"))
		},
		"sdl_diagram": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.Diagram(ctx, a.text("sdl_content"))
		},
		"sdl_completions": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.Completions(ctx, a.text("sdl_content"), a.text("cursor_path"), a.text("prefix"))
		},
		"sdl_references": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.References(ctx, a.text("sdl_content"), a.text("symbol"))
		},
		"sdl_format": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.Format(ctx, a.text("sdl_content"))
		},
		"sdl_diagnostics": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.Diagnostics(ctx, a.text("sdl_content"), a.flag("semantic_validation"))
		},
		"sdl_apply_edit": func(ctx context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.ApplyEdit(ctx, a.text("sdl_content"), a.text("operation"), a.text("pointer"), a.text("value_json"))
		},
		"experiment_validate": func(_ context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.ExperimentValidate(a.text("spec_content"))
		},
		"experiment_scaffold": func(_ context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.ExperimentScaffold(a.text("complexity"), a.text("spec_id"), a.text("task_ref_id")), nil
		},
		"experiment_get_example": func(_ context.Context, s *authoring.Service, a arguments) (string, error) {
			return s.ExperimentExample(a.text("name"))
		},
	}
}
