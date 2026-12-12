package control

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestScheduledTemporalContextsNameTheDomainOfTheClock(t *testing.T) {
	owner, _ := emptyOwner(t)
	installScheduling(t, owner, schedulingModel(t))
	policy := owner.scheduling.policies[0]
	if len(policy.Constraints) == 0 {
		t.Fatal("the reference policy has no temporal constraint")
	}
	contexts, err := owner.scheduledTemporalContexts(policy, 0, 1)
	if err != nil || len(contexts) != len(policy.Constraints) {
		t.Fatalf("contexts = %d, %v", len(contexts), err)
	}
	if domain := asObject(contexts[0].Document())["time_domain"]; domain != "simulation_time" {
		t.Fatalf("time domain = %v, want simulation_time", domain)
	}
	unknown := policy
	unknown.Clock = "time.clock.absent"
	if _, err = owner.scheduledTemporalContexts(unknown, 0, 1); err == nil {
		t.Fatal("a clock outside the model has contexts")
	}
}

func TestLiveControlContextsGetThePublishedDefaults(t *testing.T) {
	context := map[string]any{keySubject: map[string]any{}, "state_cut": map[string]any{"history_domain": "participant"}}
	if !normalizeControlContextV1(context) {
		t.Fatal("the defaults were not added")
	}
	subject := asObject(context[keySubject])
	if value, present := subject[keySubjectDigest]; !present || value != nil {
		t.Fatal("the subject digest default is missing")
	}
	if refs, _ := asObject(context["state_cut"])["predecessor_event_refs"].([]any); refs == nil || len(refs) != 0 {
		t.Fatal("the predecessor default is missing")
	}
	if normalizeControlContextV1(context) {
		t.Fatal("a normalized context changed again")
	}
}

func TestInventoryRefreshNeedsAProvisioningPlan(t *testing.T) {
	refresh := planCommand{refresh: true}
	if _, err := phaseEffectCarrier(refresh, binding.OrchestrationPlanV1{}); err == nil {
		t.Fatal("an orchestration plan was refreshed")
	}
	carrier, err := phaseEffectCarrier(refresh, binding.ProvisioningPlanV1{})
	if err != nil {
		t.Fatal(err)
	}
	plan := requireType[binding.ProvisioningPlanV1](t, carrier)
	if refreshed, _ := plan.InventoryRefresh.Value(); !refreshed {
		t.Fatal("the refresh was not marked")
	}
	unchanged, err := phaseEffectCarrier(planCommand{}, binding.OrchestrationPlanV1{})
	if err != nil || unchanged == nil {
		t.Fatalf("a phase without refresh changed its carrier: %v", err)
	}
}

func TestClockDriverRetriesOnlyStaleOrOpenAdmission(t *testing.T) {
	owner, store := emptyOwner(t)
	driver := &clockDriver{owner: owner}
	if !driver.transient(t.Context(), provider.ErrStaleBaseSnapshot) {
		t.Fatal("a stale base snapshot was not retried")
	}
	if driver.transient(t.Context(), errors.New("other")) {
		t.Fatal("another failure was retried")
	}
	if !driver.transient(t.Context(), provider.ErrAdmissionStopped) {
		t.Fatal("a stop that the store does not hold was not retried")
	}
	store.stopped = true
	if driver.transient(t.Context(), provider.ErrAdmissionStopped) {
		t.Fatal("a held admission stop was retried")
	}
}

// historyControlContext is a trusted control context with available targets.
type historyControlContext struct{}

func (historyControlContext) ControlOccurrences() [][]byte { return nil }
func (historyControlContext) ControlDeclarations() []admission.ControlDeclaration {
	return []admission.ControlDeclaration{{DeclarationRef: "context.declaration"}}
}
func (historyControlContext) ControlTargets() []admission.ControlTarget {
	return []admission.ControlTarget{{}}
}
func (historyControlContext) ControlOccurrencePolicies() [][]byte { return nil }
func (historyControlContext) ControlAvailableTargets() []admission.AvailableControlTarget {
	return []admission.AvailableControlTarget{{}}
}

func TestControlHistoryJoinsTheTrustedContextAndTheLegacyDeclarations(t *testing.T) {
	owner, _ := emptyOwner(t)
	declaration, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlDeclaration, map[string]any{
		"declaration_ref": "control-transition.proposal", "kind": "proposal", "participant_address": "participants.red.operator",
		"episode_id": "episode-1", "controller_ref": "controller.human.red", "controller_state_ref": "controller-state.human",
		"authority_basis_refs": []any{"authority:red-team"}, "controlled_scope_refs": []any{"scope:red-team"},
		"behavior_specification_ref": "behavior-spec:red", "mixed_control_policy_ref": "mixed-control:red", "policy_revision": "policy-v3",
		"expected_state_revision": json.Number("4"), "effective_order": json.Number("10"), "valid_from_order": json.Number("8"), "valid_until_order": json.Number("12"),
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	owner.controlContext = historyControlContext{}
	owner.mixed = &mixedControlInstallation{legacy: []admission.Fragment{declaration}}
	var history controlHistoryAdmission
	if err = owner.addControlContext(&history); err != nil {
		t.Fatal(err)
	}
	if len(history.declarations) != 2 || history.declarations[1].DeclarationRef != "control-transition.proposal" {
		t.Fatalf("declarations = %+v", history.declarations)
	}
	if len(history.targets) != 1 || len(history.available) != 1 {
		t.Fatalf("targets = %d, available = %d", len(history.targets), len(history.available))
	}
}

// scopedIdentity carries the given authorization scopes.
type scopedIdentity struct {
	startupIdentity

	scopes []string
}

func (identity scopedIdentity) AuthorizationScopes() []string { return identity.scopes }

func TestDeliveryControllerNeedsAtMostOneValidControlScope(t *testing.T) {
	const participant = "participant.behavior.agent"
	scoped := func(scopes ...string) Identity { return scopedIdentity{startupIdentity("operator"), scopes} }
	if controller, err := deliveryController(scoped("role:operator"), participant); err != nil || controller != unboundController {
		t.Fatalf("no control scope = %q, %v", controller, err)
	}
	if controller, err := deliveryController(scoped("participant-control:"+participant+":controller.human"), participant); err != nil || controller != "controller.human" {
		t.Fatalf("one control scope = %q, %v", controller, err)
	}
	for _, scopes := range [][]string{
		{"participant-control:" + participant + ":controller.a", "participant-control:" + participant + ":controller.b"},
		{"participant-control:" + participant + ":"},
	} {
		if _, err := deliveryController(scoped(scopes...), participant); err == nil {
			t.Fatalf("scopes %v were admitted", scopes)
		}
	}
}

func crossingDecision(t *testing.T, order any, extra map[string]any) binding.ParticipantCrossingOccurrenceV1 {
	t.Helper()
	occurrence := map[string]any{"decision_id": "decision-1", "effective_order": order, "policy": map[string]any{"decision_cut_ref": "cut"}, keySubject: map[string]any{keySubjectRef: "subject-1"}}
	maps.Copy(occurrence, extra)
	var decision binding.ParticipantCrossingOccurrenceV1
	if err := encodeTo(map[string]any{keyEventID: "event-1", "occurrence": occurrence}, &decision); err != nil {
		t.Fatal(err)
	}
	return decision
}

func TestCrossingDeliveryEventsFollowTheDecisionOrTheTransformation(t *testing.T) {
	decision := crossingDecision(t, json.Number("5"), nil)
	transformed := crossingDecision(t, json.Number("7"), map[string]any{"transformation_id": "transformation-1"})
	withheld, err := crossingDeliveryEvents(decision, &transformed, false)
	if err != nil || len(withheld) != 1 {
		t.Fatalf("withheld = %d, %v", len(withheld), err)
	}
	attempt := asObject(asObject(transportDocument(t, withheld[0]))["occurrence"])
	if attempt["transformation_ref"] != "transformation-1" || attempt[keyDisposition] != controlEffectWithheld || attempt["decision_ref"] != "decision-1" {
		t.Fatalf("attempt = %v", attempt)
	}
	if order, _ := attempt["effective_order"].(json.Number); order != "8" {
		t.Fatalf("the attempt order is %v, want 8", attempt["effective_order"])
	}
	delivered, err := crossingDeliveryEvents(decision, nil, true)
	if err != nil || len(delivered) != 2 {
		t.Fatalf("delivered = %d, %v", len(delivered), err)
	}
	for _, order := range []any{"5", json.Number("9223372036854775806")} {
		if _, err = crossingDeliveryEvents(crossingDecision(t, order, nil), nil, true); err == nil {
			t.Fatalf("order %v was admitted", order)
		}
	}
}

func transportDocument(t *testing.T, value any) map[string]any {
	t.Helper()
	document, err := transportObject(value)
	if err != nil {
		t.Fatal(err)
	}
	return document
}

func TestLegacyControlDetailsRecordTheTransitionOutcome(t *testing.T) {
	declaration := admission.ControlDeclaration{ControllerRef: "controller.a", ControllerStateRef: "state.a"}
	handoff := map[string]any{}
	setLegacyControlDetails(handoff, declaration, controlTransition{Kind: handoffKind, Source: "state.a", Target: "state.b", Resulting: 3}, "", 0)
	if handoff["resulting_controller_state_ref"] != "state.b" || handoff["resulting_state_revision"] != int64(3) || handoff[keyDisposition] != stateAccepted {
		t.Fatalf("handoff = %v", handoff)
	}
	cancellation := map[string]any{"target_kind": attemptKind}
	setLegacyControlDetails(cancellation, declaration, controlTransition{Kind: cancellationAction}, "late", 1)
	if cancellation["cancellation_effect"] != "too-late" || cancellation[keyDisposition] != stateRejected || cancellation["reason_code"] != "late" || cancellation["occurrence_revision"] != 2 {
		t.Fatalf("cancellation = %v", cancellation)
	}
}

func TestLegacyControlRequestsWaitOnlyForPredecessors(t *testing.T) {
	realized := controlEvaluation{Realizations: []json.RawMessage{json.RawMessage(`{}`)}}
	if requests := controlEvaluationRequests(realized); requests != nil {
		t.Fatal("a realized evaluation has requests")
	}
	blocked := controlEvaluation{}
	blocked.Composition.Blockers = []string{"predecessor:a", "authority:b"}
	if requests := controlEvaluationRequests(blocked); requests != nil {
		t.Fatal("an evaluation with another blocker has requests")
	}
	blocked.Composition.Blockers = []string{"predecessor:a"}
	request := json.RawMessage(`{"kind":"` + controlEffectKind + `","phase":"` + controlRequiredPredecessor + `","effect_id":"effect-1"}`)
	blocked.Results = append(blocked.Results, struct {
		Payload json.RawMessage `json:"payload"`
	}{request})
	if requests := controlEvaluationRequests(blocked); len(requests) != 1 {
		t.Fatalf("predecessor requests = %d", len(requests))
	}
}

func TestTransitionHistoryHeadsMustMatchWhenTheyAreGiven(t *testing.T) {
	const participant = "participant.behavior.agent"
	var snapshot binding.RuntimeSnapshotV1
	if err := expectedHistoryHeads(snapshot, ParticipantTransition{ParticipantAddress: participant}); err != nil {
		t.Fatalf("absent heads = %v", err)
	}
	heads, err := participantHistoryHeads(snapshot, participant)
	if err != nil {
		t.Fatal(err)
	}
	if err = expectedHistoryHeads(snapshot, ParticipantTransition{ParticipantAddress: participant, ExpectedHistoryHeads: heads}); err != nil {
		t.Fatalf("current heads = %v", err)
	}
	stale := "stale-event"
	if err = expectedHistoryHeads(snapshot, ParticipantTransition{ParticipantAddress: participant, ExpectedHistoryHeads: map[string]*string{episodeHistory: &stale}}); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("stale heads = %v", err)
	}
}

func TestResourceStateMapsAreCreatedOnlyWhenAbsent(t *testing.T) {
	var working binding.RuntimeSnapshotV1
	if err := ensureResourceStateMaps(&working); err != nil {
		t.Fatal(err)
	}
	budgets, budgetsPresent := working.ParticipantResourceBudgetStates.Value()
	pools, poolsPresent := working.ParticipantResourcePoolStates.Value()
	if !budgetsPresent || !poolsPresent || budgets == nil || pools == nil {
		t.Fatal("the resource state maps were not created")
	}
	if err := ensureResourceStateMaps(&working); err != nil {
		t.Fatal(err)
	}
}

func TestCancellationLinksMatchOnlyTheirOccurrence(t *testing.T) {
	accepted := cancellationLink{Participant: "p", Episode: "e", Occurrence: "o", Disposition: stateAccepted, TargetKind: attemptKind, TargetRef: "t", TargetRevision: "1"}
	event := retainedControl{EventID: "o", Participant: "p", Episode: "e", Revision: controlOccurrenceV2, Details: map[string]any{
		keyDisposition: stateAccepted, keyKind: cancellationAction, "target_kind": attemptKind, "target_ref": "t", "target_revision": json.Number("1"),
	}}
	if !matchesCancellationLink(event, accepted) {
		t.Fatal("the accepted cancellation does not match")
	}
	other := event
	other.EventID = "other"
	if matchesCancellationLink(other, accepted) {
		t.Fatal("another occurrence matches")
	}
	rejected := accepted
	rejected.Disposition = stateRejected
	refused := retainedControl{EventID: "o", Participant: "p", Episode: "e", Revision: controlOccurrenceV2, Details: map[string]any{
		keyDisposition: stateRejected, "attempted": map[string]any{keyKind: cancellationAction},
	}}
	if !matchesCancellationLink(refused, rejected) {
		t.Fatal("the rejected cancellation does not match")
	}
}

func TestOperationCommittedNeedsACommitOfTheOperation(t *testing.T) {
	events := map[string]map[string]any{
		"a": {keyOperationID: "operation-1", keyTransition: "reserve"},
		"b": {keyOperationID: "operation-2", keyTransition: transitionCommit},
	}
	if operationCommitted(events, "operation-1") {
		t.Fatal("a reservation is a commit")
	}
	if !operationCommitted(events, "operation-2") {
		t.Fatal("a commit is not found")
	}
}

func TestWorkflowBoundaryEntryStopsOnACancelledContext(t *testing.T) {
	owner, _ := emptyOwner(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := owner.enterWorkflowBoundary(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled entry = %v", err)
	}
	if len(owner.workflowBoundary) != 0 {
		t.Fatal("a cancelled entry kept the boundary")
	}
}
