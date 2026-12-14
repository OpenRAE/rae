package processor

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func TestInvocationToolRelationRetainsExactParticipantsAndInteraction(t *testing.T) {
	raw, err := os.ReadFile("testdata/invocation-tools.sdl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	source, err := sdl.Parse(raw, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := Compile(source, nil)
	if err != nil {
		t.Fatal(err)
	}
	model, err := nativeRuntimeModel(compiled.Model())
	if err != nil {
		t.Fatal(err)
	}
	policy := model.participants.specifications["participant.behavior-specification.participant-behavior"].AutonomousExecution
	if policy == nil || len(policy.InvocationToolBindings) != 1 {
		t.Fatal("expected one compiled invocation relation")
	}
	binding := policy.InvocationToolBindings[0]
	if binding.ToolAffordanceAddress != "participant.behavior-specification.participant-behavior.tool-affordance.portal-client" || binding.ActionContractAddress != "participant.action-contract.probe-customer-portal-login" {
		t.Fatalf("tool identity=%+v", binding)
	}
	if !slices.Equal(binding.ObservationBoundaryAddresses, []string{"participant.observation-boundary.participant-view"}) || !slices.Equal(binding.ParticipantAddresses, []string{"participant.behavior.participant-agent", "participant.behavior.second-agent"}) {
		t.Fatalf("tool scope=%+v", binding)
	}
	if !slices.Contains(binding.TargetAddresses, "provision.node.customer-portal.service.http") || binding.SharedTimeBound {
		t.Fatalf("tool target/time=%+v", binding)
	}
	if binding.Interaction == nil || binding.Interaction.ActionContractAddress != binding.ActionContractAddress || binding.Interaction.ParticipantImplementationRef != policy.ParticipantImplementationRef || !slices.Equal(binding.Interaction.TargetAddresses, binding.TargetAddresses) {
		t.Fatal("invocation relation lost its execution interaction")
	}
}

// Python test_tool_relation_compiles_without_autonomous_policy: the delivery
// path compiles the same relation from the specification alone.
func TestInvocationToolRelationCompilesWithoutAutonomousPolicy(t *testing.T) {
	raw, err := os.ReadFile("testdata/invocation-tools.sdl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const specification = "participant.behavior-specification.participant-behavior"
	scheduled := compileInvocationToolSource(t, raw)
	policy := scheduled.participants.specifications[specification].AutonomousExecution
	limit := int64(2)
	bindings, temporal, err := ParticipantInvocationTools(scheduled, specification, policy.ParticipantImplementationRef, &limit, 2)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := json.Marshal(policy.InvocationToolBindings)
	if err != nil || string(expected) != string(bindings) || string(temporal) != "[]" {
		t.Fatalf("shared relation differs:\n%s\n%s\n%s", expected, bindings, temporal)
	}
	start := strings.Index(string(raw), "    autonomous_execution:\n")
	end := strings.Index(string(raw[start:]), "    tool_affordances:\n")
	if start < 0 || end < 0 {
		t.Fatal("fixture lost its autonomous policy")
	}
	model := compileInvocationToolSource(t, slices.Concat(raw[:start], raw[start+end:]))
	if model.participants.specifications[specification].AutonomousExecution != nil {
		t.Fatal("autonomous policy remained")
	}
	bindings, temporal, err = ParticipantInvocationTools(model, specification, "implementations.participant-fixture", &limit, 2)
	var decoded []struct {
		ActionContractAddress string   `json:"action_contract_address"`
		TargetAddresses       []string `json:"target_addresses"`
		Interaction           struct {
			ParticipantImplementationRef string `json:"participant_implementation_ref"`
		} `json:"interaction"`
	}
	if err != nil || json.Unmarshal(bindings, &decoded) != nil || len(decoded) != 1 || string(temporal) != "[]" {
		t.Fatalf("relation without a policy: %v %s", err, bindings)
	}
	if decoded[0].ActionContractAddress != "participant.action-contract.probe-customer-portal-login" || decoded[0].Interaction.ParticipantImplementationRef != "implementations.participant-fixture" ||
		!slices.Contains(decoded[0].TargetAddresses, "provision.node.customer-portal.service.http") {
		t.Fatalf("relation=%+v", decoded[0])
	}
	for _, refused := range []struct {
		address, implementation string
		actions                 *int64
		inFlight                int64
	}{{"participant.behavior-specification.unknown", "impl", &limit, 2}, {specification, "", &limit, 2}, {specification, "impl", &limit, 0}, {specification, "impl", new(int64(1)), 2}} {
		if _, _, err = ParticipantInvocationTools(model, refused.address, refused.implementation, refused.actions, refused.inFlight); err == nil {
			t.Fatalf("invalid scope %+v compiled", refused)
		}
	}
}

func compileInvocationToolSource(t *testing.T, raw []byte) *runtimeModel {
	t.Helper()
	source, err := sdl.Parse(raw, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := Compile(source, nil)
	if err != nil {
		t.Fatal(err)
	}
	model, err := nativeRuntimeModel(compiled.Model())
	if err != nil {
		t.Fatal(err)
	}
	return model
}
