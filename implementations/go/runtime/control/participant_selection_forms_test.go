package control

import (
	"maps"
	"testing"
)

func TestParticipantSelectionRequiresItsActionInTheDeliveredForm(t *testing.T) {
	var fixture participantSelectionFixture
	readMaterializationFixture(t, "../../contract/admission/testdata/participant-decision-runtime-reference.json", &fixture)
	document, err := transportObject(fixture.Surface)
	if err != nil {
		t.Fatal(err)
	}
	view := controlChild(document, "participant_view")
	entry := controlWitnessFirst(t, view["action_entries"])
	view["action_entries"] = []any{map[string]any{"action_contract_address": "action:other"}, entry}
	selection := ParticipantDecisionSelection{ActionContractAddress: fixture.Selection.ActionContract, ArgumentShapeRef: fixture.Selection.ArgumentShape}
	for _, test := range []struct {
		name, form, key string
		member          any
	}{
		{"constrained action", "constrained_form", "action_entry_id", entry["entry_id"]},
		{"open-ended proposal", "open_ended_generation", "allowed_action_contract_addresses", []any{selection.ActionContractAddress}},
	} {
		t.Run(test.name, func(t *testing.T) {
			form := map[string]any{"surface_form": test.form, test.key: test.member, "argument_shape_ref": fixture.Selection.ArgumentShape}
			candidate := maps.Clone(view)
			candidate["form"] = form
			if !surfaceAllowsSelection(candidate, selection) {
				t.Fatal("delivered form refused its own action")
			}
			form["argument_shape_ref"] = "shape:unrelated"
			if surfaceAllowsSelection(candidate, selection) {
				t.Fatal("delivered form allowed an unbound argument shape")
			}
			form["argument_shape_ref"] = fixture.Selection.ArgumentShape
			delete(form, test.key)
			if surfaceAllowsSelection(candidate, selection) {
				t.Fatal("delivered form allowed an action absent from its form")
			}
		})
	}
	view["action_entries"] = []any{}
	if surfaceAllowsSelection(view, selection) {
		t.Fatal("a form referenced an undisclosed entry")
	}
	entry["eligibility"] = "ineligible"
	view["action_entries"] = []any{entry}
	if surfaceAllowsSelection(view, selection) {
		t.Fatal("a form referenced an ineligible action")
	}
}
