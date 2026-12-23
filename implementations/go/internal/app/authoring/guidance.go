package authoring

import (
	"encoding/json"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/profile"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

const guidancePath = "specs/agent-guidance/agent-guidance.yaml"

// AgentGuidance returns the guidance profile, filtered by audience.
func (s *Service) AgentGuidance(audience string) (string, error) {
	key := termAll
	if audience != "" {
		key = strings.ToLower(strings.TrimSpace(audience))
	}
	if !slices.Contains([]string{termAll, "contributor", "operator"}, key) {
		return jsonText(map[string]any{termStatus: termInvalid, termStage: "guidance_filter", termDiagnostics: []any{map[string]string{
			termStage: "guidance_filter", termSeverity: termError, termCode: "agent_guidance.audience", termMessage: "audience must be one of: all, contributor, operator"}}})
	}
	raw, err := fs.ReadFile(s.resources, guidancePath)
	if err != nil {
		return "", err
	}
	options := source.DefaultOptions()
	options.KeyScope, options.MigrationPolicy = "data", "accept"
	document, err := source.Decode(raw, options)
	if err != nil {
		return "", err
	}
	profileDocument, ok := document.Value().(map[string]any)
	if !ok {
		return "", errGuidanceShape
	}
	filterGuidance(profileDocument, key)
	profileDocument[termStatus], profileDocument["audience"] = "ok", key
	return jsonText(profileDocument)
}

func filterGuidance(document map[string]any, audience string) {
	guidance, ok := document["guidance"].(map[string]any)
	if audience == termAll || !ok {
		return
	}
	for category, raw := range guidance {
		entries, isList := raw.([]any)
		if !isList {
			continue
		}
		kept := []any{}
		for _, item := range entries {
			entry, isMap := item.(map[string]any)
			if isMap && slices.ContainsFunc(listValues(entry["audience"]), func(value any) bool { return pyText(value) == audience }) {
				kept = append(kept, entry)
			}
		}
		guidance[category] = kept
	}
}

func listValues(value any) []any { items, _ := value.([]any); return items }

// IntendedUseProfiles returns the profile catalog or one selected profile.
// It reports OpenRAE delivery capability, not a scenario assessment.
func (s *Service) IntendedUseProfiles(profileID string) (string, error) {
	catalog := s.completeness
	base := map[string]any{
		termStatus: "ok", "scope": "raes-delivery-capability", "profile_family": catalog.taxonomy["profile_family"],
		"taxonomy_revision": catalog.taxonomy["revision"], "assessment_revision": catalog.assessment["assessment_revision"], "assessed_on": catalog.assessment["assessed_on"],
		"scenario_assessment": map[string]any{"performed": false, termStatus: "not-assessed",
			"reason": "This tool reports whether OpenRAE delivers the concerns required by an intended-use profile. It does not inspect or certify an individual scenario, experiment, backend, or run."},
	}
	selected := strings.TrimSpace(profileID)
	profiles := listValues(catalog.taxonomy["profiles"])
	if selected == "" {
		summaries := make([]any, 0, len(profiles))
		for _, raw := range profiles {
			item, _ := raw.(map[string]any)
			summaries = append(summaries, catalog.summary(item))
		}
		base["profiles"], base["next_action"] = summaries, "Select one profile_id before authoring or making readiness claims."
		return jsonText(base)
	}
	index := slices.IndexFunc(profiles, func(raw any) bool { item, _ := raw.(map[string]any); return item["profile_id"] == selected })
	if index < 0 {
		ids := make([]any, 0, len(profiles))
		for _, raw := range profiles {
			item, _ := raw.(map[string]any)
			ids = append(ids, item["profile_id"])
		}
		quoted, err := json.Marshal(selected)
		if err != nil {
			return "", err
		}
		base[termStatus] = termInvalid
		base[termDiagnostics] = []any{map[string]any{termCode: "raes.intended_use_profile.unknown", termMessage: "Unknown intended-use profile " + string(quoted) + ".", "available_profile_ids": ids}}
		return jsonText(base)
	}
	item, _ := profiles[index].(map[string]any)
	summary := catalog.summary(item)
	summary["required_concerns"] = catalog.requiredConcerns(item)
	summary["next_tools"] = authoringTools(selected)
	base["profile"] = summary
	return jsonText(base)
}

func authoringTools(profileID string) []string {
	tools := []string{termSDLOverview, termSDLSectionReference, "sdl_scaffold", "sdl_diagnostics", termSDLValidate, termSDLDesignAssessment, termSDLPlan, termSDLClaimsAssessment}
	if profileID == "controlled-experiment-scenario" || profileID == "reproducible-benchmark-study-input" {
		tools = append(tools, "experiment_scaffold", "experiment_get_example", "experiment_validate")
	}
	return tools
}

type completenessCatalog struct {
	taxonomy, assessment map[string]any
	outcomes             map[string]profile.CompletenessResult
}

// loadCompleteness reads the packaged taxonomy and the current assessment,
// and evaluates each profile through the profile owner.
func loadCompleteness() (completenessCatalog, error) {
	schemas, err := validation.New(nil)
	if err != nil {
		return completenessCatalog{}, err
	}
	owner, err := profile.Load(schemas)
	if err != nil {
		return completenessCatalog{}, err
	}
	assessment, err := owner.CompletenessAssessment(profile.CurrentAssessmentRevision)
	if err != nil {
		return completenessCatalog{}, err
	}
	results, err := profile.EvaluateCompleteness(owner.CompletenessTaxonomy(), assessment)
	if err != nil {
		return completenessCatalog{}, err
	}
	catalog := completenessCatalog{outcomes: map[string]profile.CompletenessResult{}}
	for _, result := range results {
		catalog.outcomes[result.ProfileID] = result
	}
	for _, document := range owner.Documents() {
		switch document.Path {
		case completenessTaxonomyPath:
			err = unmarshal(document.JSON, &catalog.taxonomy)
		case completenessAssessmentPath(profile.CurrentAssessmentRevision):
			err = unmarshal(document.JSON, &catalog.assessment)
		}
		if err != nil {
			return completenessCatalog{}, err
		}
	}
	if catalog.taxonomy == nil || catalog.assessment == nil {
		return completenessCatalog{}, errGuidanceShape
	}
	return catalog, nil
}

const completenessTaxonomyPath = "profiles/scientific-completeness/scientific-scenario-completeness-rev1.json"

func completenessAssessmentPath(revision string) string {
	return "profiles/scientific-completeness/delivery-assessment-" + revision + ".json"
}

func (c completenessCatalog) summary(item map[string]any) map[string]any {
	dispositions, _ := item["dispositions"].(map[string]any)
	counts := map[string]int{}
	for _, value := range dispositions {
		counts[pyText(value)]++
	}
	outcome := c.outcomes[pyText(item["profile_id"])]
	blocking := append([]string{}, outcome.BlockingConcerns...)
	return map[string]any{
		"profile_id": item["profile_id"], "title": item["title"], "intended_claim": item["intended_claim"], "disposition_counts": counts,
		"raes_delivery":       map[string]any{"complete": outcome.Complete, "blocking_concern_count": len(blocking), "blocking_concern_ids": blocking},
		"explicit_non_claims": orEmpty(item["explicit_non_claims"], []any{}), "example_refs": orEmpty(item["example_refs"], []any{}),
	}
}

// deliveryDefaults are the assessment member defaults that a full record reports.
var deliveryDefaults = map[string]func() any{ //nolint:gochecknoglobals // A fixed table of constructors.
	"evidence": func() any { return []any{} }, "issue_refs": func() any { return []any{} }, "external_contract_refs": func() any { return []any{} },
	"satisfiability_witness_refs": func() any { return map[string]any{} }, "binding_obligation": func() any { return nil }, "exclusion_rationale": func() any { return nil },
}

func (c completenessCatalog) requiredConcerns(item map[string]any) []any {
	dispositions, _ := item["dispositions"].(map[string]any)
	required := []string{}
	for concern, value := range dispositions {
		if pyText(value) == "required" {
			required = append(required, concern)
		}
	}
	slices.Sort(required)
	concerns, delivery := keyed(c.taxonomy["concerns"]), keyed(c.assessment["concerns"])
	result := make([]any, 0, len(required))
	for _, id := range required {
		result = append(result, concernRecord(concerns[id], delivery[id]))
	}
	return result
}

// concernRecord joins a taxonomy concern with its delivery assessment and the
// reference defaults of absent members.
func concernRecord(concern, delivery map[string]any) map[string]any {
	record := maps.Clone(concern)
	for name, value := range delivery {
		if name != "concern_id" {
			record[name] = value
		}
	}
	for name, empty := range deliveryDefaults {
		if _, present := record[name]; !present {
			record[name] = empty()
		}
	}
	// The catalog is shared by concurrent requests, so each record owns copies.
	evidence := slices.Clone(listValues(record["evidence"]))
	for i, raw := range evidence {
		if entry, ok := raw.(map[string]any); ok {
			entry = maps.Clone(entry)
			if _, present := entry["contract_id"]; !present {
				entry["contract_id"] = nil
			}
			evidence[i] = entry
		}
	}
	if evidence != nil {
		record["evidence"] = evidence
	}
	return record
}

func keyed(value any) map[string]map[string]any {
	result := map[string]map[string]any{}
	for _, raw := range listValues(value) {
		if item, ok := raw.(map[string]any); ok {
			result[pyText(item["concern_id"])] = item
		}
	}
	return result
}
