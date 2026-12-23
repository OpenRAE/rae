package authoring

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/internal/app/pipeline"
)

// DesignAssessment reports stage status, design notes and diagnostics.
func (s *Service) DesignAssessment(ctx context.Context, content, parameters string) (string, error) {
	planned, refusal, err := s.compile(ctx, content, parameters, false, pipeline.Planning)
	if refusal != "" || err != nil {
		return refusal, err
	}
	fields, err := genericDocument(planned.Instance.Document())
	if err != nil {
		return "", err
	}
	model := planned.Compilation.Model().View()
	summary, err := planSummary(planned)
	if err != nil {
		return "", err
	}
	instantiation, err := instantiationSummary(planned.Instance)
	if err != nil {
		return "", err
	}
	status := "ready_for_review"
	if hasErrors(planned.Plan.Diagnostics) {
		status = "needs_attention"
	}
	completed := stages(planned.Completed[:len(planned.Completed)-1])
	return jsonText(map[string]any{termStatus: status, termStages: append(completed, stageOK("planning", "reference backend dry-run")),
		termScenario:    map[string]any{termName: fields[termName], termPopulatedSections: sectionCounts(fields, operationSections), termInstantiation: instantiation},
		"runtime_model": runtimeSummary(model), "plan": summary, "design_notes": designNotes(fields, planned), termDiagnostics: modelDiagnostics(planned.Plan.Diagnostics, "assessment")})
}

// ClaimsAssessment reports which claims a scenario can support.
func (s *Service) ClaimsAssessment(ctx context.Context, content, parameters string) (string, error) {
	planned, refusal, err := s.compile(ctx, content, parameters, false, pipeline.Planning)
	if refusal != "" || err != nil {
		return refusal, err
	}
	fields, err := genericDocument(planned.Instance.Document())
	if err != nil {
		return "", err
	}
	return jsonText(map[string]any{termStatus: "assessed", termScenario: map[string]any{termName: fields[termName], termPopulatedSections: sectionCounts(fields, operationSections)},
		"claims": claims(fields, planned), termDiagnostics: modelDiagnostics(planned.Plan.Diagnostics, "claims")})
}

type note struct {
	Topic    string `json:"topic"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

func designNotes(fields map[string]any, planned pipeline.Result) []note {
	notes := []note{}
	objectives, _ := fields[termObjectives].(map[string]any)
	if len(objectives) == 0 {
		notes = append(notes, note{termObjectives, termWarning, "No objectives are authored; range intent and success criteria may be hard to assess."})
	}
	if len(objectives) > 0 && !anySuccessAssertions(objectives) {
		notes = append(notes, note{"assessment", termWarning, "Objectives exist without any backend-neutral success assertions; objective truth is under-specified."})
	}
	agents := members(fields[termAgents]) > 0
	if agents && members(fields[termActionContracts]) == 0 {
		notes = append(notes, note{"participant_actions", termWarning, "Agents declare action names without action contracts; do not treat action names as behavior semantics."})
	}
	if agents && members(fields[termObservationBoundaries]) == 0 {
		notes = append(notes, note{"participant_visibility", termWarning, "Agents are present without observation boundaries; participant-visible state claims are limited."})
	}
	if members(fields[termWorkflows]) > 0 && len(startupOrder(planned)) == 0 {
		notes = append(notes, note{"workflow", termInfo, "Workflows are authored; inspect planning diagnostics if no orchestration startup order is emitted."})
	}
	counts := participantCounts(planned)
	if counts["action-contract"] > 0 && counts["observation-boundary"] > 0 {
		notes = append(notes, note{"participant_semantics", termInfo, "Participant action and observation contract surfaces are present for semantic review."})
	}
	if planned.Plan.Plan.Valid() {
		notes = append(notes, note{"planning", termInfo, "The scenario plans against the reference backend manifest; live execution still requires a concrete target and run evidence."})
	}
	return notes
}

func anySuccessAssertions(objectives map[string]any) bool {
	for _, raw := range objectives {
		objective, _ := raw.(map[string]any)
		success, _ := objective["success"].(map[string]any)
		if members(success[termAssertions]) > 0 {
			return true
		}
	}
	return false
}

func startupOrder(planned pipeline.Result) []string {
	document, err := genericDocument(planned.Plan.Plan.Orchestration())
	if err != nil {
		return nil
	}
	return textList(document["startup_order"])
}

func participantCounts(planned pipeline.Result) map[string]int {
	counts := map[string]int{}
	for _, resource := range planned.Compilation.Model().View().ParticipantResources {
		counts[resource.Kind]++
	}
	return counts
}

type claim struct {
	ID    string `json:"id"`
	Claim string `json:"claim"`
	Basis string `json:"basis"`
}

func claims(fields map[string]any, planned pipeline.Result) map[string][]claim {
	supported := []claim{
		{"authoring-syntax", "SDL YAML parses into the closed OpenRAE SDL model.", "parse_sdl completed successfully."},
		{"semantic-validation", "Static SDL semantic validation passed.", "parse_sdl completed with semantic validation enabled."},
		{termInstantiation, "Variables/defaults can be resolved into a concrete scenario.", "instantiate_scenario completed successfully."},
		{"runtime-compilation", "The scenario can be compiled into the OpenRAE runtime model.", "compile_runtime_model completed successfully."},
	}
	basis := "Planning produced diagnostics that must be resolved."
	if planned.Plan.Plan.Valid() {
		basis = "sdl_plan dry-run is valid."
	}
	conditional := []claim{{"reference-planning", "The scenario can be planned against the reference stub backend manifest.", basis}}
	unsupported := []claim{
		{"live-execution", "The scenario has run successfully in a real range.", "Requires control-plane operation results, runtime snapshots, and backend provenance."},
		{"causal-attribution", "A participant action caused a detection, state change, or outcome.", "Requires evidence-labeled attribution, ordering support, observation support, and run evidence."},
		{"participant-skill", "A participant or agent demonstrated portable cyber skill.", "Requires participant action/observation contracts, scaffold disclosure, trajectory/history, and evaluation evidence."},
		{"assessment-result", "The scenario supports scoring or assessment-result claims.", "Per ADR-073 the SDL no longer authors scoring/reward surfaces; graded scoring and evaluation results live in the experiment/evaluator plane (ADR-055/064/069)."},
	}
	counts := participantCounts(planned)
	if counts["action-contract"] > 0 && counts["observation-boundary"] > 0 && counts["participant-behavior"] > 0 {
		supported = append(supported, claim{"participant-contract-review", "Participant actions and observations can be reviewed as semantic contracts.", "Action contracts, observation boundaries, and participant behavior bindings are compiled."})
	} else if members(fields[termAgents]) > 0 {
		conditional = append(conditional, claim{"participant-behavior", "Participant behavior can be interpreted beyond authored action names.", "Agents are present, but action contracts, observation boundaries, or participant behavior bindings are incomplete."})
	}
	if counts["outcome-interpretation-rule"] > 0 {
		conditional = append(conditional, claim{"outcome-interpretation", "Participant-local outcomes can be mapped into scenario/evaluation/evidence layers.", "Outcome interpretation rules are present; run evidence is still required for realized outcomes."})
	}
	return map[string][]claim{
		"supported": supported, "conditional": conditional, "unsupported_without_more_evidence": unsupported,
		"missing_evidence_for_stronger_claims": {
			{"backend-provenance", "Concrete backend identity, manifest, realization support, and runtime result envelopes.", "Needed for live execution and backend compatibility claims beyond the reference dry run."},
			{"participant-history", "Participant episode history, behavior history, observations, and scaffold exposure record.", "Needed for participant behavior, visibility, and skill claims."},
			{"evidence-record", "Observation/evidence references with capture basis, loss/redaction, ordering, and observer effects.", "Needed for defensible outcome and causality claims."},
		},
	}
}
