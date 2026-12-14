package governance

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	scientificCompletenessTool = "scientific-scenario-completeness"
	scientificCompletenessSpec = "specs/sdl/scientific-scenario-completeness.md"
	scientificOp               = "evaluate-completeness"
	scientificProfileID        = "profile_id"
	scientificConcernID        = "concern_id"
	scientificCompleteMark     = "yes"
)

type scientificBundle struct {
	profiles []*mapping
	concerns []*mapping
	outcomes []*mapping
	byID     map[string]*mapping
}

func checkScientificCompleteness(ctx context.Context, repo *repository, request ResearchRequest) (Report, error) {
	observer, err := openResearchObserver(request.ObserverPath, request.ObserverSHA256)
	if err != nil {
		return Report{}, err
	}
	defer func() { _ = observer.file.Close() }()
	result, refusal, err := observer.request(ctx, scientificOp, struct{}{})
	if err != nil {
		return Report{}, err
	}
	if refusal != nil {
		return finish([]Finding{finding("scientific-completeness-invalid", refusal.message, "")}), nil
	}
	bundle, err := readScientificBundle(result)
	if err != nil {
		return Report{}, err
	}
	evidence, err := scientificEvidence(ctx, repo, observer, bundle.concerns)
	if err != nil {
		return Report{}, err
	}
	findings := bundle.profileSet()
	findings = append(findings, evidence...)
	findings = append(findings, scientificPublication(repo, bundle.concerns)...)
	findings = append(findings, bundle.examples(repo)...)
	findings = append(findings, bundle.nonclaims()...)
	summary, err := bundle.summaryFinding(repo)
	if err != nil {
		return Report{}, err
	}
	findings = append(findings, summary...)
	findings = append(findings, bundle.exclusions()...)
	return finish(findings), ctx.Err()
}

func readScientificBundle(result *mapping) (scientificBundle, error) {
	if result.size() != 4 {
		return scientificBundle{}, errors.New("invalid completeness observation")
	}
	catalog, assessment := object(result.get("taxonomy")), object(result.get("assessment"))
	revision := scientificString(result, "assessment_revision")
	if catalog.size() == 0 || assessment.size() == 0 || revision == "" || scientificString(assessment, "assessment_revision") != revision {
		return scientificBundle{}, errors.New("invalid completeness authority")
	}
	profiles, validProfiles := scientificRows(catalog.get("profiles"))
	concerns, validConcerns := scientificRows(assessment.get("concerns"))
	outcomes, validOutcomes := scientificRows(result.get("profiles"))
	if !validProfiles || !validConcerns || !validOutcomes || len(profiles) != len(outcomes) {
		return scientificBundle{}, errors.New("invalid completeness result rows")
	}
	bundle := scientificBundle{profiles: profiles, concerns: concerns, outcomes: outcomes, byID: map[string]*mapping{}}
	for i, outcome := range outcomes {
		id := scientificString(outcome, scientificProfileID)
		_, complete := outcome.get(researchExecutionComplete).(bool)
		_, blockers := outcome.get("blocking_concerns").([]any)
		if outcome.size() != 3 || id == "" || id != scientificString(profiles[i], scientificProfileID) || !complete || !blockers || bundle.byID[id] != nil {
			return scientificBundle{}, errors.New("invalid completeness profile outcome")
		}
		bundle.byID[id] = outcome
	}
	return bundle, nil
}

func scientificRows(value any) ([]*mapping, bool) {
	items, ok := value.([]any)
	if !ok {
		return nil, false
	}
	rows := make([]*mapping, 0, len(items))
	for _, item := range items {
		row := object(item)
		if row == nil {
			return nil, false
		}
		rows = append(rows, row)
	}
	return rows, true
}

func scientificString(row *mapping, name string) string {
	value, _ := row.get(name).(string)
	return value
}

func scientificStrings(row *mapping, name string) []string {
	items, _ := row.get(name).([]any)
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			result = append(result, text)
		}
	}
	return result
}

func (bundle scientificBundle) profileSet() []Finding {
	expected := []string{"controlled-experiment-scenario", "deployable-scenario-intent", "participant-evaluation-scenario", "reproducible-benchmark-study-input", "valid-sdl-fragment"}
	got := slices.Sorted(maps.Keys(bundle.byID))
	if slices.Equal(expected, got) {
		return nil
	}
	message := fmt.Sprintf("REV1 profiles must exactly match %s; got %s", semanticCellList(expected), semanticCellList(got))
	return []Finding{finding("scientific-completeness-profile-set", message, "")}
}

func (bundle scientificBundle) examples(repo *repository) []Finding {
	var findings []Finding
	for _, row := range bundle.profiles {
		id := scientificString(row, scientificProfileID)
		complete, _ := bundle.byID[id].get(researchExecutionComplete).(bool)
		examples := scientificStrings(row, "example_refs")
		switch {
		case complete && len(examples) == 0:
			findings = append(findings, finding("scientific-completeness-example-required", "complete profile "+pythonRepr(id)+" requires a minimal example", ""))
		case !complete && len(examples) > 0:
			findings = append(findings, finding("scientific-completeness-example-overclaim", "incomplete profile "+pythonRepr(id)+" must not present an example as completeness evidence", ""))
		}
		for _, path := range examples {
			if !repo.file(path) {
				findings = append(findings, finding("scientific-completeness-example-missing", "profile "+pythonRepr(id)+" example is missing or escapes the repository", path))
			}
		}
	}
	return findings
}

func (bundle scientificBundle) nonclaims() []Finding {
	var statements []string
	for _, profile := range bundle.profiles {
		statements = append(statements, scientificStrings(profile, "explicit_non_claims")...)
	}
	text := strings.ToLower(strings.Join(statements, " "))
	var missing []string
	for _, criterion := range []string{"backend conformance", "behavioral equivalence", "deployability", "reproducibility"} {
		if !strings.Contains(text, criterion) {
			missing = append(missing, criterion)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return []Finding{finding("scientific-completeness-nonclaim-coverage", "REV1 explicit non-claims must cover: "+semanticCellList(missing), "")}
}

func (bundle scientificBundle) summaryFinding(repo *repository) ([]Finding, error) {
	if repo.file(scientificCompletenessSpec) {
		text, err := researchText(repo, scientificCompletenessSpec)
		if err != nil {
			return nil, err
		}
		if strings.Contains(text, bundle.summary()) {
			return nil, nil
		}
	}
	return []Finding{finding("scientific-completeness-summary-drift", "normative reader-facing outcome table does not match the computed profile outcomes", scientificCompletenessSpec)}, nil
}

func (bundle scientificBundle) summary() string {
	var out strings.Builder
	out.WriteString("<!-- scientific-completeness-summary:start -->\n| Profile | Complete | Blocking required concerns |\n| --- | --- | --- |\n")
	for _, row := range bundle.outcomes {
		id := scientificString(row, scientificProfileID)
		blockers := scientificStrings(row, "blocking_concerns")
		detail := semanticNoneToken
		if len(blockers) != 0 {
			detail = "`" + strings.Join(blockers, "`, `") + "`"
		}
		complete := "no"
		if row.get(researchExecutionComplete) == true {
			complete = scientificCompleteMark
		}
		_, _ = fmt.Fprintf(&out, "| `%s` | %s | %s |\n", id, complete, detail)
	}
	out.WriteString("<!-- scientific-completeness-summary:end -->")
	return out.String()
}

func (bundle scientificBundle) exclusions() []Finding {
	var excluded []string
	for _, concern := range bundle.concerns {
		id := scientificString(concern, scientificConcernID)
		if concern.get(researchStatusField) == "deliberately-excluded" && bundle.required(id) {
			excluded = append(excluded, id)
		}
	}
	if len(excluded) == 0 {
		return nil
	}
	slices.Sort(excluded)
	message := "deliberately excluded concerns cannot satisfy required profile rows: " + strings.Join(excluded, ", ")
	return []Finding{finding("scientific-completeness-required-exclusion", message, "")}
}

func (bundle scientificBundle) required(concern string) bool {
	return slices.ContainsFunc(bundle.profiles, func(row *mapping) bool {
		return object(row.get("dispositions")).get(concern) == catalogPhaseRequired
	})
}
