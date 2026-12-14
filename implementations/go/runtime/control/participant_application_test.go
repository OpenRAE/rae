package control

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type policyTestIdentity struct {
	startupIdentity

	participant, controller string
}

func (identity policyTestIdentity) AuthorizationScopes() []string {
	return []string{"role:operator", "participant-control:" + identity.participant + ":" + identity.controller}
}

type controlCutFixture struct{}

func (controlCutFixture) ResolveCut(_ context.Context, _, intent admission.Fragment, _ binding.RuntimeSnapshotV1) (LiveCut, error) {
	cut := LiveCut{RequestRef: "episode-admission", ActiveAuthorityBasisRefs: []string{"entities.red-team", "entities.blue-team"},
		AuthorizedScopeRefs: []string{"provision.node.web"}, EvidenceRefs: []string{"entities.red-team", "entities.blue-team"}}
	if intent != nil {
		cut.RequestRef, cut.EffectiveOrder = "switch-controller", 10
	}
	return cut, nil
}

func (controlCutFixture) ResolveDeliveryCut(_ context.Context, _ admission.Fragment, application binding.ParticipantInjectApplicationV1,
	_ binding.RuntimeSnapshotV1) (LiveCut, error) {
	key, _ := application.RequestKey.Value()
	return LiveCut{RequestRef: key, EffectiveOrder: 10, ActiveAuthorityBasisRefs: []string{"entities.red-team", "entities.blue-team"},
		AuthorizedScopeRefs: []string{"provision.node.web"}, EvidenceRefs: []string{"entities.blue-team"}}, nil
}

//nolint:ireturn // The fixture supplies the compiler-owned sealed model.
func readCompiledControlFixture(t *testing.T) processor.RuntimeModel {
	t.Helper()
	return compiledParticipantFixture(t, "compiled-participant-reference-7.json", "a_rev1_binding_joins_the_source_controller_and_compiles_to_a_typed_control_child")
}

//nolint:ireturn // The fixture supplies the compiler-owned sealed model.
func compiledParticipantFixture(t *testing.T, file, name string, editSource ...func(map[string]any)) processor.RuntimeModel {
	t.Helper()
	raw := compiledParticipantFixtureSource(t, file, name)
	if len(editSource) != 0 {
		source, err := transportObject(raw)
		if err != nil {
			t.Fatal(err)
		}
		for _, edit := range editSource {
			edit(source)
		}
		raw = marshalControlWitness(source)
	}
	scenario, err := sdl.Parse(raw, sdl.DefaultParseOptions())
	if err != nil {
		if findings, ok := errors.AsType[diagnostic.Error](err); ok {
			t.Fatalf("fixture SDL rejected: %v", findings.Diagnostics())
		}
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		if findings, ok := errors.AsType[diagnostic.Error](err); ok {
			t.Fatalf("fixture compilation rejected: %v", findings.Diagnostics())
		}
		t.Fatal(err)
	}
	return compiled.Model()
}

func compiledParticipantFixtureSource(t *testing.T, file, name string) json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile("../../processor/testdata/" + file) // #nosec G304 -- Tests select fixed fixtures.
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string          `json:"name"`
		Source json.RawMessage `json:"source"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, row := range cases {
		if row.Name == name {
			return row.Source
		}
	}
	t.Fatal("compiled control fixture unavailable")
	return nil
}

func TestRuntimeParticipantControlKeepsEpisodePolicy(t *testing.T) {
	checkRuntimeParticipantControlKeepsEpisodePolicy(t, false)
}

func TestRuntimeParticipantControlHandoffRetainsItsCrossingDecision(t *testing.T) {
	checkRuntimeParticipantControlKeepsEpisodePolicy(t, true)
}

const handoffSpecification = "participant.behavior-specification.red-briefing"
const handoffEpisode = "control-episode-1"

func checkRuntimeParticipantControlKeepsEpisodePolicy(t *testing.T, governed bool) {
	t.Helper()
	owner, store, identity, intent := participantHandoffFixture(t)
	participant := identity.participant
	checkControlApplicationPreconditions(t, owner, store, identity, intent)
	checkPolicyBackedEffectHandoff(t, owner, identity, handoffSpecification, handoffEpisode, intent)
	evidence := handoffCrossingEvidence(t, owner, governed)
	receipt, err := owner.RecordParticipantControl(t.Context(), identity, participant, intent, evidence, "handoff")
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	state, _ := store.records[id].Status().State.Value()
	if state != "succeeded" || store.snapshot.Revision != 14 {
		t.Fatalf("handoff produced %q at revision %d", state, store.snapshot.Revision)
	}
	retained, err := owner.RecordParticipantControl(t.Context(), identity, participant, intent, evidence, "handoff")
	if err != nil || !sameCarrier(retained, receipt) || store.snapshot.Revision != 14 {
		t.Fatalf("handoff retry did not reuse the committed receipt: %v", err)
	}
	checkCompiledDeliveryAuthority(t, owner, store.snapshot.Snapshot, identity, handoffSpecification)
	if governed {
		checkHandoffCrossingReceipt(t, store, participant, id)
		owner.crossing = nil
	}
	checkControlRejectsStaleEpisodeAuthority(t, owner, store, identity, intent)
}

//nolint:ireturn // The test uses an admitted control intent to exercise the runtime owner.
func participantHandoffFixture(t *testing.T) (*runtimeOwner, *startupStore, policyTestIdentity, admission.Fragment) {
	t.Helper()
	model := readCompiledControlFixture(t)
	owner, store := emptyOwner(t)
	configured, err := NewMixedControlBinding(model, controlCutFixture{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	installed, ok := configured.(*mixedControlInstallation)
	if !ok {
		t.Fatal("constructor returned an unexpected binding")
	}
	owner.mixed = installed
	component, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	const participant = "participant.behavior.red-agent"
	identity := policyTestIdentity{startupIdentity("operator"), participant, participant}
	command, err := ParticipantCommand(ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{
		ParticipantAddress: participant, EpisodeID: new(handoffEpisode),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, transitionErr := owner.TransitionParticipant(t.Context(), identity, ParticipantTransition{ParticipantAddress: participant, Command: command}); transitionErr != nil {
		t.Fatal(transitionErr)
	}
	policies, err := owner.archivedEpisodePolicies(t.Context(), participant)
	if err != nil || policies[handoffEpisode] == nil {
		t.Fatalf("episode policy not retained: %v", err)
	}
	intent, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlIntent, map[string]any{
		"kind": "handoff", "declaration_ref": handoffSpecification + ".permitted-transition.take", "episode_id": handoffEpisode,
		"client_correlation_id": "switch-controller", "policy_revision": "1.0.0", "expected_state_revision": json.Number("0"),
		"provenance_refs": []any{"provenance:test"}, "evidence_refs": []any{"entities.blue-team"},
		"object_marking_refs": []any{"marking:test"}, "limitation_refs": []any{"limitation:test"}, "completion_evidence_ref": "entities.blue-team",
		"application": map[string]any{"semantics": reusableControlSemantics, "policy_ref": handoffSpecification + ".mixed-control-policy",
			"prior_state_ref": handoffSpecification + ".controller-state.autonomous", "expected_history_head": json.Number("0"), "effective_order": json.Number("10")},
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	return owner, store, identity, intent
}

func checkHandoffCrossingReceipt(t *testing.T, store *startupStore, participant, operation string) {
	t.Helper()
	histories, _ := store.snapshot.Snapshot.ParticipantCrossingHistory.Value()
	if len(histories[participant]) != 2 || store.records[operation].ResultHistoryHeads()[crossingHistory+":"+participant] == nil {
		t.Fatal("handoff did not bind the exact crossing decision to its receipt")
	}
}

func handoffCrossingEvidence(t *testing.T, owner *runtimeOwner, governed bool) *CrossingEvidence {
	t.Helper()
	if !governed {
		return nil
	}
	owner.target.manifest = crossingManifest(t, "participant_ingress_admission", "participant_intervention")
	policy := &governedTestPolicy{}
	policy.policy = transformationTestPolicy(t, owner)
	owner.crossing = policy
	return &CrossingEvidence{AudienceScopeRef: "audience:controller", AuthorizationScope: "scope:controller",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:controller"},
		LossAndLimitations: []string{"limitation:bounded-handoff"}}
}

func checkPolicyBackedEffectHandoff(t *testing.T, owner *runtimeOwner, actor policyTestIdentity, specification, episode string, intent admission.Fragment) {
	t.Helper()
	principal := controlEffectIdentity{actor: actor.ActorRef(), target: actor.TargetRef(), scopes: identityScopes(actor)}
	effect := boundControlEffect{v2: true, operation: EffectOperation{Kind: HandoffEffect, Intent: intent},
		scope: map[string]any{keyParticipantAddress: actor.participant, keyEpisodeID: episode},
		target: map[string]any{keyParticipantAddress: actor.participant, keyEpisodeID: episode, "expected_state_revision": json.Number("0"),
			"transition":            map[string]any{keyReference: specification + ".permitted-transition.take"},
			"completion_obligation": map[string]any{keyReference: "entities.blue-team"},
			"prior_controller_ref":  actor.controller, "resulting_controller_ref": "participant.behavior.supervisor-agent"}}
	if !owner.controlInterventionMatches(t.Context(), effect, principal) {
		t.Fatal("effect binder refused the compiled policy handoff")
	}
	effect.target["resulting_controller_ref"] = actor.controller
	if owner.controlInterventionMatches(t.Context(), effect, principal) {
		t.Fatal("effect binder accepted the wrong resulting controller")
	}
}

type unavailableControlCut struct{}

func (unavailableControlCut) ResolveCut(context.Context, admission.Fragment, admission.Fragment, binding.RuntimeSnapshotV1) (LiveCut, error) {
	return LiveCut{EffectiveOrder: -1}, nil
}

func checkControlApplicationPreconditions(t *testing.T, owner *runtimeOwner, store *startupStore, actor policyTestIdentity, intent admission.Fragment) {
	t.Helper()
	before, records, events := store.snapshot, len(store.records), len(store.events)
	resolver := owner.mixed.resolver
	for _, row := range []struct {
		name, field, value, key string
		resolver                CutResolver
	}{
		{"unarchived episode", keyEpisodeID, "episode:missing", "unknown-episode", resolver},
		{"undeclared edge", "declaration_ref", "participant.control.transition.unknown", "unknown-transition", resolver},
		{"invalid key", "", "", "invalid key", resolver},
		{"invalid live cut", "", "", "unavailable-cut", unavailableControlCut{}},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner.mixed.resolver = row.resolver
			defer func() { owner.mixed.resolver = resolver }()
			document, _ := intent.Document().(map[string]any)
			if row.field != "" {
				document[row.field] = row.value
			}
			changed, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlIntent, document, snapshotLimits())
			if err != nil {
				t.Fatal(err)
			}
			_, err = owner.RecordParticipantControl(t.Context(), actor, actor.participant, changed, nil, row.key)
			if err == nil || !sameWire(store.snapshot, before) || len(store.records) != records || len(store.events) != events {
				t.Fatalf("refused precondition changed the control ledger: %v", err)
			}
		})
	}
}

func checkControlRejectsStaleEpisodeAuthority(t *testing.T, owner *runtimeOwner, store *startupStore, actor policyTestIdentity,
	intent admission.Fragment) {
	t.Helper()
	unscoped := startupIdentity("another-operator")
	if _, err := owner.RecordParticipantControl(t.Context(), unscoped, actor.participant, intent, nil, "unscoped"); err == nil {
		t.Fatal("actor without controller authority recorded a handoff")
	} else if category, _ := fault.CategoryOf(err); category != fault.Authorization {
		t.Fatalf("unscoped handoff failed for a different reason: %v", err)
	}
	for _, row := range []struct {
		key, head, reason string
	}{
		{"stale-history", "0", "stale-history-head"},
		{"stale-state", "2", "stale-state"},
	} {
		document, _ := intent.Document().(map[string]any)
		application, _ := document["application"].(map[string]any)
		application["expected_history_head"] = json.Number(row.head)
		next, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlIntent, document, snapshotLimits())
		if err != nil {
			t.Fatal(err)
		}
		receipt, err := owner.RecordParticipantControl(t.Context(), actor, actor.participant, next, nil, row.key)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := receipt.OperationId.Value()
		state, _ := store.records[id].Status().State.Value()
		histories, _ := store.snapshot.Snapshot.ParticipantControlHistory.Value()
		history, err := readControlHistory(actor.participant, histories[actor.participant])
		if err != nil || len(history) == 0 || state != stateFailed {
			t.Fatalf("stale handoff was not retained as a failure: %q, %v", state, err)
		}
		last := history[len(history)-1]
		observed, _ := last.Details[stateObserved].(map[string]any)
		if last.Details[keyDisposition] != stateRejected || last.Details["reason_code"] != row.reason ||
			observed["state_revision"] != json.Number("1") {
			t.Fatalf("refusal changed the accepted episode revision: %v", last.Details)
		}
	}
}

func checkCompiledDeliveryAuthority(t *testing.T, owner *runtimeOwner, snapshot binding.RuntimeSnapshotV1, actor policyTestIdentity, specification string) {
	t.Helper()
	histories, _ := snapshot.ParticipantControlHistory.Value()
	events := histories[actor.participant]
	if len(events) != 1 {
		t.Fatalf("handoff fixture retained %d events", len(events))
	}
	raw := events[0]
	var event binding.ParticipantControlOccurrenceV2
	if err := json.Unmarshal(raw, &event); err != nil {
		t.Fatal(err)
	}
	_, application := deliveryControlFixture(t, event, raw)
	if err := setField(&application.RequestKey, "deliver-under-handoff"); err != nil {
		t.Fatal(err)
	}
	owner.delivery = &injectDeliveryInstallation{model: owner.mixed.model}
	delivery := injectDeliverySpec{Participant: actor.participant, Specification: specification, Kind: "handoff",
		Control: &injectControlSpec{PolicyRevision: "1.0.0", Transition: specification + ".permitted-transition.take",
			Controller: actor.controller, ScopeAddresses: []string{"provision.node.web"}, EvidenceRefs: []string{"entities.blue-team"}}}
	if err := owner.requireDeliveryControl(t.Context(), actor, snapshot, application, delivery, 10, nil); err != nil {
		t.Fatalf("matching delivery lost its retained controller authority: %v", err)
	}
	if err := owner.requireDeliveryControl(t.Context(), actor, snapshot, application, delivery, 9, nil); err == nil {
		t.Fatal("delivery acted before the retained handoff")
	}
	checkToolCutDeliveryAuthority(t, owner, snapshot, actor, application, delivery)
}

// checkToolCutDeliveryAuthority ports Python
// test_originating_control_is_checked_without_a_validated_selection: a tool
// action checks the originating control against its own live cut, so revoked
// control evidence on that cut refuses the action.
func checkToolCutDeliveryAuthority(t *testing.T, owner *runtimeOwner, snapshot binding.RuntimeSnapshotV1, actor policyTestIdentity,
	application binding.ParticipantInjectApplicationV1, delivery injectDeliverySpec) {
	t.Helper()
	live := LiveCut{RequestRef: "tool-action-1", EffectiveOrder: 10, ActiveAuthorityBasisRefs: []string{"entities.red-team", "entities.blue-team"},
		AuthorizedScopeRefs: []string{"provision.node.web"}, EvidenceRefs: []string{"evidence.operator.authorization", "entities.blue-team"}}
	revoked := live
	revoked.EvidenceRefs = []string{"evidence.operator.authorization"}
	for _, row := range []struct {
		name    string
		cut     LiveCut
		request string
		allowed bool
	}{
		{"granted", live, "tool-action-1", true},
		{"revoked control evidence", revoked, "tool-action-1", false},
		{"cut of another action", live, "tool-action-2", false},
	} {
		err := owner.requireDeliveryControl(t.Context(), actor, snapshot, application, delivery, 10, &suppliedControlCut{cut: row.cut, requestRef: row.request})
		if (err == nil) != row.allowed {
			t.Fatalf("%s: tool control check returned %v", row.name, err)
		}
	}
}

func TestRuntimeControlScriptUsesTheNextStepAndIntersectionOfAuthorityWindows(t *testing.T) {
	const transition = "control.handoff"
	const step = "script.handoff"
	policy := controlPolicy{Form: "finite-script", Steps: []controlScriptStep{
		{Address: step, Transition: transition, Expected: new(int64(0)), From: new(int64(6)), Until: new(int64(13))},
	}}
	source := controllerState{From: 1, Until: 12}
	target := controllerState{From: 5, Until: 16}
	edge := controlTransition{Address: transition, From: 4, Until: 15}
	for _, row := range []struct {
		name        string
		cursor      int
		revision    int64
		order       int64
		step        string
		from, until int64
		refusal     string
	}{
		{"first admitted order", 0, 0, 6, step, 6, 12, ""},
		{"last admitted order", 0, 0, 12, step, 6, 12, ""},
		{"before script window", 0, 0, 5, step, 6, 12, "late-authority"},
		{"after controller expiry", 0, 0, 13, step, 6, 12, "late-authority"},
		{"wrong step", 0, 0, 10, "script.other", 5, 12, "script-step-mismatch"},
		{"wrong revision", 0, 1, 10, step, 5, 12, "script-step-mismatch"},
		{"exhausted script", 1, 1, 10, step, 5, 12, "script-exhausted"},
	} {
		t.Run(row.name, func(t *testing.T) {
			episode := controlEpisode{Cursor: row.cursor, Revision: row.revision}
			begin, end, reason := applicationWindow(policy, episode, edge, source, target, controlApplication{Order: row.order, Step: row.step})
			if reason != row.refusal || begin != row.from || end != row.until {
				t.Fatalf("authority window [%d, %d] returned %q", begin, end, reason)
			}
		})
	}
}

func TestRuntimeControlApplicationChecksLiveAuthorityAndEvidence(t *testing.T) {
	const transition, participantState = "control.handoff", "control.initial"
	for _, row := range []struct {
		name, refusal string
		change        func(*LiveCut, *controlEpisode, *controllerState, map[string]any)
	}{
		{"current cut", "", func(*LiveCut, *controlEpisode, *controllerState, map[string]any) {}},
		{"foreign correlation", "non-increasing-order", func(c *LiveCut, _ *controlEpisode, _ *controllerState, _ map[string]any) {
			c.RequestRef = "other-request"
		}},
		{"reused order", "non-increasing-order", func(_ *LiveCut, e *controlEpisode, _ *controllerState, _ map[string]any) {
			e.LastOrder = new(int64(10))
		}},
		{"inactive destination", "revoked-authority", func(_ *LiveCut, _ *controlEpisode, s *controllerState, _ map[string]any) {
			s.Status = "revoked"
		}},
		{"withdrawn authority", "revoked-authority", func(c *LiveCut, _ *controlEpisode, _ *controllerState, _ map[string]any) {
			c.ActiveAuthorityBasisRefs = []string{"authority.source"}
		}},
		{"narrower current scope", "scope-widened", func(c *LiveCut, _ *controlEpisode, _ *controllerState, _ map[string]any) {
			c.AuthorizedScopeRefs = []string{"scope.source"}
		}},
		{"no applicable evidence", "missing-evidence", func(c *LiveCut, _ *controlEpisode, _ *controllerState, _ map[string]any) {
			c.EvidenceRefs = []string{"evidence.completion"}
		}},
		{"unverified completion", "missing-evidence", func(c *LiveCut, _ *controlEpisode, _ *controllerState, _ map[string]any) {
			c.EvidenceRefs = []string{"evidence.intent"}
		}},
		{"stale policy revision", "stale-policy", func(_ *LiveCut, _ *controlEpisode, _ *controllerState, d map[string]any) {
			d["policy_revision"] = "0.9.0"
		}},
		{"cannot advance past maximum revision", "coordinate-out-of-range", func(_ *LiveCut, e *controlEpisode, _ *controllerState, d map[string]any) {
			d["expected_state_revision"] = json.Number("1000000")
			e.Revision = 1000000
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			source := controllerState{Status: stateActive, AuthorityRefs: []string{"authority.source"}, ScopeRefs: []string{"scope.source"}}
			destination := controllerState{Status: stateActive, AuthorityRefs: []string{"authority.destination"}, ScopeRefs: []string{"scope.destination"}}
			policy := controlPolicy{Address: "control.policy", Revision: "1.0.0", Order: "total-effective-order"}
			edge := controlTransition{Address: transition, Source: participantState}
			live := controlEpisode{State: participantState}
			intent := controlApplication{Policy: policy.Address, State: participantState, Order: 10, Head: 2}
			cut := LiveCut{RequestRef: "handoff", EffectiveOrder: 10, ActiveAuthorityBasisRefs: []string{"authority.source", "authority.destination"},
				AuthorizedScopeRefs: []string{"scope.source", "scope.destination"}, EvidenceRefs: []string{"evidence.intent", "evidence.completion"}}
			request := map[string]any{"client_correlation_id": "handoff", "policy_revision": policy.Revision,
				"expected_state_revision": json.Number("0"), "completion_evidence_ref": "evidence.completion"}
			row.change(&cut, &live, &destination, request)
			planned := controlApplicationTransition{policy: policy, edge: edge, source: source, target: destination, request: intent}
			observed := controlApplicationCut{live: live, cut: cut, head: 2, evidence: []string{"evidence.intent"}, running: true, currentPolicy: true}
			if reason := applicationRefusal(planned, observed, request); reason != row.refusal {
				t.Fatalf("control application returned %q, want %q", reason, row.refusal)
			}
		})
	}
}

func TestRuntimeRejectsAmbiguousOrUnboundedLiveControlEvidence(t *testing.T) {
	makeCut := func() LiveCut {
		return LiveCut{RequestRef: "cut-1", EffectiveOrder: 1, ActiveAuthorityBasisRefs: []string{"authority:one"},
			AuthorizedScopeRefs: []string{"scope:one"}, EvidenceRefs: []string{"evidence:one"}}
	}
	if !validLiveControlCut(makeCut()) {
		t.Fatal("an independently verifiable live cut was refused")
	}
	for _, row := range []struct {
		name   string
		change func(*LiveCut)
	}{
		{"no evidence", func(c *LiveCut) { c.EvidenceRefs = nil }},
		{"no request identity", func(c *LiveCut) { c.RequestRef = "" }},
		{"order outside authorized history", func(c *LiveCut) { c.EffectiveOrder = 1_000_001 }},
		{"duplicate evidence", func(c *LiveCut) { c.EvidenceRefs = []string{"evidence:one", "evidence:one"} }},
		{"missing scope identity", func(c *LiveCut) { c.AuthorizedScopeRefs = []string{""} }},
		{"too many authority references", func(c *LiveCut) { c.ActiveAuthorityBasisRefs = make([]string, 257) }},
	} {
		t.Run(row.name, func(t *testing.T) {
			cut := makeCut()
			row.change(&cut)
			if validLiveControlCut(cut) {
				t.Fatal("ambiguous or unbounded live authority was admitted")
			}
		})
	}
}

func TestRuntimeLiveControlCutBoundsAuthorizedScopeReferences(t *testing.T) {
	scopes := make([]string, 257)
	for index := range scopes {
		scopes[index] = "scope:authorized-" + strconv.Itoa(index)
	}
	cut := LiveCut{RequestRef: "cut-1", EffectiveOrder: 1, ActiveAuthorityBasisRefs: []string{"authority:one"},
		AuthorizedScopeRefs: scopes[:256], EvidenceRefs: []string{"evidence:one"}}
	if !validLiveControlCut(cut) {
		t.Fatal("the 256-reference authorized scope was refused")
	}
	cut.AuthorizedScopeRefs = scopes
	if validLiveControlCut(cut) {
		t.Fatal("the 257-reference authorized scope was admitted")
	}
}
