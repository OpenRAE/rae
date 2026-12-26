package parity

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/profile"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

const (
	keyIntendedUse = "mcp raes_intended_use_profiles"
	// recordedAssessment is the assessment that was current for the recorder.
	recordedAssessment = "2026-10-31"
)

// The recorder and Go report different dated assessments. Thus the evidence,
// the limitation and the two dates can differ. Each side must first equal the
// published assessment that it names. All other content compares exactly.
func compareIntendedUse(want, got json.RawMessage) (string, error) {
	expected, err := assessmentComparison(want, recordedAssessment)
	if err != nil {
		return "", fmt.Errorf("recorded assessment: %w", err)
	}
	actual, err := assessmentComparison(got, profile.CurrentAssessmentRevision)
	if err != nil {
		return "", fmt.Errorf("current assessment: %w", err)
	}
	return compareResults(expected, actual)
}

// assessmentComparison checks one result against the published assessment and
// removes only the members that the check covered.
func assessmentComparison(raw json.RawMessage, revision string) (json.RawMessage, error) {
	value, err := decodeResult(raw)
	if err != nil {
		return nil, err
	}
	result, _ := value.(map[string]any)
	content, _ := result["content"].([]any)
	if len(content) == 0 {
		return raw, nil
	}
	published, err := publishedAssessment(revision)
	if err != nil {
		return nil, err
	}
	for _, item := range content {
		entry, _ := item.(map[string]any)
		text, ok := entry["text"].(map[string]any)
		if !ok {
			continue
		}
		if err = projectAssessment(text, published); err != nil {
			return nil, err
		}
	}
	return json.Marshal(value)
}

func publishedAssessment(revision string) (map[string]any, error) {
	schemas, err := validation.New(nil)
	if err != nil {
		return nil, err
	}
	profiles, err := profile.Load(schemas)
	if err != nil {
		return nil, err
	}
	for _, document := range profiles.Documents() {
		if document.Path != "profiles/scientific-completeness/delivery-assessment-"+revision+".json" {
			continue
		}
		value, err := decodeResult(document.JSON)
		if err != nil {
			return nil, err
		}
		if assessment, ok := value.(map[string]any); ok {
			return assessment, nil
		}
	}
	return nil, errors.New("the assessment is not published")
}

func projectAssessment(text, published map[string]any) error {
	for _, field := range []string{"assessment_revision", "assessed_on"} {
		if text[field] != published[field] {
			return fmt.Errorf("%s does not name the published assessment", field)
		}
		delete(text, field)
	}
	selected, _ := text["profile"].(map[string]any)
	required, _ := selected["required_concerns"].([]any)
	for _, item := range required {
		concern, _ := item.(map[string]any)
		if err := projectConcern(concern, published); err != nil {
			return err
		}
	}
	return nil
}

func projectConcern(concern, published map[string]any) error {
	rows, _ := published["concerns"].([]any)
	index := slices.IndexFunc(rows, func(item any) bool {
		row, _ := item.(map[string]any)
		return row["concern_id"] == concern["concern_id"]
	})
	if index < 0 {
		return fmt.Errorf("concern %v is not in the published assessment", concern["concern_id"])
	}
	row, _ := rows[index].(map[string]any)
	for field, want := range map[string]any{"evidence": reportedEvidence(row), "limitation": row["limitation"]} {
		got, present := concern[field]
		if !present {
			return fmt.Errorf("concern %v has no %s", row["concern_id"], field)
		}
		if err := sameMember(want, got); err != nil {
			return fmt.Errorf("concern %v %s: %w", row["concern_id"], field, err)
		}
		delete(concern, field)
	}
	return nil
}

// reportedEvidence gives published evidence as the tool reports it. The tool
// reports an absent contract as null and absent evidence as an empty list.
func reportedEvidence(row map[string]any) []any {
	evidence, _ := row["evidence"].([]any)
	for _, item := range evidence {
		if entry, ok := item.(map[string]any); ok && entry["contract_id"] == nil {
			entry["contract_id"] = nil
		}
	}
	return append([]any{}, evidence...)
}

func sameMember(want, got any) error {
	expected, err := json.Marshal(want)
	if err != nil {
		return err
	}
	actual, err := json.Marshal(got)
	if err != nil {
		return err
	}
	diff, err := compareResults(expected, actual)
	if err != nil {
		return err
	}
	if diff != "" {
		return errors.New("differs from the published assessment")
	}
	return nil
}
