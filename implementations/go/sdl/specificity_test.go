package sdl

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

const specificitySource = `name: dsl-115-specificity
version: ${scenario_version}
variables:
  scenario_version: {type: string, default: 1.0.0, allowed_values: [1.0.0, 1.1.0]}
  participant_label: {type: string, default: red operator, allowed_values: [red operator, autonomous red team]}
entities: {red: {role: red}}
agents: {red-agent: {affiliations: [red], description: "${participant_label}"}}
propositions:
  objective-complete:
    description: The red participant has completed the governed assessment activity.
    subjects: [entities.red]
    basis: declared_state
    predicate: {kind: boolean, property: assessment-complete, semantic_ref: "urn:raes:declared-property:assessment-complete", operator: equals, expected: true}
assertions:
  objective-complete: {description: Assessment completion is required., proposition: objective-complete, role: postcondition, polarity: positive}
objectives: {assess: {assigned_participant: red-agent, success: {assertions: [objective-complete]}}}
`

//nolint:ireturn // Parse returns the sealed scenario handle.
func specificityScenario(t *testing.T) Scenario {
	t.Helper()
	parsed, err := Parse([]byte(specificitySource), DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestSpecificityKeepsAMissingFieldUnclassified(t *testing.T) {
	result, err := AuthoringSpecificity(specificityScenario(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"agents.red-agent.initial_knowledge", "objectives.assess.window"} {
		if _, present := result.Records[path]; present {
			t.Errorf("%s has a record without an admitted open path", path)
		}
	}
}

func TestSpecificityAddsOnlyAdmittedOpenConcerns(t *testing.T) {
	result, err := AuthoringSpecificity(specificityScenario(t), []string{
		"version", "objectives.assess.success.assertions[0]", " agents.red-agent.initial_knowledge ", "objectives.assess.window",
		"agents.red-agent.initialKnowlege", "agents.ghost.initial_knowledge", "objectives.assess.success.assertions[1]",
		"objectives.assess.window.story", "name.part", " ",
	})
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"version":                      "constrained",
		"agents.red-agent.description": "constrained",
		"objectives.assess.success.assertions[0]": "exact",
		"agents.red-agent.initial_knowledge":      "open",
		"objectives.assess.window":                "open",
	} {
		if got := result.Records[path].Classification; got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
	want := []string{
		"Cannot classify open specificity for 'agents.red-agent.initialKnowlege': path does not resolve to a model surface",
		"Cannot classify open specificity for 'agents.ghost.initial_knowledge': path does not resolve to a model surface",
		"Cannot classify open specificity for 'objectives.assess.success.assertions[1]': path does not resolve to a model surface",
		"Cannot classify open specificity for 'objectives.assess.window.story': path does not resolve to a model surface",
		"Cannot classify open specificity for 'name.part': path does not resolve to a model surface",
		"Cannot classify open specificity for an empty path",
	}
	if diff := cmp.Diff(want, result.Errors); diff != "" {
		t.Fatalf("path refusals (-want +got):\n%s", diff)
	}
}

func TestSpecificityNeedsAnAdmittedScenario(t *testing.T) {
	if _, err := AuthoringSpecificity(nil, nil); err == nil {
		t.Fatal("an absent scenario is classified")
	}
}
