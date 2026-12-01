package control

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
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
