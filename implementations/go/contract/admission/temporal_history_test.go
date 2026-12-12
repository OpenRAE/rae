package admission

import (
	"encoding/json"
	"testing"
)

func TestClockHistoryAndTemporalAssessments(t *testing.T) {
	clock := decodeRuleObject(t, `{"clock_address":"clock.c","sequence":1,"state":"running","coordinate":{"segment":0,"tick":2,"microstep":0},"history":[{"sequence":0,"kind":"initialize","previous":null,"resulting":{"segment":0,"tick":0,"microstep":0},"resulting_state":"running"},{"sequence":1,"kind":"advance","previous":{"segment":0,"tick":0,"microstep":0},"resulting":{"segment":0,"tick":2,"microstep":0},"resulting_state":"running"}]}`)
	if err := runtimeClock(clock); err != nil {
		t.Fatal(err)
	}
	object(array(at(clock, "history"))[1])["sequence"] = jsonZero
	if err := runtimeClock(clock); err == nil {
		t.Error("accepted rewritten clock sequence")
	}
	context := decodeRuleObject(t, `{"binding":{"temporal_kind":"deadline","event_point":"end"},"submitted_at":{"segment":0,"tick":1,"microstep":0},"bound_end":{"segment":0,"tick":2,"microstep":0}}`)
	proof := decodeRuleObject(t, `{"evidence_mode":"event","event_point":"end","observation_boundary_address":"boundary","coordinate":{"segment":0,"tick":2,"microstep":0}}`)
	status, _ := temporalDeadline(context, []any{proof}, "boundary", clock, "reported")
	if status != "met" {
		t.Fatal(status)
	}
	object(proof)["coordinate"] = decodeRuleObject(t, `{"segment":0,"tick":3,"microstep":0}`)
	status, _ = temporalDeadline(context, []any{proof}, "boundary", clock, "reported")
	if status != "indeterminate" {
		t.Error("accepted evidence beyond the committed clock")
	}
}

// withheldTemporalHistory returns the Python deadline history with a terminal
// tool context and a not-dispatched assessment.
func withheldTemporalHistory(t *testing.T, tool string, native string) (any, []any, map[string]any) {
	t.Helper()
	var reference struct {
		Baselines map[string]json.RawMessage `json:"baselines"`
	}
	readFullReferenceJSON(t, "testdata/temporal-verdicts.json", &reference)
	value := decodeRuleObject(t, string(reference.Baselines["deadline"]))
	events := array(at(value, "history"))
	terminal := object(events[len(events)-1])
	terminal["invocation_tool_context"] = decodeRuleObject(t, tool)
	assessment := object(array(terminal["temporal_assessments"])[0])
	assessment["native_execution"] = native
	assessment["status"] = outcomeIndeterminate
	assessment["reason"] = "The action was not dispatched; its selected event did not occur."
	delete(assessment, termEvidence)
	e := boundTestOwner(t)
	history, clocks, err := temporalTypedHistory(e, value)
	if err != nil {
		t.Fatal(err)
	}
	return value, history, clocks
}

func TestWithheldDeliveryToolCountsAsNotDispatched(t *testing.T) {
	const (
		delivery   = `{"semantics":"participant-invocation-tool-actions/v2","invocation_id":"invocation-1","delivery_operation_ref":"operation-1","tool_affordance_address":"participant.tool-affordance.portal","tool_call_id":"call-1","admission_ordinal":0,"settlement":"withheld","execution_scope_ref":"participant.autonomous-execution.participant-behavior","execution_generation":0}`
		completed  = `{"semantics":"participant-invocation-tool-actions/v2","invocation_id":"invocation-1","delivery_operation_ref":"operation-1","tool_affordance_address":"participant.tool-affordance.portal","tool_call_id":"call-1","admission_ordinal":0,"settlement":"completed","execution_scope_ref":"participant.autonomous-execution.participant-behavior","execution_generation":0}`
		invocation = `{"semantics":"participant-invocation-tool-actions/v1","invocation_action_instance_id":"invocation-1","invocation_action_contract_address":"participant.action-contract.invoke","tool_affordance_address":"participant.tool-affordance.portal","tool_call_id":"call-1","admission_ordinal":0,"settlement":"withheld","execution_scope_ref":"participant.autonomous-execution.participant-behavior","execution_generation":0}`
	)
	for _, test := range []struct {
		name, tool, native string
		admitted           bool
	}{
		{"withheld-delivery", delivery, termNotDispatched, true},
		{"withheld-delivery-reported", delivery, termReported, false},
		{"completed-delivery", completed, termNotDispatched, false},
		{"withheld-invocation", invocation, termNotDispatched, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			value, history, clocks := withheldTemporalHistory(t, test.tool, test.native)
			err := temporalParticipantHistory(stringAt(value, "participant"), history, clocks)
			if (err == nil) != test.admitted {
				t.Fatalf("admitted=%v, want %v: %v", err == nil, test.admitted, err)
			}
		})
	}
}
