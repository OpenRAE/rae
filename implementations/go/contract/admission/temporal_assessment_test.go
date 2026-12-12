package admission

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const (
	assessmentBoundary = "participant.observation-boundary.participant-view"
	deadlineBinding    = `{"profile":"participant-shared-time/v1","action_contract_address":"participant.action-contract.probe","temporal_id":"finish","temporal_kind":"deadline","clock_address":"time.clock.scenario-clock","constraint_address":"time.constraint.finish-by-five","event_point":"end","evidence_mode":"event","end":{"segment":0,"tick":5,"microstep":0},"contract_digest":"sha256:1111111111111111111111111111111111111111111111111111111111111111","time_domain":"simulation_time","clock_authority":"scenario-clock","event_points":["end","deadline"],"backend_disclosure_refs":["timing"],"reset_boundary":"fresh-segment","replay_boundary":"fresh-evidence"}`
	dwellBinding       = `{"action_contract_address":"participant.action-contract.probe","temporal_id":"finish","temporal_kind":"dwell","clock_address":"time.clock.scenario-clock","constraint_address":"time.constraint.hold-window","event_point":"start","evidence_mode":"continuous","start":{"tick":0},"end":{"tick":10},"condition_precondition_id":"portal-present","observation_boundary_address":"participant.observation-boundary.participant-view","contract_digest":"sha256:1111111111111111111111111111111111111111111111111111111111111111","time_domain":"simulation_time","clock_authority":"scenario-clock","event_points":["start","end"],"reset_boundary":"fresh-segment","replay_boundary":"fresh-evidence"}`
)

func assessmentOwner(t *testing.T) *Validator {
	t.Helper()
	owner, err := New()
	if err != nil {
		t.Fatal(err)
	}
	return owner
}

func assessmentLimits() ingress.Limits { return ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64} }

// assessmentScope admits one runtime context carrier for a shared-time scope.
//
//nolint:ireturn // The admitted fragment type is sealed.
func assessmentScope(t *testing.T, owner *Validator, bindingJSON, scope string) Fragment {
	t.Helper()
	carrier := decodeRuleObject(t, `{"temporal_contract_id":"finish","time_domain":"simulation_time","clock_authority":"scenario-clock","event_points":["end"],"observation_point":"shared-time:a","reset_boundary":"fresh-segment","replay_boundary":"fresh-evidence","shared_time":`+scope+`}`)
	object(at(carrier, "shared_time"))["binding"] = decodeRuleObject(t, bindingJSON)
	fragment, err := AdmitFragment(owner, ParticipantTemporalContext, carrier, assessmentLimits())
	if err != nil {
		t.Fatal(err)
	}
	return fragment
}

//nolint:ireturn // The admitted fragment type is sealed.
func deadlineScope(t *testing.T, owner *Validator) Fragment {
	t.Helper()
	return assessmentScope(t, owner, deadlineBinding, `{"participant_address":"participant.behavior.agent","episode_id":"episode-1","action_instance_id":"action-1","execution_scope_ref":"participant.autonomous-execution.behavior","execution_generation":0,"submitted_at":{"segment":0,"tick":0,"microstep":0},"clock_sequence":0,"bound_end":{"segment":0,"tick":5,"microstep":0}}`)
}

//nolint:ireturn // The admitted fragment type is sealed.
func dwellScope(t *testing.T, owner *Validator) Fragment {
	t.Helper()
	return assessmentScope(t, owner, dwellBinding, `{"participant_address":"participant.behavior.agent","episode_id":"episode-1","action_instance_id":"action-1","execution_scope_ref":"participant.autonomous-execution.behavior","execution_generation":0,"submitted_at":{"tick":10},"clock_sequence":1,"bound_start":{"tick":0},"bound_end":{"tick":10}}`)
}

// assessmentProof admits one proof for the scope after an edit of its document.
//
//nolint:ireturn // The admitted fragment type is sealed.
func assessmentProof(t *testing.T, owner *Validator, scope Fragment, raw string, edit func(map[string]any)) Fragment {
	t.Helper()
	proof := object(decodeRuleObject(t, raw))
	proof["context"] = at(scope.Document(), "shared_time")
	if edit != nil {
		edit(proof)
	}
	fragment, err := AdmitFragment(owner, ParticipantTemporalEvidence, proof, assessmentLimits())
	if err != nil {
		t.Fatal(err)
	}
	return fragment
}

//nolint:ireturn // The admitted fragment type is sealed.
func deadlineProof(t *testing.T, owner *Validator, scope Fragment, coordinate string, edit func(map[string]any)) Fragment {
	t.Helper()
	return assessmentProof(t, owner, scope, `{"observation_boundary_address":"`+assessmentBoundary+`","event_point":"end","coordinate":`+coordinate+`,"evidence_refs":["content.participant-observation"]}`, edit)
}

//nolint:ireturn // The admitted fragment type is sealed.
func dwellProof(t *testing.T, owner *Validator, scope Fragment, mode, condition, coverage string) Fragment {
	t.Helper()
	return assessmentProof(t, owner, scope, `{"observation_boundary_address":"`+assessmentBoundary+`","evidence_mode":"`+mode+`","condition_precondition_id":"`+condition+`","coverage":`+coverage+`,"evidence_refs":["content.participant-observation"]}`, nil)
}

// assessmentSnapshot holds one shared clock with the given transitions after initialization.
func assessmentSnapshot(t *testing.T, transitions ...string) binding.RuntimeSnapshotV1 {
	t.Helper()
	history := []string{`{"sequence":0,"kind":"initialize","previous":null,"resulting":{"segment":0,"tick":0,"microstep":0},"resulting_state":"running"}`}
	coordinate, state := `{"segment":0,"tick":0,"microstep":0}`, "running"
	for i, transition := range transitions {
		parts := strings.SplitN(transition, " ", 3)
		previous := coordinate
		coordinate, state = parts[1], parts[2]
		history = append(history, `{"sequence":`+strconv.Itoa(i+1)+`,"kind":"`+parts[0]+`","previous":`+previous+`,"resulting":`+coordinate+`,"resulting_state":"`+state+`"}`)
	}
	sequence := len(history) - 1
	raw := `{"time_model_state":{"schema_version":"time-runtime-state/v1","declaration_digest":"sha256:508172cdded1e04945fcf5dce643408789536d8c8088c33c63121343dcedef16","clocks":{"time.clock.scenario-clock":{"clock_address":"time.clock.scenario-clock","time_domain_address":"time.domain.scenario","progression_policy_address":"time.policy.scenario-progression","authority_kind":"runtime","authority_ref":"runtime.time-coordinator","state":"` + state + `","coordinate":` + coordinate + `,"sequence":` + strconv.Itoa(sequence) + `,"history":[` + strings.Join(history, ",") + `]}}}}`
	var snapshot binding.RuntimeSnapshotV1
	if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func assess(t *testing.T, owner *Validator, scope Fragment, evidence []Fragment, snapshot binding.RuntimeSnapshotV1, dispatched bool) map[string]any {
	t.Helper()
	assessment, err := AssessParticipantTemporalGuarantee(owner, scope, evidence, assessmentBoundary, snapshot, dispatched)
	if err != nil {
		t.Fatal(err)
	}
	return assessment
}

func TestTemporalAssessmentUsesTheSelectedEventAndExactSuperdenseDeadline(t *testing.T) {
	owner := assessmentOwner(t)
	scope := deadlineScope(t, owner)
	advanced := assessmentSnapshot(t, `advance {"segment":0,"tick":10,"microstep":0} running`)
	other := func(field string) func(map[string]any) {
		return func(proof map[string]any) {
			context := copiedObject(t, proof["context"])
			context[field] = "another"
			proof["context"] = context
		}
	}
	for _, test := range []struct {
		name, coordinate, status, reason string
		edit                             func(map[string]any)
		scoped                           int
	}{
		{"inclusive", `{"segment":0,"tick":5,"microstep":0}`, "met", "The selected action event is evidenced at or before the authored deadline.", nil, 1},
		{"next-microstep", `{"segment":0,"tick":5,"microstep":1}`, "missed", "The selected action event is evidenced after the authored deadline.", nil, 1},
		{"late-event", `{"segment":0,"tick":10,"microstep":0}`, "missed", "The selected action event is evidenced after the authored deadline.", nil, 1},
		{"default-coordinate", `{"tick":5}`, "met", "The selected action event is evidenced at or before the authored deadline.", nil, 1},
		{"future", `{"segment":0,"tick":11,"microstep":0}`, "indeterminate", "Missing or invalid evidence for the bound action event and shared-time context.", nil, 1},
		{"event", `{"segment":0,"tick":5,"microstep":0}`, "indeterminate", "Missing or invalid evidence for the bound action event and shared-time context.", func(proof map[string]any) { proof["event_point"] = "start" }, 1},
		{"boundary", `{"segment":0,"tick":5,"microstep":0}`, "indeterminate", "Missing or invalid evidence for the bound action event and shared-time context.", func(proof map[string]any) {
			proof["observation_boundary_address"] = "participant.observation-boundary.other"
		}, 1},
		{"segment", `{"segment":1,"tick":5,"microstep":0}`, "indeterminate", "Missing or invalid evidence for the bound action event and shared-time context.", nil, 1},
		{"episode", `{"segment":0,"tick":5,"microstep":0}`, "indeterminate", "Missing or invalid evidence for the bound action event and shared-time context.", other("episode_id"), 0},
		{"instance", `{"segment":0,"tick":5,"microstep":0}`, "indeterminate", "Missing or invalid evidence for the bound action event and shared-time context.", other("action_instance_id"), 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			proof := deadlineProof(t, owner, scope, test.coordinate, test.edit)
			assessment := assess(t, owner, scope, []Fragment{proof}, advanced, true)
			if assessment["status"] != test.status || assessment["reason"] != test.reason || assessment["native_execution"] != "reported" || len(array(assessment["evidence"])) != test.scoped {
				t.Fatalf("assessment=%v", assessment)
			}
			if !equal(assessment["evaluation_sequence"], json.Number("1")) || stringAt(assessment["context"], "action_instance_id") != "action-1" || stringAt(assessment["context"], "binding", "temporal_id") != "finish" {
				t.Fatalf("assessment identity=%v", assessment)
			}
		})
	}
	missing := assess(t, owner, scope, nil, advanced, true)
	if missing["status"] != "indeterminate" || len(array(missing["evidence"])) != 0 {
		t.Fatalf("missing evidence assessment=%v", missing)
	}
	duplicate := deadlineProof(t, owner, scope, `{"segment":0,"tick":5,"microstep":0}`, nil)
	if twice := assess(t, owner, scope, []Fragment{duplicate, duplicate}, advanced, true); twice["status"] != "indeterminate" {
		t.Fatalf("duplicate evidence assessment=%v", twice)
	}
}

func TestTemporalAssessmentBeforeDispatchNeverInfersTheEvent(t *testing.T) {
	owner := assessmentOwner(t)
	scope := deadlineScope(t, owner)
	proof := deadlineProof(t, owner, scope, `{"segment":0,"tick":0,"microstep":0}`, nil)
	pending := assess(t, owner, scope, []Fragment{proof}, assessmentSnapshot(t), false)
	if pending["status"] != "indeterminate" || pending["reason"] != "The action was not dispatched; its selected event did not occur." || pending["native_execution"] != "not_dispatched" {
		t.Fatalf("pending assessment=%v", pending)
	}
	late := assessmentScope(t, owner, deadlineBinding, `{"participant_address":"participant.behavior.agent","episode_id":"episode-1","action_instance_id":"action-1","execution_scope_ref":"participant.autonomous-execution.behavior","execution_generation":0,"submitted_at":{"segment":0,"tick":10,"microstep":0},"clock_sequence":1,"bound_end":{"segment":0,"tick":5,"microstep":0}}`)
	missed := assess(t, owner, late, nil, assessmentSnapshot(t, `advance {"segment":0,"tick":10,"microstep":0} running`), false)
	if missed["status"] != "missed" || missed["reason"] != "The shared clock is past the authored deadline before dispatch." {
		t.Fatalf("late assessment=%v", missed)
	}
}

func TestTemporalAssessmentRequiresContinuousDwellCoverage(t *testing.T) {
	owner := assessmentOwner(t)
	scope := dwellScope(t, owner)
	advanced := assessmentSnapshot(t, `advance {"segment":0,"tick":10,"microstep":0} running`)
	const (
		met     = "Continuous coverage attests the condition throughout the authored interval."
		missing = "Missing or invalid continuous evidence for the bound condition and interval."
	)
	for _, test := range []struct {
		name, mode, condition, coverage, status, reason string
	}{
		{"covered", "continuous", "portal-present", `[{"start":{"tick":0},"end":{"tick":10},"condition_holds":true}]`, "met", met},
		{"gap", "continuous", "portal-present", `[{"start":{"tick":0},"end":{"tick":4},"condition_holds":true},{"start":{"tick":6},"end":{"tick":10},"condition_holds":true}]`, "indeterminate", missing},
		{"false", "continuous", "portal-present", `[{"start":{"tick":0},"end":{"tick":10},"condition_holds":false}]`, "missed", "The condition did not hold throughout the authored interval."},
		{"endpoints", "sampled", "portal-present", `[{"start":{"tick":0},"end":{"tick":0},"condition_holds":true},{"start":{"tick":10},"end":{"tick":10},"condition_holds":true}]`, "indeterminate", missing},
		{"wrong-condition", "continuous", "participant-authorized", `[{"start":{"tick":0},"end":{"tick":10},"condition_holds":true}]`, "indeterminate", missing},
		{"empty", "continuous", "portal-present", `[]`, "indeterminate", missing},
	} {
		t.Run(test.name, func(t *testing.T) {
			proof := dwellProof(t, owner, scope, test.mode, test.condition, test.coverage)
			assessment := assess(t, owner, scope, []Fragment{proof}, advanced, false)
			if assessment["status"] != test.status || assessment["reason"] != test.reason || assessment["native_execution"] != "not_dispatched" {
				t.Fatalf("assessment=%v", assessment)
			}
		})
	}
	if absent := assess(t, owner, scope, nil, advanced, false); absent["status"] != "indeterminate" || absent["reason"] != missing {
		t.Fatalf("absent coverage assessment=%v", absent)
	}
	paused := assessmentSnapshot(t, `pause {"segment":0,"tick":0,"microstep":0} paused`, `resume {"segment":0,"tick":0,"microstep":0} running`, `advance {"segment":0,"tick":10,"microstep":0} running`)
	pausedScope := assessmentScope(t, owner, dwellBinding, `{"participant_address":"participant.behavior.agent","episode_id":"episode-1","action_instance_id":"action-1","execution_scope_ref":"participant.autonomous-execution.behavior","execution_generation":0,"submitted_at":{"tick":10},"clock_sequence":3,"bound_start":{"tick":0},"bound_end":{"tick":10}}`)
	proof := dwellProof(t, owner, pausedScope, "continuous", "portal-present", `[{"start":{"tick":0},"end":{"tick":10},"condition_holds":true}]`)
	frozen := assess(t, owner, pausedScope, []Fragment{proof}, paused, false)
	if frozen["status"] != "indeterminate" || frozen["reason"] != "The dwell interval crosses a pause; frozen shared time is not continuous condition evidence." {
		t.Fatalf("paused assessment=%v", frozen)
	}
}

func TestTemporalAssessmentRefusesUnboundInputs(t *testing.T) {
	owner := assessmentOwner(t)
	scope := deadlineScope(t, owner)
	proof := deadlineProof(t, owner, scope, `{"segment":0,"tick":5,"microstep":0}`, nil)
	unbound, err := AdmitFragment(owner, ParticipantTemporalContext, decodeRuleObject(t, `{"temporal_contract_id":"finish","time_domain":"simulation_time","clock_authority":"scenario-clock","event_points":["end"],"observation_point":"shared-time:a"}`), assessmentLimits())
	if err != nil {
		t.Fatal(err)
	}
	snapshot := assessmentSnapshot(t)
	var missingClock binding.RuntimeSnapshotV1
	if err = json.Unmarshal([]byte(`{"time_model_state":{"schema_version":"time-runtime-state/v1","declaration_digest":"sha256:508172cdded1e04945fcf5dce643408789536d8c8088c33c63121343dcedef16","clocks":{}}}`), &missingClock); err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() error{
		"validator": func() error {
			_, err := AssessParticipantTemporalGuarantee(nil, scope, nil, assessmentBoundary, snapshot, true)
			return err
		},
		"scope-profile": func() error {
			_, err := AssessParticipantTemporalGuarantee(owner, proof, nil, assessmentBoundary, snapshot, true)
			return err
		},
		"scope-shared": func() error {
			_, err := AssessParticipantTemporalGuarantee(owner, unbound, nil, assessmentBoundary, snapshot, true)
			return err
		},
		"evidence-profile": func() error {
			_, err := AssessParticipantTemporalGuarantee(owner, scope, []Fragment{scope}, assessmentBoundary, snapshot, true)
			return err
		},
		"clock": func() error {
			_, err := AssessParticipantTemporalGuarantee(owner, scope, nil, assessmentBoundary, missingClock, true)
			return err
		},
		"time-state": func() error {
			_, err := AssessParticipantTemporalGuarantee(owner, scope, nil, assessmentBoundary, binding.RuntimeSnapshotV1{}, true)
			return err
		},
	} {
		if call() == nil {
			t.Errorf("%s: accepted an unbound assessment input", name)
		}
	}
}

// copiedObject returns a writable deep copy of one decoded JSON object.
func copiedObject(t *testing.T, value any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return object(decodeRuleObject(t, string(raw)))
}
