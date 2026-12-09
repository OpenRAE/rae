package control

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const foreignProfileTool = "participant.behavior-specification.red-scan-behavior.tool-affordance.foreign-scanner"

func TestRuntimeParticipantSelectionPreservesActionWithoutAnotherParticipantsTool(t *testing.T) {
	withForeignTool := observeSelectionWithForeignTool(t, true)
	withoutForeignTool := observeSelectionWithForeignTool(t, false)
	if !sameWire(withForeignTool, withoutForeignTool) {
		t.Fatal("the foreign tool changed the admitted participant action history")
	}
}

func observeSelectionWithForeignTool(t *testing.T, includeTool bool) json.RawMessage {
	t.Helper()
	fixture, identity, backend := prepareToolProfileSelection(t, includeTool, true)
	revision := fixture.store.snapshot.Revision
	receipt, err := fixture.service.AdmitSelection(t.Context(), identity, fixture.request)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernedCut(t, backend, receipt, "", stateSucceeded, 1, revision+2)
	histories, _ := fixture.store.snapshot.Snapshot.ParticipantBehaviorHistory.Value()
	history := histories[governedTestParticipant]
	if len(history) != 3 || fixture.resolver.calls != 1 {
		t.Fatalf("the selection retained %d events and used %d authority calls", len(history), fixture.resolver.calls)
	}
	return marshalControlWitness(history)
}

func TestRuntimeParticipantSelectionRefusesVisibleUndeclaredAction(t *testing.T) {
	fixture, identity, backend := prepareToolProfileSelection(t, true, false)
	before, records, audit := fixture.store.snapshot, len(fixture.store.records), len(fixture.store.events)
	receipt, err := fixture.service.AdmitSelection(t.Context(), identity, fixture.request)
	if !errors.Is(err, provider.ErrConflict) || receipt.OperationId.Present() || fixture.resolver.calls != 1 || backend.calls != 0 {
		t.Fatalf("visible undeclared action reached the backend or refused before resolving the live selection: %v", err)
	}
	if !sameWire(fixture.store.snapshot, before) || len(fixture.store.records) != records || len(fixture.store.events) != audit {
		t.Fatal("the undeclared action changed persisted evidence")
	}
}

func TestRuntimeParticipantSelectionRefusesAnotherScopedParticipantsViewDigest(t *testing.T) {
	fixture, identity, backend := prepareToolProfileSelection(t, true, true)
	surface, err := transportObject(fixture.request.Surface)
	if err != nil {
		t.Fatal(err)
	}
	view := controlChild(surface, "participant_view")
	view[keyParticipantAddress] = "participant.behavior.blue-agent"
	view["affordance_refs"] = []any{foreignProfileTool}
	entry := controlWitnessFirst(t, view["action_entries"])
	entry["affordance_refs"] = []any{foreignProfileTool}
	foreignDigest, err := commitmentOf(view)
	if err != nil || foreignDigest == fixture.request.Selection.ParticipantViewDigest {
		t.Fatalf("other participant's view digest = %q: %v", foreignDigest, err)
	}
	request := fixture.request
	request.Selection.ParticipantViewDigest = foreignDigest
	before, records, audit := fixture.store.snapshot, len(fixture.store.records), len(fixture.store.events)
	receipt, err := fixture.service.AdmitSelection(t.Context(), identity, request)
	refusal, classified := errors.AsType[*fault.Error](err)
	if !classified || refusal.Category() != fault.Conflict || refusal.Code() != "runtime-participant-decision-selection-invalid" ||
		receipt.OperationId.Present() || fixture.resolver.calls != 0 || backend.calls != 0 {
		t.Fatalf("selection with a foreign view digest reached authority resolution or dispatch: %v", err)
	}
	if !sameWire(fixture.store.snapshot, before) || len(fixture.store.records) != records || len(fixture.store.events) != audit {
		t.Fatal("selection with a foreign view digest changed persisted evidence")
	}
}

func prepareToolProfileSelection(t *testing.T, includeTool, declared bool) (referenceSelectionFixture, admissionBoundaryIdentity, *governedTestBackend) {
	t.Helper()
	fixture := prepareReferenceSelection(t, "agent")
	owner := fixture.owner
	owner.participantModel = compiledParticipantFixture(t, "compiled-participant-reference-2.json", "participant_behavior_runtime_carries_act607_authority_scope_metadata", func(source map[string]any) {
		configureToolProfileSelection(source, includeTool, declared)
	})
	owner.target.manifest = crossingManifest(t, "participant_ingress_admission")
	owner.crossing = &governedTestPolicy{policy: transformationTestPolicy(t, owner)}
	backend := &governedTestBackend{ParticipantRuntime: owner.target.components.Participant, store: fixture.store}
	owner.target.components.Participant = backend
	shape, hasTool := compiledToolSelectionCoordinates(t, owner, fixture.request.Selection.ActionContractAddress)
	if hasTool != includeTool {
		t.Fatal("compiled model did not match the other participant's tool variant")
	}
	bindToolSelectionSurface(t, &fixture, shape)
	assurance, _ := fixture.request.Surface.Assurance.Value()
	audience, _ := assurance.AudienceScopeRef.Value()
	fixture.request.Evidence = &CrossingEvidence{AudienceScopeRef: audience, AuthorizationScope: "scope:red",
		ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"},
		RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:red"},
		LossAndLimitations: []string{"limitation:governed-selection"}}
	identity := admissionBoundaryIdentity{startupIdentity: fixture.identity.startupIdentity, scopes: fixture.identity.AuthorizationScopes(),
		audiences: []ParticipantAudienceBinding{{governedTestParticipant, audience}}}
	return fixture, identity, backend
}

func configureToolProfileSelection(source map[string]any, includeTool, declared bool) {
	agents := controlChild(source, "agents")
	red := controlChild(agents, "red-agent")
	agents["blue-agent"] = maps.Clone(red)
	if !declared {
		red["actions"] = []any{}
	}
	spec := controlChild(controlChild(source, "behavior_specifications"), "red-scan-behavior")
	spec["participant_refs"] = []any{"red-agent", "blue-agent"}
	if includeTool {
		boundary := controlChild(controlChild(source, "observation_boundaries"), "red-view")
		const toolRef = "behavior_specifications.red-scan-behavior.tool_affordances.foreign-scanner"
		boundary["observable_refs"] = []any{toolRef}
		boundary["view_rules"] = []any{map[string]any{
			"information_ref": toolRef, "boundary_class": "observable_resource",
			"disposition": "observable", "visibility_basis": "tool applies only to the other participant",
		}}
		spec["tool_affordances"] = map[string]any{"foreign-scanner": map[string]any{
			"tool_ref": "docs", "participant_refs": []any{"blue-agent"}, "action_contract_refs": []any{"scan"},
			"observation_boundary_refs": []any{"red-view"},
		}}
	}
}

func compiledToolSelectionCoordinates(t *testing.T, owner *runtimeOwner, action string) (string, bool) {
	t.Helper()
	var shape string
	var hasTool bool
	for _, resource := range owner.participantModel.View().ParticipantResources {
		switch resource.Address {
		case action:
			compiled, err := transportObject(json.RawMessage(resource.Payload.JSON()))
			if err != nil {
				t.Fatal(err)
			}
			shape = controlText(compiled, "argument_shape_ref")
		case foreignProfileTool:
			compiled, err := transportObject(json.RawMessage(resource.Payload.JSON()))
			if err != nil || !slices.Equal(controlList(compiled["participant_addresses"]), []any{"participant.behavior.blue-agent"}) ||
				!slices.Equal(controlList(compiled["action_contract_addresses"]), []any{action}) {
				t.Fatalf("the compiled foreign tool did not bind the intended participant and action: %v", err)
			}
			hasTool = true
		}
	}
	if shape == "" {
		t.Fatal("compiled model lacks the offered action shape")
	}
	return shape, hasTool
}

func bindToolSelectionSurface(t *testing.T, fixture *referenceSelectionFixture, shape string) {
	t.Helper()
	output, err := transportObject(fixture.request.Surface)
	if err != nil {
		t.Fatal(err)
	}
	view := controlChild(output, "participant_view")
	entry := controlWitnessFirst(t, view["action_entries"])
	tools := controlList(view["affordance_refs"])
	view["affordance_refs"], entry["affordance_refs"], entry["selection_shape_ref"] = []any{}, []any{}, shape
	assurance := controlChild(output, "assurance")
	assurance["behavior_specification_address"] = "participant.behavior-specification.red-scan-behavior"
	assurance["exposure_bindings"] = slices.DeleteFunc(controlList(assurance["exposure_bindings"]), func(raw any) bool {
		binding, _ := raw.(map[string]any)
		return slices.Contains(tools, binding["item_ref"])
	})
	digest, err := commitmentOf(view)
	if err != nil {
		t.Fatal(err)
	}
	assurance["participant_view_digest"], controlChild(output, "delivery")["participant_view_digest"] = digest, digest
	if encodeErr := encodeTo(output, &fixture.request.Surface); encodeErr != nil {
		t.Fatal(encodeErr)
	}
	fixture.request.Selection.ArgumentShapeRef, fixture.request.Selection.ParticipantViewDigest = shape, digest
	selection, _ := fixture.resolver.selection.Document().(map[string]any)
	selection["argument_shape_ref"] = shape
	fixture.resolver.selection, err = admission.AdmitFragment(fixture.owner.validator, admission.ValidatedActionSelection, selection, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
}
