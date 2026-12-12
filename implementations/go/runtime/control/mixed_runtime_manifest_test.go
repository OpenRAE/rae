package control

import (
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

// mixedManifestTarget seals a target the way NewTarget does: from the normalized manifest.
//
//nolint:ireturn // The runtime target type is sealed.
func mixedManifestTarget(t *testing.T, owner *runtimeOwner, manifest binding.BackendManifestV2) Target {
	t.Helper()
	normalized, err := admission.NormalizeBackendManifest(owner.validator, manifest)
	if err != nil {
		t.Fatal(err)
	}
	identity, _ := normalized.Identity.Value()
	name, _ := identity.Name.Value()
	return &runtimeTarget{manifest: normalized, name: name}
}

// mixedManifestInstallation is the staged profile with its evaluator and no backend services.
func mixedManifestInstallation(t *testing.T, owner *runtimeOwner) MixedRuntimeInstallation {
	t.Helper()
	input := mixedStagedInstallation(t, owner)
	input.Backends = nil
	return input
}

func editMixedManifest(t *testing.T, manifest binding.BackendManifestV2, edit func(map[string]any)) binding.BackendManifestV2 {
	t.Helper()
	document, err := transportObject(manifest)
	if err != nil {
		t.Fatal(err)
	}
	edit(document)
	var out binding.BackendManifestV2
	if err = encodeTo(document, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMixedRuntimeBindingComparesContractForms(t *testing.T) {
	owner, _ := emptyOwner(t)
	base := mixedManifestInstallation(t, owner)
	admitted := base.Manifests["sim"]
	normalized, err := admission.NormalizeBackendManifest(owner.validator, admitted)
	if err != nil {
		t.Fatal(err)
	}
	if sameWire(normalized, admitted) {
		t.Fatal("the fixture must hold the admitted contract in another representation")
	}
	if _, err = NewMixedRuntimeBinding(base); err != nil {
		t.Fatalf("a target that carries the admitted contract: %v", err)
	}
	narrower := editMixedManifest(t, admitted, func(document map[string]any) {
		versions, _ := document["supported_contract_versions"].([]any)
		document["supported_contract_versions"] = slices.DeleteFunc(slices.Clone(versions), func(value any) bool { return value == "operation-status-v1" })
	})
	otherEnvelope := editMixedManifest(t, admitted, func(document map[string]any) {
		envelope, _ := document["realization_envelope"].(map[string]any)
		envelope["configuration_digest"] = "sha256:" + string(slices.Repeat([]byte("d"), 64))
	})
	for _, row := range []struct {
		name   string
		change func(*MixedRuntimeInstallation)
	}{
		{"target with another contract", func(input *MixedRuntimeInstallation) {
			input.Components["sim"] = mixedManifestTarget(t, owner, narrower)
		}},
		{"target with another envelope", func(input *MixedRuntimeInstallation) {
			input.Components["sim"] = mixedManifestTarget(t, owner, otherEnvelope)
		}},
		{"admitted manifest that differs from its reference", func(input *MixedRuntimeInstallation) {
			input.Manifests["sim"] = narrower
			input.Components["sim"] = mixedManifestTarget(t, owner, narrower)
		}},
		{"missing admitted manifest", func(input *MixedRuntimeInstallation) {
			delete(input.Manifests, "sim")
		}},
		{"admitted manifest for an unknown component", func(input *MixedRuntimeInstallation) {
			input.Manifests["other"] = admitted
		}},
		{"admitted manifest outside its contract", func(input *MixedRuntimeInstallation) {
			input.Manifests["sim"] = editMixedManifest(t, admitted, func(document map[string]any) { document["schema_version"] = "backend-manifest/v9" })
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			input := mixedManifestInstallation(t, owner)
			row.change(&input)
			if _, err := NewMixedRuntimeBinding(input); err == nil {
				t.Fatal("binding accepted a target without the admitted contract")
			}
		})
	}
}
