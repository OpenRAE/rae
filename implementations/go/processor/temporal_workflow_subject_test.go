package processor_test

import (
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const workflowTimedScenario = `name: timed-workflow
nodes:
  server: {type: compute}
workflows:
  flow:
    start: finish
    steps:
      finish: {type: end}
time_domains:
  scenario:
    kind: simulated
    tick_period_seconds: {numerator: 1, denominator: 1}
    epoch: scenario_start
    visibility: participant_visible
    description: scenario seconds
clocks:
  clock:
    time_domain_ref: scenario
    authority_kind: runtime
    authority_ref: runtime.time-coordinator
    monotonicity: non_decreasing
    supports_pause: true
    supports_reset: true
    description: scenario clock
temporal_constraints:
  window:
    constraint_kind: window
    clock_ref: clock
    subject_refs: [SUBJECT]
    start: {tick: 10}
    end: {tick: 100}
    description: step window
`

func TestCompileTimeNamesAWorkflowStepSubject(t *testing.T) {
	scenario, err := sdl.Parse([]byte(strings.Replace(workflowTimedScenario, "SUBJECT", "flow.finish", 1)), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	result, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	subjects := result.Model().View().TimeModel.Constraints[0].SubjectAddresses
	if len(subjects) != 1 || subjects[0] != "sdl.workflow-step.flow.finish" {
		t.Fatalf("time subject = %v", subjects)
	}
}
