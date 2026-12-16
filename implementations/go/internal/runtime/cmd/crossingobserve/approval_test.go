package main

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

func TestCrossingObserverCannotOmitSelectionToBypassInstalledApproval(t *testing.T) {
	fixture := observerApprovalFixture(t, false)
	recordObserverApprovalProposal(t, fixture)
	observed, err := fixture.observe(t.Context(), "plain", "p0", false)
	if err != nil {
		t.Fatal(err)
	}
	observed.finish(t.Context())
	if observed.ErrorType == "" || observed.BackendCalls != 0 || len(observed.Commits) != 0 {
		t.Fatal("omitting selection bypassed the retained proposal's approval boundary")
	}
}

func TestCrossingObserverReusableApprovalPermissionDoesNotRequireAnUnlinkedProposal(t *testing.T) {
	fixture := observerApprovalFixture(t, false)
	observed, err := fixture.observe(t.Context(), "plain", "p0", false)
	if err != nil {
		t.Fatal(err)
	}
	observed.finish(t.Context())
	if observed.ErrorType != "" || observed.BackendCalls != 1 || len(observed.Commits) == 0 {
		t.Fatal("an unused reusable approval permission blocked ordinary action admission")
	}
}

func observerApprovalFixture(t *testing.T, withProvider bool) *observerFixture {
	t.Helper()
	input := crossingFixtureInput(t)
	var source map[string]any
	if err := json.Unmarshal(input.ControlScenario, &source); err != nil {
		t.Fatal(err)
	}
	spec := observerObject(observerObject(source["behavior_specifications"])["red-briefing"])
	mixed := observerObject(spec["mixed_control"])
	transitions := observerObject(mixed["permitted_transitions"])
	for name, kind := range map[string]string{"propose-action": "proposal", "approve-action": "approval"} {
		transitions[name] = map[string]any{
			"transition_kind": kind, "from_state_ref": "autonomous", "to_state_ref": "autonomous",
			"valid_from_order": 0, "valid_until_order": 99, "evidence_refs": []any{"entities.red-team"},
			"target_kinds": nil, "completion_evidence_refs": nil,
		}
	}
	raw, err := json.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	input.ControlScenario = raw
	fixture, err := newObserverFixtureWithProvider(t.Context(), input, "provider", "p0", withProvider)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := fixture.close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	return fixture
}

func recordObserverApprovalProposal(t *testing.T, fixture *observerFixture) {
	t.Helper()
	validator, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	intent, err := admission.AdmitFragment(validator, admission.ParticipantControlIntent, map[string]any{
		"kind": "proposal", "declaration_ref": observerControlSpec + ".permitted-transition.propose-action",
		"episode_id": observerEpisode, "client_correlation_id": "switch-controller", "policy_revision": "1.0.0",
		"expected_state_revision": json.Number("0"), "proposal_id": "proposal:requires-approval", "proposal_revision": json.Number("1"),
		"action_contract_ref": "participant.action-contract.scan", "payload_ref": "payload:requires-approval",
		"provenance_refs": []any{"provenance:observer"}, "evidence_refs": []any{"entities.red-team"},
		"object_marking_refs": []any{observerTextMarkingRed}, "limitation_refs": []any{"limitation:bounded-proposal"},
		"application": map[string]any{"semantics": "mixed-control-policy-occurrence/rev1", "policy_ref": observerControlSpec + ".mixed-control-policy",
			"prior_state_ref": observerControlSpec + ".controller-state.autonomous", "expected_history_head": json.Number("0"), "effective_order": json.Number("10")},
	}, observerLimits())
	if err != nil {
		t.Fatal(err)
	}
	evidence := observerEvidence()
	if _, err = fixture.plane.RecordParticipantControl(t.Context(), fixture.identity, observerParticipant, intent, &evidence, "proposal-requires-approval"); err != nil {
		t.Fatal(err)
	}
	state, err := fixture.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	histories, _ := state.Snapshot.ParticipantControlHistory.Value()
	if len(histories[observerParticipant]) != 1 {
		t.Fatal("public proposal admission did not retain one occurrence")
	}
	var row map[string]any
	if err = observerDecode(histories[observerParticipant][0], &row); err != nil {
		t.Fatal(err)
	}
	occurrence := observerObject(row["occurrence"])
	if occurrence["kind"] != "proposal" || occurrence["disposition"] != "accepted" {
		t.Fatal("the proposal was not admitted")
	}
}
