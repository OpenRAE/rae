package control

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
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
