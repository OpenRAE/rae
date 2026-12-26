package sdl_test

import (
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const assertionScenario = `name: assertion-roles
nodes:
  web: {type: compute}
entities:
  blue: {role: blue}
propositions:
  ready:
    description: The web node is declared.
    subjects: [nodes.web]
    basis: declared_state
    predicate: {kind: presence, property: state, semantic_ref: "urn:test:state"}
assertions:
  gate: {proposition: ready, role: precondition}
  result: {proposition: ready, role: postcondition}
evidence_requirements:
  evaluation:
    source_refs: [nodes.web]
    scope: authored assertion evaluation
    boundary_kind: assertion_evaluation
    sensitivity: plain
    redaction: redact_secrets
    integrity: checksum
    retention: study_lifetime
    loss_disclosure: required
objectives:
  goal:
    owner: blue
    targets: [nodes.web]
    success: {assertions: [result]}
workflows:
  recover:
    start: choose
    steps:
      choose:
        type: decision
        when: {assertions: [gate]}
        then: work
        else: done
      work: {type: objective, objective: goal, on_success: done, compensate_with: undo}
      done: {type: end}
  undo:
    start: done
    steps:
      done: {type: end}
`

func parseText(t *testing.T, text string) error {
	t.Helper()
	_, err := sdl.ParseWithContext(t.Context(), []byte(text), sdl.DefaultParseOptions())
	return err
}

// Each use of an assertion permits only the roles that have a meaning there.
func TestAssertionUsesRequireTheirRole(t *testing.T) {
	if err := parseText(t, assertionScenario); err != nil {
		t.Fatalf("the unedited scenario was refused: %v\n%s", err, boundaryFindings(err))
	}
	for _, edit := range []boundaryEdit{
		{"objective-precondition", "success: {assertions: [result]}", "success: {assertions: [gate]}", "must be an invariant or postcondition"},
		{"workflow-postcondition", "when: {assertions: [gate]}", "when: {assertions: [result]}", "must be a precondition"},
		{"undeclared-proposition", "gate: {proposition: ready", "gate: {proposition: absent", "not in propositions section"},
		{"undeclared-compensation", "compensate_with: undo", "compensate_with: absent", "undefined compensation workflow 'absent'"},
	} {
		t.Run(edit.name, func(t *testing.T) {
			if !strings.Contains(assertionScenario, edit.old) {
				t.Fatal("the edit does not match the scenario")
			}
			err := parseText(t, strings.Replace(assertionScenario, edit.old, edit.new, 1))
			if found := boundaryFindings(err); !strings.Contains(found, edit.finding) {
				t.Errorf("findings = %s; want a refusal that contains %q", found, edit.finding)
			}
		})
	}
	if err := parseText(t, strings.Replace(assertionScenario, "role: precondition", "role: hope", 1)); err == nil {
		t.Error("an undeclared assertion role was accepted")
	}
}

func TestScenarioModelRefusesUndeclaredFields(t *testing.T) {
	if err := parseText(t, "name: closed\nnodes: {web: {type: compute}}\n"); err != nil {
		t.Fatalf("the declared fields were refused: %v", err)
	}
	for name, text := range map[string]string{
		"root section": "name: closed\nundeclared_section: {}\n",
		"node field":   "name: closed\nnodes: {web: {type: compute, undeclared_field: 1}}\n",
		"node kind":    "name: closed\nnodes: {web: {type: mainframe}}\n",
		"section type": "name: closed\nnodes: [web]\n",
		"name type":    "name: [closed]\n",
		"no name":      "description: no name\n",
	} {
		if err := parseText(t, text); err == nil {
			t.Errorf("%s: the scenario was accepted", name)
		}
	}
}
