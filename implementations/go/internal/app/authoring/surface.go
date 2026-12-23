package authoring

import (
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/processor"
)

// ToolSurface describes the tool families and the recommended workflow.
func (s *Service) ToolSurface() string { return s.surface }

// surfaceText renders the fixed tool surface once, when the service loads.
func surfaceText() (string, error) {
	return jsonText(map[string]any{
		"surface": "raes",
		"intent":  "Author, parse, validate, inspect, assess, and dry-run OpenRAE scenarios for researchers and range designers.",
		"recommended_workflow": []string{"raes_agent_guidance", "raes_intended_use_profiles", termSDLOverview, termSDLSectionReference, "sdl_scaffold or user-authored SDL",
			"sdl_completions / sdl_diagnostics / sdl_apply_edit while authoring", "sdl_parse", termSDLValidate, termSDLDesignAssessment, "sdl_compile", termSDLPlan, termSDLClaimsAssessment},
		"tool_families": map[string][]string{
			"reference":             {termSDLOverview, termSDLSectionReference, "sdl_get_example", "sdl_parser_reference", "sdl_validation_reference"},
			"authoring":             {"sdl_scaffold", termSDLValidate, "sdl_validate_section", "sdl_instantiate"},
			"experiment_authoring":  {"experiment_scaffold", "experiment_validate", "experiment_get_example"},
			"language_service":      {"sdl_completions", "sdl_references", "sdl_format", "sdl_diagnostics", "sdl_apply_edit"},
			"parsing":               {"sdl_parse"},
			"inspection":            {"sdl_summarize", "sdl_list_elements", "sdl_get_element", "sdl_check_references", "sdl_diagram"},
			"experiment_operations": {"sdl_compile", termSDLPlan, "raes_reference_manifests"},
			"assessment":            {termSDLDesignAssessment, termSDLClaimsAssessment},
			"guidance":              {"raes_agent_guidance", "raes_intended_use_profiles"},
		},
		"boundaries": []string{
			"This surface helps design and assess scenarios; it does not expose participant cyber actions such as scan, exploit, SSH, command execution, or hidden-state access.",
			"Planning is a dry-run against declared manifests. Actual run claims require runtime results, evidence, and provenance.",
			"Participant skill, causality, visibility, and evidence claims require participant contracts and run evidence beyond basic SDL validity.",
		},
	})
}

// ReferenceManifests summarizes the reference processor and backend manifests.
func (s *Service) ReferenceManifests() (string, error) {
	processorManifest, err := processor.Manifest(s.options.Release, nil)
	if err != nil {
		return "", err
	}
	processorDocument, err := genericDocument(processorManifest)
	if err != nil {
		return "", err
	}
	backend, err := s.backendDocument()
	if err != nil {
		return "", err
	}
	return jsonText(map[string]any{termStatus: "ok", "processor": manifestSummary(processorDocument), "backend": manifestSummary(backend)})
}

func genericDocument(value any) (map[string]any, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var document map[string]any
	return document, unmarshal(raw, &document)
}

func manifestSummary(payload map[string]any) map[string]any {
	capabilities, _ := payload["capabilities"].(map[string]any)
	sections := make([]string, 0, len(capabilities))
	for name := range capabilities {
		sections = append(sections, name)
	}
	slices.Sort(sections)
	return map[string]any{
		"identity": payload["identity"], "supported_contract_versions": orEmpty(payload["supported_contract_versions"], []any{}),
		"compatibility": orEmpty(payload["compatibility"], map[string]any{}), "capability_sections": sections,
		"realization_support": orEmpty(payload["realization_support"], []any{}), "concept_bindings": orEmpty(payload["concept_bindings"], []any{}),
	}
}

// orEmpty returns fallback for an absent or empty value, as the reference does.
func orEmpty(value, fallback any) any {
	switch typed := value.(type) {
	case nil:
		return fallback
	case []any:
		if len(typed) == 0 {
			return fallback
		}
	case map[string]any:
		if len(typed) == 0 {
			return fallback
		}
	}
	return value
}
