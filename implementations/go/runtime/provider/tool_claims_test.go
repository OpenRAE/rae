package provider_test

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// The Python reference for this claim payload: runtime/control testdata
// participant-tool-events.json, from tool_action_instance_id and
// canonical_json_digest.
const (
	toolActionID         = "participant-tool-action-68706f964e44c42ee606b2fba4ce0663a3f4b3d468e6be13cc63ac294b82e2a6"
	toolActionCommitment = "sha256:e1f8a7e3cf339f6da0621ef1a36c66d8d3fd9f7ed250e06752c4195f43c9eaca"
	toolParentID         = "outer-dispatch"
)

func toolClaimPayload() map[string]any {
	return map[string]any{
		"kind": "participant-invocation-tool-action/v1", "tool_call_id": "call-1", "invocation_action_instance_id": "outer-1",
		"participant_address": "participant.behavior.participant-agent", "episode_id": "episode-1", "participant_implementation_ref": "impl-ref",
		"tool_affordance_address": "aff", "action_contract_address": "participant.action-contract.probe",
		"observation_boundary_address": "participant.observation-boundary.view", "target_addresses": []any{"t1", "t2"},
		"execution_scope_ref": "scope", "execution_generation": 3,
	}
}

type toolRecordSpec struct {
	id, key, kind, state, commitment string
	parent                           *string
	payload                          map[string]any
}

func validToolSpec() toolRecordSpec {
	return toolRecordSpec{id: toolActionID, key: "invocation-tool-action:" + toolActionID, kind: "participant-action", state: "accepted", commitment: toolActionCommitment, parent: new(toolParentID), payload: toolClaimPayload()}
}

func toolRecordData(t *testing.T, spec toolRecordSpec) provider.OperationRecordData {
	t.Helper()
	data := recordInput(t)
	data.IdempotencyKey = spec.key
	setClaimFixtureScope(t, &data, spec.id, spec.kind, spec.parent, spec.commitment)
	for _, field := range []func([]byte) error{data.Receipt.Domain.UnmarshalJSON, data.Status.Domain.UnmarshalJSON} {
		if err := field([]byte(`"participant"`)); err != nil {
			t.Fatal(err)
		}
	}
	if err := data.Status.State.UnmarshalJSON(requireJSON(t, spec.state)); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"contract_id": "participant-invocation-tool-action/v1", "payload": spec.payload})
	if err != nil {
		t.Fatal(err)
	}
	data.ParticipantResult = raw
	return data
}

//nolint:ireturn // The operation record type is sealed.
func toolParent(t *testing.T, state string, edit func(*provider.OperationRecordData)) provider.OperationRecord {
	t.Helper()
	data := recordInput(t)
	setClaimFixtureScope(t, &data, toolParentID, "composition-phase", nil, commitment)
	if err := data.Status.State.UnmarshalJSON(requireJSON(t, state)); err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(&data)
	}
	return makeRecord(t, data)
}

func TestToolActionRecordBindsItsClaim(t *testing.T) {
	if _, err := provider.NewOperationRecord(toolRecordData(t, validToolSpec())); err != nil {
		t.Fatalf("valid tool claim refused: %v", err)
	}
	settledResult := map[string]any{"status": "succeeded", "participant_address": "participant.behavior.participant-agent", "episode_id": "episode-1", "action_instance_id": toolActionID, "action_contract_address": "participant.action-contract.probe", "observation_point": "p"}
	settled := validToolSpec()
	settled.state, settled.payload = "succeeded", maps.Clone(settled.payload)
	settled.payload["settlement"], settled.payload["action_result"] = "completed", settledResult
	if _, err := provider.NewOperationRecord(toolRecordData(t, settled)); err != nil {
		t.Fatalf("settled tool record refused: %v", err)
	}
	for name, edit := range map[string]func(*toolRecordSpec){
		"other id": func(s *toolRecordSpec) {
			s.id = "participant-tool-action-other"
			s.key = "invocation-tool-action:" + s.id
		},
		"other key":        func(s *toolRecordSpec) { s.key = "invocation-tool-action:other" },
		"other commitment": func(s *toolRecordSpec) { s.commitment = commitment },
		"no parent":        func(s *toolRecordSpec) { s.parent = nil },
		"other kind":       func(s *toolRecordSpec) { s.kind = "composition-phase" },
		"extra key":        func(s *toolRecordSpec) { s.payload["extra"] = true },
		"missing key":      func(s *toolRecordSpec) { delete(s.payload, "tool_affordance_address") },
		"bad call id":      func(s *toolRecordSpec) { s.payload["tool_call_id"] = "-bad" },
		"empty targets":    func(s *toolRecordSpec) { s.payload["target_addresses"] = []any{} },
		"settled early": func(s *toolRecordSpec) {
			s.payload["settlement"], s.payload["action_result"] = "completed", settledResult
		},
		"wrong settlement": func(s *toolRecordSpec) {
			s.state = "succeeded"
			s.payload["settlement"], s.payload["action_result"] = "withheld", settledResult
		},
	} {
		t.Run(name, func(t *testing.T) {
			spec := validToolSpec()
			spec.payload = maps.Clone(spec.payload)
			edit(&spec)
			if _, err := provider.NewOperationRecord(toolRecordData(t, spec)); err == nil {
				t.Fatal("an unbound tool record was accepted")
			}
		})
	}
}

func TestToolActionClaimRequiresALiveParent(t *testing.T) {
	candidate := makeRecord(t, toolRecordData(t, validToolSpec()))
	if err := provider.ValidateNewClaim(candidate, provider.ClaimState{Records: []provider.OperationRecord{toolParent(t, "running", nil)}}, provider.ClaimOptions{}); err != nil {
		t.Fatalf("live parent refused: %v", err)
	}
	for name, records := range map[string][]provider.OperationRecord{
		"missing":  nil,
		"accepted": {toolParent(t, "accepted", nil)},
		"settled":  {recordAtLifecycle(t, "failed", "2026-01-01T00:00:00Z"), toolParent(t, "succeeded", nil)},
		"other run": {toolParent(t, "running", func(d *provider.OperationRecordData) {
			setClaimFixtureScope(t, d, toolParentID, "provisioning", nil, commitment)
		})},
		"participant action": {toolParent(t, "running", func(d *provider.OperationRecordData) {
			setClaimFixtureScope(t, d, toolParentID, "participant-action", nil, commitment)
		})},
	} {
		t.Run(name, func(t *testing.T) {
			if err := provider.ValidateNewClaim(candidate, provider.ClaimState{Records: records}, provider.ClaimOptions{}); err == nil {
				t.Fatal("a tool claim without a live composition-phase parent was admitted")
			}
		})
	}
}

func TestToolActionTransitionKeepsItsClaim(t *testing.T) {
	running := validToolSpec()
	running.state = "running"
	before := makeRecord(t, toolRecordData(t, running))
	result := map[string]any{"status": "succeeded", "participant_address": "participant.behavior.participant-agent", "episode_id": "episode-1", "action_instance_id": toolActionID, "action_contract_address": "participant.action-contract.probe", "observation_point": "p"}
	settled := running
	settled.state, settled.payload = "succeeded", maps.Clone(running.payload)
	settled.payload["settlement"], settled.payload["action_result"] = "completed", result
	audit := provider.AuditEvent{Timestamp: "2026-01-01T00:00:00Z", Action: "participant-action_terminal", Identity: "operator", Target: "target:stub", OperationID: toolActionID, Allowed: true}
	if err := provider.ValidateInvocationTransition(before, makeRecord(t, toolRecordData(t, settled)), audit); err != nil {
		t.Fatalf("settlement refused: %v", err)
	}
	changed := settled
	changed.payload = maps.Clone(settled.payload)
	changed.payload["delivery_tool"] = map[string]any{"invented": true}
	if _, err := provider.NewOperationRecord(toolRecordData(t, changed)); err == nil {
		t.Fatal("an invented delivery admission was retained")
	}
}
