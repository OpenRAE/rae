package control

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
)

type unavailableAugmentationFixture struct {
	backend.Provisioner

	previews int
}

func (fixture *unavailableAugmentationFixture) PrepareAugmentation(context.Context, validation.Value, binding.RuntimeSnapshotV1) (binding.BackendAugmentationScopeV1, error) {
	fixture.previews++
	return binding.BackendAugmentationScopeV1{}, errors.New("augmentation authority unavailable")
}

func TestRuntimeRunChecksAugmentationBeforeClaimingAProvisioningOperation(t *testing.T) {
	const source = `name: materialization-fixture
augmentation_scope: {default: closed}
nodes: {host: {type: compute}}
`
	preparer := &unavailableAugmentationFixture{}
	owner, store, plan := plannerRuntimeConfigured(t, source, func(manifest *binding.BackendManifestV2, components *Components, options *planning.Options) {
		options.Scope = &planning.Scope{RunID: new("default")}
		versions, _ := manifest.SupportedContractVersions.Value()
		if err := setField(&manifest.SupportedContractVersions,
			slices.Concat(versions, []string{augmentationContract, materializationAttestationContract})); err != nil {
			t.Fatal(err)
		}
		preparer.Provisioner, components.Provisioner = components.Provisioner, preparer
	})
	owner.materialization = materializationOwner{compiler: augmentationCompilerFixture{}, archive: &materializationArchiveFixture{}}
	actor := startupIdentity("operator")
	revision := store.snapshot.Revision
	decisions := len(store.decisions)
	_, err := owner.advancePlan(t.Context(), actor, plan, "withhold-preview")
	if err == nil || preparer.previews != 1 || store.snapshot.Revision != revision ||
		len(store.records) != 0 || len(store.decisions) != decisions {
		t.Fatalf("run claimed or dispatched without its augmentation preview after %d requests: %v", preparer.previews, err)
	}
}
