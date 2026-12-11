package control

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type transformedStatusFixture struct {
	crossingFixture

	result     admission.Fragment
	view       binding.ParticipantStatusViewV1
	transforms int
}

func (f *transformedStatusFixture) Resolve(ctx context.Context, intent CrossingIntent, snapshot binding.RuntimeSnapshotV1) (CrossingResolution, error) {
	resolution, err := f.crossingFixture.Resolve(ctx, intent, snapshot)
	resolution.RequiredOperation = new("redaction")
	resolution.Transformation = &CrossingTransformation{ResultSubject: f.result, RuleRef: "rule:hide-operations", RuleRevision: "1",
		ResultMarkingRefs: []string{"marking:blue"}}
	return resolution, err
}

func (f *transformedStatusFixture) ValidationContext(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string) (CrossingValidation, error) {
	validation, err := f.crossingFixture.ValidationContext(ctx, snapshot, participant)
	validation.KnownSubjects = append(validation.KnownSubjects, f.result)
	return validation, err
}

func (f *transformedStatusFixture) TransformView(context.Context, CrossingIntent, admission.Fragment, CrossingView) (CrossingView, error) {
	f.transforms++
	return CrossingView{Status: &f.view}, nil
}

func TestRuntimeCrossingTransformsAndCommitsBeforeDisclosure(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant, episode, audience = "participants.blue.rl", "ep-blue-002", "audience:blue"
	identity := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{participant, audience}}}
	initializeParticipantProjectionEpisode(t, owner, identity, participant, episode)
	owner.target.manifest = crossingManifest(t, "participant_egress_projection", "participant_transformation", "participant_directed_inject_delivery")
	policy := transformationTestPolicy(t, owner)
	var view binding.ParticipantStatusViewV1
	loadInjectFixture(t, "participant-status-view-v1/valid/running-episode.json", &view)
	if err := setField(&view.SourceSnapshotRef, "runtime.snapshot.revision.13"); err != nil {
		t.Fatal(err)
	}
	if err := setField(&view.OpenOperationRefs, []string{"operation:private"}); err != nil {
		t.Fatal(err)
	}
	governed := view
	if err := setField(&governed.ViewId, "view:blue-redacted"); err != nil {
		t.Fatal(err)
	}
	if err := setField(&governed.OpenOperationRefs, []string{}); err != nil {
		t.Fatal(err)
	}
	result, _, _, err := owner.directedViewSubject(governed, store.snapshot, participant)
	if err != nil {
		t.Fatal(err)
	}
	basePolicy := crossingFixture{policy: policy}
	fixture := &transformedStatusFixture{crossingFixture: basePolicy, result: result, view: view}
	owner.crossing = fixture
	evidence := &CrossingEvidence{AudienceScopeRef: audience, AuthorizationScope: "scope:blue",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:blue"},
		LossAndLimitations: []string{"limitation:operation-refs-withheld"}}
	before := store.snapshot.Revision
	if refused, deliveryErr := owner.DeliverParticipantDirectedView(t.Context(), identity, participant, view, evidence, "redact-view"); deliveryErr == nil || refused.ViewId.Present() || store.snapshot.Revision != before {
		t.Fatalf("unverified view was released or committed: %v", deliveryErr)
	}
	fixture.view = governed
	first, err := owner.DeliverParticipantDirectedView(t.Context(), identity, participant, view, evidence, "redact-view")
	if err != nil || !sameCarrier(first, governed) || store.snapshot.Revision != before+1 {
		t.Fatalf("governed view did not commit: %v", err)
	}
	histories, _ := store.snapshot.Snapshot.ParticipantCrossingHistory.Value()
	if len(histories[participant]) != 3 {
		t.Fatalf("crossing history length = %d", len(histories[participant]))
	}
	retained, err := owner.DeliverParticipantDirectedView(t.Context(), identity, participant, view, evidence, "redact-view")
	if err != nil || !sameCarrier(retained, governed) || fixture.transforms != 2 || store.snapshot.Revision != before+1 {
		t.Fatalf("retry did not return the retained governed view: %v", err)
	}
}

//nolint:ireturn // The fixture uses the admitted crossing policy interface.
func transformationTestPolicy(t *testing.T, owner *runtimeOwner) admission.Fragment {
	t.Helper()
	policy, err := admission.AdmitFragment(owner.validator, admission.CrossingPolicy, map[string]any{
		"policy_id": "policy:blue", "policy_revision": "1", "policy_digest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"policy_decision_ref": "policy-decision:blue", "decision_cut_ref": "policy-cut:blue", "effective_order": json.Number("1"),
		"valid_from_order": json.Number("1"), "valid_until_order": json.Number("50"),
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

type transformedActionPolicy struct {
	governedTestPolicy

	source, result admission.Fragment
	action         runtimecontract.ParticipantActionRequest
	refused        bool
	declassify     bool
	transforms     int
}

func (f *transformedActionPolicy) Resolve(ctx context.Context, intent CrossingIntent, snapshot binding.RuntimeSnapshotV1) (CrossingResolution, error) {
	answer, err := f.governedTestPolicy.Resolve(ctx, intent, snapshot)
	if sameWire(intent.Subject.Document(), f.result.Document()) {
		if f.refused {
			answer.Gates.ActionAdmission = policyDeny
		}
		return answer, err
	}
	f.source = intent.Subject
	answer.RequiredOperation = new("redaction")
	answer.Transformation = &CrossingTransformation{ResultSubject: f.result, RuleRef: "rule:governed-action", RuleRevision: "1", ResultMarkingRefs: []string{"marking:red"}}
	if f.declassify {
		answer.RequiredOperation = new(declassification)
		answer.Transformation.DeclassificationBasisRef = &intent.AuthorityBasisRefs[0]
		answer.Transformation.ResultMarkingRefs = []string{"marking:public"}
		answer.Gates.Declassification = policyPermit
	}
	return answer, err
}

func (f *transformedActionPolicy) ValidationContext(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string) (CrossingValidation, error) {
	answer, err := f.governedTestPolicy.ValidationContext(ctx, snapshot, participant)
	answer.KnownSubjects = []admission.Fragment{f.source, f.result}
	return answer, err
}

//nolint:ireturn // The fixture implements the runtime transformation interface.
func (f *transformedActionPolicy) TransformAction(context.Context, CrossingIntent, admission.Fragment, runtimecontract.ParticipantActionRequest) (runtimecontract.ParticipantActionRequest, error) {
	f.transforms++
	return f.action, nil
}

type transformedActionBackend struct {
	backend.ParticipantRuntime

	store *startupStore
	calls int
}

func (b *transformedActionBackend) AdmitAction(ctx context.Context, request runtimecontract.ParticipantActionRequest,
	snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	b.calls++
	histories, _ := snapshot.ParticipantCrossingHistory.Value()
	input, err := runtimecontract.ParticipantActionInputFor(request)
	if err != nil || len(histories[governedTestParticipant]) != 5 || !sameCarrier(b.store.snapshot.Snapshot, snapshot) || input.ActionInstanceID != "action-governed" {
		return runtimecontract.ApplyResult{}, provider.ErrConflict
	}
	return b.ParticipantRuntime.AdmitAction(ctx, request, snapshot)
}

func TestRuntimeCrossingReadmitsTransformedAction(t *testing.T) {
	t.Run("fresh permit", func(t *testing.T) { checkActionTransformation(t, false, true, false) })
	t.Run("fresh denial", func(t *testing.T) { checkActionTransformation(t, true, true, false) })
	t.Run("unsupported transformation", func(t *testing.T) { checkActionTransformation(t, false, false, false) })
	t.Run("declassification", func(t *testing.T) { checkActionTransformation(t, false, true, true) })
}

func checkActionTransformation(t *testing.T, refused, supported, declassify bool) {
	t.Helper()
	owner, store := emptyOwner(t)
	owner.participantModel = compiledParticipantFixture(t, "compiled-participant-reference-2.json", "participant_behavior_runtime_carries_act607_authority_scope_metadata")
	features := []string{"participant_ingress_admission"}
	if supported {
		features = append(features, "participant_transformation")
	}
	if declassify {
		features = append(features, "participant_declassification")
	}
	owner.target.manifest = crossingManifest(t, features...)
	identity := governedTestIdentity{policyTestIdentity{startupIdentity("operator"), governedTestParticipant, "controller:red"}}
	initializeParticipantProjectionEpisode(t, owner, identity, governedTestParticipant, "episode:governed")
	component := &transformedActionBackend{ParticipantRuntime: owner.target.components.Participant, store: store}
	owner.target.components.Participant = component
	incumbent := governedActionFixture(t, owner.validator)
	input, err := runtimecontract.ParticipantActionInputFor(incumbent)
	if err != nil {
		t.Fatal(err)
	}
	input.ActionInstanceID = "action-governed"
	governed, err := runtimecontract.BindParticipantAction(input)
	if err != nil {
		t.Fatal(err)
	}
	_, arguments, _, err := owner.participantAction(governed)
	if err != nil {
		t.Fatal(err)
	}
	evidence := CrossingEvidence{AudienceScopeRef: "audience:red", AuthorizationScope: "scope:red",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:red"},
		LossAndLimitations: []string{"limitation:bounded-control"}}
	intent, err := owner.governedActionIntent(store.snapshot.Snapshot, input, arguments, "controller:red", evidence)
	if err != nil {
		t.Fatal(err)
	}
	basePolicy := crossingFixture{policy: transformationTestPolicy(t, owner)}
	governedPolicy := governedTestPolicy{crossingFixture: basePolicy}
	resolver := &transformedActionPolicy{governedTestPolicy: governedPolicy,
		result: intent.Subject, action: governed, refused: refused, declassify: declassify}
	owner.crossing = resolver
	command, err := GovernedParticipantActionCommand(incumbent, evidence)
	if err != nil {
		t.Fatal(err)
	}
	request := Request{Command: command, IdempotencyKey: "transformed-action"}
	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	state, _ := store.records[id].Status().State.Value()
	wantState, calls, policyCalls := stateSucceeded, 1, 2
	if refused || !supported {
		wantState, calls = stateFailed, 0
	}
	if !supported {
		policyCalls = 1
	}
	if string(state) != wantState || component.calls != calls || resolver.transforms != calls || resolver.calls != policyCalls {
		t.Fatalf("state = %q, backend = %d, transform = %d, policy = %d", state, component.calls, resolver.transforms, resolver.calls)
	}
	retained, err := owner.Submit(t.Context(), identity, request)
	if err != nil || !sameWire(retained, receipt) || component.calls != calls || resolver.calls != policyCalls {
		t.Fatalf("retry recomputed the transformation: %v", err)
	}
}
