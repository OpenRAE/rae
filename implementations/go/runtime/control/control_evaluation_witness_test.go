package control

import (
	"context"
	"encoding/json"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const controlWitnessDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

type liveControlWitness struct {
	crossingHistoryContext
	controlHistoryAdmission

	snapshot admission.ControlResolutionSnapshot
}

func (w liveControlWitness) ControlResolutionSnapshot() admission.ControlResolutionSnapshot {
	return w.snapshot
}

func (liveControlWitness) ControlDeclaredSupport(_, _ json.RawMessage) (string, error) {
	return "exact", nil
}
func (liveControlWitness) ControlSatisfiedSupport(json.RawMessage) (bool, error) { return true, nil }

type witnessControlResolver struct {
	ControlResolver

	validator       *admission.Validator
	request         map[string]any
	support         map[string]any
	gate            map[string]any
	gateDisposition string
	providerResult  map[string]any
	witness         liveControlWitness
	beforeAdmission func(map[string]any)
}

func (r *witnessControlResolver) Resolve(_ context.Context, input map[string]any) (*ControlResolution, error) {
	cut, _ := input["crossing"].(CrossingCut)
	decision, err := transportObject(cut.Decision)
	if err != nil {
		return nil, err
	}
	occurrence, _ := decision["occurrence"].(map[string]any)
	resolved, _ := r.request["context"].(map[string]any)
	if coordinateErr := r.setWitnessCoordinates(cut, input, decision, occurrence, resolved); coordinateErr != nil {
		return nil, coordinateErr
	}
	if r.beforeAdmission != nil {
		r.beforeAdmission(r.request)
	}
	request, err := admission.AdmitFragment(r.validator, admission.ParticipantControlRequest, r.request, snapshotLimits())
	if err != nil {
		return nil, err
	}
	support, err := admission.AdmitFragment(r.validator, admission.ParticipantControlSupport, r.support, snapshotLimits())
	if err != nil {
		return nil, err
	}
	gate, err := admission.AdmitFragment(r.validator, admission.ControlArtifactReference, r.gate, snapshotLimits())
	return &ControlResolution{Request: request, Support: []admission.Fragment{support}, IncumbentGateDisposition: r.gateDisposition, IncumbentGateEvidence: gate}, err
}

func (r *witnessControlResolver) setWitnessCoordinates(cut CrossingCut, input, decision, occurrence, resolved map[string]any) error {
	subject, _ := occurrence[keySubject].(map[string]any)
	resolved[keySubject], resolved["policy"] = subject, occurrence["policy"]
	controlChild(resolved, "state_cut")["cut_ref"] = controlChild(occurrence, "policy")["decision_cut_ref"]
	r.witness.authority = cut.Intent.AuthorityBasisRefs
	if len(r.witness.authority) > 0 {
		resolved["authority"] = witnessReference("authority", r.witness.authority[0], controlWitnessDigest)
	}
	commitment, err := commitmentOf(decision)
	if err != nil {
		return err
	}
	resolved["crossing"] = witnessReference("crossing", decision["event_id"], commitment)
	headRefs, _ := input["expected_history_head_refs"].([]string)
	heads := make([]any, 0, len(headRefs))
	for _, head := range headRefs {
		heads = append(heads, witnessReference("history", head, controlWitnessDigest))
	}
	resolved["expected_history_heads"] = heads
	subject["subject_revision"] = nil
	commitment, err = commitmentOf(resolved)
	if err != nil {
		return err
	}
	r.providerResult["context_digest"], r.support["context_digest"] = commitment, commitment
	history, _ := cut.NextSnapshot.ParticipantCrossingHistory.Value()
	for _, row := range history[cut.Intent.ParticipantAddress] {
		r.witness.history = append(r.witness.history, marshalControlWitness(row))
	}
	r.witness.subjects = [][]byte{marshalControlWitness(occurrence[keySubject])}
	r.witness.crossingHistoryContext.policies = [][]byte{marshalControlWitness(occurrence["policy"])}
	return nil
}

//nolint:ireturn // Implements the installed control resolver interface.
func (r *witnessControlResolver) ValidationContext(_ context.Context, request admission.Fragment) (admission.ControlResolutionContext, error) {
	selection, _ := r.request["selection"].(map[string]any)
	bindings, _ := selection["bindings"].([]any)
	r.witness.snapshot = admission.ControlResolutionSnapshot{
		AdmittedRequest: marshalControlWitness(request.Document()), IncumbentGateDisposition: r.gateDisposition,
		IncumbentGateEvidence: marshalControlWitness(r.gate), InstalledBindings: map[string][]byte{"influence": marshalControlWitness(bindings[0])},
		EffectiveSupport: map[string][]byte{"influence": marshalControlWitness(r.support)},
		ResolvedResults:  map[string][]byte{"result-fact": marshalControlWitness(r.providerResult)},
	}
	for _, item := range []any{r.request, r.support, r.gate, r.providerResult, witnessReference("evidence", "requirement:crossing-review", controlWitnessDigest),
		witnessReference("evidence", "evidence:crossing-review", controlWitnessDigest)} {
		collectControlWitnessRefs(&r.witness.snapshot.SafeReferences, item)
	}
	for _, ref := range r.witness.authority {
		collectControlWitnessRefs(&r.witness.snapshot.SafeReferences, witnessReference("authority", ref, controlWitnessDigest))
	}
	return r.witness, nil
}

type witnessControlProvider struct{ resolver *witnessControlResolver }

func (p witnessControlProvider) Resolve(context.Context, admission.Fragment) ([]admission.Fragment, error) {
	result, err := admission.AdmitFragment(p.resolver.validator, admission.ParticipantControlResult, p.resolver.providerResult, snapshotLimits())
	return []admission.Fragment{result}, err
}

func TestRuntimeParticipantControlCommitsAdmittedProviderResult(t *testing.T) {
	checkLiveV1ProviderResult(t, false)
}

func TestRuntimeParticipantControlRetainsFailedMandatoryProviderResult(t *testing.T) {
	checkLiveV1ProviderResult(t, true)
}

func checkLiveV1ProviderResult(t *testing.T, failed bool) {
	t.Helper()
	owner, store := emptyOwner(t)
	const participant, episode, audience = "participants.blue.rl", "ep-blue-002", "audience:blue"
	identity := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{participant, audience}}}
	initializeParticipantProjectionEpisode(t, owner, identity, participant, episode)
	owner.target.manifest = crossingManifest(t, "participant_egress_projection", "participant_transformation", "participant_directed_inject_delivery", "participant_modular_control")
	owner.crossing = &crossingFixture{policy: transformationTestPolicy(t, owner)}
	installLiveControlWitness(t, owner, participant, episode, audience)
	if failed {
		owner.participantControl.input.Providers["influence"] = refusingControlProvider{}
	}
	var view binding.ParticipantStatusViewV1
	loadInjectFixture(t, "participant-status-view-v1/valid/running-episode.json", &view)
	if err := setField(&view.SourceSnapshotRef, "runtime.snapshot.revision.13"); err != nil {
		t.Fatal(err)
	}
	evidence := &CrossingEvidence{AudienceScopeRef: audience, AuthorizationScope: "scope:blue",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:blue"},
		LossAndLimitations: []string{"limitation:governed-projection"}}
	got, err := owner.DeliverParticipantDirectedView(t.Context(), identity, participant, view, evidence, "admitted-live-control")
	if failed {
		if err == nil || got.ViewId.Present() {
			t.Fatalf("failed mandatory provider released a view: %v", err)
		}
	} else if err != nil || !sameCarrier(got, view) {
		t.Fatalf("eligible evaluation did not release its view: %v", err)
	}
	histories, _ := store.snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	if len(histories[participant]) != 1 || string(histories[participant][0]["composition"]) == "" {
		t.Fatal("runtime released the view without a retained evaluation")
	}
	if verifyErr := owner.verifyControlHistories(t.Context(), store.snapshot.Snapshot, store.records); verifyErr != nil {
		t.Fatalf("committed evaluation failed restored history validation: %v", verifyErr)
	}
}

func installLiveControlWitness(t *testing.T, owner *runtimeOwner, participant, episode, audience string) {
	t.Helper()
	resolver := newLiveV1ControlWitness(t, owner, func(request, provider map[string]any) {
		selection := controlChild(request, "selection")
		selection["slots"] = []any{controlWitnessFirst(t, selection["slots"])}
		coordinates := map[string]any{keyParticipantAddress: participant, keyEpisodeID: episode, keyDirection: "egress", "sink_ref": "participant-output"}
		applicability := maps.Clone(coordinates)
		applicability[keySubjectKind], applicability["phase_ref"] = "participant-status-view", "practice"
		provider["applicability"] = []any{applicability}
		context := controlChild(request, keyContext)
		maps.Copy(context, coordinates)
		context["audience_ref"], context[keyControllerRef] = audience, "runtime.control-plane.participant-retrieval"
		context["authority"] = witnessReference("authority", "runtime.authority:participant-projection", controlWitnessDigest)
	})
	bindLiveV1ControlWitness(t, owner, resolver, controlChild(resolver.request, "selection"), witnessControlProvider{resolver})
}

func newLiveV1ControlWitness(t *testing.T, owner *runtimeOwner, configure func(request, provider map[string]any)) *witnessControlResolver {
	t.Helper()
	var raw json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v1/valid/teaching-inject.json", &raw)
	evaluation, err := transportObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	request := controlWitnessObject(t, evaluation["request"])
	selection := controlWitnessObject(t, request["selection"])
	provider := controlWitnessFirst(t, selection["bindings"])
	configure(request, provider)
	result := controlWitnessFirst(t, evaluation["results"])
	result["binding_digest"], err = commitmentOf(provider)
	if err != nil {
		t.Fatal(err)
	}
	composition := controlWitnessObject(t, evaluation["composition"])
	return &witnessControlResolver{validator: owner.validator, request: request, providerResult: result,
		support: controlWitnessFirst(t, evaluation["support"]), gate: controlWitnessObject(t, composition["incumbent_gate_evidence"]),
		gateDisposition: policyPermit}
}

func bindLiveV1ControlWitness(t *testing.T, owner *runtimeOwner, resolver ControlResolver, selection map[string]any, provider backend.ParticipantControlProvider) {
	t.Helper()
	value, err := owner.validator.Validate(controlSelectionV1, marshalControlWitness(selection), snapshotLimits(), nil)
	if err != nil {
		t.Fatal(err)
	}
	installed, err := NewParticipantControlBinding(ControlInstallation{Selection: value, Resolver: resolver,
		Providers: map[string]backend.ParticipantControlProvider{"influence": provider}})
	if err != nil {
		t.Fatal(err)
	}
	owner.participantControl, _ = installed.(*participantControlInstallation)
}

func controlWitnessObject(t *testing.T, value any) map[string]any {
	t.Helper()
	doc, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("expected a fixture object, got %T", value)
	}
	return doc
}

func controlWitnessFirst(t *testing.T, value any) map[string]any {
	t.Helper()
	rows, ok := value.([]any)
	if !ok || len(rows) == 0 {
		t.Fatal("expected a fixture row")
	}
	return controlWitnessObject(t, rows[0])
}

func witnessReference(kind string, ref any, digest string) map[string]any {
	return map[string]any{keyKind: kind, "ref": ref, "revision": "rev1", keyDigest: digest}
}

func collectControlWitnessRefs(out *[][]byte, value any) {
	switch doc := value.(type) {
	case map[string]any:
		if len(doc) == 4 && doc[keyKind] != nil && doc["ref"] != nil && doc["revision"] != nil && doc[keyDigest] != nil {
			*out = append(*out, marshalControlWitness(doc))
			return
		}
		for _, field := range doc {
			collectControlWitnessRefs(out, field)
		}
	case []any:
		for _, entry := range doc {
			collectControlWitnessRefs(out, entry)
		}
	}
}

func marshalControlWitness(value any) []byte {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return raw
}
