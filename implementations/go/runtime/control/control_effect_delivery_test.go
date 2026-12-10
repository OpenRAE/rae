package control

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	runtimestore "github.com/OpenRAE/rae/implementations/go/runtime/store"
)

type deliveryControlEffectResolver struct{ viewControlEffectResolver }

func (*deliveryControlEffectResolver) Resolve(context.Context, map[string]any) (*ControlResolution, error) {
	return nil, nil //nolint:nilnil // No additional control selection applies to the dispatched delivery crossing.
}

func TestRuntimeControlHandoffEffectDispatchRefusesSubstitutedOwnerInput(t *testing.T) {
	owner, store, actor, resolver := handoffEffectDispatchFixture(t)
	intent := resolver.operation.Intent
	recordCount := len(store.records)
	baseline := checkedDeliveryDispatchState(t, store, recordCount)
	evaluation, request := retainedDispatchEffect(t, owner, actor.participant, baseline, store.records)
	if _, err := owner.bindControlEffect(t.Context(), evaluation, actor.participant, request.document); err != nil {
		t.Fatalf("bind unchanged handoff: %v", err)
	}
	for _, scenario := range []struct {
		name, field string
		value       any
	}{
		{"declaration", keyDeclarationRef, handoffSpecification + ".permitted-transition.override"},
		{"state revision", "expected_state_revision", json.Number("99")},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			document, _ := intent.Document().(map[string]any)
			document[scenario.field] = scenario.value
			changed, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlIntent, document, snapshotLimits())
			if err != nil {
				t.Fatal(err)
			}
			resolver.operation.Intent = changed
			outcomes, err := owner.DispatchParticipantControlEffects(t.Context(), actor, actor.participant)
			if err != nil || len(outcomes) != 1 || outcomes[0].Disposition != policyUnsupported {
				t.Fatalf("dispatch returned %v, %v, want one unsupported handoff", outcomes, err)
			}
			if !sameWire(baseline, checkedDeliveryDispatchState(t, store, recordCount)) {
				t.Fatal("substituted handoff changed the snapshot or its control history")
			}
		})
	}
}

func TestRuntimeControlHandoffEffectDispatchUsesTheOriginatingPrincipal(t *testing.T) {
	owner, store, origin, resolver := handoffEffectDispatchFixture(t)
	participant := origin.participant
	audience := resolver.operation.CrossingEvidence.AudienceScopeRef
	drainer := crossingIdentity{startupIdentity("audience-drainer"), []ParticipantAudienceBinding{{participant, audience}}}
	if hasParticipantScope(identityScopes(drainer), participant) {
		t.Fatal("drainer has controller authority")
	}
	before := len(store.records)
	outcomes, err := owner.DispatchParticipantControlEffects(t.Context(), drainer, participant)
	if err != nil || len(outcomes) != 1 || outcomes[0].Disposition != controlEffectApplied {
		t.Fatalf("audience-only drain returned %v, %v, want one applied effect", outcomes, err)
	}
	claim := store.records[outcomes[0].ReceiptRef]
	if claim == nil || claim.AdmissionContext().ActorID != origin.ActorRef() {
		t.Fatal("effect claim lost the originating actor")
	}
	operation, err := owner.loadControlEffectOwner(t.Context(), claim, participantControlKind, controlEffectOwnerPrefix+outcomes[0].ReceiptRef)
	if err != nil || operation == nil || operation.AdmissionContext().ActorID != origin.ActorRef() {
		t.Fatalf("handoff owner did not act as the originating principal: %v", err)
	}
	histories, _ := store.snapshot.Snapshot.ParticipantControlHistory.Value()
	if len(store.records) != before+2 || len(histories[participant]) != 1 {
		t.Fatal("audience-only drain did not commit exactly one handoff")
	}
}

func handoffEffectDispatchFixture(t *testing.T) (*runtimeOwner, *startupStore, policyTestIdentity, *deliveryControlEffectResolver) {
	t.Helper()
	owner, store, actor, intent := participantHandoffFixture(t)
	evidence := handoffCrossingEvidence(t, owner, true)
	effect := boundControlEffect{
		operation: EffectOperation{Kind: HandoffEffect, Intent: intent, CrossingEvidence: evidence},
		scope:     map[string]any{"audience_ref": evidence.AudienceScopeRef},
		target: map[string]any{keyKind: string(HandoffEffect), keyParticipantAddress: actor.participant, keyEpisodeID: handoffEpisode,
			"expected_state_revision": json.Number("0"), "prior_controller_ref": actor.controller,
			"resulting_controller_ref": "participant.behavior.supervisor-agent",
			"transition":               witnessReference("control", handoffSpecification+".permitted-transition.take", controlWitnessDigest),
			"completion_obligation":    witnessReference("evidence", "entities.blue-team", controlWitnessDigest)},
	}
	resolver := installV1DispatchEvaluation(t, owner, store, actor, effect)
	resolver.operation = &effect.operation
	return owner, store, actor, resolver
}

func retainedDispatchEffect(t *testing.T, owner *runtimeOwner, participant string, baseline provider.SnapshotState,
	records map[string]provider.OperationRecord) (controlEvaluation, pendingControlEffect) {
	t.Helper()
	histories, _ := baseline.Snapshot.ParticipantControlEvaluationHistory.Value()
	evaluations, err := owner.readControlDrainHistory(t.Context(), participant, histories[participant], records)
	if err != nil || len(evaluations) != 1 {
		t.Fatalf("read effect evaluation: %v", err)
	}
	requests, err := orderedControlEffects(controlEvaluationRequests(evaluations[0]))
	if err != nil || len(requests) != 1 {
		t.Fatalf("read dispatchable effect: %v", err)
	}
	return evaluations[0], requests[0]
}

func TestRuntimeControlDispatchRequiresTrustedDeliveryEvidence(t *testing.T) {
	for _, scenario := range []struct {
		name     string
		evidence *CrossingEvidence
	}{
		{name: "missing"},
		{name: "wrong audience", evidence: &CrossingEvidence{AudienceScopeRef: "audience:elsewhere"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			owner, store, actor, application, delivery := participantScheduledDelivery(t)
			effect := deliveryEffectApplication(t, application)
			resolver := installV1DispatchEvaluation(t, owner, store, actor, effect)
			ledger := installV1DeliveryLedger(t, owner, store)
			records := len(store.records)
			initial := checkedDeliveryDispatchState(t, ledger, records)
			operation := effect.operation
			operation.CrossingEvidence = scenario.evidence
			resolver.operation = &operation

			outcome := checkDeliveryDispatch(t, owner, actor, policyUnsupported)
			unchanged := checkedDeliveryDispatchState(t, ledger, records)
			if outcome.ReceiptRef == "" || delivery.calls != 0 ||
				unchanged.Revision != initial.Revision || !sameWire(unchanged.Snapshot, initial.Snapshot) {
				t.Fatal("unavailable owner evidence changed the snapshot or reached the delivery owner")
			}

			resolver.operation = &effect.operation
			applied := checkDeliveryDispatch(t, owner, actor, controlEffectApplied)
			replay := checkDeliveryDispatch(t, owner, actor, controlEffectApplied)
			committed := checkedDeliveryDispatchState(t, ledger, records+2)
			histories, _ := committed.Snapshot.ParticipantControlEvaluationHistory.Value()
			if delivery.calls != 1 || applied.ReceiptRef == outcome.ReceiptRef || replay.ReceiptRef != applied.ReceiptRef ||
				len(histories[directedParticipant]) != 2 || committed.Revision != initial.Revision+2 {
				t.Fatal("restored owner evidence did not produce exactly one delivery and realization")
			}
		})
	}
}

//nolint:ireturn // Dispatch uses the standard atomic ledger.
func installV1DeliveryLedger(t *testing.T, owner *runtimeOwner, store *startupStore) provider.AtomicStore {
	t.Helper()
	ledger := runtimestore.NewMemory()
	if err := ledger.AdmitRuntime(t.Context(), owner.targetRef(), owner.scope); err != nil {
		t.Fatal(err)
	}
	seedProductionControlHistory(t, ledger, store.snapshot, slices.Collect(maps.Values(store.records))...)
	owner.store = ledger
	return ledger
}

func checkedDeliveryDispatchState(t *testing.T, ledger provider.AtomicStore, recordCount int) provider.SnapshotState {
	t.Helper()
	records, err := ledger.LoadRecords(t.Context())
	if err != nil || len(records) != recordCount {
		t.Fatalf("read %d operation records, want %d: %v", len(records), recordCount, err)
	}
	snapshot, err := ledger.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func checkDeliveryDispatch(t *testing.T, owner *runtimeOwner, actor Identity, disposition string) EffectRealization {
	t.Helper()
	outcomes, err := owner.DispatchParticipantControlEffects(t.Context(), actor, directedParticipant)
	if err != nil || len(outcomes) != 1 || outcomes[0].Disposition != disposition {
		t.Fatalf("dispatch returned %d outcomes and %v, want one %s outcome", len(outcomes), err, disposition)
	}
	return outcomes[0]
}

func installV1DispatchEvaluation(t *testing.T, owner *runtimeOwner, store *startupStore, actor Identity,
	effect boundControlEffect) *deliveryControlEffectResolver {
	t.Helper()
	var document, crossing map[string]any
	readMaterializationFixture(t, "../../contract/admission/testdata/control-resolution-v1.json", &document)
	readMaterializationFixture(t, "../../contract/admission/testdata/control-resolution-crossing.json", &crossing)
	request := controlChild(document, keyRequest)
	scope := controlChild(request, keyContext)
	subject := controlChild(scope, keySubject)
	bindings := controlIndexedRows(controlChild(request, "selection")["bindings"], keyInstanceID)
	applicability := controlWitnessFirst(t, bindings["influence"]["applicability"])
	participant, episode, audience := controlText(effect.target, keyParticipantAddress), effect.target[keyEpisodeID], effect.scope["audience_ref"]
	for _, coordinates := range []map[string]any{scope, subject, applicability, crossing} {
		coordinates[keyParticipantAddress], coordinates[keyEpisodeID] = participant, episode
	}
	scope["audience_ref"] = audience
	occurrence := controlChild(crossing, "occurrence")
	occurrence[keySubject], occurrence["audience_scope_ref"] = subject, audience
	if effect.operation.View != nil {
		ref, _ := effect.operation.View.SourceSnapshotRef.Value()
		controlChild(scope, "state_cut")["cut_ref"] = ref
		controlChild(scope, "policy")["decision_cut_ref"] = ref
		controlChild(occurrence, "policy")["decision_cut_ref"] = ref
	}
	controlChild(scope, "crossing")[keyDigest] = deliveryFixtureCommitment(t, crossing)
	contextDigest := deliveryFixtureCommitment(t, scope)
	for _, result := range controlIndexedRows(document["results"], keyResultID) {
		result["context_digest"] = contextDigest
		result[keyBindingDigest] = deliveryFixtureCommitment(t, bindings[controlText(result, keyInstanceID)])
	}
	controlWitnessFirst(t, document[keySupport])["context_digest"] = contextDigest
	payload := controlChild(controlIndexedRows(document["results"], keyResultID)["result-rule"], keyPayload)
	target := controlChild(payload, "target")
	if effect.target[keyKind] != target[keyKind] {
		clear(target)
	}
	maps.Copy(target, effect.target)

	var decision binding.ParticipantCrossingOccurrenceV1
	if err := encodeTo(crossing, &decision); err != nil {
		t.Fatal(err)
	}
	witness := v1EffectWitness(t, document, decision)
	origin, err := owner.controlCandidate(actor, participant, request, nil, "v1-delivery-effect-origin", store.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	installContinuationOrigin(t, store, origin, participant, controlText(document, "evaluation_id"), document)
	resolver := &deliveryControlEffectResolver{}
	resolver.witness = witness
	owner.participantControl = &participantControlInstallation{input: ControlInstallation{Resolver: resolver}}
	return resolver
}

func deliveryFixtureCommitment(t *testing.T, object map[string]any) string {
	t.Helper()
	digest, err := commitmentOf(object)
	if err != nil {
		t.Fatal(err)
	}
	return digest
}

func TestRuntimeControlDeliveryEffectUsesItsBoundApplication(t *testing.T) {
	owner, store, actor, application, _ := participantScheduledDelivery(t)
	origin, err := owner.controlCandidate(actor, directedParticipant, map[string]any{"fixture": "delivery-origin"}, nil, "delivery-origin", store.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	originID, _ := origin.Receipt().OperationId.Value()
	store.records[originID] = origin
	effect := deliveryEffectApplication(t, application)
	principal := controlEffectPrincipal(origin.AdmissionContext(), directedParticipant, "")
	if !owner.controlEffectMatches(t.Context(), effect, principal) {
		t.Fatal("declared delivery did not match its application")
	}
	effect.target[keyEpisodeID] = "unrelated-episode"
	if owner.controlEffectMatches(t.Context(), effect, principal) {
		t.Fatal("delivery matched an application in another episode")
	}
	effect.target[keyEpisodeID], _ = application.EpisodeId.Value()
	intent := pendingControlEffect{document: map[string]any{"target": effect.target}, key: controlWitnessDigest}
	claim, fresh, err := owner.claimControlEffect(t.Context(), origin, intent, &effect)
	if err != nil || !fresh {
		t.Fatalf("claim a delivery effect: %v", err)
	}
	checkBoundEffectDelivery(t, owner, store, actor, effect, claim)
}

func deliveryEffectApplication(t *testing.T, application binding.ParticipantInjectApplicationV1) boundControlEffect {
	t.Helper()
	doc, err := transportObject(application)
	if err != nil {
		t.Fatal(err)
	}
	return boundControlEffect{
		operation: EffectOperation{Kind: InjectEffect, InjectApplication: &application, CrossingEvidence: &CrossingEvidence{AudienceScopeRef: directedAudience}},
		scope:     map[string]any{"audience_ref": directedAudience},
		target: map[string]any{keyKind: string(InjectEffect), keyParticipantAddress: doc[keyParticipantAddress], keyEpisodeID: doc[keyEpisodeID],
			"delivery_ref": witnessReference("inject-delivery", doc["delivery_address"], controlText(doc, "delivery_digest"))},
	}
}

func checkBoundEffectDelivery(t *testing.T, owner *runtimeOwner, store *startupStore, actor Identity, effect boundControlEffect, claim provider.OperationRecord) {
	t.Helper()
	before := store.snapshot.Revision
	disposition, id, err := owner.observeControlEffect(t.Context(), directedParticipant, effect, claim)
	if err != nil || disposition != controlEffectApplied || id == "" || store.snapshot.Revision != before+1 {
		t.Fatalf("bound delivery was not committed: %q, %q, %v", disposition, id, err)
	}
	payload, err := owner.InjectDelivery(t.Context(), actor, id)
	if err != nil || payload == nil {
		t.Fatalf("owner lacked the verified delivery: %v", err)
	}
	replay, replayID, err := owner.observeControlEffect(t.Context(), directedParticipant, effect, claim)
	if err != nil || replay != disposition || replayID != id || store.snapshot.Revision != before+1 {
		t.Fatalf("delivery ran again after the effect claim: %q, %q, %v", replay, replayID, err)
	}
}
