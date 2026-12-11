package processor

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const (
	decisionFixtureParticipant = "participant.behavior.red-agent"
	decisionFixtureSpec        = "participant.behavior-specification.red-surface"
	decisionFixtureBoundary    = "participant.observation-boundary.red-view"
	decisionFixtureAction      = "participant.action-contract.scan"
	decisionFixtureTool        = "participant.behavior-specification.red-surface.tool-affordance.scanner"
)

type decisionFixtureAuthority struct {
	implementation admission.Fragment
	items          map[string]json.RawMessage
	foreignCut     bool
}

func (f decisionFixtureAuthority) ResolveDecisionExposurePolicy(_ context.Context, scope DecisionExposureScope) (DecisionExposurePolicy, error) {
	cut := scope.DecisionCutRef
	if f.foreignCut {
		cut = "foreign-cut"
	}
	return DecisionExposurePolicy{Implementation: f.implementation, ImplementationSelectionRef: scope.ImplementationSelectionRef,
		ProjectionPolicyRef: scope.ProjectionPolicyRef, ProjectionPolicyRevision: scope.ProjectionPolicyRevision,
		ProjectionPolicyDecisionRef: scope.ProjectionPolicyDecisionRef, DecisionCutRef: cut,
		EvidenceRefs: []string{"evidence.policy.v2"}, ProvenanceRefs: []string{"provenance.policy.v2"}, Limitations: []string{"one decision cut"}}, nil
}

func (f decisionFixtureAuthority) ResolveDecisionExposure(_ context.Context, query DecisionExposureQuery) (DecisionExposureAuthorization, error) {
	return DecisionExposureAuthorization{Binding: f.items[query.ItemRef], ImplementationSelectionRef: query.Scope.ImplementationSelectionRef,
		BackendSupportRef: "backend-support:fixture"}, nil
}

func TestParticipantDecisionSurfaceProjectionBindsReferenceCut(t *testing.T) {
	body, err := os.ReadFile("../contract/admission/testdata/participant-decision-runtime-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Snapshot       binding.RuntimeSnapshotV1 `json:"snapshot"`
		Surface        json.RawMessage           `json:"surface"`
		Implementation json.RawMessage           `json:"implementation"`
	}
	if decodeErr := json.Unmarshal(body, &fixture); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	owner, err := processorAdmissionOwner()
	if err != nil {
		t.Fatal(err)
	}
	implementation, err := decisionObject(fixture.Implementation)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := admission.AdmitFragment(owner, admission.ParticipantImplementationSelection, implementation, participantRelationLimits())
	if err != nil {
		t.Fatal(err)
	}
	expected, err := decisionObject(fixture.Surface)
	if err != nil {
		t.Fatal(err)
	}
	expected["surface_state"] = "projected"
	delete(expected, "delivery")
	assurance, view := decisionChild(expected, "assurance"), decisionChild(expected, "participant_view")
	items := map[string]json.RawMessage{}
	var exposed []map[string]any
	if err := participantDecode(rawJSON(assurance["exposure_bindings"]), &exposed); err != nil {
		t.Fatal(err)
	}
	for _, row := range exposed {
		items[decisionText(row, "item_ref")] = rawJSON(row)
	}
	var entries []map[string]any
	if err := participantDecode(rawJSON(view["action_entries"]), &entries); err != nil {
		t.Fatal(err)
	}
	resolver := decisionFixtureAuthority{implementation: selected, items: items}
	model := decisionFixtureModel(decisionText(entries[0], "selection_shape_ref"))
	checkFixtureDecisionProjection(t, owner, model, fixture.Snapshot, expected, resolver)
}

func checkFixtureDecisionProjection(t *testing.T, owner *admission.Validator, model *runtimeModel, snapshot binding.RuntimeSnapshotV1,
	expected map[string]any, resolver decisionFixtureAuthority) {
	t.Helper()
	var request binding.ParticipantDecisionSurfaceV2
	if decodeErr := json.Unmarshal(rawJSON(expected), &request); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	answer, err := ProjectParticipantDecisionSurfaceV2(t.Context(), owner, model, snapshot, request, resolver)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := decisionObject(rawJSON(answer))
	if err != nil || !sameDecisionObject(expected, parsed) {
		t.Fatalf("projection differs from reference: %v", err)
	}
	resolver.foreignCut = true
	if _, err := ProjectParticipantDecisionSurfaceV2(t.Context(), owner, model, snapshot, request, resolver); err == nil {
		t.Fatal("foreign policy decision cut admitted")
	}
}

func decisionFixtureModel(shape string) *runtimeModel {
	return &runtimeModel{participants: compiledParticipants{
		behaviors:      map[string]participantBehavior{decisionFixtureParticipant: {ActionContractAddresses: []string{decisionFixtureAction}, ObservationBoundaryAddresses: []string{decisionFixtureBoundary}}},
		specifications: map[string]participantSpecification{decisionFixtureSpec: {ParticipantAddresses: []string{decisionFixtureParticipant}, ActionContractAddresses: []string{decisionFixtureAction}, ObservationBoundaryAddresses: []string{decisionFixtureBoundary}, ToolAffordanceAddresses: []string{decisionFixtureTool}}},
		actions:        map[string]participantAction{decisionFixtureAction: {ArgumentShapeRef: shape}},
		tools:          map[string]participantTool{decisionFixtureTool: {ActionContractAddresses: []string{decisionFixtureAction}, ObservationBoundaryAddresses: []string{decisionFixtureBoundary}}},
		boundaries:     map[string]participantBoundary{decisionFixtureBoundary: {ViewRelationTimeline: []viewSnapshot{{EffectiveOrder: "-1", ViewRelation: map[string]string{"context.public": "observable", decisionFixtureAction: "observable", decisionFixtureTool: "observable"}}}}},
	}}
}

func TestParticipantDecisionSurfaceV1UsesEffectiveExposure(t *testing.T) {
	request, snapshot, resolver, owner := decisionFixtureV1Projection(t)
	model := decisionFixtureModel("selection-shapes.scan.v1")
	got, err := ProjectParticipantDecisionSurfaceV1(t.Context(), owner, model, snapshot, request, resolver)
	if err != nil || string(rawJSON(got)) != string(rawJSON(request)) {
		t.Fatalf("v1 exposure differs from the published fixture: %v", err)
	}
	delete(resolver.items, decisionFixtureAction)
	if _, err := ProjectParticipantDecisionSurfaceV1(t.Context(), owner, model, snapshot, request, resolver); err == nil {
		t.Fatal("a visible action without its recorded authorization was projected")
	}
}

func TestParticipantDecisionSurfaceRejectsIncompleteObservationCuts(t *testing.T) {
	request, snapshot, resolver, owner := decisionFixtureV1Projection(t)
	model := decisionFixtureModel("selection-shapes.scan.v1")
	for _, row := range []struct {
		name string
		edit func(map[string]any)
	}{
		{"missing participant", func(v map[string]any) { v["participant_address"] = "" }},
		{"missing episode", func(v map[string]any) { v["episode_id"] = "" }},
		{"negative observation", func(v map[string]any) { v["observation_order"] = json.Number("-1") }},
		{"observation beyond limit", func(v map[string]any) { v["observation_order"] = json.Number("4096") }},
		{"unretained observation", func(v map[string]any) { v["observation_order"] = json.Number("1") }},
		{"unknown boundary", func(v map[string]any) { v["observation_boundary_address"] = "participant.observation-boundary.foreign" }},
		{"hidden context", func(v map[string]any) { v["visible_context_refs"] = []string{"context.private"} }},
		{"unknown form", func(v map[string]any) { decisionChild(v, "form")["surface_form"] = "unknown" }},
		{"duplicate form entry", func(v map[string]any) {
			form := decisionChild(v, "form")
			ids := decisionStrings(form["candidate_entry_ids"])
			form["candidate_entry_ids"] = []string{ids[0], ids[0]}
		}},
		{"duplicate assessment", func(v map[string]any) {
			entries, _ := v["action_entries"].([]any)
			v["action_entries"] = append(entries, entries[0])
		}},
		{"too many assessments", func(v map[string]any) {
			entries, _ := v["action_entries"].([]any)
			v["action_entries"] = slices.Repeat(entries[:1], 1025)
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			doc, err := decisionObject(rawJSON(request))
			if err != nil {
				t.Fatal(err)
			}
			row.edit(doc)
			var changed binding.ParticipantDecisionSurfaceV1
			if decodeErr := json.Unmarshal(rawJSON(doc), &changed); decodeErr != nil {
				t.Fatal(decodeErr)
			}
			result, projectionErr := ProjectParticipantDecisionSurfaceV1(t.Context(), owner, model, snapshot, changed, resolver)
			if projectionErr == nil || string(rawJSON(result)) != string(rawJSON(binding.ParticipantDecisionSurfaceV1{})) {
				t.Fatalf("incomplete observation cut yielded a surface: %v", projectionErr)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if result, err := ProjectParticipantDecisionSurfaceV1(ctx, owner, model, snapshot, request, resolver); err == nil ||
		string(rawJSON(result)) != string(rawJSON(binding.ParticipantDecisionSurfaceV1{})) {
		t.Fatalf("cancelled projection yielded a surface: %v", err)
	}
}

func decisionFixtureV1Projection(t *testing.T) (binding.ParticipantDecisionSurfaceV1, binding.RuntimeSnapshotV1, decisionFixtureAuthority, *admission.Validator) {
	t.Helper()
	raw, err := os.ReadFile("../../../contracts/fixtures/control-plane/participant-decision-surface-v1/valid/human-candidate.json")
	if err != nil {
		t.Fatal(err)
	}
	expected, err := decisionObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	expected["observation_order"], expected["observation_point"] = json.Number("0"), "behavior-history:0"
	resolver, owner := decisionFixtureV1Exposure(t, expected)
	var request binding.ParticipantDecisionSurfaceV1
	if decodeErr := json.Unmarshal(rawJSON(expected), &request); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	var snapshot binding.RuntimeSnapshotV1
	const behavior = `{"event_type":"action_attempted","timestamp":"2026-01-01T00:00:00Z","participant_address":"participant.behavior.red-agent","episode_id":"episode-1","action_instance_id":"attempt-1","action_contract_address":"participant.action-contract.scan","actor_provenance":"operator"}`
	raw = rawJSON(map[string]any{"participant_behavior_history": map[string][]json.RawMessage{decisionFixtureParticipant: {json.RawMessage(behavior)}}})
	if decodeErr := json.Unmarshal(raw, &snapshot); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	return request, snapshot, resolver, owner
}

func decisionFixtureV1Exposure(t *testing.T, expected map[string]any) (decisionFixtureAuthority, *admission.Validator) {
	t.Helper()
	owner, err := processorAdmissionOwner()
	if err != nil {
		t.Fatal(err)
	}
	var exposed []map[string]any
	if decodeErr := participantDecode(rawJSON(expected["exposure_bindings"]), &exposed); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	items := map[string]json.RawMessage{}
	for _, row := range exposed {
		row["observation_order"], row["observation_point"] = expected["observation_order"], expected["observation_point"]
		items[decisionText(row, "item_ref")] = rawJSON(row)
	}
	raw, err := os.ReadFile("../contract/admission/testdata/participant-decision-runtime-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := decisionObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	implementation := decisionChild(fixture, "implementation")
	implementation["selected_decision_surface_mode"] = expected["decision_control_mode"]
	policy := decisionChild(implementation, "exposure_policy")
	policy["policy_id"], policy["policy_version"], policy["policy_digest"] = expected["exposure_policy_ref"], exposed[0]["exposure_policy_version"], exposed[0]["exposure_policy_digest"]
	selected, err := admission.AdmitFragment(owner, admission.ParticipantImplementationSelection, implementation, participantRelationLimits())
	if err != nil {
		t.Fatal(err)
	}
	expected["exposure_bindings"] = exposed
	return decisionFixtureAuthority{implementation: selected, items: items}, owner
}
