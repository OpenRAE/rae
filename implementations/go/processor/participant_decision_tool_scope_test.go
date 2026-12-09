package processor

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestParticipantDecisionSurfaceV1RefusesScopedToolProfiles(t *testing.T) {
	request, snapshot, resolver, owner := decisionFixtureV1Projection(t)
	for _, test := range []struct {
		name                      string
		participantRefs, roleRefs []string
		participantAddresses      []string
	}{
		{name: "unscoped"},
		{name: "matching participant", participantRefs: []string{"red-agent"}, participantAddresses: []string{decisionFixtureParticipant}},
		{name: "matching role", roleRefs: []string{"red"}, participantAddresses: []string{decisionFixtureParticipant}},
		{name: "foreign role", roleRefs: []string{"blue"}, participantAddresses: []string{"participant.behavior.blue-agent"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			model := decisionFixtureModel("selection-shapes.scan.v1")
			tool := model.participants.tools[decisionFixtureTool]
			tool.ParticipantRefs, tool.ParticipantRoleRefs = test.participantRefs, test.roleRefs
			tool.ParticipantAddresses = test.participantAddresses
			model.participants.tools[decisionFixtureTool] = tool
			got, err := ProjectParticipantDecisionSurfaceV1(t.Context(), owner, model, snapshot, request, resolver)
			if test.name == "unscoped" {
				if err != nil || string(rawJSON(got)) != string(rawJSON(request)) {
					t.Fatalf("unscoped profile did not preserve the published projection: %v", err)
				}
				return
			}
			category, _ := fault.CategoryOf(err)
			if category != fault.InvalidInput || got.SurfaceId.Present() {
				t.Fatalf("scoped profile returned a v1 projection: %v", err)
			}
		})
	}
}

func TestParticipantDecisionSurfaceV2NarrowsToolProfilesByParticipant(t *testing.T) {
	for _, test := range []struct {
		name, role     string
		selected, want []string
	}{
		{"matching role", "red", []string{decisionFixtureParticipant}, []string{decisionFixtureTool}},
		{"foreign role", "blue", []string{"participant.behavior.blue-agent"}, nil},
		{"unresolved role", "red", nil, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			checkDecisionToolScope(t, test.role, test.selected, test.want)
		})
	}
}

func TestParticipantDecisionSurfaceV2PreservesViewForFullProfileSelector(t *testing.T) {
	want := []string{decisionFixtureTool}
	unscoped := checkDecisionToolScope(t, "", nil, want)
	full := checkDecisionToolScope(t, "red", []string{decisionFixtureParticipant}, want)
	unscopedView, _ := unscoped.ParticipantView.Value()
	fullView, _ := full.ParticipantView.Value()
	unscopedAssurance, _ := unscoped.Assurance.Value()
	fullAssurance, _ := full.Assurance.Value()
	digest := fieldValue(unscopedAssurance.ParticipantViewDigest)
	if digest == "" || digest != fieldValue(fullAssurance.ParticipantViewDigest) ||
		string(rawJSON(unscopedView)) != string(rawJSON(fullView)) {
		t.Fatal("a selector covering the entire profile changed the participant view or its digest")
	}
}

func TestParticipantDecisionSurfaceV2FiltersToolsBeforeVisibilityCheck(t *testing.T) {
	surface, snapshot, resolver := projectedDecisionFixture(t)
	owner, err := processorAdmissionOwner()
	if err != nil {
		t.Fatal(err)
	}
	var request binding.ParticipantDecisionSurfaceV2
	if err := json.Unmarshal(rawJSON(surface), &request); err != nil {
		t.Fatal(err)
	}
	const otherParticipant = "participant.behavior.white-agent"
	const hiddenTool = decisionFixtureSpec + ".tool-affordance.hidden-scanner"
	for _, test := range []struct {
		name, visibleOwner, hiddenOwner string
		wantProjection                  bool
	}{
		{"only the visible tool selects this participant", decisionFixtureParticipant, otherParticipant, true},
		{"only the hidden tool selects this participant", otherParticipant, decisionFixtureParticipant, false},
		{"both tools are unscoped", "", "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			view, _ := request.ParticipantView.Value()
			entries, _ := view.ActionEntries.Value()
			model := decisionFixtureModel(fieldValue(entries[0].SelectionShapeRef))
			spec := model.participants.specifications[decisionFixtureSpec]
			spec.ParticipantAddresses = append(spec.ParticipantAddresses, otherParticipant)
			spec.ToolAffordanceAddresses = append(spec.ToolAffordanceAddresses, hiddenTool)
			model.participants.specifications[decisionFixtureSpec] = spec
			model.participants.behaviors[otherParticipant] = model.participants.behaviors[decisionFixtureParticipant]
			tool := model.participants.tools[decisionFixtureTool]
			model.participants.tools[decisionFixtureTool] = scopedDecisionTool(tool, test.visibleOwner)
			model.participants.tools[hiddenTool] = scopedDecisionTool(tool, test.hiddenOwner)
			model.participants.boundaries[decisionFixtureBoundary].ViewRelationTimeline[0].ViewRelation[hiddenTool] = "hidden"
			got, err := ProjectParticipantDecisionSurfaceV2(t.Context(), owner, model, snapshot, request, resolver)
			if !test.wantProjection {
				category, _ := fault.CategoryOf(err)
				if category != fault.InvalidInput || got.ParticipantView.Present() {
					t.Fatalf("a selected hidden tool did not prevent projection: %v", err)
				}
				return
			}
			projected, _ := got.ParticipantView.Value()
			actions, _ := projected.ActionEntries.Value()
			want := []string{decisionFixtureTool}
			if err != nil || len(actions) != 1 || !slices.Equal(fieldValue(projected.AffordanceRefs), want) ||
				!slices.Equal(fieldValue(actions[0].AffordanceRefs), want) {
				t.Fatalf("foreign hidden tool changed the expected action and tool: %v", err)
			}
		})
	}
}

func scopedDecisionTool(tool participantTool, participant string) participantTool {
	if participant != "" {
		tool.ParticipantRefs = []string{participant}
		tool.ParticipantAddresses = []string{participant}
	}
	return tool
}

func checkDecisionToolScope(t *testing.T, role string, selected, want []string) binding.ParticipantDecisionSurfaceV2 {
	t.Helper()
	surface, snapshot, resolver := projectedDecisionFixture(t)
	view := decisionChild(surface, "participant_view")
	entries, _ := view["action_entries"].([]any)
	entry, _ := entries[0].(map[string]any)
	model := decisionFixtureModel(decisionText(entry, "selection_shape_ref"))
	tool := model.participants.tools[decisionFixtureTool]
	if role != "" {
		tool.ParticipantRoleRefs, tool.ParticipantAddresses = []string{role}, selected
	}
	model.participants.tools[decisionFixtureTool] = tool
	if len(want) == 0 {
		removeDecisionToolExposure(surface)
	}
	owner, err := processorAdmissionOwner()
	if err != nil {
		t.Fatal(err)
	}
	var request binding.ParticipantDecisionSurfaceV2
	if decodeErr := json.Unmarshal(rawJSON(surface), &request); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	got, err := ProjectParticipantDecisionSurfaceV2(t.Context(), owner, model, snapshot, request, resolver)
	if err != nil {
		t.Fatal(err)
	}
	projected, _ := got.ParticipantView.Value()
	actions, _ := projected.ActionEntries.Value()
	affordances, _ := projected.AffordanceRefs.Value()
	if len(actions) != 1 || fieldValue(actions[0].ActionContractAddress) != decisionFixtureAction ||
		!slices.Equal(affordances, want) || !slices.Equal(fieldValue(actions[0].AffordanceRefs), want) {
		t.Fatalf("projection returned %v with %v surface affordances", actions, affordances)
	}
	return got
}

func removeDecisionToolExposure(surface map[string]any) {
	assurance := decisionChild(surface, "assurance")
	bindings, _ := assurance["exposure_bindings"].([]any)
	assurance["exposure_bindings"] = slices.DeleteFunc(bindings, func(raw any) bool {
		row, _ := raw.(map[string]any)
		return decisionText(row, "item_ref") == decisionFixtureTool
	})
}

func TestParticipantDecisionProjectionSharesOneAffordanceAcrossActions(t *testing.T) {
	request, snapshot, _, _ := decisionFixtureV1Projection(t)
	model := decisionFixtureModel("selection-shapes.scan.v1")
	additionalAction := "participant.action-contract.scan-again"
	actor := model.participants.behaviors[decisionFixtureParticipant]
	actor.ActionContractAddresses = append(actor.ActionContractAddresses, additionalAction)
	model.participants.behaviors[decisionFixtureParticipant] = actor
	spec := model.participants.specifications[decisionFixtureSpec]
	spec.ActionContractAddresses = append(spec.ActionContractAddresses, additionalAction)
	model.participants.specifications[decisionFixtureSpec] = spec
	model.participants.actions[additionalAction] = model.participants.actions[decisionFixtureAction]
	tool := model.participants.tools[decisionFixtureTool]
	tool.ActionContractAddresses = append(tool.ActionContractAddresses, additionalAction)
	model.participants.tools[decisionFixtureTool] = tool
	boundary := model.participants.boundaries[decisionFixtureBoundary]
	boundary.ViewRelationTimeline[0].ViewRelation[additionalAction] = "observable"

	projection, err := prepareDecisionProjection(snapshot, request, false)
	if err != nil {
		t.Fatal(err)
	}
	authority, err := projection.authority(model, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	input, _ := projection.view["action_entries"].([]any)
	entry, _ := input[0].(map[string]any)
	second := maps.Clone(entry)
	second["entry_id"], second["action_contract_address"] = additionalAction, additionalAction
	projection.view["action_entries"] = append(input, second)
	decisionChild(projection.view, "form")["candidate_entry_ids"] = []any{entry["entry_id"], additionalAction}

	entries, affordances, err := projection.projectActions(authority, map[string]bool{})
	want := []string{decisionFixtureTool}
	if err != nil || len(entries) != 2 || !slices.Equal(affordances, want) {
		t.Fatalf("projection returned %d entries and affordances %v: %v", len(entries), affordances, err)
	}
	for _, entry := range entries {
		row, _ := entry.(map[string]any)
		refs, _ := row["affordance_refs"].([]string)
		if !slices.Equal(refs, want) {
			t.Fatalf("action %q lost its affordance: %v", row["action_contract_address"], refs)
		}
	}
}
