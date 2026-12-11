package processor

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

type unavailableDecisionExposureAuthority struct {
	decisionFixtureAuthority
}

func (unavailableDecisionExposureAuthority) ResolveDecisionExposure(context.Context, DecisionExposureQuery) (DecisionExposureAuthorization, error) {
	panic("synthetic exposure provider outage")
}

func TestParticipantDecisionProjectionRefusesUnavailableOrForeignToolAuthority(t *testing.T) {
	surface, snapshot, resolver := projectedDecisionFixture(t)
	var request binding.ParticipantDecisionSurfaceV2
	if err := json.Unmarshal(rawJSON(surface), &request); err != nil {
		t.Fatal(err)
	}
	view := decisionChild(surface, "participant_view")
	assessments, _ := view["action_entries"].([]any)
	entry, _ := assessments[0].(map[string]any)
	model := decisionFixtureModel(decisionText(entry, "selection_shape_ref"))
	owner, err := processorAdmissionOwner()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ProjectParticipantDecisionSurfaceV2(t.Context(), owner, model, snapshot, request,
		unavailableDecisionExposureAuthority{decisionFixtureAuthority: resolver}); err == nil {
		t.Fatal("an unavailable exposure provider produced a decision view")
	}
	tool := model.participants.tools[decisionFixtureTool]
	tool.ParticipantRefs, tool.ParticipantAddresses = []string{"another-agent"}, []string{"participant.behavior.another-agent"}
	model.participants.tools[decisionFixtureTool] = tool
	if _, err := ProjectParticipantDecisionSurfaceV2(t.Context(), owner, model, snapshot, request, resolver); err == nil {
		t.Fatal("projection reached an affordance scoped to a different participant")
	}
	tool.ParticipantRefs, tool.ParticipantAddresses = []string{"red-agent"}, []string{decisionFixtureParticipant}
	model.participants.tools[decisionFixtureTool] = tool
	boundary := model.participants.boundaries[decisionFixtureBoundary]
	boundary.ViewRelationTimeline[0].ViewRelation[decisionFixtureTool] = "hidden"
	model.participants.boundaries[decisionFixtureBoundary] = boundary
	if _, err := ProjectParticipantDecisionSurfaceV2(t.Context(), owner, model, snapshot, request, resolver); err == nil {
		t.Fatal("projection disclosed an affordance outside its observation boundary")
	}
	boundary.ViewRelationTimeline[0].ViewRelation[decisionFixtureTool] = "observable"
	model.participants.boundaries[decisionFixtureBoundary] = boundary
	actor := model.participants.behaviors[decisionFixtureParticipant]
	actor.ActionContractAddresses = nil
	model.participants.behaviors[decisionFixtureParticipant] = actor
	if _, err := ProjectParticipantDecisionSurfaceV2(t.Context(), owner, model, snapshot, request, resolver); err == nil {
		t.Fatal("visible action and tool bypassed the participant's compiled action declarations")
	}
}
