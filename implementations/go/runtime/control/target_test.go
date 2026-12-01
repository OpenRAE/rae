package control

import (
	"context"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

func TestRuntimeTargetRejectsComponentsThatDisagreeWithTheManifest(t *testing.T) {
	var manifest binding.BackendManifestV2
	readMaterializationFixture(t, "../../../../contracts/fixtures/backend-manifest/backend-manifest-v2/valid/operation-supervision.json", &manifest)
	components := supervisedTargetComponents(t)
	if _, err := NewTarget(manifest, components); err != nil {
		t.Fatalf("matching supervised target was refused: %v", err)
	}
	for _, row := range []struct {
		name   string
		change func(*Components)
	}{
		{"missing provisioner", func(value *Components) { value.Provisioner = nil }},
		{"missing orchestrator", func(value *Components) { value.Orchestrator = nil }},
		{"missing evaluator", func(value *Components) { value.Evaluator = nil }},
		{"missing participant runtime", func(value *Components) { value.Participant = nil }},
		{"unadvertised time runtime", func(value *Components) { value.Time = testTimeRuntime{} }},
		{"typed nil operation provider", func(value *Components) { value.Operations = (*providerExecutionTestBackend)(nil) }},
	} {
		t.Run(row.name, func(t *testing.T) {
			candidate := components
			row.change(&candidate)
			target, err := NewTarget(manifest, candidate)
			if category, _ := fault.CategoryOf(err); category != fault.InvalidInput || target != nil {
				t.Fatalf("incompatible target was admitted: %v", err)
			}
		})
	}
}

type targetInventoryProvisioner struct{ backend.Provisioner }

func (targetInventoryProvisioner) RefreshInventory(context.Context, binding.ProvisioningPlanV1, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{}, invalidCommand()
}

func TestRuntimeTargetInventoryRequiresItsAttestationContract(t *testing.T) {
	var manifest binding.BackendManifestV2
	readMaterializationFixture(t, "../../../../contracts/fixtures/backend-manifest/backend-manifest-v2/valid/operation-supervision.json", &manifest)
	components := supervisedTargetComponents(t)
	versions, _ := manifest.SupportedContractVersions.Value()
	for _, row := range []struct {
		name                string
		attestation, report bool
	}{
		{"complete inventory authority", true, true},
		{"missing attestation contract", false, true},
		{"missing inventory reporter", true, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			targetManifest := manifest
			contracts := slices.Concat(versions, []string{materializationInventoryContract})
			if row.attestation {
				contracts = append(contracts, materializationAttestationContract)
			}
			if err := setField(&targetManifest.SupportedContractVersions, contracts); err != nil {
				t.Fatal(err)
			}
			candidate := components
			if row.report {
				candidate.Provisioner = targetInventoryProvisioner{components.Provisioner}
			}
			target, err := NewTarget(targetManifest, candidate)
			want := row.attestation && row.report
			if (err == nil) != want || (target != nil) != want {
				t.Fatalf("inventory target admitted=%t, want %t: %v", target != nil, want, err)
			}
		})
	}
}

func TestRuntimeTargetAdmitsOnlyAdvertisedRecoveryObservers(t *testing.T) {
	var manifest binding.BackendManifestV2
	readMaterializationFixture(t, "../../../../contracts/fixtures/backend-manifest/backend-manifest-v2/valid/operation-supervision.json", &manifest)
	components := supervisedTargetComponents(t)
	observer := recoveryObserver(func(context.Context, runtimecontract.RecoveryObservationRequest) (runtimecontract.RecoveryObservationResult, error) {
		return runtimecontract.RecoveryObservationResult{}, invalidCommand()
	})
	for _, row := range []struct {
		name     string
		kinds    []string
		observer recoveryObserver
		want     bool
	}{
		{"advertised recovery observer", []string{provisioningDomain, "evaluation"}, observer, true},
		{"missing advertised observer", []string{provisioningDomain}, nil, false},
		{"unadvertised observer", nil, observer, false},
		{"empty operation kinds", []string{}, observer, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			candidate := manifestWithRecoveryObservation(t, manifest, row.kinds)
			target, err := NewTargetWithOptions(candidate, components, TargetOptions{RecoveryObserver: row.observer})
			if (err == nil) != row.want || (target != nil) != row.want {
				t.Fatalf("recovery target admitted=%t, want %t: %v", target != nil, row.want, err)
			}
			expectedKinds := slices.Sorted(slices.Values(row.kinds))
			if admitted, ok := target.(*runtimeTarget); ok && !slices.Equal(admitted.recoveryKinds, expectedKinds) {
				t.Fatalf("runtime retained recovery kinds %v, want %v", admitted.recoveryKinds, expectedKinds)
			}
		})
	}
}

func manifestWithRecoveryObservation(t *testing.T, manifest binding.BackendManifestV2, kinds []string) binding.BackendManifestV2 {
	t.Helper()
	if kinds == nil {
		return manifest
	}
	capabilities, _ := manifest.Capabilities.Value()
	if err := setField(&capabilities.RecoveryObservation, map[string]any{
		"name": "fixture-recovery", "supported_operation_kinds": kinds,
	}); err != nil {
		t.Fatal(err)
	}
	if err := setField(&manifest.Capabilities, capabilities); err != nil {
		t.Fatal(err)
	}
	return manifest
}

func supervisedTargetComponents(t *testing.T) Components {
	t.Helper()
	provisioner, err := stub.NewProvisioner()
	if err != nil {
		t.Fatal(err)
	}
	orchestrator, err := stub.NewOrchestrator()
	if err != nil {
		t.Fatal(err)
	}
	evaluator, err := stub.NewEvaluator()
	if err != nil {
		t.Fatal(err)
	}
	participant, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	return Components{Provisioner: provisioner, Orchestrator: orchestrator, Evaluator: evaluator,
		Participant: participant, Operations: &providerExecutionTestBackend{}}
}

func TestRuntimeTargetOwnsTheManifestItReturns(t *testing.T) {
	var manifest binding.BackendManifestV2
	readMaterializationFixture(t, "../../../../contracts/fixtures/backend-manifest/backend-manifest-v2/valid/operation-supervision.json", &manifest)
	target, err := NewTarget(manifest, supervisedTargetComponents(t))
	if err != nil {
		t.Fatal(err)
	}
	first := target.Manifest()
	versions, _ := first.SupportedContractVersions.Value()
	original := versions[0]
	source, _ := manifest.SupportedContractVersions.Value()
	source[0], versions[0] = "caller-change", "returned-change"
	retained, _ := target.Manifest().SupportedContractVersions.Value()
	if retained[0] != original {
		t.Fatal("target manifest changed after admission")
	}
}
