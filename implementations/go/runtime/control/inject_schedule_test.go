package control

import (
	"cmp"
	"context"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type scheduleCut struct {
	source     func(string) string
	coordinate map[string]any
	state      string
	placement  func(map[string]any)
	untimed    bool
}

func replaceSource(old, replacement string) func(string) string {
	return func(source string) string { return strings.Replace(source, old, replacement, 1) }
}

const assertingReleaseSource = `conditions:
  health: {command: /bin/true, interval: 15}
propositions:
  health:
    description: declared runtime
    subjects: [nodes.host]
    basis: declared_state
    predicate: {kind: presence, property: runtime, semantic_ref: urn:raes:declared-property:runtime, operator: exists}
assertions:
  ready: {proposition: health, role: precondition}
events:
  gate: {injects: [release], assertions: [ready]}
`

func TestRuntimeScheduledInjectRequiresItsAuthoredCut(t *testing.T) {
	withoutStory := func(placement map[string]any) { delete(placement, "story") }
	slowStory := replaceSource("notice: {speed: 1.0, scripts", "notice: {speed: 2.0, scripts")
	for _, row := range []struct {
		name     string
		cut      scheduleCut
		accepted bool
	}{
		{"authored cut", scheduleCut{}, true},
		{"story omitted", scheduleCut{placement: withoutStory}, true},
		{"omitted story keeps its own speed", scheduleCut{source: slowStory, placement: withoutStory}, true},
		{"exact rational tick period", scheduleCut{source: replaceSource("numerator: 1, denominator: 1", "numerator: 1, denominator: 2"),
			coordinate: map[string]any{"segment": 0, "tick": 120, "microstep": 0}}, true},
		{"tick period changes the cut", scheduleCut{source: replaceSource("numerator: 1, denominator: 1", "numerator: 1, denominator: 2")}, false},
		{"earlier tick", scheduleCut{coordinate: map[string]any{"segment": 0, "tick": 0, "microstep": 0}}, false},
		{"later microstep", scheduleCut{coordinate: map[string]any{"segment": 0, "tick": 60, "microstep": 1}}, false},
		{"later segment", scheduleCut{coordinate: map[string]any{"segment": 1, "tick": 60, "microstep": 0}}, false},
		{"paused clock", scheduleCut{state: "paused"}, false},
		{"no shared time", scheduleCut{untimed: true}, false},
		{"run epoch", scheduleCut{source: replaceSource("epoch: scenario_start", "epoch: run_start")}, false},
		{"script speed", scheduleCut{source: replaceSource("speed: 1.0, events", "speed: 2.0, events")}, false},
		{"story speed", scheduleCut{source: slowStory}, false},
		{"second clock", scheduleCut{source: func(source string) string {
			return source + "  backup-clock: {time_domain_ref: exercise-time, authority_kind: runtime, authority_ref: runtime.backup,\n" +
				"    monotonicity: non_decreasing, description: backup scheduler clock}\n"
		}}, false},
		{"asserting event", scheduleCut{source: func(source string) string {
			source = strings.Replace(source, "    injects: {release: operator}", "    injects: {release: operator}\n    conditions: {health: operator}", 1)
			return strings.Replace(source, "events:\n  gate: {injects: [release]}\n", assertingReleaseSource, 1)
		}}, false},
		{"unrelated story", scheduleCut{placement: func(placement map[string]any) { placement["story"] = "orchestration.story.unrelated" }}, false},
		{"script outside the story", scheduleCut{placement: func(placement map[string]any) { placement["script"] = "orchestration.script.unrelated" }}, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			checkScheduledRelease(t, row.cut, row.accepted)
		})
	}
}

func checkScheduledRelease(t *testing.T, cut scheduleCut, accepted bool) {
	t.Helper()
	source := releaseFixtureSource
	if cut.source != nil {
		source = cut.source(source)
	}
	owner, store, plan := plannerRuntimeSource(t, source)
	fixture, command := prepareReleaseFixture(t, owner, plan)
	installReleaseFixture(t, owner, store, fixture)
	applyScheduleCut(t, cut, fixture, store, &command)
	receipt, err := owner.SubmitInject(t.Context(), startupIdentity("operator"), command)
	admitted, _ := receipt.Accepted.Value()
	component, _ := owner.target.components.Operations.(*releaseProviderFixture)
	if err != nil || component == nil || admitted != accepted || component.starts != len(store.records) || component.starts != fixture.fresh {
		t.Fatalf("scheduled release accepted %t with %d claims, %d starts and %d rechecks: %v; want accepted %t",
			admitted, len(store.records), component.starts, fixture.fresh, err, accepted)
	}
	if accepted && component.starts != 1 || !accepted && component.starts != 0 {
		t.Fatalf("scheduled release started the world %d times", component.starts)
	}
}

// applyScheduleCut moves the clock and changes the placement that a row selects.
func applyScheduleCut(t *testing.T, cut scheduleCut, fixture *releaseResolverFixture, store *startupStore, command *binding.InjectTriggerRequestV1) {
	t.Helper()
	if cut.coordinate != nil || cut.state != "" {
		coordinate := cut.coordinate
		if coordinate == nil {
			coordinate = map[string]any{"segment": 0, "tick": fixture.tick, "microstep": 0}
		}
		setScheduleClockState(t, fixture.model, &store.snapshot.Snapshot, coordinate, cmp.Or(cut.state, stateRunning))
	}
	if cut.untimed {
		var untimed binding.RuntimeSnapshotV1
		store.snapshot.Snapshot.TimeModelState = untimed.TimeModelState
	}
	if cut.placement == nil {
		return
	}
	raw, _ := command.Placement.Value()
	placement, err := transportObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	cut.placement(placement)
	if err = setField(&command.Placement, placement); err != nil {
		t.Fatal(err)
	}
}

type movingScheduleResolver struct {
	*releaseResolverFixture

	move func()
}

func (r movingScheduleResolver) Admit(ctx context.Context, request binding.InjectTriggerRequestV1, scope provider.OperationAdmissionContext,
	id string, revision int64, snapshot binding.RuntimeSnapshotV1) (InjectAdmission, error) {
	admitted, err := r.releaseResolverFixture.Admit(ctx, request, scope, id, revision, snapshot)
	r.move()
	return admitted, err
}

func TestRuntimeScheduledInjectIsRevalidatedBeforeWorldDispatch(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, releaseFixtureSource)
	fixture, command := prepareReleaseFixture(t, owner, plan)
	installReleaseFixture(t, owner, store, fixture)
	owner.inject = movingScheduleResolver{fixture, func() {
		setScheduleClockState(t, fixture.model, &store.snapshot.Snapshot, map[string]any{"segment": 0, "tick": 61, "microstep": 0}, stateRunning)
	}}
	receipt, err := owner.SubmitInject(t.Context(), startupIdentity("operator"), command)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	component, _ := owner.target.components.Operations.(*releaseProviderFixture)
	record := store.records[id]
	if record == nil || component == nil {
		t.Fatal("the admitted release lost its claim")
	}
	state, _ := record.Status().State.Value()
	if state != stateCancelled || component.starts != 0 || fixture.fresh != 0 {
		t.Fatalf("a moved clock reached the world: state %q, %d starts, %d rechecks", state, component.starts, fixture.fresh)
	}
}
