package control

import (
	"context"
	"errors"
	"maps"
	"strconv"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	runtimestore "github.com/OpenRAE/rae/implementations/go/runtime/store"
)

type opacityPolicyFixture struct {
	serviceCrossingSubjects

	visibility string
	selected   admission.Fragment
}

func (f *opacityPolicyFixture) Resolve(ctx context.Context, intent CrossingIntent, snapshot binding.RuntimeSnapshotV1) (CrossingResolution, error) {
	resolution, err := f.serviceCrossingSubjects.Resolve(ctx, intent, snapshot)
	if f.visibility != "" {
		resolution.Gates.Visibility = f.visibility
	}
	resolution.OpacityEnforcement = f.selected
	return resolution, err
}

func TestRuntimeFreshIngressUsesTrustedOpacityWhenRouteOmitsClaim(t *testing.T) {
	for _, test := range []struct {
		name, routeGate, state, disposition string
		support                             bool
		calls                               int
		revision                            int64
	}{
		{"trusted support and permitting route", "", stateFailed, policyDeny, true, 0, 2},
		{"trusted support and denying route", policyDeny, stateFailed, policyDeny, true, 0, 2},
		{"claim and trusted support withdrawn", "", stateSucceeded, policyPermit, false, 1, 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			owner := governedProductionTestOwner(t)
			identity, request, policy, backend := prepareGovernedTestAction(t, owner, test.routeGate, nil)
			actor, request := opacityIngressRequest(t, identity, request)
			var expected any
			if test.support {
				support := exactRuntimeOpacitySupport(t, owner)
				policy.opacity = []admission.Fragment{support}
				document, _ := support.Document().(map[string]any)
				expected = document["binding"]
			}
			receipt, err := owner.Submit(t.Context(), actor, request)
			if err != nil {
				t.Fatal(err)
			}
			gate := ""
			if test.support {
				gate = policyDeny
			}
			checkGovernedCut(t, backend, receipt, gate, test.state, test.calls, test.revision)
			checkFreshIngressOpacity(t, owner, test.disposition, expected)
		})
	}
}

func opacityIngressRequest(t *testing.T, identity governedTestIdentity, request Request) (admissionBoundaryIdentity, Request) {
	t.Helper()
	const audience = "audience:red-operator"
	action, ok := request.Command.(governedParticipantActionCommand)
	if !ok {
		t.Fatal("expected the governed action fixture")
	}
	action.evidence.AudienceScopeRef = audience
	command, err := GovernedParticipantActionCommand(action.action, action.evidence)
	if err != nil {
		t.Fatal(err)
	}
	request.Command = command
	return admissionBoundaryIdentity{startupIdentity: identity.startupIdentity, scopes: identity.AuthorizationScopes(),
		audiences: []ParticipantAudienceBinding{{governedTestParticipant, audience}}}, request
}

func checkFreshIngressOpacity(t *testing.T, owner *runtimeOwner, disposition string, expected any) {
	t.Helper()
	snapshot, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	histories, _ := snapshot.Snapshot.ParticipantCrossingHistory.Value()
	row, err := transportObject(histories[governedTestParticipant][1])
	if err != nil {
		t.Fatal(err)
	}
	decision := controlChild(row, "occurrence")
	claim, present := decision["opacity_enforcement"]
	if decision["stage"] != crossingDecided || decision[keyDisposition] != disposition || (expected != nil) != present ||
		!sameCarrier(claim, expected) {
		t.Fatalf("fresh ingress retained the wrong opacity decision: %q, opacity present %t", decision[keyDisposition], present)
	}
	if present {
		want := map[string]any{"caller_authorization": policyPermit, "target_authorization": policyPermit, "backend_support": policyPermit,
			"participant_authority": policyDeny, "action_admission": policyDeny, "visibility": policyDeny,
			"marking_authorization": policyDeny, "declassification": policyDeny, "transformation_validity": policyDeny}
		if !sameWire(controlChild(decision, "gates"), want) {
			t.Fatal("the contained gates retained information about the underlying route decision")
		}
	}
}

func TestRuntimeSQLiteReopenRequiresExactOpacitySupport(t *testing.T) {
	directory := t.TempDir()
	first := governedFinalSinkStoreOwner(t, directory)
	identity, request, policy, backend := prepareGovernedTestAction(t, first, "", nil)
	actor, request := opacityIngressRequest(t, identity, request)
	support := exactRuntimeOpacitySupport(t, first)
	policy.opacity = []admission.Fragment{support}
	receipt, err := first.Submit(t.Context(), actor, request)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernedCut(t, backend, receipt, policyDeny, stateFailed, 0, 2)
	document, _ := support.Document().(map[string]any)
	checkFreshIngressOpacity(t, first, policyDeny, document["binding"])
	before, err := first.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	stale := staleRuntimeOpacitySupport(t, first, support)
	if closeErr := first.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	witness := *policy
	witness.calls = 0
	reopened, err := openSQLiteOpacityHistory(t, directory, &witness)
	if err != nil {
		t.Fatalf("reopen with exact opacity support: %v", err)
	}
	after, readErr := reopened.store.LoadSnapshotState(t.Context())
	if closeErr := reopened.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if readErr != nil || !sameWire(after, before) || witness.calls != 0 {
		t.Fatalf("reopen changed the retained opacity decision or called the policy to replace it: %v", readErr)
	}
	witness.opacity = []admission.Fragment{stale}
	rejected, err := openSQLiteOpacityHistory(t, directory, &witness)
	if rejected != nil {
		t.Fatal(errors.Join(errors.New("stale opacity support admitted startup"), rejected.Close()))
	}
	failure, ok := errors.AsType[*fault.Error](err)
	if !ok || failure.Category() != fault.EvidenceIntegrity || failure.Code() != "runtime-crossing-history-unverified" || witness.calls != 0 {
		t.Fatalf("stale support returned the wrong startup outcome: %v", err)
	}
}

func openSQLiteOpacityHistory(t *testing.T, directory string, witness *governedTestPolicy) (*runtimeOwner, error) {
	t.Helper()
	ledger, err := runtimestore.NewSQLite(directory)
	if err != nil {
		return nil, err
	}
	lease, err := ledger.Acquire(t.Context(), "target:stub")
	if err != nil {
		return nil, errors.Join(err, ledger.Close())
	}
	target := &runtimeTarget{name: "stub", manifest: crossingManifest(t, "participant_ingress_admission")}
	owner, err := newRuntimeOwner(t.Context(), target, Options{
		Profile: profile.P1, Store: ledger, Lease: lease, Authority: startupAuthority{}, Clock: testStartupClock, Supervision: productionStoreSupervision(),
		CrossingPolicy: witness, EnforceFinalSinkFlowControl: new(false),
	})
	if err != nil {
		return nil, errors.Join(err, lease.Close(), ledger.Close())
	}
	return owner, nil
}

func TestRuntimeCrossingContainsExactOpacityProfile(t *testing.T) {
	owner, store := emptyOwner(t)
	const participant, episode, audience = "participant.behavior.red-agent", "ep-blue-002", "audience:red-operator"
	identity := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{participant, audience}}}
	initializeParticipantProjectionEpisode(t, owner, identity, participant, episode)
	owner.target.manifest = crossingManifest(t, "participant_egress_projection", "participant_transformation", "participant_directed_inject_delivery")
	support := exactRuntimeOpacitySupport(t, owner)
	resolver := &opacityPolicyFixture{}
	resolver.subjects = make(map[string]admission.Fragment)
	resolver.policy, resolver.opacity = transformationTestPolicy(t, owner), []admission.Fragment{support}
	owner.crossing = resolver
	var view binding.ParticipantStatusViewV1
	loadInjectFixture(t, "participant-status-view-v1/valid/running-episode.json", &view)
	if fieldErr := setField(&view.ParticipantAddress, participant); fieldErr != nil {
		t.Fatal(fieldErr)
	}
	if fieldErr := setField(&view.SourceSnapshotRef, "runtime.snapshot.revision.13"); fieldErr != nil {
		t.Fatal(fieldErr)
	}
	evidence := &CrossingEvidence{AudienceScopeRef: audience, AuthorizationScope: "scope:red",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:red"},
		LossAndLimitations: []string{"limitation:bounded-reference-runtime"}}
	result, err := owner.DeliverParticipantDirectedView(t.Context(), identity, participant, view, evidence, "opaque-view")
	category, _ := fault.CategoryOf(err)
	if result.ViewId.Present() || category != fault.Authorization || store.snapshot.Revision != 14 {
		t.Fatalf("expected a retained refusal, got %v at revision %d", err, store.snapshot.Revision)
	}
	histories, _ := store.snapshot.Snapshot.ParticipantCrossingHistory.Value()
	rows := histories[participant]
	if len(rows) != 3 {
		t.Fatalf("crossing history length = %d", len(rows))
	}
	decisionEnvelope, err := transportObject(rows[1])
	if err != nil {
		t.Fatal(err)
	}
	decision, _ := decisionEnvelope["occurrence"].(map[string]any)
	if decision["reason_code"] != "participant-opacity-contained" || decision["opacity_enforcement"] == nil {
		t.Fatal("decision lacks the contained outcome and exact binding")
	}
	checkRetainedOpacityRetry(t, owner, identity, view, evidence, resolver, support)
	if err := owner.validateRestoredCrossings(t.Context(), store.snapshot.Snapshot, store.records); err != nil {
		t.Fatalf("restart refused the exact supported profile: %v", err)
	}
	resolver.opacity = nil
	if err := owner.validateRestoredCrossings(t.Context(), store.snapshot.Snapshot, store.records); err == nil {
		t.Fatal("restart admitted a binding without trusted support")
	}
	resolver.opacity = []admission.Fragment{support}
	resolver.visibility = policyDeny
	checkOpacityAcrossReset(t, owner, store, identity, view, evidence, decision["gates"])
}

//nolint:ireturn // Opacity support is sealed by contract admission.
func exactRuntimeOpacitySupport(t *testing.T, owner *runtimeOwner) admission.Fragment {
	t.Helper()
	var document map[string]any
	readMaterializationFixture(t, "../../contract/admission/testdata/participant-opacity-runtime-reference.json", &document)
	support, err := admission.AdmitFragment(owner.validator, admission.OpacitySupport, document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	return support
}

func checkRetainedOpacityRetry(t *testing.T, owner *runtimeOwner, actor Identity, view binding.ParticipantStatusViewV1,
	evidence *CrossingEvidence, resolver *opacityPolicyFixture, support admission.Fragment) {
	t.Helper()
	participant, _ := view.ParticipantAddress.Value()
	result, err := owner.DeliverParticipantDirectedView(t.Context(), actor, participant, view, evidence, "opaque-view")
	if category, _ := fault.CategoryOf(err); category != fault.Authorization || result.ViewId.Present() {
		t.Fatalf("unchanged opacity retry did not reuse the refusal: %v", err)
	}
	updated := staleRuntimeOpacitySupport(t, owner, support)
	changed, _ := updated.Document().(map[string]any)
	resolver.opacity = []admission.Fragment{support, updated}
	resolver.selected, err = admission.AdmitFragment(owner.validator, admission.OpacityEnforcement, controlChild(changed, "binding"), snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { resolver.opacity, resolver.selected = []admission.Fragment{support}, nil }()
	result, err = owner.DeliverParticipantDirectedView(t.Context(), actor, participant, view, evidence, "opaque-view")
	if !errors.Is(err, provider.ErrIdempotencyConflict) || result.ViewId.Present() {
		t.Fatalf("changed opacity binding reused the retained decision: %v", err)
	}
}

//nolint:ireturn // Opacity support is sealed by contract admission.
func staleRuntimeOpacitySupport(t *testing.T, owner *runtimeOwner, support admission.Fragment) admission.Fragment {
	t.Helper()
	changed, _ := support.Document().(map[string]any)
	controlChild(changed, "binding")["enforcement_rule_digest"] = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	updated, err := admission.AdmitFragment(owner.validator, admission.OpacitySupport, changed, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	return updated
}

func checkOpacityAcrossReset(t *testing.T, owner *runtimeOwner, store *startupStore, actor Identity,
	view binding.ParticipantStatusViewV1, evidence *CrossingEvidence, gates any) {
	t.Helper()
	participant, _ := view.ParticipantAddress.Value()
	state, found := participantReadState(store.snapshot.Snapshot, participant)
	if !found {
		t.Fatal("participant episode is missing before reset")
	}
	episode := state.episodeID
	before, _ := store.snapshot.Snapshot.ParticipantCrossingHistory.Value()
	command, err := ParticipantCommand(ParticipantCommandInput{Reset: &runtimecontract.EpisodeResetRequest{
		ParticipantAddress: participant, EpisodeID: &episode, Reason: "bounded test reset",
	}})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := owner.Submit(t.Context(), actor, Request{Command: command, IdempotencyKey: "opacity-reset"})
	if err != nil {
		t.Fatal(err)
	}
	resetID, _ := receipt.OperationId.Value()
	operationState, _ := store.records[resetID].Status().State.Value()
	reset, _ := store.snapshot.Snapshot.ParticipantCrossingHistory.Value()
	if operationState != stateSucceeded || !sameWire(reset, before) {
		t.Fatal("participant reset changed the retained opacity history")
	}
	if fieldErr := setField(&view.SourceSnapshotRef, snapshotRevisionPrefix+strconv.FormatInt(store.snapshot.Revision, 10)); fieldErr != nil {
		t.Fatal(fieldErr)
	}
	result, err := owner.DeliverParticipantDirectedView(t.Context(), actor, participant, view, evidence, "opaque-after-reset")
	category, _ := fault.CategoryOf(err)
	after, _ := store.snapshot.Snapshot.ParticipantCrossingHistory.Value()
	prior, retained := before[participant], after[participant]
	if category != fault.Authorization || result.ViewId.Present() || len(retained) != len(prior)+3 || !sameWire(prior, retained[:len(prior)]) {
		t.Fatalf("post-reset crossing did not extend the retained opacity history: %v", err)
	}
	decided, decisionErr := transportObject(retained[len(prior)+1])
	delivered, deliveryErr := transportObject(retained[len(prior)+2])
	detail := controlChild(delivered, "occurrence")
	if decisionErr != nil || deliveryErr != nil || !sameWire(controlChild(decided, "occurrence")["gates"], gates) ||
		detail["stage"] != "delivery-attempted" || detail[keyDisposition] != controlEffectWithheld {
		t.Fatal("different provider gates changed the observable opacity refusal")
	}
}

func TestRuntimeCrossingOpacityRejectsAmbiguousAndDifferentBindings(t *testing.T) {
	owner, _ := emptyOwner(t)
	var document map[string]any
	readMaterializationFixture(t, "../../contract/admission/testdata/participant-opacity-runtime-reference.json", &document)
	support, err := admission.AdmitFragment(owner.validator, admission.OpacitySupport, document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	binding := controlChild(document, "binding")
	exact, err := admission.AdmitFragment(owner.validator, admission.OpacityEnforcement, binding, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	if _, selectErr := selectCrossingOpacity([]admission.Fragment{support, support}, nil); selectErr == nil {
		t.Fatal("omitted opacity binding with ambiguous support")
	}
	candidates := []admission.Fragment{support, support}
	if chosen, selectErr := selectCrossingOpacity(candidates, exact); selectErr != nil || !sameWire(chosen, exact.Document()) {
		t.Fatalf("explicit exact opacity binding did not resolve: %v", selectErr)
	}
	other := maps.Clone(binding)
	other["profile_id"] = "unrelated-profile-v1"
	different, err := admission.AdmitFragment(owner.validator, admission.OpacityEnforcement, other, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	for _, mark := range []admission.Fragment{different, support} {
		if _, err := selectCrossingOpacity([]admission.Fragment{support}, mark); err == nil {
			t.Fatal("introduced an opacity binding without exact runtime support")
		}
	}
	if _, err := selectCrossingOpacity([]admission.Fragment{exact}, exact); err == nil {
		t.Fatal("a declared binding was treated as proof of support")
	}
}

func TestRuntimeStatusRefusesOpacitySupportForAnotherObserver(t *testing.T) {
	owner := governedProductionTestOwner(t)
	const participant, audience = "participant.behavior.other", "audience:red-operator"
	actor := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{participant, audience}}}
	initializeParticipantProjectionEpisode(t, owner, actor, participant, "ep-other-001")
	owner.target.manifest = crossingManifest(t, "participant_egress_projection", "participant_transformation")
	resolver := &crossingFixture{policy: transformationTestPolicy(t, owner),
		opacity: []admission.Fragment{exactRuntimeOpacitySupport(t, owner)}}
	owner.crossing = resolver
	service, err := ParticipantServiceFor(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	before, err := owner.store.LoadSnapshotState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	evidence := &CrossingEvidence{AudienceScopeRef: audience, AuthorizationScope: "scope:red",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:red"},
		LossAndLimitations: []string{"limitation:bounded-reference-runtime"}}
	view, _, err := service.ReadStatus(ctx, actor, participant, ParticipantViewScope{
		IdempotencyKey: "foreign-opacity-observer", Evidence: evidence,
	})
	category, _ := fault.CategoryOf(err)
	if category != fault.InvalidInput || view != nil || resolver.calls != 1 {
		t.Fatalf("valid opacity support for the red observer reached the other participant: %v", err)
	}
	after, err := owner.store.LoadSnapshotState(ctx)
	if err != nil || !sameWire(after, before) {
		t.Fatalf("opacity support for a different observer altered retained history: %v", err)
	}
}
