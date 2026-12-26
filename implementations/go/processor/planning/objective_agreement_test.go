package planning_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const objectiveScenario = `name: objectives
entities:
  blue: {role: blue}
propositions:
  health:
    description: The blue entity has a declared role.
    subjects: [entities.blue]
    basis: declared_state
    predicate: {kind: presence, property: role, semantic_ref: urn:raes:declared-property:entity-role, operator: exists}
  gate:
    description: The blue entity opens the gate.
    subjects: [entities.blue]
    basis: declared_state
    predicate: {kind: presence, property: role, semantic_ref: urn:raes:declared-property:entity-role, operator: exists}
assertions:
  health: {proposition: health, role: postcondition}
  gate: {proposition: gate, role: postcondition}
  before: {proposition: health, role: precondition}
events:
  kickoff: {assertions: [before]}
  cleanup: {assertions: [before]}
scripts:
  timeline: {start_time: 0, end_time: 60, speed: 1, events: {kickoff: 10}}
  side: {start_time: 0, end_time: 60, speed: 1, events: {cleanup: 20}}
stories:
  main: {scripts: [timeline]}
objectives:
  base:
    owner: blue
    success: {assertions: [health]}
    window: {stories: [main], scripts: [timeline], events: [kickoff], workflows: [flow], steps: [flow.finish]}
  dependent:
    owner: blue
    success: {assertions: [gate]}
    depends_on: [base]
workflows:
  flow: {start: finish, steps: {finish: {type: end}}}
  other: {start: finish, steps: {finish: {type: end}}}
`

func checkRefusal(t *testing.T, err error, want string) {
	t.Helper()
	var refusal interface {
		Diagnostics() []diagnostic.Diagnostic
	}
	if !errors.As(err, &refusal) {
		t.Fatalf("error = %v, want a refusal with diagnostics", err)
	}
	for _, finding := range refusal.Diagnostics() {
		if strings.Contains(finding.Message, want) {
			return
		}
	}
	t.Fatalf("diagnostics = %+v, want %q", refusal.Diagnostics(), want)
}

// Validation and instantiation use the same objective rules. A scenario that
// validation refuses cannot reach the compiler.
func TestValidationAndInstantiationRefuseTheSameObjectives(t *testing.T) {
	const window = "{stories: [main], scripts: [timeline], events: [kickoff], workflows: [flow], steps: [flow.finish]}"
	for _, test := range []struct{ name, old, new, want string }{
		{"story", window, "{stories: [missing]}", "Objective 'base' references undefined story 'missing' in window"},
		{"script", window, "{scripts: [missing]}", "Objective 'base' references undefined script 'missing' in window"},
		{"event", window, "{events: [missing]}", "Objective 'base' references undefined event 'missing' in window"},
		{"workflow", window, "{workflows: [missing]}", "Objective 'base' references undefined workflow 'missing' in window"},
		{"script outside the stories", window, "{stories: [main], scripts: [side]}", "window script 'side' is not included by the referenced stories"},
		{"event outside the scripts", window, "{scripts: [side], events: [kickoff]}", "window event 'kickoff' is not included by the referenced scripts"},
		{"step syntax", window, "{workflows: [flow], steps: [finish]}", "window step 'finish' must use '<workflow>.<step>' syntax"},
		{"step without a workflow", window, "{steps: [flow.finish]}", "window steps require at least one referenced workflow"},
		{"step of an undefined workflow", window, "{workflows: [flow], steps: [missing.finish]}", "window step 'missing.finish' references undefined workflow 'missing'"},
		{"undefined step", window, "{workflows: [flow], steps: [flow.missing]}", "window step 'flow.missing' references undefined step 'missing'"},
		{"step outside the workflows", window, "{workflows: [flow], steps: [other.finish]}", "window step 'other.finish' is not part of the referenced workflows"},
		{"assertion", "assertions: [health]}", "assertions: [missing]}", "Objective 'base' references undefined assertion 'missing' in success criteria"},
		{"dependency", "depends_on: [base]", "depends_on: [missing]", "Objective 'dependent' depends on undefined objective 'missing'"},
		{"cycle", "depends_on: [base]", "depends_on: [dependent]", "Objective dependency graph contains a cycle"},
	} {
		t.Run(test.name, func(t *testing.T) {
			scenario, err := sdl.AuthoredScenario([]byte(strings.Replace(objectiveScenario, test.old, test.new, 1)), sdl.DefaultParseOptions())
			if err != nil {
				t.Fatal(err)
			}
			_, validation := sdl.Validate(scenario)
			checkRefusal(t, validation, test.want)
			_, instantiation := sdl.Instantiate(scenario, nil)
			checkRefusal(t, instantiation, test.want)
			if _, err := processor.Compile(scenario, nil); err == nil {
				t.Fatal("the compiler accepted a scenario that validation refuses")
			}
		})
	}
}

func resources(compiled processor.Compilation) map[string]processor.Resource {
	result := map[string]processor.Resource{}
	for _, resource := range compiled.Model().View().Resources {
		result[resource.Address] = resource
	}
	return result
}

// A success or an objective dependency orders and refreshes. A window
// reference only refreshes.
func TestObjectiveDependencyRoles(t *testing.T) {
	compiled := resources(compile(t, objectiveScenario))
	windows := []string{"orchestration.story.main", "orchestration.script.timeline", "orchestration.event.kickoff", "orchestration.workflow.flow"}
	for address, want := range map[string]struct{ ordering, window []string }{
		"evaluation.objective.base":      {[]string{"evaluation.assertion.health"}, windows},
		"evaluation.objective.dependent": {[]string{"evaluation.assertion.gate", "evaluation.objective.base"}, nil},
	} {
		got := compiled[address]
		if !slices.Equal(got.OrderingDependencies, want.ordering) || !slices.Equal(got.RefreshDependencies, slices.Concat(want.ordering, want.window)) {
			t.Errorf("%s: ordering %v, refresh %v", address, got.OrderingDependencies, got.RefreshDependencies)
		}
	}
}

func updatedObjectives(plan planning.ExecutionPlan) []string {
	var updated []string
	for _, operation := range field(plan.Evaluation().Operations) {
		address := field(operation.Address)
		if strings.HasPrefix(address, "evaluation.objective.") && field(operation.Action) == "update" {
			updated = append(updated, address)
		}
	}
	return updated
}

func TestPlannerFollowsObjectiveDependencyRoles(t *testing.T) {
	baseline := compile(t, objectiveScenario)
	for name, test := range map[string]struct {
		old, new string
		updated  []string
	}{
		"success": {"The blue entity has a declared role.", "The blue entity keeps its role.", []string{"evaluation.objective.base", "evaluation.objective.dependent"}},
		"window":  {"main: {scripts: [timeline]}", "main: {scripts: [timeline], description: changed}", []string{"evaluation.objective.base", "evaluation.objective.dependent"}},
		"leaf":    {"The blue entity opens the gate.", "The blue entity opens the next gate.", []string{"evaluation.objective.dependent"}},
	} {
		t.Run(name, func(t *testing.T) {
			candidate := compile(t, strings.Replace(objectiveScenario, test.old, test.new, 1))
			result, err := planning.Reconcile(baseline, candidate, manifest(t), planning.Options{})
			if err != nil || !result.Candidate.Plan.Valid() {
				t.Fatalf("reconciliation failed: %v %+v", err, result.Candidate.Diagnostics)
			}
			if updated := updatedObjectives(result.Candidate.Plan); !slices.Equal(updated, test.updated) {
				t.Fatalf("updated objectives = %v, want %v", updated, test.updated)
			}
		})
	}
}

type windowReference struct {
	CanonicalName   string   `json:"canonical_name"`
	ReferenceKind   string   `json:"reference_kind"`
	DependencyRoles []string `json:"dependency_roles"`
	NamespacePath   []string `json:"namespace_path"`
}

func windowReferences(t *testing.T, compiled processor.Compilation, objective string) []windowReference {
	t.Helper()
	var payload struct {
		References []windowReference `json:"window_references"`
	}
	if err := json.Unmarshal(resources(compiled)["evaluation.objective."+objective].Payload.JSON(), &payload); err != nil {
		t.Fatal(err)
	}
	return payload.References
}

// A module namespace extends the identity of a window reference. It changes no
// reference kind and no dependency role.
func TestImportedObjectiveWindowKeepsItsReferenceKindsAndRoles(t *testing.T) {
	module := strings.Replace(objectiveScenario, "name: objectives\n", `name: objectives
version: 1.0.0
module:
  id: raes/window
  version: 1.0.0
  exports:
    propositions: [health, gate]
    assertions: [health, gate, before]
    entities: [blue]
    stories: [main]
    scripts: [timeline, side]
    events: [kickoff, cleanup]
    objectives: [base, dependent]
    workflows: [flow, other]
`, 1)
	workspace := fstest.MapFS{
		"module.sdl.yaml": {Data: []byte(module)},
		"root.sdl.yaml":   {Data: []byte("name: root\nimports:\n  - {path: module.sdl.yaml, namespace: shared, version: 1.0.0}\n")},
	}
	scenario, err := sdl.ParseFile(workspace, "root.sdl.yaml", sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	imported, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	local := windowReferences(t, compile(t, objectiveScenario), "base")
	shared := windowReferences(t, imported, "shared.base")
	if len(local) != 5 || len(shared) != len(local) {
		t.Fatalf("window references: %d local, %d imported", len(local), len(shared))
	}
	for index, reference := range shared {
		want := local[index]
		if !strings.HasPrefix(reference.CanonicalName, "shared.") || strings.TrimPrefix(reference.CanonicalName, "shared.") != want.CanonicalName ||
			reference.ReferenceKind != want.ReferenceKind || !slices.Equal(reference.DependencyRoles, want.DependencyRoles) || !slices.Equal(reference.DependencyRoles, []string{"refresh"}) {
			t.Errorf("imported reference = %+v, local reference = %+v", reference, want)
		}
	}
}
