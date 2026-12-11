package control

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type crossingIdentity struct {
	startupIdentity

	audiences []ParticipantAudienceBinding
}

func (identity crossingIdentity) ParticipantAudienceSubjects() []ParticipantAudienceBinding {
	return identity.audiences
}

type crossingFixture struct {
	policy, subject admission.Fragment
	opacity         []admission.Fragment
	calls           int
}

func (f *crossingFixture) Resolve(_ context.Context, intent CrossingIntent, _ binding.RuntimeSnapshotV1) (CrossingResolution, error) {
	f.calls++
	f.subject = intent.Subject
	return CrossingResolution{Policy: f.policy, ReasonCode: "projection-approved", RequiredSupportLevel: "exact",
		Gates: CrossingGates{ParticipantAuthority: "permit", ActionAdmission: "not-applicable", Visibility: "permit",
			MarkingAuthorization: "permit", Declassification: "not-applicable", TransformationValidity: "permit"}}, nil
}

func (f *crossingFixture) ValidationContext(context.Context, binding.RuntimeSnapshotV1, string) (CrossingValidation, error) {
	return CrossingValidation{Policies: []admission.Fragment{f.policy}, KnownSubjects: []admission.Fragment{f.subject},
		KnownEvidenceRefs:          []string{"evidence:crossing-review", "requirement:crossing-review"},
		KnownAuthorityBasisRefs:    []string{"runtime.authority:participant-projection"},
		OpacityEnforcementSupports: f.opacity}, nil
}

func (*crossingFixture) ResolveParticipantViewEvidence(context.Context, ViewEvidenceRequest) (CrossingEvidence, error) {
	return CrossingEvidence{}, invalidCommand()
}

func crossingManifest(t *testing.T, features ...string) binding.BackendManifestV2 {
	t.Helper()
	raw, err := os.ReadFile("../../../../contracts/fixtures/backend-manifest/backend-manifest-v2/valid/stub.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest binding.BackendManifestV2
	if decodeErr := json.Unmarshal(raw, &manifest); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	capabilities, _ := manifest.Capabilities.Value()
	participant, _ := capabilities.ParticipantRuntime.Value()
	document, err := transportObject(participant)
	if err != nil {
		t.Fatal(err)
	}
	behavior, _ := document["supported_behavior_features"].([]any)
	for _, feature := range features {
		if !slices.Contains(behavior, any(feature)) {
			behavior = append(behavior, feature)
		}
	}
	document["supported_behavior_features"] = behavior
	rows, _ := document["feature_support"].([]any)
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		feature, _ := row["feature"].(string)
		if slices.Contains(features, feature) {
			row["support_level"] = "exact"
			row["evidence_refs"] = []string{"evidence:exact-support"}
			row["limitation_refs"] = []string{}
			row["disclosure_refs"] = []string{}
		}
	}
	if err := setField(&capabilities.ParticipantRuntime, document); err != nil {
		t.Fatal(err)
	}
	if err := setField(&manifest.Capabilities, capabilities); err != nil {
		t.Fatal(err)
	}
	contracts, _ := manifest.SupportedContractVersions.Value()
	for _, contract := range []string{"participant-observation-envelope-v1", "participant-crossing-occurrence-v1"} {
		if !slices.Contains(contracts, contract) {
			contracts = append(contracts, contract)
		}
	}
	if err := setField(&manifest.SupportedContractVersions, contracts); err != nil {
		t.Fatal(err)
	}
	return manifest
}

func TestRuntimeRequiresFinalSinkResolverWithCrossingPolicy(t *testing.T) {
	store := pendingStore(t, "running")
	clear(store.records)
	target := &runtimeTarget{name: "stub"}
	options := Options{
		Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{},
		CrossingPolicy: &crossingFixture{},
	}
	owner, err := New(target, options)
	if owner != nil {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}
	if category, _ := fault.CategoryOf(err); category != fault.InvalidInput || store.admitCalls != 0 {
		t.Fatalf("default flow enforcement admitted the runtime or accessed the store: %v", err)
	}

	options.EnforceFinalSinkFlowControl = new(false)
	owner, err = New(target, options)
	if err != nil {
		t.Fatalf("explicit legacy flow policy was refused: %v", err)
	}
	if err = owner.Close(); err != nil {
		t.Error(err)
	}
}

func TestRuntimeRequiresCrossingResolverForAdvertisedPolicy(t *testing.T) {
	store := pendingStore(t, "running")
	clear(store.records)
	target := &runtimeTarget{name: "stub", manifest: crossingManifest(t, "participant_ingress_admission")}
	options := Options{
		Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{},
	}
	owner, err := New(target, options)
	if owner != nil {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}
	if category, _ := fault.CategoryOf(err); category != fault.InvalidInput || store.admitCalls != 0 {
		t.Fatalf("runtime admitted participant policy support without a crossing resolver: %v", err)
	}
}

func TestRuntimeRequiresCrossingResolverBeforeRecoveringRetainedHistory(t *testing.T) {
	store := pendingStore(t, stateRunning)
	target := &runtimeTarget{name: "stub", recoveryKinds: []string{provisioningDomain}}
	calls := 0
	target.recovery = recoveryObserver(func(context.Context, runtimecontract.RecoveryObservationRequest) (runtimecontract.RecoveryObservationResult, error) {
		calls++
		return runtimecontract.RecoveryObservationResult{}, invalidCommand()
	})
	var crossing binding.ParticipantCrossingOccurrenceV1
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-crossing-occurrence-v1/valid/request.json", &crossing)
	participant, _ := crossing.ParticipantAddress.Value()
	if err := setField(&store.snapshot.Snapshot.ParticipantCrossingHistory,
		map[string][]binding.ParticipantCrossingOccurrenceV1{participant: {crossing}}); err != nil {
		t.Fatal(err)
	}
	baseline, pending := store.snapshot, store.records[interruptedID]
	owner, err := New(target, Options{Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}})
	if owner != nil {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}
	if err == nil || err.Error() != "invalid-input: runtime-crossing-resolver-required" || owner != nil || target.owner.Load() != nil {
		t.Fatalf("runtime opened retained crossings without their resolver: %v", err)
	}
	if calls != 0 || !provider.RecordsEqual(pending, store.records[interruptedID]) || len(store.events) != 0 || !sameWire(store.snapshot, baseline) {
		t.Fatal("startup changed the ledger or consulted a recovery observer before admitting crossing history")
	}
}

func TestRuntimeDirectedProjectionCommitsBeforeReplay(t *testing.T) {
	owner, store := emptyOwner(t)
	features := []string{"participant_egress_projection", "participant_transformation", "participant_directed_inject_delivery"}
	owner.target.manifest = crossingManifest(t, features...)
	if gaps, err := admission.ParticipantFeatureSupportGaps(owner.validator, owner.target.manifest, features, "exact"); err != nil || len(gaps) != 0 {
		t.Fatalf("crossing manifest support = %v, %v", gaps, err)
	}
	runtime, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = runtime
	const participant, episode, audience = "participants.blue.rl", "ep-blue-002", "audience:blue"
	identity := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{participant, audience}}}
	command, err := ParticipantCommand(ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{
		ParticipantAddress: participant, EpisodeID: new(episode),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, transitionErr := owner.TransitionParticipant(t.Context(), identity, ParticipantTransition{ParticipantAddress: participant, Command: command}); transitionErr != nil {
		t.Fatal(transitionErr)
	}
	policy, err := admission.AdmitFragment(owner.validator, admission.CrossingPolicy, map[string]any{
		"policy_id": "policy:blue", "policy_revision": "1", "policy_digest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"policy_decision_ref": "policy-decision:blue", "decision_cut_ref": "policy-cut:blue", "effective_order": json.Number("1"),
		"valid_from_order": json.Number("1"), "valid_until_order": json.Number("50"),
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	fixture := &crossingFixture{policy: policy}
	owner.crossing = fixture
	var view binding.ParticipantStatusViewV1
	loadInjectFixture(t, "participant-status-view-v1/valid/running-episode.json", &view)
	if updateErr := setField(&view.SourceSnapshotRef, "runtime.snapshot.revision.13"); updateErr != nil {
		t.Fatal(updateErr)
	}
	evidence := &CrossingEvidence{AudienceScopeRef: audience, AuthorizationScope: "scope:blue",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:blue"},
		LossAndLimitations: []string{"limitation:delivery-does-not-prove-observation"}}
	if _, deliveryErr := owner.DeliverParticipantDirectedView(t.Context(), startupIdentity("operator"), participant, view, evidence, "delivery"); deliveryErr == nil {
		t.Fatal("actor without an audience binding received the projection")
	}
	checkProjectionCannotOmitOpacity(t, owner, store, identity, view, evidence, fixture)
	first := commitPreUpgradeDirectedView(t, owner, store.snapshot, identity, view, evidence)
	second, err := owner.DeliverParticipantDirectedView(t.Context(), identity, participant, view, evidence, "delivery")
	if err != nil {
		t.Fatal(err)
	}
	firstDigest, _ := commitmentOf(first)
	secondDigest, _ := commitmentOf(second)
	if store.snapshot.Revision != 14 || firstDigest != secondDigest || fixture.calls != 2 {
		t.Fatalf("repeat changed the projection or state at revision %d after %d policy calls", store.snapshot.Revision, fixture.calls)
	}
	evidence.AuthorizationScope = "scope:other"
	if _, err := owner.DeliverParticipantDirectedView(t.Context(), identity, participant, view, evidence, "delivery"); !errors.Is(err, provider.ErrIdempotencyConflict) {
		t.Fatalf("changed request joined retained delivery: %v", err)
	}
	evidence.AuthorizationScope = "scope:blue"
	checkProjectionSourceRevisionBindsReplay(t, owner, identity, view, evidence)
	checkProjectionReplayRequiresOpacity(t, owner, store, identity, view, evidence, fixture)
}

func commitPreUpgradeDirectedView(t *testing.T, owner *runtimeOwner, baseline provider.SnapshotState, identity crossingIdentity,
	view binding.ParticipantStatusViewV1, evidence *CrossingEvidence) binding.ParticipantStatusViewV1 {
	t.Helper()
	document, err := transportObject(view)
	if err != nil {
		t.Fatal(err)
	}
	delete(document, "generated_at")
	legacyDigest, err := commitmentOf(document)
	if err != nil {
		t.Fatal(err)
	}
	participant, _ := view.ParticipantAddress.Value()
	episode, _ := document[keyEpisodeID].(string)
	viewID, _ := view.ViewId.Value()
	projection, _ := view.VisibilityProjectionRef.Value()
	subject, err := admission.AdmitFragment(owner.validator, admission.CrossingSubject, map[string]any{
		keySubjectKind: "participant-status-view", keyContractID: statusViewContract, keySubjectRef: viewID,
		keySubjectDigest: legacyDigest, keyParticipantAddress: participant, keyEpisodeID: episode,
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	intent, err := projectionIntent(baseline.Snapshot, participant, episode, projection, subject, *evidence)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := owner.projectionClaim(identity, intent, "delivery")
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := owner.projectionCandidate(claim, baseline, participant)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	payload, _, err := owner.deliverCrossingProjection(t.Context(), identity, baseline, intent, candidate,
		participantProjection{Contract: statusViewContract, Payload: raw}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var retained binding.ParticipantStatusViewV1
	if err = json.Unmarshal(payload, &retained); err != nil {
		t.Fatal(err)
	}
	return retained
}

func checkProjectionSourceRevisionBindsReplay(t *testing.T, owner *runtimeOwner, identity crossingIdentity,
	view binding.ParticipantStatusViewV1, evidence *CrossingEvidence) {
	t.Helper()
	participant := identity.audiences[0].ParticipantAddress
	var changed binding.ParticipantStatusViewV1
	if err := encodeTo(view, &changed); err != nil {
		t.Fatal(err)
	}
	if err := setField(&changed.SourceSnapshotRef, "runtime.snapshot.revision.14"); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.DeliverParticipantDirectedView(t.Context(), identity, participant, changed, evidence, "delivery"); !errors.Is(err, provider.ErrIdempotencyConflict) {
		t.Fatalf("changed source revision joined the retained delivery: %v", err)
	}
	if _, err := owner.DeliverParticipantDirectedView(t.Context(), identity, participant, view, evidence, "new-delivery"); !errors.Is(err, provider.ErrStaleBaseSnapshot) {
		category, _ := fault.CategoryOf(err)
		t.Fatalf("old snapshot authorized fresh delivery: %v (%s)", err, category)
	}
}

func checkProjectionReplayRequiresOpacity(t *testing.T, owner *runtimeOwner, store *startupStore, identity crossingIdentity,
	view binding.ParticipantStatusViewV1, evidence *CrossingEvidence, resolver *crossingFixture) {
	t.Helper()
	resolver.opacity = []admission.Fragment{projectionOpacitySupport(t, owner)}
	before, audits, records := store.snapshot, len(store.events), len(store.records)
	if _, err := owner.DeliverParticipantDirectedView(t.Context(), identity, identity.audiences[0].ParticipantAddress, view, evidence, "delivery"); !errors.Is(err, provider.ErrIdempotencyConflict) {
		t.Fatalf("new opacity support allowed replay of an oblivious delivery: %v", err)
	}
	if !sameWire(store.snapshot, before) || len(store.events) != audits || len(store.records) != records {
		t.Fatal("the rejected replay changed persisted history")
	}
}

func checkProjectionCannotOmitOpacity(t *testing.T, owner *runtimeOwner, store *startupStore, identity crossingIdentity,
	view binding.ParticipantStatusViewV1, evidence *CrossingEvidence, resolver *crossingFixture) {
	t.Helper()
	resolver.opacity = []admission.Fragment{projectionOpacitySupport(t, owner)}
	defer func() { resolver.opacity = nil }()
	before, audits, records := store.snapshot, len(store.events), len(store.records)
	_, err := owner.DeliverParticipantDirectedView(t.Context(), identity, identity.audiences[0].ParticipantAddress, view, evidence, "delivery")
	if err == nil || err.Error() != "conflict: runtime-crossing-opacity-unavailable" ||
		!sameWire(store.snapshot, before) || len(store.events) != audits || len(store.records) != records {
		t.Fatalf("route-local omission of active opacity support reached delivery: %v", err)
	}
}

//nolint:ireturn // The fixture uses the same admitted fragment as the resolver.
func projectionOpacitySupport(t *testing.T, owner *runtimeOwner) admission.Fragment {
	t.Helper()
	input, err := transportObject(crossingOpacityFixture(t, admission.OpacitySupport, "base-0"))
	if err != nil {
		t.Fatal(err)
	}
	support, err := admission.AdmitFragment(owner.validator, admission.OpacitySupport, input, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	return support
}
