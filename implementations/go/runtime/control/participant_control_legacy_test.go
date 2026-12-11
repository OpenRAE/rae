package control

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeControlHistoryChecksEveryRecordAgainstItsStream(t *testing.T) {
	const participant = "participant.alice"
	const matching = `{"event_id":"control.primary","participant_address":"participant.alice"}`
	const foreign = `{"event_id":"control.foreign","participant_address":"participant.bob"}`
	records := []json.RawMessage{json.RawMessage(matching)}
	if decoded, err := readControlHistory(participant, records); err != nil || len(decoded) != 1 {
		t.Fatalf("the participant's own control record was refused: %v", err)
	}
	records = append(records, json.RawMessage(foreign))
	if decoded, err := readControlHistory(participant, records); !errors.Is(err, provider.ErrConflict) || decoded != nil {
		t.Fatalf("foreign record did not invalidate the entire stream: %v", err)
	}
}

func TestLegacyControlRequiresCurrentPolicyStateAndAuthorityWindow(t *testing.T) {
	const revision, controller = "policy-2", "participant.control.active"
	spec := controlSpecification{Order: "total-effective-order", Revision: revision}
	transition := controlTransition{Revision: revision, Source: controller, Expected: 4, Order: 5, From: 4, Until: 6}
	state := controllerState{Status: stateActive, From: 3, Until: 7}
	input := map[string]any{"policy_revision": revision, "expected_state_revision": json.Number("4")}
	if reason := legacyControlRejection(spec, transition, state, controller, 4, input); reason != "" {
		t.Fatalf("current control authority refused: %q", reason)
	}
	oldPolicy := map[string]any{"policy_revision": "policy-1", "expected_state_revision": json.Number("4")}
	for _, row := range []struct {
		name  string
		spec  controlSpecification
		state controllerState
		head  int64
		input map[string]any
		want  string
	}{
		{"unordered specification", controlSpecification{Revision: revision}, state, 4, input, "unsupported-order-strategy"},
		{"old policy", spec, state, 4, oldPolicy, "stale-policy"},
		{"old controller state", spec, state, 5, input, "stale-state"},
		{"revoked controller", spec, controllerState{Status: "revoked", From: 3, Until: 7}, 4, input, "revoked-authority"},
		{"expired authority", spec, controllerState{Status: stateActive, From: 3, Until: 4}, 4, input, "late-authority"},
	} {
		t.Run(row.name, func(t *testing.T) {
			if got := legacyControlRejection(row.spec, transition, row.state, controller, row.head, row.input); got != row.want {
				t.Fatalf("control refusal = %q, want %q", got, row.want)
			}
		})
	}
}

func TestRuntimeLegacyParticipantControlRetainsProposalApprovalOrder(t *testing.T) {
	owner, store := emptyOwner(t)
	actor := installLegacyControlFixture(t, owner)
	participant := actor.participant
	proposal := legacyControlIntentFixture(t, owner, proposalKind)
	if _, err := owner.RecordParticipantControl(t.Context(), startupIdentity("other"), participant, proposal, nil, "propose"); err == nil {
		t.Fatal("foreign controller obtained proposal authority")
	}
	issued, err := owner.RecordParticipantControl(t.Context(), actor, participant, proposal, nil, "propose")
	if err != nil {
		t.Fatal(err)
	}
	revision := store.snapshot.Revision
	replay, err := owner.RecordParticipantControl(t.Context(), actor, participant, proposal, nil, "propose")
	if err != nil || !sameWire(replay, issued) || store.snapshot.Revision != revision {
		t.Fatalf("legacy proposal replay changed the retained decision: %v", err)
	}
	checkLegacyProposalApproval(t, owner, store, actor)
}

func TestRuntimeConcurrentParticipantControlReplaysAfterRevisionAdvances(t *testing.T) {
	owner, store := emptyOwner(t)
	actor := installLegacyControlFixture(t, owner)
	proposal := legacyControlIntentFixture(t, owner, proposalKind)
	before := store.snapshot
	owner.directory.gate.Lock()
	first, second := submitAfterBothRetryLookups(t, owner, store, owner.directory.gate.Unlock, func(ctx context.Context) (binding.OperationReceiptV1, error) {
		return owner.RecordParticipantControl(ctx, actor, actor.participant, proposal, nil, "concurrent-proposal")
	})
	streams, _ := store.snapshot.Snapshot.ParticipantControlHistory.Value()
	if !sameWire(first, second) || store.snapshot.Revision != before.Revision+1 || len(store.records) != 1 ||
		len(store.events) != 1 || len(streams[actor.participant]) != 1 {
		t.Fatal("concurrent proposal did not retain one receipt, audit, and control occurrence")
	}
}

func installLegacyControlFixture(t *testing.T, owner *runtimeOwner) policyTestIdentity {
	t.Helper()
	model := compiledParticipantFixture(t, "compiled-participant-reference-6.json",
		"compiler_preserves_typed_control_addresses_order_dependencies_and_provenance")
	configured, err := NewMixedControlBinding(model, controlCutFixture{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	installation, ok := configured.(*mixedControlInstallation)
	if !ok {
		t.Fatal("mixed control did not return its native installation")
	}
	owner.mixed = installation
	const participant = "participant.behavior.red-agent"
	return policyTestIdentity{startupIdentity("operator"), participant, participant}
}

func TestRuntimeParticipantControlCommitsIngressWithTheProposal(t *testing.T) {
	t.Run("authorized proposal", func(t *testing.T) {
		checkProposalIngress(t, policyPermit, false, "")
	})
	t.Run("denied proposal", func(t *testing.T) {
		checkProposalIngress(t, policyDeny, false, "crossing-refused")
	})
	t.Run("unavailable final sink", func(t *testing.T) {
		checkProposalIngress(t, policyPermit, true, "flow-sink-refused")
	})
}

func checkProposalIngress(t *testing.T, gate string, requireFlow bool, wantReason string) {
	t.Helper()
	owner, store := emptyOwner(t)
	actor, proposal, evidence, resolver := prepareProposalIngress(t, owner, gate)
	owner.requireFlow = requireFlow
	if _, refuseErr := owner.RecordParticipantControl(t.Context(), actor, actor.participant, proposal, nil, "propose"); !errors.Is(refuseErr, provider.ErrConflict) {
		t.Fatalf("proposal passed ingress without policy evidence: %v", refuseErr)
	}
	receipt, err := owner.RecordParticipantControl(t.Context(), actor, actor.participant, proposal, evidence, "propose")
	if err != nil {
		t.Fatal(err)
	}
	crossing, _ := store.snapshot.Snapshot.ParticipantCrossingHistory.Value()
	control, _ := store.snapshot.Snapshot.ParticipantControlHistory.Value()
	id, _ := receipt.OperationId.Value()
	state, _ := store.records[id].Status().State.Value()
	wantControlEvents, wantState := 1, stateSucceeded
	if wantReason != "" {
		wantControlEvents, wantState = 0, stateFailed
	}
	if resolver.calls != 1 || len(crossing[actor.participant]) != 2 || len(control[actor.participant]) != wantControlEvents ||
		string(state) != wantState || len(store.events) != 1 || store.events[0].Reason != wantReason || store.snapshot.Revision != 13 {
		t.Fatalf("ingress at revision %d retained state %s with %d control events", store.snapshot.Revision, state, len(control[actor.participant]))
	}
	if requireFlow && store.events[0].Details["flow_final_disposition"] != policyUnresolved {
		t.Fatal("participant control lost the final-sink audit result")
	}
}

//nolint:ireturn // Only an admitted control intent can reach public control ingress.
func prepareProposalIngress(t *testing.T, owner *runtimeOwner, gate string) (policyTestIdentity, admission.Fragment, *CrossingEvidence, *governedTestPolicy) {
	t.Helper()
	actor := installLegacyControlFixture(t, owner)
	owner.target.manifest = crossingManifest(t, "participant_ingress_admission")
	policy, err := admission.AdmitFragment(owner.validator, admission.CrossingPolicy, map[string]any{
		"policy_id": "policy:proposal", "policy_revision": "1", "policy_digest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"policy_decision_ref": "policy-decision:proposal", "decision_cut_ref": "policy-cut:proposal", "effective_order": json.Number("1"),
		"valid_from_order": json.Number("1"), "valid_until_order": json.Number("50"),
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	resolver := &governedTestPolicy{policy: policy, actionGate: gate}
	owner.crossing = resolver
	evidence := &CrossingEvidence{AudienceScopeRef: "audience:controller", AuthorizationScope: "scope:controller",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:controller"},
		LossAndLimitations: []string{"limitation:bounded-proposal"}}
	return actor, legacyControlIntentFixture(t, owner, proposalKind), evidence, resolver
}

func checkLegacyProposalApproval(t *testing.T, owner *runtimeOwner, store *startupStore, actor policyTestIdentity) {
	t.Helper()
	participant := actor.participant
	approved := legacyControlIntentFixture(t, owner, "approval")
	if _, err := owner.RecordParticipantControl(t.Context(), actor, participant, approved, nil, "approve"); err != nil {
		t.Fatal(err)
	}
	streams, _ := store.snapshot.Snapshot.ParticipantControlHistory.Value()
	events, err := readControlHistory(participant, streams[participant])
	if err != nil || len(events) != 2 || events[0].Details[keyDisposition] != stateAccepted ||
		events[1].Details[keyDisposition] != stateAccepted || events[1].Details["proposal_ref"] != "proposal:supervision" {
		t.Fatalf("proposal and approval were not retained in order: %+v, %v", events, err)
	}
	proposal := legacyControlIntentFixture(t, owner, proposalKind)
	revision := store.snapshot.Revision
	if _, replayErr := owner.RecordParticipantControl(t.Context(), actor, participant, proposal, nil, "propose"); !errors.Is(replayErr, provider.ErrIdempotencyConflict) ||
		store.snapshot.Revision != revision {
		t.Fatalf("the old proposal reused a later control cut: %v", replayErr)
	}
	if _, replayErr := owner.RecordParticipantControl(t.Context(), actor, participant, approved, nil, "propose"); !errors.Is(replayErr, provider.ErrIdempotencyConflict) {
		t.Fatalf("approval reused a proposal receipt: %v", replayErr)
	}
	denied, err := owner.RecordParticipantControl(t.Context(), actor, participant, approved, nil, "approve-again")
	if err != nil {
		t.Fatalf("stale approval did not record its refusal: %v", err)
	}
	checkLegacyControlRefusal(t, store, participant, denied)
}

func checkLegacyControlRefusal(t *testing.T, store *startupStore, participant string, receipt binding.OperationReceiptV1) {
	t.Helper()
	id, _ := receipt.OperationId.Value()
	status := store.records[id].Status()
	state, _ := status.State.Value()
	findings, _ := status.Diagnostics.Value()
	if state != stateFailed || len(findings) != 2 {
		t.Fatalf("stale approval was recorded as %q with %d findings", state, len(findings))
	}
	location, _ := findings[0].Address.Value()
	if location != "/participant_control_history/"+participant {
		t.Fatalf("refusal diagnostic points to %q", location)
	}
}

func TestRuntimeExternalControlTargetMustExistAtTheSelectedHistoryPosition(t *testing.T) {
	owner, _ := emptyOwner(t)
	const participant, episode = "participant.behavior.agent", "active-episode"
	target := admission.ControlTarget{Kind: admittedActionKind, Reference: "action:approved", Revision: json.Number("3"),
		ParticipantAddress: participant, EpisodeID: episode}
	owner.controlContext = controlHistoryAdmission{targets: []admission.ControlTarget{target},
		available: []admission.AvailableControlTarget{{Target: target, AvailableAt: json.Number("5")}}}
	request := map[string]any{"kind": cancellationAction, "target_kind": target.Kind, "target_ref": target.Reference, "target_revision": target.Revision}
	if !owner.externalControlTarget(t.Context(), participant, episode, 0, request) {
		t.Fatal("legacy operation did not resolve its trusted target")
	}
	request["application"] = map[string]any{"semantics": reusableControlSemantics}
	for _, row := range []struct {
		name, participant, episode string
		head                       int
		want                       bool
	}{
		{"available at next cut", participant, episode, 4, true},
		{"not yet available", participant, episode, 3, false},
		{"another episode", participant, "later-episode", 4, false},
		{"another participant", "participant.behavior.other", episode, 4, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			if got := owner.externalControlTarget(t.Context(), row.participant, row.episode, row.head, request); got != row.want {
				t.Fatalf("external target availability = %t, expected %t", got, row.want)
			}
		})
	}
}

//nolint:ireturn // Only the admission package mints the sealed intent.
func legacyControlIntentFixture(t *testing.T, owner *runtimeOwner, kind string) admission.Fragment {
	t.Helper()
	const specification = "participant.behavior-specification.controlled-red"
	body := map[string]any{
		"kind": kind, "episode_id": "legacy-control-episode", "client_correlation_id": "legacy-" + kind, "policy_revision": "1.0.0",
		"provenance_refs": []any{"provenance:test"}, "evidence_refs": []any{"entities.red-team"},
		"object_marking_refs": []any{"marking:test"}, "limitation_refs": []any{"limitation:test"},
		"proposal_revision": json.Number("1"),
	}
	if kind == proposalKind {
		body["declaration_ref"] = specification + ".control-transition.propose_supervision"
		body["expected_state_revision"] = json.Number("0")
		body["proposal_id"], body["action_contract_ref"], body["payload_ref"] =
			"proposal:supervision", "participant.action-contract.inspect", "payload:supervision"
	} else {
		body["declaration_ref"] = specification + ".control-transition.approve_supervision"
		body["expected_state_revision"] = json.Number("1")
		body["proposal_ref"], body["decision_ref"], body["decision_revision"] = "proposal:supervision", "decision:supervision", json.Number("1")
	}
	intent, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlIntent, body, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	return intent
}
