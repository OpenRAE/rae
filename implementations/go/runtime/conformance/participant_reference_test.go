package conformance

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const referenceParticipant = "participant.behavior.red-agent"

type participantIdentity struct{ operator }

func (participantIdentity) AuthorizationScopes() []string {
	return []string{"role:operator", "participant-control:" + referenceParticipant + ":controller:red"}
}
func (participantIdentity) ParticipantAudienceSubjects() []control.ParticipantAudienceBinding {
	return []control.ParticipantAudienceBinding{{ParticipantAddress: referenceParticipant, AudienceScopeRef: "audience:red"}}
}

type participantPolicyReference struct {
	policy    admission.Fragment
	subjects  []admission.Fragment
	authority []string
	gate      string
}

func (p *participantPolicyReference) Resolve(_ context.Context, intent control.CrossingIntent, _ binding.RuntimeSnapshotV1) (control.CrossingResolution, error) {
	p.subjects = append(p.subjects, intent.Subject)
	p.authority = append(p.authority, intent.AuthorityBasisRefs...)
	gate := p.gate
	if gate == "" {
		gate = "permit"
	}
	return control.CrossingResolution{Policy: p.policy, RequiredSupportLevel: "exact", ReasonCode: "action-reviewed", Gates: control.CrossingGates{ParticipantAuthority: "permit", ActionAdmission: gate, Visibility: "not-applicable", MarkingAuthorization: "permit", Declassification: "not-applicable", TransformationValidity: "permit"}}, nil
}
func (p *participantPolicyReference) ValidationContext(context.Context, binding.RuntimeSnapshotV1, string) (control.CrossingValidation, error) {
	return control.CrossingValidation{Policies: []admission.Fragment{p.policy}, KnownSubjects: p.subjects, KnownEvidenceRefs: []string{"evidence:crossing-review", "requirement:crossing-review"}, KnownAuthorityBasisRefs: p.authority}, nil
}
func referenceParticipantModel(t *testing.T) processor.RuntimeModel { //nolint:ireturn // Only an authentic compilation supplies the model.
	t.Helper()
	raw, err := os.ReadFile("../../processor/testdata/compiled-participant-reference-2.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string          `json:"name"`
		Source json.RawMessage `json:"source"`
	}
	if err = json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, row := range cases {
		if row.Name != "participant_behavior_runtime_carries_act607_authority_scope_metadata" {
			continue
		}
		scenario, parseErr := sdl.Parse(row.Source, sdl.DefaultParseOptions())
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		compiled, compileErr := processor.Compile(scenario, nil)
		if compileErr != nil {
			t.Fatal(compileErr)
		}
		return compiled.Model()
	}
	t.Fatal("independent participant scenario is absent")
	return nil
}
func referenceParticipantAction(t *testing.T) runtimecontract.ParticipantActionRequest { //nolint:ireturn // The contract owner supplies the action request.
	t.Helper()
	raw, err := os.ReadFile("../../contract/runtime/testdata/participant-binding.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Manifest  binding.ParticipantImplementationManifestV1 `json:"manifest"`
		Selection map[string]any                              `json:"selection"`
	}
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	fixture.Selection["participant_address"] = referenceParticipant
	owner, err := liveAdmission()
	if err != nil {
		t.Fatal(err)
	}
	selection, err := admission.AdmitFragment(owner, admission.ParticipantImplementationSelection, fixture.Selection, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64})
	if err != nil {
		t.Fatal(err)
	}
	request, err := runtimecontract.BindParticipantAction(runtimecontract.ParticipantActionInput{ParticipantAddress: referenceParticipant, ActionContractAddress: "participant.action-contract.scan", ObservationBoundaryAddress: "participant.observation-boundary.red-view", ActionInstanceID: "action-1", StateTransitionKind: "participant_action_admitted", ImplementationManifest: fixture.Manifest, ImplementationSelection: selection})
	if err != nil {
		t.Fatal(err)
	}
	return request
}
func participantLiveFixture(t *testing.T, gate string) (Target, PolicyCase) {
	t.Helper()
	target, options := targetFixture(t, stub.DefaultOptions())
	target.Manifest = policyTarget(t).Manifest
	participant, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	target.Components.Participant = participant
	owner, err := liveAdmission()
	if err != nil {
		t.Fatal(err)
	}
	policy, err := admission.AdmitFragment(owner, admission.CrossingPolicy, document(map[string]any{"policy_id": "policy:red", "policy_revision": "1", "policy_digest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "policy_decision_ref": "policy-decision:red", "decision_cut_ref": "policy-cut:red", "effective_order": 1, "valid_from_order": 1, "valid_until_order": 50}), ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64})
	if err != nil {
		t.Fatal(err)
	}
	options.Runtime.Participants.OutcomeModel = referenceParticipantModel(t)
	options.Runtime.CrossingPolicy = &participantPolicyReference{policy: policy, gate: gate}
	options.Runtime.FlowSink = flowReferenceResolver{}
	evidence := &control.CrossingEvidence{AudienceScopeRef: "audience:red", AuthorizationScope: "scope:red", ProvenanceRefs: []string{"provenance:crossing-review"}, EvidenceRefs: []string{"evidence:crossing-review"}, RequiredEvidenceRefs: []string{"requirement:crossing-review"}, ObjectMarkingRefs: []string{"marking:red"}, LossAndLimitations: []string{"limitation:backend-action"}}
	return target, PolicyCase{Obligation: "ingress", Feature: "participant_ingress_admission", Expectation: resultReleased, Operation: "action-ingress", Runtime: options.Runtime, Identity: participantIdentity{operator("target:stub")}, Participant: referenceParticipant, Episode: "episode:governed", Action: ActionInput{Request: referenceParticipantAction(t), Evidence: evidence, Key: "governed-action"}, ExpectAudit: true}
}

func (*participantPolicyReference) ResolveParticipantViewEvidence(context.Context, control.ViewEvidenceRequest) (control.CrossingEvidence, error) {
	return control.CrossingEvidence{}, invalid()
}
