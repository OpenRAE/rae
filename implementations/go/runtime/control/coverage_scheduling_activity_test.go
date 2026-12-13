package control

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

// activityControlDocument returns the stochastic control of the activity
// reference as a transport object.
func activityControlDocument(t *testing.T) map[string]any {
	t.Helper()
	var control struct {
		Control json.RawMessage `json:"control"`
	}
	if err := json.Unmarshal(readTestdata(t, "activity-progress.json"), &control); err != nil {
		t.Fatal(err)
	}
	document, err := transportObject(control.Control)
	if err != nil {
		t.Fatal(err)
	}
	return document
}

//nolint:ireturn // The admitted fragment type is sealed.
func admitActivityControl(t *testing.T, owner *runtimeOwner, change func(map[string]any)) admission.Fragment {
	t.Helper()
	document := activityControlDocument(t)
	if change != nil {
		change(document)
	}
	fragment, err := admission.AdmitFragment(owner.validator, admission.StochasticControl, document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	return fragment
}

// activityOwnerWithControl binds the reference stochastic control to the
// policy of the activity owner.
func activityOwnerWithControl(t *testing.T) (*runtimeOwner, scheduledPolicy) {
	t.Helper()
	owner := activityOwner(t)
	policy := owner.scheduling.policies[0]
	owner.stochastic = map[string]admission.Fragment{policy.Stochastic: admitActivityControl(t, owner, nil)}
	return owner, policy
}

func TestSchedulingControlsAdmitOnlyDistinctPublicSeedAgentPolicies(t *testing.T) {
	owner := activityOwner(t)
	valid := admitActivityControl(t, owner, nil)
	id := requireType[string](t, activityControlDocument(t)["control_id"])
	controls, err := admitSchedulingControls([]admission.Fragment{valid})
	if err != nil || len(controls) != 1 || controls[id] == nil {
		t.Fatalf("controls=%v err=%v", controls, err)
	}
	observer := admitActivityControl(t, owner, func(document map[string]any) {
		document["control_id"] = "observer-control"
		document["role"] = "seed"
		delete(document, "executable_binding")
	})
	if controls, err = admitSchedulingControls([]admission.Fragment{valid, observer}); err != nil || len(controls) != 1 {
		t.Fatalf("a control of another role was bound: %v %v", controls, err)
	}
	otherProfile := admitActivityControl(t, owner, func(document map[string]any) {
		binding := requireType[map[string]any](t, document["executable_binding"])
		requireType[map[string]any](t, binding["profile_ref"])["ref_id"] = "other-profile-v1"
	})
	fixture := schedulingReferenceFixture(t, owner)
	temporal := admitFixtureFragments(t, owner, admission.ParticipantTemporalContext, fixture.reference.Input.Temporal)
	for name, inputs := range map[string][]admission.Fragment{
		"duplicate":     {valid, valid},
		"other profile": {otherProfile},
		"other kind":    temporal[:1],
	} {
		if controls, err = admitSchedulingControls(inputs); err == nil || controls != nil {
			t.Fatalf("%s: controls were admitted", name)
		}
	}
}

func TestSchedulingWindowsSkipPausesAndEndAtTheWindowEnd(t *testing.T) {
	owner, policy := activityOwnerWithControl(t)
	for _, row := range []struct {
		candidate int64
		want      *int64
	}{
		{0, new(int64(0))},
		{13, new(int64(20))},
		{40, new(int64(50))},
		{45, new(int64(50))},
		{91, nil},
		{100, nil},
	} {
		opening, err := owner.nextActivityOpening(policy, row.candidate, 10)
		if err != nil || (opening == nil) != (row.want == nil) || opening != nil && *opening != *row.want {
			t.Fatalf("candidate %d: opening=%v err=%v", row.candidate, opening, err)
		}
	}
	for tick, want := range map[int64]bool{0: true, 39: true, 40: false, 49: false, 50: true, 99: true, 100: false} {
		if eligible, err := owner.activityEligible(policy, tick); err != nil || eligible != want {
			t.Fatalf("tick %d: eligible=%v err=%v", tick, eligible, err)
		}
	}
	missing := policy
	missing.PauseWindows = []string{"time.constraint.absent"}
	if _, err := owner.nextActivityOpening(missing, 0, 10); err == nil {
		t.Fatal("an absent pause window was accepted")
	}
	missing = policy
	missing.WorkWindows = []string{"time.constraint.absent"}
	if _, err := owner.nextActivityOpening(missing, 0, 10); err == nil {
		t.Fatal("an absent work window was accepted")
	}
	if _, err := owner.windowOpening(policy, schedulingWindow{startTick: math.MaxInt64, startMicro: 1}, nil, 0, 10); err == nil {
		t.Fatal("a window start past the last tick was accepted")
	}
	if _, err := owner.windowOpening(policy, schedulingWindow{startTick: -5, endTick: 10}, nil, -10, 10); err == nil {
		t.Fatal("a negative candidate was accepted")
	}
}

func TestSchedulingWindowArithmeticRefusesOverflowAndInvalidBounds(t *testing.T) {
	if tick, err := afterMicrostep(4, 1); err != nil || tick != 5 {
		t.Fatalf("after microstep = %d, %v", tick, err)
	}
	if _, err := afterMicrostep(math.MaxInt64, 1); err == nil {
		t.Fatal("microstep overflow was accepted")
	}
	for _, row := range []struct{ tick, step int64 }{{1, 0}, {-1, 10}, {math.MaxInt64, 10}} {
		if _, err := schedulingAlign(row.tick, row.step); err == nil {
			t.Fatalf("align(%d, %d) was accepted", row.tick, row.step)
		}
	}
	if tick, err := schedulingAlign(30, 10); err != nil || tick != 30 {
		t.Fatalf("aligned tick moved: %d %v", tick, err)
	}
	pauses := []schedulingWindow{{startTick: 10, endTick: 20}, {startTick: 15, endTick: 25, endMicro: 3}}
	if next, err := pausesEnd(pauses, 16); err != nil || next != 26 {
		t.Fatalf("pause end = %d, %v", next, err)
	}
	if next, err := nextUnpausedTick(pauses, 5); err != nil || next != 6 {
		t.Fatalf("unpaused tick = %d, %v", next, err)
	}
	if _, err := pausesEnd([]schedulingWindow{{startTick: 0, endTick: math.MaxInt64, endMicro: 1}}, 1); err == nil {
		t.Fatal("pause end overflow was accepted")
	}
	if _, err := nextUnpausedTick(nil, math.MaxInt64); err == nil {
		t.Fatal("tick overflow was accepted")
	}
}

func TestSchedulingConstraintWindowsNeedExactClockBounds(t *testing.T) {
	start, end, half, negative := json.Number("2"), json.Number("8"), json.Number("1.5"), json.Number("-1")
	valid := processor.TemporalConstraint{ClockAddress: "clock", StartTick: &start, EndTick: &end, EndMicrostep: &start}
	window, err := constraintWindow(valid, "clock")
	if err != nil || window != (schedulingWindow{startTick: 2, endTick: 8, endMicro: 2}) {
		t.Fatalf("window=%v err=%v", window, err)
	}
	for name, change := range map[string]func(*processor.TemporalConstraint){
		"other clock":        func(c *processor.TemporalConstraint) { c.ClockAddress = "other" },
		"open start":         func(c *processor.TemporalConstraint) { c.StartTick = nil },
		"open end":           func(c *processor.TemporalConstraint) { c.EndTick = nil },
		"fractional tick":    func(c *processor.TemporalConstraint) { c.EndTick = &half },
		"negative microstep": func(c *processor.TemporalConstraint) { c.StartMicrostep = &negative },
		"fractional step":    func(c *processor.TemporalConstraint) { c.EndMicrostep = &half },
	} {
		constraint := valid
		change(&constraint)
		if _, err = constraintWindow(constraint, "clock"); err == nil {
			t.Fatalf("%s: the constraint window was accepted", name)
		}
	}
}

func TestSchedulingActivityTimingFollowsTheOutsideWindowDisposition(t *testing.T) {
	owner, policy := activityOwnerWithControl(t)
	next, disposition, err := owner.nextActivityTiming(policy, "participant.behavior.green", 0, 0, 0)
	if err != nil || next == nil || disposition == "" {
		t.Fatalf("next=%v disposition=%q err=%v", next, disposition, err)
	}
	late, lateDisposition, err := owner.nextActivityTiming(policy, "participant.behavior.green", 0, 0, 95)
	if err != nil || late != nil || lateDisposition != "next_opening" {
		t.Fatalf("a timing after the last window gave %v %q %v", late, lateDisposition, err)
	}
	skip := policy
	skip.OutsideWindow = "skip"
	if skipped, how, skipErr := owner.nextActivityTiming(skip, "participant.behavior.green", 0, 0, 95); skipErr != nil || skipped != nil || how != "drawn" {
		t.Fatalf("a skipped timing gave %v %q %v", skipped, how, skipErr)
	}
	inverted := policy
	inverted.TimingMinimum, inverted.TimingMaximum = policy.TimingMaximum, policy.TimingMinimum
	if _, _, err = owner.nextActivityTiming(inverted, "participant.behavior.green", 0, 0, 0); err == nil {
		t.Fatal("an inverted timing range was accepted")
	}
	unknown := policy
	unknown.Progression = "time.progression.absent"
	if _, _, err = owner.nextActivityTiming(unknown, "participant.behavior.green", 0, 0, 0); err == nil {
		t.Fatal("an absent progression policy was accepted")
	}
	if _, _, err = owner.nextActivityTiming(policy, "participant.behavior.green", 0, 0, math.MaxInt64-1); err == nil {
		t.Fatal("a timing past the last tick was accepted")
	}
	unbound := policy
	unbound.Stochastic = "absent-control"
	if _, _, err = owner.nextActivityTiming(unbound, "participant.behavior.green", 0, 0, 0); err == nil {
		t.Fatal("an unbound stochastic control was accepted")
	}
	if _, err = owner.initialActivityState(unbound, "participant.behavior.green", 0, 0); err == nil {
		t.Fatal("an unbound activity control was initialized")
	}
	state, err := owner.initialActivityState(policy, "participant.behavior.green", 0, 95)
	if err != nil || state[keyLifecycleState] != stateCompleted {
		t.Fatalf("a policy without an opening stayed active: %v %v", state, err)
	}
	if !strings.HasPrefix(requireType[string](t, state["next_timing_disposition"]), "next") {
		t.Fatalf("disposition = %v", state["next_timing_disposition"])
	}
}

func TestEmptyActivityWaitsForTheNextOpeningUnlessItCompletes(t *testing.T) {
	owner, policy := activityOwnerWithControl(t)
	const participant = "participant.behavior.green"
	key := policy.Address + ".state." + participant
	for _, test := range []struct {
		disposition string
		tick        int64
		lifecycle   string
	}{{"complete", 0, stateCompleted}, {"wait", 0, stateRunning}, {"wait", 95, stateCompleted}} {
		state, err := owner.initialActivityState(policy, participant, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		state[keyParticipantAddress] = participant
		current := policy
		current.EmptyEligible = test.disposition
		var snapshot binding.RuntimeSnapshotV1
		if err = owner.finishEmptySchedulingActivity(current, &snapshot, key, state, test.tick); err != nil {
			t.Fatalf("%s at %d: %v", test.disposition, test.tick, err)
		}
		states, _ := snapshot.ParticipantAutonomousExecutionStates.Value()
		if lifecycle, _ := states[key].LifecycleState.Value(); lifecycle != test.lifecycle {
			t.Fatalf("%s at %d: lifecycle = %s, want %s", test.disposition, test.tick, lifecycle, test.lifecycle)
		}
	}
}
