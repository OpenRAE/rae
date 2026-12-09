package control

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	runtimestore "github.com/OpenRAE/rae/implementations/go/runtime/store"
)

func TestRuntimeControlReopensV2BudgetWithV1Binding(t *testing.T) {
	fixtureOwner, fixture := emptyOwner(t)
	const original = "participants.student"
	actor := policyTestIdentity{startupIdentity("teacher"), original, "teacher"}
	history, source := installContinuationSource(t, fixtureOwner, fixture, actor, false)
	directory := t.TempDir()
	first, ledger := openContinuationRecoveryLedger(t, directory, fixtureOwner, false)
	seedProductionControlHistory(t, ledger, fixture.snapshot, fixture.records[source.Commit.Receipt.Reference])
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	const peer, episode, audience = "participants.blue.rl", "ep-blue-002", "audience:blue"
	installation, resolver, counter := legacyBindingSwitch(t, fixtureOwner, peer, episode, audience, history.witness)
	policy := &bindingSwitchPolicy{}
	policy.policy = transformationTestPolicy(t, fixtureOwner)
	reopened, ledger := openParticipantControlLedger(t, directory, policy, installation)
	if effects, drainErr := reopened.DispatchParticipantControlEffects(t.Context(), actor, original); drainErr != nil || len(effects) != 0 || resolver.effectCalls != 0 {
		t.Fatalf("the legacy binding dispatched historical v2 work: %v, %v", effects, drainErr)
	}
	identity := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{peer, audience}}}
	initializeParticipantProjectionEpisode(t, reopened, identity, peer, episode)

	checkReopenedLegacyBudget(t, reopened, identity, peer, source, resolver, counter)
	snapshot, err := ledger.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	retained, _ := fixture.snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	observed, _ := snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	if !sameWire(retained[original], observed[original]) || len(observed[peer]) != 1 ||
		string(observed[peer][0][keySchemaVersion]) != `"`+controlEvaluationV1Wire+`"` {
		t.Fatal("reopened v1 did not preserve the exact v2 history and append only its fresh evaluation")
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
	t.Run("intervening v1 attempt", func(t *testing.T) {
		checkInterveningBindingSwitch(t, fixtureOwner, directory, policy, resolver, observed)
	})
}

//nolint:ireturn // Reuse the participant control installation accepted by runtime.
func legacyBindingSwitch(t *testing.T, owner *runtimeOwner, participant, episode, audience string,
	history liveControlWitness) (ParticipantControlBinding, *bindingSwitchResolver, *bindingSwitchProvider) {
	t.Helper()
	installLiveControlWitness(t, owner, participant, episode, audience)
	installation := owner.participantControl.input
	legacy, ok := installation.Resolver.(*witnessControlResolver)
	if !ok {
		t.Fatal("legacy fixture did not install its witness")
	}
	resolver := &bindingSwitchResolver{witnessControlResolver: legacy, history: history}
	installation.Resolver = resolver
	counter := &bindingSwitchProvider{witnessControlProvider: witnessControlProvider{legacy}}
	installation.Providers = map[string]backend.ParticipantControlProvider{"influence": counter}
	binding, err := NewParticipantControlBinding(installation)
	if err != nil {
		t.Fatal(err)
	}
	return binding, resolver, counter
}

func checkInterveningBindingSwitch(t *testing.T, fixture *runtimeOwner, directory string, policy *bindingSwitchPolicy,
	prior *bindingSwitchResolver, expected map[string][]map[string]json.RawMessage) {
	t.Helper()
	const participant, episode, audience = "participants.green.rl", "ep-green-003", "audience:blue"
	installation, resolver, counter := legacyBindingSwitch(t, fixture, participant, episode, audience, prior.history)
	resolver.retainedV1 = prior.witness
	reopened, ledger := openParticipantControlLedger(t, directory, policy, installation)
	identity := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{participant, audience}}}
	initializeParticipantProjectionEpisode(t, reopened, identity, participant, episode)

	request, err := transportObject(json.RawMessage(prior.witness.snapshot.AdmittedRequest))
	if err != nil {
		t.Fatal(err)
	}
	cut := controlChild(request, keyContext)
	legacyContext := controlChild(resolver.request, keyContext)
	for _, field := range []string{"run", "trigger_root", "attempt", "effects_consumed", "prior_effect_claims", "rule_firings"} {
		legacyContext[field] = cut[field]
	}
	checkRefusedSwitchProjection(t, reopened, identity, participant, "reuse-intervening-attempt", counter)
	snapshot, err := ledger.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	history, _ := snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	if !sameWire(history, expected) {
		t.Fatal("the third participant's refusal changed the retained v2 or v1 evaluation")
	}

	legacyContext["attempt"] = controlContinuationNumber(controlAttempt(cut) + 1)
	view, err := switchTestProjection(t, reopened, identity, participant, "after-intervening-attempt")
	if err != nil || !view.ViewId.Present() || counter.calls != 1 {
		t.Fatalf("the next shared attempt did not proceed: provider calls %d, audit %q, resolver %v, %v",
			counter.calls, latestSwitchAuditReason(t, reopened), resolver.lastError, err)
	}
}

func checkReopenedLegacyBudget(t *testing.T, reopened *runtimeOwner, identity Identity, peer string, source controlEvaluation,
	resolver *bindingSwitchResolver, counter *bindingSwitchProvider) {
	t.Helper()
	request, err := transportObject(source.Request)
	if err != nil {
		t.Fatal(err)
	}
	cut := controlChild(request, keyContext)
	legacyContext := controlChild(resolver.request, keyContext)
	legacyContext["run"], legacyContext["trigger_root"], legacyContext["attempt"] = cut["run"], cut["trigger_root"], cut["attempt"]
	checkRefusedSwitchProjection(t, reopened, identity, peer, "reused-attempt", counter)

	current, err := reopened.loadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	next, err := controlContinuationCurrent(current, cut)
	if err != nil {
		t.Fatal(err)
	}
	next, err = transportObject(json.RawMessage(marshalControlWitness(next)))
	if err != nil {
		t.Fatal(err)
	}
	checkControlCausalCut(t, next)
	legacyContext["attempt"] = json.Number("2")
	checkRefusedSwitchProjection(t, reopened, identity, peer, "omitted-spending", counter)
	for _, field := range []string{"effects_consumed", "prior_effect_claims", "rule_firings"} {
		legacyContext[field] = next[field]
	}
	if view, projectionErr := switchTestProjection(t, reopened, identity, peer, "fresh-attempt"); projectionErr != nil || !view.ViewId.Present() || counter.calls != 1 {
		t.Fatalf("reopened v1 did not admit its next attempt: calls %d, audit %q, resolver %v, %v",
			counter.calls, latestSwitchAuditReason(t, reopened), resolver.lastError, projectionErr)
	}
}

func checkRefusedSwitchProjection(t *testing.T, owner *runtimeOwner, identity Identity, participant, key string, counter *bindingSwitchProvider) {
	t.Helper()
	view, err := switchTestProjection(t, owner, identity, participant, key)
	reason := latestSwitchAuditReason(t, owner)
	if err == nil || view.ViewId.Present() || counter.calls != 0 || reason != "control-exhausted-or-stale-claims" {
		t.Fatalf("%s escaped the retained budget check: calls %d, audit %q, %v", key, counter.calls, reason, err)
	}
}

func latestSwitchAuditReason(t *testing.T, owner *runtimeOwner) string {
	t.Helper()
	events, err := owner.store.ReadAudit(t.Context())
	if err != nil || len(events) == 0 {
		t.Fatalf("read the attempt audit: %v", err)
	}
	return events[len(events)-1].Reason
}

type bindingSwitchResolver struct {
	*witnessControlResolver

	history     liveControlWitness
	retainedV1  liveControlWitness
	subjects    [][]byte
	lastError   error
	effectCalls int
}

func (r *bindingSwitchResolver) Resolve(ctx context.Context, input map[string]any) (*ControlResolution, error) {
	r.witness.history = nil
	result, err := r.witnessControlResolver.Resolve(ctx, input)
	r.subjects = append(r.subjects, r.witness.subjects...)
	r.witness.subjects = r.subjects
	r.lastError = err
	return result, err
}

//nolint:ireturn // Implements the installed control witness protocol.
func (r *bindingSwitchResolver) ValidationContext(ctx context.Context, request admission.Fragment) (admission.ControlResolutionContext, error) {
	document, _ := request.Document().(map[string]any)
	if document["applicability"] != nil {
		return r.history, nil
	}
	if sameCarrier(document, json.RawMessage(r.retainedV1.snapshot.AdmittedRequest)) {
		return r.retainedV1, nil
	}
	return r.witnessControlResolver.ValidationContext(ctx, request)
}

func (r *bindingSwitchResolver) EffectOperation(context.Context, admission.Fragment, admission.ControlResolutionContext) (*EffectOperation, error) {
	r.effectCalls++
	return nil, invalidCommand()
}

type bindingSwitchProvider struct {
	witnessControlProvider

	calls int
}

func (p *bindingSwitchProvider) Resolve(ctx context.Context, request admission.Fragment) ([]admission.Fragment, error) {
	p.calls++
	return p.witnessControlProvider.Resolve(ctx, request)
}

type bindingSwitchPolicy struct {
	crossingFixture

	subjects []admission.Fragment
}

func (p *bindingSwitchPolicy) Resolve(ctx context.Context, intent CrossingIntent, snapshot binding.RuntimeSnapshotV1) (CrossingResolution, error) {
	p.subjects = append(p.subjects, intent.Subject)
	return p.crossingFixture.Resolve(ctx, intent, snapshot)
}

func (p *bindingSwitchPolicy) ValidationContext(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string) (CrossingValidation, error) {
	witness, err := p.crossingFixture.ValidationContext(ctx, snapshot, participant)
	witness.KnownSubjects = p.subjects
	return witness, err
}

//nolint:ireturn // The test uses the same durable store interface as the runtime.
func openParticipantControlLedger(t *testing.T, directory string, policy CrossingResolver, installation ParticipantControlBinding) (*runtimeOwner, provider.AtomicStore) {
	t.Helper()
	ledger, err := runtimestore.NewSQLite(directory)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := ledger.Acquire(t.Context(), "target:stub")
	if err != nil {
		t.Fatal(errors.Join(err, ledger.Close()))
	}
	target := &runtimeTarget{name: "stub", manifest: crossingManifest(t, "participant_ingress_admission", "participant_egress_projection", "participant_transformation",
		"participant_directed_inject_delivery", "participant_modular_control")}
	owner, err := newRuntimeOwner(t.Context(), target, Options{
		Profile: profile.P1, Store: ledger, Lease: lease, Authority: startupAuthority{}, Clock: testStartupClock, Supervision: productionStoreSupervision(),
		CrossingPolicy: policy, EnforceFinalSinkFlowControl: new(false), ParticipantControl: installation,
	})
	if err != nil {
		t.Fatalf("open the SQLite ledger with its participant-control binding: %v", errors.Join(err, lease.Close(), ledger.Close()))
	}
	t.Cleanup(func() {
		if err := owner.Close(); err != nil {
			t.Error(err)
		}
	})
	return owner, ledger
}

func switchTestProjection(t *testing.T, owner *runtimeOwner, identity Identity, participant, key string) (binding.ParticipantStatusViewV1, error) {
	t.Helper()
	baseline, err := owner.loadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var view binding.ParticipantStatusViewV1
	loadInjectFixture(t, "participant-status-view-v1/valid/running-episode.json", &view)
	if err := setField(&view.SourceSnapshotRef, "runtime.snapshot.revision."+strconv.FormatInt(baseline.Revision, 10)); err != nil {
		t.Fatal(err)
	}
	if err := setField(&view.ViewId, "view:binding-switch:"+key); err != nil {
		t.Fatal(err)
	}
	episodes, _ := baseline.Snapshot.ParticipantEpisodeResults.Value()
	episode, _ := episodes[participant].EpisodeId.Value()
	if err := setField(&view.ParticipantAddress, participant); err != nil {
		t.Fatal(err)
	}
	if err := setField(&view.EpisodeId, episode); err != nil {
		t.Fatal(err)
	}
	evidence := &CrossingEvidence{AudienceScopeRef: "audience:blue", AuthorizationScope: "scope:blue",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:blue"},
		LossAndLimitations: []string{"limitation:governed-projection"}}
	return owner.DeliverParticipantDirectedView(t.Context(), identity, participant, view, evidence, key)
}
