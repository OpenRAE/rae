package processor

import (
	"encoding/json"
	"maps"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestParticipantDecisionProjectionBindsFormsToTheCompiledAction(t *testing.T) {
	surface, snapshot, resolver := projectedDecisionFixture(t)
	view := decisionChild(surface, "participant_view")
	assessments, _ := view["action_entries"].([]any)
	entry, _ := assessments[0].(map[string]any)
	model := decisionFixtureModel(decisionText(entry, "selection_shape_ref"))
	owner, err := processorAdmissionOwner()
	if err != nil {
		t.Fatal(err)
	}
	for name, form := range referenceProjectionForms(entry) {
		t.Run(name, func(t *testing.T) {
			current := maps.Clone(surface)
			projected := maps.Clone(view)
			current["participant_view"], projected["form"] = projected, form
			checkParticipantDecisionForm(t, owner, model, snapshot, current, form, resolver)
		})
	}
}

func checkParticipantDecisionForm(t *testing.T, owner *admission.Validator, model *runtimeModel, snapshot binding.RuntimeSnapshotV1,
	current, form map[string]any, resolver decisionFixtureAuthority) {
	t.Helper()
	var request binding.ParticipantDecisionSurfaceV2
	if err := json.Unmarshal(rawJSON(current), &request); err != nil {
		t.Fatal(err)
	}
	result, err := ProjectParticipantDecisionSurfaceV2(t.Context(), owner, model, snapshot, request, resolver)
	if err != nil {
		t.Fatal(err)
	}
	delivered, _ := result.ParticipantView.Value()
	if entries, _ := delivered.ActionEntries.Value(); len(entries) != 1 {
		t.Fatal("projection lost its single compiled action")
	}
	form["argument_shape_ref"] = "shape:incorrect"
	if err := json.Unmarshal(rawJSON(current), &request); err != nil {
		t.Fatal(err)
	}
	if _, err := ProjectParticipantDecisionSurfaceV2(t.Context(), owner, model, snapshot, request, resolver); err == nil {
		t.Fatal("form admitted a shape different from its compiled action")
	}
}

func referenceProjectionForms(action map[string]any) map[string]map[string]any {
	common := map[string]any{"argument_shape_ref": action["selection_shape_ref"], "selection_meaning_ref": "meaning:select",
		"validation_policy_ref": "policy:argument"}
	constrained := maps.Clone(common)
	constrained["surface_form"], constrained["action_entry_id"] = "constrained_form", action["entry_id"]
	for _, key := range []string{"constraint_refs", "default_disclosure_refs", "normalization_disclosure_refs", "omission_disclosure_refs", "loss_disclosure_refs"} {
		constrained[key] = []any{"constraints:" + key}
	}
	open := maps.Clone(common)
	open["surface_form"], open["proposal_binding_ref"] = "open_ended_generation", "proposal:binding"
	open["allowed_action_contract_addresses"] = []any{action["action_contract_address"]}
	return map[string]map[string]any{"constrained": constrained, "open ended": open}
}

func projectedDecisionFixture(t *testing.T) (map[string]any, binding.RuntimeSnapshotV1, decisionFixtureAuthority) {
	t.Helper()
	raw, err := os.ReadFile("../contract/admission/testdata/participant-decision-runtime-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Snapshot       binding.RuntimeSnapshotV1 `json:"snapshot"`
		Surface        map[string]any            `json:"surface"`
		Implementation map[string]any            `json:"implementation"`
	}
	if decodeErr := participantDecode(raw, &fixture); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	owner, err := processorAdmissionOwner()
	if err != nil {
		t.Fatal(err)
	}
	selection, err := admission.AdmitFragment(owner, admission.ParticipantImplementationSelection, fixture.Implementation, participantRelationLimits())
	if err != nil {
		t.Fatal(err)
	}
	items := map[string]json.RawMessage{}
	bindings, _ := decisionChild(fixture.Surface, "assurance")["exposure_bindings"].([]any)
	for _, raw := range bindings {
		value, _ := raw.(map[string]any)
		items[decisionText(value, "item_ref")] = rawJSON(value)
	}
	fixture.Surface["surface_state"] = "projected"
	delete(fixture.Surface, "delivery")
	return fixture.Surface, fixture.Snapshot, decisionFixtureAuthority{implementation: selection, items: items}
}
