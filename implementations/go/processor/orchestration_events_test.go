package processor_test

import (
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// An external trigger needs no participant, script or story.
func TestCompileInjectsWithoutParticipantsOrSchedule(t *testing.T) {
	scenario, err := sdl.Parse([]byte("name: external-trigger-design\nnodes:\n  host: {type: compute, resources: {ram: 1 gib, cpu: 1}}\ninjects:\n  release: {}\nevents:\n  gate: {injects: [release]}\n"), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	result, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	view := result.Model().View()
	if len(view.Diagnostics) != 0 || len(view.ParticipantResources) != 0 {
		t.Fatalf("diagnostics = %v, participant resources = %v", view.Diagnostics, view.ParticipantResources)
	}
	event := compiledTestResource(t, view.Resources, "orchestration.event.gate")
	if !slices.Contains(event.OrderingDependencies, "orchestration.inject.release") {
		t.Fatalf("event dependencies = %v", event.OrderingDependencies)
	}
	for _, resource := range view.Resources {
		if resource.Kind == "script" || resource.Kind == "story" {
			t.Errorf("compiled an unauthored %s", resource.Kind)
		}
	}
}
