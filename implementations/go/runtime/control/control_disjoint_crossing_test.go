package control

import (
	"context"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestRuntimeControlV2KeepsOneInstallationAcrossDisjointCrossings(t *testing.T) {
	owner := governedProductionTestOwner(t)
	identity, request, policy, component := prepareGovernedTestAction(t, owner, "", nil)
	owner.target.manifest = crossingManifest(t, "participant_ingress_admission", "participant_egress_projection", "participant_transformation")
	owner.crossing = &disjointCrossingPolicy{governedTestPolicy: policy}
	resolver, digest := installDisjointCrossingControl(t, owner)

	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernedCut(t, component, receipt, "", stateSucceeded, 1, 3)
	service, err := ParticipantServiceFor(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	evidence := &CrossingEvidence{AudienceScopeRef: "audience:red", AuthorizationScope: "scope:red",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:red"},
		LossAndLimitations: []string{"limitation:delivery-does-not-prove-observation"}}
	view, revision, err := service.ReadStatus(t.Context(), identity, governedTestParticipant, ParticipantViewScope{
		Audience: &ParticipantAudienceBinding{governedTestParticipant, "audience:red"}, Evidence: evidence, IdempotencyKey: "disjoint-egress",
	})
	if err != nil || view == nil || revision != 3 {
		t.Fatalf("status projection at the ingress cut failed: revision %d, provider calls %v, %v", revision, resolver.calls, err)
	}
	checkDisjointCrossingEvaluations(t, owner, resolver.calls, digest)
}

func checkDisjointCrossingEvaluations(t *testing.T, owner *runtimeOwner, calls []string, digest string) {
	t.Helper()
	want := []string{"fact", "assessment"}
	if !slices.Equal(calls, want) {
		t.Fatalf("provider calls = %v, want %v", calls, want)
	}
	state, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	histories, _ := state.Snapshot.ParticipantControlEvaluationHistory.Value()
	history := histories[governedTestParticipant]
	if len(history) != len(want) || state.Revision != 4 {
		t.Fatalf("retained %d evaluations at revision %d", len(history), state.Revision)
	}
	for i, row := range history {
		evaluation, err := transportObject(row)
		if err != nil {
			t.Fatal(err)
		}
		request := controlChild(evaluation, keyRequest)
		applicability := controlChild(request, "applicability")
		selectedDigest, err := commitmentOf(request["selection"])
		direction := []string{ingressDirection, "egress"}[i]
		if err != nil || selectedDigest != digest || applicability["selection_digest"] != digest ||
			controlChild(request, keyContext)[keyDirection] != direction ||
			!slices.Equal(controlList(applicability["applicable_slot_ids"]), []any{want[i]}) ||
			!slices.Equal(controlList(applicability["required_slot_ids"]), []any{want[i]}) ||
			controlChild(evaluation, "composition")[keyDisposition] != controlEligible {
			t.Fatalf("evaluation %d did not use the installed selection and only %q: %v", i, want[i], err)
		}
	}
}

type disjointCrossingPolicy struct {
	*governedTestPolicy

	subjects []admission.Fragment
	bases    []string
}

func (p *disjointCrossingPolicy) Resolve(ctx context.Context, intent CrossingIntent, snapshot binding.RuntimeSnapshotV1) (CrossingResolution, error) {
	p.subjects = append(p.subjects, intent.Subject)
	p.bases = append(p.bases, intent.AuthorityBasisRefs...)
	if intent.Direction == ingressDirection {
		return p.governedTestPolicy.Resolve(ctx, intent, snapshot)
	}
	return p.crossingFixture.Resolve(ctx, intent, snapshot)
}

func (p *disjointCrossingPolicy) ValidationContext(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string) (CrossingValidation, error) {
	result, err := p.governedTestPolicy.ValidationContext(ctx, snapshot, participant)
	result.KnownSubjects, result.KnownAuthorityBasisRefs = p.subjects, p.bases
	return result, err
}

type disjointCrossingControl struct {
	*liveAdviceFixture

	states, supports []any
}

func (f *disjointCrossingControl) Resolve(ctx context.Context, input map[string]any) (*ControlResolution, error) {
	cut, _ := input["crossing"].(CrossingCut)
	slotIndex := 0
	if cut.Intent.Direction == "egress" {
		slotIndex = 1
	}
	request := f.request
	coordinates := controlChild(request, keyContext)
	coordinates[keyParticipantAddress], coordinates[keyEpisodeID] = cut.Intent.ParticipantAddress, cut.Intent.EpisodeID
	coordinates[keyDirection], coordinates["sink_ref"] = cut.Intent.Direction, input["sink_kind"]
	coordinates["audience_ref"], coordinates[keyControllerRef] = cut.Intent.AudienceScopeRef, cut.Intent.ControllerRef
	coordinates["trigger_root"] = "disjoint-" + cut.Intent.Direction
	coordinates["provider_states"] = []any{f.states[slotIndex]}

	applicability := controlChild(request, "applicability")
	slot := []string{"fact", "assessment"}[slotIndex]
	applicability["applicable_slot_ids"], applicability["required_slot_ids"] = []any{slot}, []any{slot}
	for i, item := range controlList(applicability["coverage"]) {
		entry, _ := item.(map[string]any)
		entry[keyStatus], entry["slot_ids"] = "proven-inapplicable", []any{}
		if i == slotIndex {
			entry[keyStatus], entry["slot_ids"] = "applies", []any{slot}
		}
	}
	f.support = []any{f.supports[slotIndex]}
	clear(f.resolvedRows)
	prior := f.witness
	resolved, err := f.liveAdviceFixture.Resolve(ctx, input)
	if err == nil {
		f.witness.subjects = append(slices.Clone(prior.subjects), f.witness.subjects...)
		f.witness.snapshot.SafeReferences = append(slices.Clone(prior.snapshot.SafeReferences), f.witness.snapshot.SafeReferences...)
	}
	return resolved, err
}

func installDisjointCrossingControl(t *testing.T, owner *runtimeOwner) (*disjointCrossingControl, string) {
	t.Helper()
	stage, provider, _ := controlStageReference(t, owner, "optional-failure")
	selection := controlChild(stage.document, "selection")
	context := controlChild(stage.document, keyContext)
	configureDisjointSelection(selection, controlText(context, "phase_ref"))
	selected, err := owner.validator.Validate(controlSelectionV2, marshalControlWitness(selection), snapshotLimits(), nil)
	if err != nil {
		t.Fatalf("disjoint apparatus is invalid: %v", err)
	}
	digest, err := commitmentOf(selection)
	if err != nil {
		t.Fatal(err)
	}
	applicability := controlChild(stage.document, "applicability")
	applicability["selection_digest"] = digest
	coverage := controlList(applicability["coverage"])
	for i, slot := range []string{"fact", "assessment"} {
		entry, _ := coverage[i].(map[string]any)
		entry["obligation_id"] = slot
	}
	support := controlIndexedRows(stage.support, "obligation_id")
	first, second := support["teaching-here"], support["input:assessment"]
	first["obligation_id"], second["obligation_id"] = "fact", "assessment"
	resolver := &disjointCrossingControl{
		liveAdviceFixture: &liveAdviceFixture{controlStageFixture: provider, request: stage.document, resolvedRows: map[string][]byte{}},
		states:            controlList(context["provider_states"]),
		supports:          []any{first, second},
	}
	installed, err := NewParticipantControlBinding(ControlInstallation{
		Selection: selected, ResolverV2: resolver,
		ProvidersV2:     map[string]backend.ParticipantControlProviderV2{"influence": resolver, "other": resolver},
		Stages:          map[string]ControlStageBinding{"fact": stage.installed.Stages["fact"], "assessment": stage.installed.Stages["assessment"]},
		ContractDigests: map[string]string{controlSelectionV2: controlSelectionV2Digest, controlEvaluationV2: controlEvaluationV2Digest},
	})
	if err != nil {
		t.Fatal(err)
	}
	owner.participantControl, _ = installed.(*participantControlInstallation)
	return resolver, digest
}

func configureDisjointSelection(selection map[string]any, phase string) {
	slots := controlList(selection["slots"])[:2]
	selection["slots"] = slots
	bindings := controlList(selection["bindings"])
	obligations := controlList(selection["obligations"])
	for i, direction := range []string{ingressDirection, "egress"} {
		binding, _ := bindings[i].(map[string]any)
		slot, _ := slots[i].(map[string]any)
		obligation, _ := obligations[i].(map[string]any)
		slot["dependencies"], slot["role"] = []any{}, "mandatory"
		obligation["obligation_id"], obligation["required_kind"] = slot[keySlotID], slot[keyKind]
		sink, subject := "action-argument", "participant-action-admission"
		if i == 1 {
			sink, subject = "participant-output", "participant-status-view"
		}
		binding["applicability"] = []any{map[string]any{
			keyParticipantAddress: governedTestParticipant, keyEpisodeID: "episode:governed",
			keyDirection: direction, "sink_ref": sink, "phase_ref": phase, keySubjectKind: subject,
		}}
	}
}
