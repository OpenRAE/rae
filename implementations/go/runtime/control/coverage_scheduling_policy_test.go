package control

import (
	"errors"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func referencePolicy(t *testing.T) (scheduledPolicy, processor.CompiledTimeModel) {
	t.Helper()
	installed, err := NewSchedulingBinding(schedulingModel(t))
	if err != nil {
		t.Fatal(err)
	}
	scheduling := requireType[*schedulingInstallation](t, installed)
	return scheduling.policies[0], scheduling.model.View().TimeModel
}

func TestScheduledPoliciesNeedAddressesActionsLimitsAndAKnownProfile(t *testing.T) {
	policy, model := referencePolicy(t)
	if err := checkScheduledPolicy(policy, model); err != nil {
		t.Fatalf("the reference policy was refused: %v", err)
	}
	for name, change := range map[string]func(*scheduledPolicy){
		"bad address":     func(p *scheduledPolicy) { p.Address = "not an address" },
		"bad clock":       func(p *scheduledPolicy) { p.Clock = "" },
		"no participants": func(p *scheduledPolicy) { p.Participants = nil },
		"no actions":      func(p *scheduledPolicy) { p.Actions = nil },
		"unknown clock":   func(p *scheduledPolicy) { p.Clock = "time.clock.absent" },
		"no attempts":     func(p *scheduledPolicy) { p.Attempts = "0" },
		"bad capacity":    func(p *scheduledPolicy) { p.Capacity = "many" },
		"unknown profile": func(p *scheduledPolicy) { p.Profile = "participant-autonomous-execution/v9" },
	} {
		changed := policy
		change(&changed)
		if checkScheduledPolicy(changed, model) == nil {
			t.Fatalf("%s was accepted", name)
		}
	}
	later := policy
	later.Profile = "participant-autonomous-execution/v2"
	if err := checkScheduledPolicy(later, model); err != nil {
		t.Fatalf("a version two policy was refused: %v", err)
	}
}

func TestScheduledStateCountsAttemptsAndStopsOnFailure(t *testing.T) {
	policy, _ := referencePolicy(t)
	policy.Attempts, policy.Failure = "2", "continue"
	state := map[string]any{keyLifecycleState: stateRunning, "next_tick": 10, "attempted_actions": 0, "next_action_index": 0, keySucceededActions: 0, "failed_actions": 0, keyInFlight: 0}
	due := dueContext{policy: policy, period: 5}
	next, err := nextScheduledState(due, state, "action-1", true, false)
	if err != nil || next[keyLifecycleState] != stateRunning || next["next_tick"] != int64(15) || next[keySucceededActions] != int64(1) || next["last_action_instance_id"] != "action-1" {
		t.Fatalf("first attempt = %v, %v", next, err)
	}
	next, err = nextScheduledState(due, next, "action-2", false, false)
	if err != nil || next[keyLifecycleState] != stateCompleted || next["failed_actions"] != int64(1) {
		t.Fatalf("last attempt = %v, %v", next, err)
	}
	if failed, failErr := nextScheduledState(due, state, "action-1", true, true); failErr != nil || failed[keyLifecycleState] != stateFailed {
		t.Fatalf("a protocol failure did not stop the participant: %v", failErr)
	}
	due.policy.Failure = failureStop
	if failed, failErr := nextScheduledState(due, state, "action-1", false, false); failErr != nil || failed[keyLifecycleState] != stateFailed {
		t.Fatalf("a failure under the stop policy did not stop the participant: %v", failErr)
	}
	due.policy.Attempts = "x"
	if _, err = nextScheduledState(due, state, "action-1", true, false); err == nil {
		t.Fatal("an invalid attempt limit was used")
	}
	if _, err = nextScheduledState(due, map[string]any{"attempted_actions": "many"}, "action-1", true, false); err == nil {
		t.Fatal("a state with invalid counters was advanced")
	}
}

func TestSchedulingSnapshotMembersMergeOnlyTheirOwnedChanges(t *testing.T) {
	base := map[string]any{"realization_envelope": "a", "participant_execution_services": map[string]any{"s": 1}}
	for name, test := range map[string]struct {
		member   string
		latest   map[string]any
		proposal map[string]any
		want     error
		merged   any
	}{
		"runtime member changed": {member: "participant_execution_services", latest: base, proposal: map[string]any{"participant_execution_services": map[string]any{"s": 2}}, want: errExecutionEvidence},
		"value unchanged":        {member: "realization_envelope", latest: map[string]any{"realization_envelope": "b"}, proposal: base, merged: "b"},
		"value raced":            {member: "realization_envelope", latest: map[string]any{"realization_envelope": "b"}, proposal: map[string]any{"realization_envelope": "c"}, want: provider.ErrConflict},
		"value removed":          {member: "realization_envelope", latest: map[string]any{"realization_envelope": "a"}, proposal: map[string]any{}},
		"value replaced":         {member: "realization_envelope", latest: map[string]any{"realization_envelope": "a"}, proposal: map[string]any{"realization_envelope": "c"}, merged: "c"},
		"unknown member":         {member: "invented", latest: map[string]any{}, proposal: map[string]any{}, want: errExecutionEvidence},
	} {
		latest := maps.Clone(test.latest)
		err := mergeSnapshotMember(test.member, base, latest, test.proposal)
		if !mergeOutcome(err, test.want) {
			t.Fatalf("%s: error = %v", name, err)
		}
		if test.want == nil && test.member == "realization_envelope" && latest["realization_envelope"] != test.merged {
			t.Fatalf("%s: merged value = %v, want %v", name, latest["realization_envelope"], test.merged)
		}
	}
}

// mergeOutcome reports whether a merge error is the expected outcome. Any
// error satisfies the evidence refusal.
func mergeOutcome(err, want error) bool {
	switch {
	case want == nil:
		return err == nil
	case errors.Is(want, provider.ErrConflict):
		return errors.Is(err, provider.ErrConflict)
	default:
		return err != nil
	}
}

// errExecutionEvidence marks the cases that expect the execution evidence fault.
var errExecutionEvidence = errors.New("execution evidence mismatch")
