package control

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type viewControlEffectResolver struct {
	controlStageFixture

	operation *EffectOperation
	noWitness bool
}

func (f *viewControlEffectResolver) EffectOperation(context.Context, admission.Fragment, admission.ControlResolutionContext) (*EffectOperation, error) {
	return f.operation, nil
}

//nolint:ireturn // Implements the installed control witness protocol.
func (f *viewControlEffectResolver) ValidationContext(context.Context, admission.Fragment) (admission.ControlResolutionContext, error) {
	if f.noWitness {
		return nil, invalidCommand()
	}
	return f.witness, nil
}

const viewEffectParticipant, viewEffectAudience = "participants.blue.rl", "audience:blue"

func TestRuntimeControlViewEffectDispatchRefusesForeignLineage(t *testing.T) {
	owner, ledger, actor := viewEffectDispatchFixture(t)
	resolver, ok := owner.participantControl.input.Resolver.(*deliveryControlEffectResolver)
	if !ok {
		t.Fatal("expected the directed view effect resolver")
	}
	if err := setField(&resolver.operation.View.ViewId, "participant-inject-view:other"); err != nil {
		t.Fatal(err)
	}
	initial := viewEffectLedgerSnapshot(t, ledger)
	records, err := ledger.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	outcomes, err := owner.DispatchParticipantControlEffects(t.Context(), actor, viewEffectParticipant)
	if err != nil || len(outcomes) != 1 || outcomes[0].Disposition != policyUnsupported {
		t.Fatalf("dispatch returned %v, %v, want one unsupported effect", outcomes, err)
	}
	final := checkedDeliveryDispatchState(t, ledger, len(records))
	crossing, ok := owner.crossing.(*crossingFixture)
	if !ok || !sameWire(initial, final) || crossing.calls != 0 {
		t.Fatal("foreign view lineage reached its owner or changed the ledger")
	}
}

func TestRuntimeControlViewEffectDispatchRefusesReadOnlyAuditor(t *testing.T) {
	owner, ledger, actor := viewEffectDispatchFixture(t)
	auditor := admissionBoundaryIdentity{startupIdentity: "auditor", scopes: []string{auditorScope}, audiences: actor.audiences}
	records, err := ledger.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	initial := viewEffectLedgerSnapshot(t, ledger)
	outcomes, err := owner.DispatchParticipantControlEffects(t.Context(), auditor, viewEffectParticipant)
	failure, ok := errors.AsType[*fault.Error](err)
	category, _ := fault.CategoryOf(err)
	if !ok || category != fault.Authorization || failure.Code() != "runtime-participant-effects-forbidden" || len(outcomes) != 0 {
		t.Fatalf("read-only actor received %v, %v", outcomes, err)
	}
	final := checkedDeliveryDispatchState(t, ledger, len(records))
	crossing, ok := owner.crossing.(*crossingFixture)
	if !ok || !sameWire(initial, final) || crossing.calls != 0 {
		t.Fatal("read-only drain reached the view owner or changed the ledger")
	}
}

func TestRuntimeControlViewEffectDispatchAuditsDenialBeforeReadingEffects(t *testing.T) {
	owner, ledger, actor := viewEffectDispatchFixture(t)
	initial := viewEffectLedgerSnapshot(t, ledger)
	records, err := ledger.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	observed := &viewDrainReadObserver{AtomicStore: ledger}
	owner.store = observed
	outsider := crossingIdentity{startupIdentity("other-participant"), []ParticipantAudienceBinding{{"participants.green.rl", viewEffectAudience}}}
	for _, request := range []struct {
		identity Identity
		actor    string
		reason   string
	}{
		{nil, "anonymous", "unauthenticated"},
		{outsider, outsider.ActorRef(), "participant-forbidden"},
	} {
		outcomes, dispatchErr := owner.DispatchParticipantControlEffects(t.Context(), request.identity, viewEffectParticipant)
		if category, _ := fault.CategoryOf(dispatchErr); category != fault.Authorization || len(outcomes) != 0 {
			t.Fatalf("denied caller %q received %v, %v", request.actor, outcomes, dispatchErr)
		}
		checkDeniedViewDrainAudit(t, ledger, request.actor, request.reason, owner.targetRef())
	}
	if observed.reads != 0 || !sameWire(initial, checkedDeliveryDispatchState(t, ledger, len(records))) {
		t.Fatal("denied drain read or changed the pending effect")
	}
	owner.store = ledger
	outcomes, err := owner.DispatchParticipantControlEffects(t.Context(), actor, viewEffectParticipant)
	if err != nil || len(outcomes) != 1 || outcomes[0].Disposition != controlEffectApplied {
		t.Fatalf("authorized drain could not apply the original pending effect: %v, %v", outcomes, err)
	}
	checkViewEffectDispatchCommit(t, owner, ledger, initial.Revision)
}

func checkDeniedViewDrainAudit(t *testing.T, ledger provider.AtomicStore, actor, reason, target string) {
	t.Helper()
	events, err := ledger.ReadAudit(t.Context())
	if err != nil || len(events) == 0 {
		t.Fatalf("read denial audit for %q: %v", actor, err)
	}
	event := events[len(events)-1]
	if event.Action != dispatchControlEffects || event.Allowed || event.Identity != actor || event.Reason != reason ||
		event.Target != target || event.Details[keyParticipantAddress] != viewEffectParticipant {
		t.Fatalf("wrong denial audit for %q: %+v", actor, event)
	}
}

type viewDrainReadObserver struct {
	provider.AtomicStore

	reads int
}

func (s *viewDrainReadObserver) LoadSnapshotState(ctx context.Context) (provider.SnapshotState, error) {
	s.reads++
	return s.AtomicStore.LoadSnapshotState(ctx)
}

func (s *viewDrainReadObserver) LoadRecords(ctx context.Context) (map[string]provider.OperationRecord, error) {
	s.reads++
	return s.AtomicStore.LoadRecords(ctx)
}

func TestRuntimeControlViewEffectDispatchIgnoresAnotherActorsOwnerRecord(t *testing.T) {
	owner, ledger, actor := viewEffectDispatchFixture(t)
	initial := viewEffectLedgerSnapshot(t, ledger)
	records, err := ledger.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	evaluation, pending := retainedDispatchEffect(t, owner, viewEffectParticipant, initial, records)
	claim, fresh, err := owner.claimControlEffect(t.Context(), evaluation.origin, pending, nil)
	if err != nil || !fresh {
		t.Fatalf("retain the pending effect claim: %v", err)
	}
	claimID, _ := claim.Receipt().OperationId.Value()
	key := controlEffectOwnerPrefix + claimID
	foreign := claim.AdmissionContext()
	foreign.ActorID = "other-view-owner"
	foreign.OperationKind = participantCrossingKind
	foreign.ParentOperationID = &claimID
	record, err := owner.newClaim(operationClaim{scope: foreign, domain: participantDomain, key: key, fingerprint: foreign.RequestCommitment}, stateSucceeded)
	if err != nil {
		t.Fatal(err)
	}
	seedProductionControlRecord(t, ledger, initial, record)
	retained, err := ledger.FindByIdempotency(t.Context(), key, &foreign)
	if err != nil || retained == nil || !provider.RecordsEqual(retained, record) {
		t.Fatalf("the other actor's operation was not retained: %v", err)
	}
	outcomes, err := owner.DispatchParticipantControlEffects(t.Context(), actor, viewEffectParticipant)
	if err != nil || len(outcomes) != 1 || outcomes[0].Disposition != controlEffectApplied || outcomes[0].ReceiptRef != claimID {
		t.Fatalf("dispatch did not settle the effect with the original claim: %v, %v", outcomes, err)
	}
	checkedDeliveryDispatchState(t, ledger, len(records)+3)
	checkViewEffectDispatchCommit(t, owner, ledger, initial.Revision)
}

func TestRuntimeControlViewEffectDispatchCannotBorrowTheDrainersAudience(t *testing.T) {
	origin := policyTestIdentity{startupIdentity("controller"), viewEffectParticipant, "teacher"}
	owner, ledger, drainer := viewEffectDispatchFixtureWithOrigin(t, origin)
	initial := viewEffectLedgerSnapshot(t, ledger)
	records, err := ledger.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	outcomes, err := owner.DispatchParticipantControlEffects(t.Context(), drainer, viewEffectParticipant)
	if err != nil || len(outcomes) != 1 || outcomes[0].Disposition != stateFailed {
		t.Fatalf("the drainer's audience grant changed the originating principal's refusal: %v, %v", outcomes, err)
	}
	final := checkedDeliveryDispatchState(t, ledger, len(records)+1)
	before, _ := initial.Snapshot.ParticipantCrossingHistory.Value()
	after, _ := final.Snapshot.ParticipantCrossingHistory.Value()
	if !sameWire(before, after) {
		t.Fatal("the originating principal disclosed a view outside its audience")
	}
	other := crossingIdentity{startupIdentity("second-view-drainer"), drainer.audiences}
	retained, err := owner.DispatchParticipantControlEffects(t.Context(), other, viewEffectParticipant)
	if err != nil || !sameWire(retained, outcomes) || !sameWire(final, viewEffectLedgerSnapshot(t, ledger)) {
		t.Fatalf("second drainer did not observe the original refusal: %v, %v", retained, err)
	}
}

func TestRuntimeControlViewEffectDispatchResumesAfterOwnerOutage(t *testing.T) {
	owner, ledger, actor := viewEffectDispatchFixture(t)
	errUnavailable := errors.New("temporary view owner unavailability")
	crossing := &observedViewEffectCrossing{CrossingResolver: owner.crossing, firstError: errUnavailable}
	owner.crossing = crossing
	initial := viewEffectLedgerSnapshot(t, ledger)
	out, err := owner.DispatchParticipantControlEffects(t.Context(), actor, viewEffectParticipant)
	claim := viewEffectClaim(t, ledger)
	claimID, _ := claim.Receipt().OperationId.Value()
	state, _ := claim.Status().State.Value()
	interrupted := viewEffectLedgerSnapshot(t, ledger)
	failure, ok := errors.AsType[*fault.Error](err)
	if !ok || failure.Code() != "runtime-control-effect-owner-unavailable" || len(out) != 0 || state != stateRunning || interrupted.Revision != initial.Revision ||
		!sameWire(interrupted.Snapshot, initial.Snapshot) {
		t.Fatal("temporary view owner failure published a delivery or settled the effect")
	}

	out, err = owner.DispatchParticipantControlEffects(t.Context(), actor, viewEffectParticipant)
	if err != nil || len(out) != 1 || out[0].Disposition != controlEffectApplied || out[0].ReceiptRef != claimID || crossing.calls.Load() != 2 {
		t.Fatalf("recovery did not settle the original effect: %v", err)
	}
	checkViewEffectDispatchCommit(t, owner, ledger, initial.Revision)
}

func TestRuntimeControlViewEffectDispatchSerializesDrainers(t *testing.T) {
	owner, ledger, actor := viewEffectDispatchFixture(t)
	enter, release, second := make(chan struct{}), make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	crossing := &observedViewEffectCrossing{CrossingResolver: owner.crossing, enter: enter, release: release}
	owner.crossing = crossing
	other := crossingIdentity{startupIdentity("second-drainer"), actor.audiences}
	owner.store = viewEffectDrainAudit{AtomicStore: ledger, second: second}
	initial := viewEffectLedgerSnapshot(t, ledger)
	results := make(chan viewEffectDispatchResult, 2)
	go drainViewEffect(t.Context(), owner, actor, results)
	awaitViewEffectSignal(t, enter)
	go drainViewEffect(t.Context(), owner, other, results)
	awaitViewEffectSignal(t, second)
	unblock()
	first, next := awaitViewEffectResult(t, results), awaitViewEffectResult(t, results)
	if first.err != nil || next.err != nil || len(first.outcomes) != 1 || first.outcomes[0].Disposition != controlEffectApplied ||
		!sameWire(first.outcomes, next.outcomes) || crossing.calls.Load() != 1 {
		t.Fatalf("concurrent drains did not replay one delivery: %v, %v, owner calls %d", first.err, next.err, crossing.calls.Load())
	}
	checkViewEffectDispatchCommit(t, owner, ledger, initial.Revision)
}

type viewEffectDispatchResult struct {
	outcomes []EffectRealization
	err      error
}

func drainViewEffect(ctx context.Context, owner *runtimeOwner, actor Identity, results chan<- viewEffectDispatchResult) {
	outcomes, err := owner.DispatchParticipantControlEffects(ctx, actor, viewEffectParticipant)
	results <- viewEffectDispatchResult{outcomes, err}
}

func awaitViewEffectSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(30 * time.Second):
		t.Fatal("timed out waiting for the concurrent drain")
	}
}

func awaitViewEffectResult(t *testing.T, results <-chan viewEffectDispatchResult) viewEffectDispatchResult {
	t.Helper()
	select {
	case result := <-results:
		return result
	case <-time.After(30 * time.Second):
		t.Fatal("timed out waiting for a drain result")
		return viewEffectDispatchResult{}
	}
}

type viewEffectDrainAudit struct {
	provider.AtomicStore

	second chan struct{}
}

func (s viewEffectDrainAudit) AppendAudit(ctx context.Context, event provider.AuditEvent) error {
	if err := s.AtomicStore.AppendAudit(ctx, event); err != nil {
		return err
	}
	if event.Action == dispatchControlEffects && event.Identity == "second-drainer" {
		close(s.second)
	}
	return nil
}

type observedViewEffectCrossing struct {
	CrossingResolver

	calls      atomic.Int32
	firstError error
	enter      chan struct{}
	release    <-chan struct{}
}

func (p *observedViewEffectCrossing) Resolve(ctx context.Context, intent CrossingIntent, snapshot binding.RuntimeSnapshotV1) (CrossingResolution, error) {
	if p.calls.Add(1) == 1 {
		if p.firstError != nil {
			return CrossingResolution{}, p.firstError
		}
		close(p.enter)
		select {
		case <-p.release:
		case <-ctx.Done():
			return CrossingResolution{}, ctx.Err()
		}
	}
	return p.CrossingResolver.Resolve(ctx, intent, snapshot)
}

//nolint:ireturn // The runtime composes the standard atomic ledger.
func viewEffectDispatchFixture(t *testing.T) (*runtimeOwner, provider.AtomicStore, crossingIdentity) {
	t.Helper()
	actor := crossingIdentity{startupIdentity("view-owner"), []ParticipantAudienceBinding{{viewEffectParticipant, viewEffectAudience}}}
	return viewEffectDispatchFixtureWithOrigin(t, actor)
}

//nolint:ireturn // The runtime composes the standard atomic ledger.
func viewEffectDispatchFixtureWithOrigin(t *testing.T, origin Identity) (*runtimeOwner, provider.AtomicStore, crossingIdentity) {
	t.Helper()
	owner, store := emptyOwner(t)
	const episode = "ep-blue-002"
	actor := crossingIdentity{startupIdentity("view-owner"), []ParticipantAudienceBinding{{viewEffectParticipant, viewEffectAudience}}}
	initializeParticipantProjectionEpisode(t, owner, actor, viewEffectParticipant, episode)
	owner.target.manifest = crossingManifest(t, "participant_egress_projection", "participant_transformation", "participant_directed_inject_delivery")
	owner.crossing = &crossingFixture{policy: transformationTestPolicy(t, owner)}
	operation, request, effect := viewControlEffectFixture(t, owner, viewEffectParticipant, episode, viewEffectAudience)
	document, _ := request.Document().(map[string]any)
	resolver := installV1DispatchEvaluation(t, owner, store, origin, boundControlEffect{
		operation: operation, scope: controlChild(document, keyContext), target: controlChild(effect, "target"),
	})
	resolver.operation = &operation
	return owner, installV1DeliveryLedger(t, owner, store), actor
}

func viewEffectLedgerSnapshot(t *testing.T, ledger provider.AtomicStore) provider.SnapshotState {
	t.Helper()
	state, err := ledger.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return state
}

//nolint:ireturn // The test checks the exact sealed claim.
func viewEffectClaim(t *testing.T, ledger provider.AtomicStore) provider.OperationRecord {
	t.Helper()
	records, err := ledger.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var claim provider.OperationRecord
	for _, record := range records {
		if strings.HasPrefix(record.ClaimIdentity().IdempotencyKey, controlEffectPrefix) {
			if claim != nil {
				t.Fatal("the runtime opened more than one effect claim")
			}
			claim = record
		}
	}
	if claim == nil {
		t.Fatal("the runtime did not retain an effect claim")
	}
	return claim
}

func checkViewEffectDispatchCommit(t *testing.T, owner *runtimeOwner, ledger provider.AtomicStore, initialRevision int64) {
	t.Helper()
	state := viewEffectLedgerSnapshot(t, ledger)
	claim := viewEffectClaim(t, ledger)
	status, _ := claim.Status().State.Value()
	histories, _ := state.Snapshot.ParticipantControlEvaluationHistory.Value()
	if state.Revision != initialRevision+2 || status != stateSucceeded || len(histories[viewEffectParticipant]) != 2 {
		t.Fatalf("dispatch retained revision %d, claim state %s and %d evaluations", state.Revision, status, len(histories[viewEffectParticipant]))
	}
	id, _ := claim.Receipt().OperationId.Value()
	record, err := owner.loadControlEffectOwner(t.Context(), claim, participantCrossingKind, controlEffectOwnerPrefix+id)
	if err != nil || record == nil {
		t.Fatalf("dispatch did not retain the bound delivery operation: %v", err)
	}
	payload, _, err := projectionResult(record, statusViewContract)
	if err != nil || len(payload) == 0 {
		t.Fatalf("dispatch did not retain the delivered view: %v", err)
	}
}

func TestRuntimeControlViewEffectRequiresExactContentAndAudience(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant, episode, audience = "participants.blue.rl", "ep-blue-002", "audience:blue"
	actor := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{participant, audience}}}
	initializeParticipantProjectionEpisode(t, owner, actor, participant, episode)
	owner.target.manifest = crossingManifest(t, "participant_egress_projection", "participant_transformation", "participant_directed_inject_delivery")
	owner.crossing = &crossingFixture{policy: transformationTestPolicy(t, owner)}
	operation, request, document := viewControlEffectFixture(t, owner, participant, episode, audience)
	resolver := &viewControlEffectResolver{operation: &operation}
	origin, err := owner.controlCandidate(actor, participant, document, nil, "origin-view-effect", store.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	evaluation := controlEvaluation{Version: controlEvaluationV1Wire, request: request, origin: origin, resolver: resolver}
	checkViewControlEffectBinding(t, owner, resolver, evaluation, operation, document, participant)
	effect, err := owner.bindControlEffect(t.Context(), evaluation, participant, document)
	if err != nil {
		t.Fatal(err)
	}
	if err := setField(&operation.View.ViewId, "view:changed-after-admission"); err != nil {
		t.Fatal(err)
	}
	operation.CrossingEvidence.EvidenceRefs[0] = "evidence:changed-after-admission"
	pinned, _ := effect.operation.View.ViewId.Value()
	if pinned == "view:changed-after-admission" || effect.operation.CrossingEvidence.EvidenceRefs[0] != "evidence:crossing-review" {
		t.Fatal("bound provider evidence changed after admission")
	}
	principal := controlEffectPrincipal(origin.AdmissionContext(), participant, "")
	if err := owner.submitControlEffect(t.Context(), principal, participant, "anchored-view-effect", effect); err != nil || store.snapshot.Revision != 14 {
		t.Fatalf("bound view did not reach its crossing owner: %v", err)
	}
}

func checkViewControlEffectBinding(t *testing.T, owner *runtimeOwner, resolver *viewControlEffectResolver, evaluation controlEvaluation,
	operation EffectOperation, document map[string]any, participant string) {
	t.Helper()
	resolver.noWitness = true
	if _, err := owner.bindControlEffect(t.Context(), evaluation, participant, document); err == nil {
		t.Fatal("view effect admitted without independently resolved evidence")
	}
	resolver.noWitness, resolver.operation = false, nil
	if _, err := owner.bindControlEffect(t.Context(), evaluation, participant, document); err == nil {
		t.Fatal("view effect admitted without a carrier")
	}
	untrusted := operation
	untrusted.CrossingEvidence = &CrossingEvidence{AudienceScopeRef: "audience:other"}
	resolver.operation = &untrusted
	if _, err := owner.bindControlEffect(t.Context(), evaluation, participant, document); err == nil {
		t.Fatal("view effect admitted with a mismatched audience")
	}
	untrusted.CrossingEvidence, untrusted.View = operation.CrossingEvidence, nil
	if _, err := owner.bindControlEffect(t.Context(), evaluation, participant, document); err == nil {
		t.Fatal("view effect admitted with an absent view")
	}
	resolver.operation = &operation
}

//nolint:ireturn // Only an admitted control request can identify the evaluation's scope.
func viewControlEffectFixture(t *testing.T, owner *runtimeOwner, participant, episode, audience string) (EffectOperation, admission.Fragment, map[string]any) {
	t.Helper()
	var raw json.RawMessage
	readMaterializationFixture(t, "../../contract/admission/testdata/control-resolution-v1.json", &raw)
	document, err := transportObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	requestDocument := controlChild(document, keyRequest)
	scope := controlChild(requestDocument, keyContext)
	scope[keyParticipantAddress], scope[keyEpisodeID], scope["audience_ref"] = participant, episode, audience
	subject := controlChild(scope, keySubject)
	subject[keyParticipantAddress], subject[keyEpisodeID] = participant, episode
	selected := controlWitnessFirst(t, controlChild(requestDocument, "selection")["bindings"])
	applicability := controlWitnessFirst(t, selected["applicability"])
	applicability[keyParticipantAddress], applicability[keyEpisodeID] = participant, episode
	const source = "runtime.snapshot.revision.13"
	controlChild(scope, "policy")["decision_cut_ref"], controlChild(scope, "state_cut")["cut_ref"] = source, source
	request, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlRequest, requestDocument, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	var view binding.ParticipantStatusViewV1
	loadInjectFixture(t, "participant-status-view-v1/valid/running-episode.json", &view)
	if err := setField(&view.SourceSnapshotRef, source); err != nil {
		t.Fatal(err)
	}
	effect := controlChild(controlIndexedRows(document["results"], keyResultID)["result-rule"], keyPayload)
	target := controlChild(effect, "target")
	target[keyParticipantAddress], target[keyEpisodeID] = participant, episode
	target["result_item_ref"], _ = view.ViewId.Value()
	controlChild(target, "disclosure_ref")[keyReference], _ = view.VisibilityProjectionRef.Value()
	evidence := &CrossingEvidence{AudienceScopeRef: audience, AuthorizationScope: "scope:blue",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:blue"},
		LossAndLimitations: []string{"limitation:bounded-view"}}
	return EffectOperation{Kind: InjectEffect, CrossingEvidence: evidence, View: &view}, request, effect
}
