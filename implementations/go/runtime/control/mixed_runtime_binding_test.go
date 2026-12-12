package control

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/result"
)

type mixedFakeBridge struct {
	backend.MixedBridge

	id int
}
type mixedFakeCoordinator struct {
	backend.MixedTimeCoordinator

	id int
}
type mixedFakeReader struct {
	backend.MixedStageReader

	id int
}
type mixedFakeDual struct {
	backend.MixedBridge
	backend.MixedStageReader
}
type mixedFakeTime struct{ backend.TimeRuntime }
type mixedFakeEvidence struct{ result.EvidenceResolver }

func mixedServiceContracts() []string {
	return []string{"backend-operation-request-v1", "backend-operation-response-v1", "backend-operation-control-v1", "backend-operation-capabilities-v1", "mixed-backend-execution-binding-v1", "mixed-backend-stage-report-v1"}
}

const mixedHandoffBindingFixture = "../../../../contracts/fixtures/control-plane/mixed-backend-execution-binding-v1/valid/mixed-handoff.json"

// mixedStagedInstallation returns the staged binding input with the published
// handoff declaration pinned to the staged profile.
func mixedStagedInstallation(t *testing.T, owner *runtimeOwner) MixedRuntimeInstallation {
	t.Helper()
	input, _ := mixedRuntimeFixtureAt(t, owner, "mixed-staged.json")
	profile, err := transportObject(json.RawMessage(input.Profile.JSON()))
	if err != nil {
		t.Fatal(err)
	}
	input.Transitions = map[string]MixedTransitionEvaluator{"evaluator:admitted": mixedEvaluatorFunc(permitMixedTransition)}
	raw, err := os.ReadFile(mixedHandoffBindingFixture)
	if err != nil {
		t.Fatal(err)
	}
	document, err := transportObject(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	document["profile_id"], document["profile_digest"] = profile["profile_id"], profile["profile_digest"]
	var declaration binding.MixedBackendExecutionBindingV1
	if err = encodeTo(document, &declaration); err != nil {
		t.Fatal(err)
	}
	subject := requireType[map[string]any](t, document["subject"])
	pin := func(identity any) MixedServiceIdentity {
		fields := requireType[map[string]any](t, identity)
		return MixedServiceIdentity{requireType[string](t, fields["service_ref"]), requireType[string](t, fields["version"]), requireType[string](t, fields["digest"])}
	}
	transfer, coordinator, reader := pin(subject["transfer"]), pin(requireType[map[string]any](t, subject["time"])["coordinator"]), pin(subject["owner_reader"])
	input.Backends = map[string]MixedBackendInstallation{requireType[string](t, document["binding_id"]): {
		Binding: declaration,
		Services: map[string]MixedBackendService{
			transfer.Reference:    {Identity: transfer, DeclaredContracts: mixedServiceContracts(), Bridge: &mixedFakeBridge{id: 1}},
			coordinator.Reference: {Identity: coordinator, DeclaredContracts: mixedServiceContracts(), Coordinator: &mixedFakeCoordinator{id: 2}},
			reader.Reference:      {Identity: reader, DeclaredContracts: mixedServiceContracts(), Reader: &mixedFakeReader{id: 3}},
		},
		Time: mixedFakeTime{}, Evidence: mixedFakeEvidence{},
	}}
	return input
}

func TestMixedRuntimeBindingAdmitsStagedProfileWithoutBackends(t *testing.T) {
	owner, _ := emptyOwner(t)
	input := mixedStagedInstallation(t, owner)
	input.Backends = nil
	if _, err := NewMixedRuntimeBinding(input); err != nil {
		t.Fatalf("staged profile without installed services: %v", err)
	}
}

func firstMixedInstallation(t *testing.T, input MixedRuntimeInstallation) (string, MixedBackendInstallation) {
	t.Helper()
	for id, value := range input.Backends {
		return id, value
	}
	t.Fatal("no installation")
	return "", MixedBackendInstallation{}
}

func mixedServiceInRole(t *testing.T, input MixedRuntimeInstallation, role string) (string, MixedBackendService) {
	t.Helper()
	_, value := firstMixedInstallation(t, input)
	for reference, item := range value.Services {
		if role == "bridge" && item.Bridge != nil || role == "coordinator" && item.Coordinator != nil || role == "reader" && item.Reader != nil {
			return reference, item
		}
	}
	t.Fatal("no service")
	return "", MixedBackendService{}
}

func TestMixedRuntimeBindingRequiresExactInstallations(t *testing.T) {
	owner, _ := emptyOwner(t)
	if _, err := NewMixedRuntimeBinding(mixedStagedInstallation(t, owner)); err != nil {
		t.Fatalf("exact handoff installation: %v", err)
	}
	installation := func(input MixedRuntimeInstallation) (string, MixedBackendInstallation) {
		return firstMixedInstallation(t, input)
	}
	service := func(input MixedRuntimeInstallation, role string) (string, MixedBackendService) {
		return mixedServiceInRole(t, input, role)
	}
	cases := map[string]func(*MixedRuntimeInstallation){
		"installation key differs from binding": func(input *MixedRuntimeInstallation) {
			id, value := installation(*input)
			input.Backends = map[string]MixedBackendInstallation{id + "-other": value}
		},
		"missing time readback": func(input *MixedRuntimeInstallation) {
			id, value := installation(*input)
			value.Time = nil
			input.Backends[id] = value
		},
		"missing evidence resolution": func(input *MixedRuntimeInstallation) {
			id, value := installation(*input)
			value.Evidence = nil
			input.Backends[id] = value
		},
		"missing pinned service": func(input *MixedRuntimeInstallation) {
			reference, _ := service(*input, "reader")
			_, value := installation(*input)
			delete(value.Services, reference)
		},
		"extra service": func(input *MixedRuntimeInstallation) {
			_, value := installation(*input)
			value.Services["reader:extra"] = MixedBackendService{Identity: MixedServiceIdentity{"reader:extra", "1", "sha256:9999999999999999999999999999999999999999999999999999999999999999"}, DeclaredContracts: mixedServiceContracts(), Reader: &mixedFakeReader{id: 9}}
		},
		"service version differs from pin": func(input *MixedRuntimeInstallation) {
			reference, item := service(*input, "coordinator")
			item.Identity.Version = "2"
			_, value := installation(*input)
			value.Services[reference] = item
		},
		"service digest differs from pin": func(input *MixedRuntimeInstallation) {
			reference, item := service(*input, "bridge")
			item.Identity.Digest = "sha256:" + "7777777777777777777777777777777777777777777777777777777777777777"
			_, value := installation(*input)
			value.Services[reference] = item
		},
		"role carries a second role": func(input *MixedRuntimeInstallation) {
			reference, item := service(*input, "reader")
			item.Bridge = &mixedFakeBridge{id: 8}
			_, value := installation(*input)
			value.Services[reference] = item
		},
		"one implementation serves two roles": func(input *MixedRuntimeInstallation) {
			shared := &mixedFakeDual{}
			bridgeRef, bridge := service(*input, "bridge")
			readerRef, reader := service(*input, "reader")
			bridge.Bridge, reader.Reader = shared, shared
			_, value := installation(*input)
			value.Services[bridgeRef], value.Services[readerRef] = bridge, reader
		},
		"service lacks mixed opt-in": func(input *MixedRuntimeInstallation) {
			reference, item := service(*input, "coordinator")
			item.DeclaredContracts = mixedServiceContracts()[:4]
			_, value := installation(*input)
			value.Services[reference] = item
		},
		"declaration names another profile": func(input *MixedRuntimeInstallation) {
			id, value := installation(*input)
			document, _ := transportObject(value.Binding)
			document["profile_digest"] = "sha256:" + "8888888888888888888888888888888888888888888888888888888888888888"
			if err := encodeTo(document, &value.Binding); err != nil {
				t.Fatal(err)
			}
			input.Backends[id] = value
		},
		"missing evaluator": func(input *MixedRuntimeInstallation) {
			input.Transitions = map[string]MixedTransitionEvaluator{}
		},
		"extra evaluator": func(input *MixedRuntimeInstallation) {
			input.Transitions["evaluator:unadmitted"] = mixedEvaluatorFunc(permitMixedTransition)
		},
		"nil evaluator": func(input *MixedRuntimeInstallation) {
			input.Transitions["evaluator:admitted"] = nil
		},
		"missing component": func(input *MixedRuntimeInstallation) {
			delete(input.Components, "emu")
		},
		"swapped components": func(input *MixedRuntimeInstallation) {
			input.Components["sim"], input.Components["emu"] = input.Components["emu"], input.Components["sim"]
		},
		"unknown plan entry": func(input *MixedRuntimeInstallation) {
			input.PlanEntryID = "trial-entry-unknown"
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) { checkMixedRuntimeBindingRequiresExactInstallations(t, owner, mutate) })
	}
}

func checkMixedRuntimeBindingRequiresExactInstallations(t *testing.T, owner *runtimeOwner, mutate func(*MixedRuntimeInstallation)) {
	t.Helper()
	input := mixedStagedInstallation(t, owner)
	mutate(&input)
	if _, err := NewMixedRuntimeBinding(input); err == nil {
		t.Fatal("inexact installation admitted")
	}
}
