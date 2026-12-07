package realization

import (
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/base/softwareversion"
)

func TestRealizationResolutionRequiresSupportedVersionSemantics(t *testing.T) {
	relation, err := softwareversion.Installed("numeric-triplet")
	requireNoError(t, err)
	owner, err := realizationOwner()
	requireNoError(t, err)
	manifest := fixtureManifest(t)
	for _, row := range []struct {
		name, revision, want string
	}{
		{"uninstalled relation", "future", "realization.unsupported-version-relation"},
		{"installed relation without backend support", relation.Revision, "realization.unsupported-constraint-requirement"},
	} {
		t.Run(row.name, func(t *testing.T) {
			domain := map[string]any{"kind": "domain", "domain": map[string]any{"kind": "version", "lower": "1.0.0", "relation": map[string]any{
				"authority": relation.Authority, "contract_id": relation.ID, "revision": row.revision, "digest": relation.Digest,
			}}}
			document := map[string]any{
				"semantic_profile": "test/v1",
				"default_closure":  map[string]any{"posture": "open", "universe": "software", "profile": "test/v1"},
				"root":             map[string]any{"kind": "literal", "value": "unchanged"},
				"definitions":      map[string]any{"nested": map[string]any{"kind": "recursive-record", "fields": map[string]any{"version": domain}}},
			}
			constraint, err := admission.AdmitFragment(owner, admission.RealizationConstraint, document, ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64})
			requireNoError(t, err)
			requirement := exactRequirement("provision.node.server", "nodes.server.runtime.environment", "runtime-environment", "author-declared", "#/nodes/server/runtime/environment")
			requirement.Constraint = constraint
			requirement.ConstraintBinding = "sha256:" + strings.Repeat("a", 64)
			result, err := Resolve([]Requirement{requirement}, nil, ResolveOptions{Manifest: manifest})
			requireNoError(t, err)
			if code := result.Diagnostics; len(code) != 1 || code[0].Code != row.want {
				t.Fatalf("wanted %s, got %+v", row.want, code)
			}
		})
	}
}

func TestArtifactSupportRejectsUnboundAdmissionInputs(t *testing.T) {
	requirement, target, facts, _ := artifactTestFixture(t)
	for _, row := range []struct {
		name   string
		mutate func(*Requirement, *binding.BackendManifestV2, []ArtifactAvailability)
	}{
		{"target without identity", func(_ *Requirement, manifest *binding.BackendManifestV2, _ []ArtifactAvailability) {
			manifest.Identity = binding.BackendManifestV2{}.Identity
		}},
		{"unknown requirement address", func(requirement *Requirement, _ *binding.BackendManifestV2, _ []ArtifactAvailability) {
			requirement.Address = "invalid address"
		}},
		{"invalid artifact contract", func(requirement *Requirement, _ *binding.BackendManifestV2, _ []ArtifactAvailability) {
			requirement.ArtifactRequirement = &binding.ArtifactRequirementV1{}
		}},
		{"duplicate evidence", func(_ *Requirement, _ *binding.BackendManifestV2, facts []ArtifactAvailability) {
			facts[0].VerifiedProvenanceRefs = []string{"same", "same"}
		}},
		{"unbounded evidence claims", func(_ *Requirement, _ *binding.BackendManifestV2, facts []ArtifactAvailability) {
			facts[0].VerifiedProvenanceRefs = make([]string, 16385)
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			input, manifest, availability := requirement, target, slices.Clone(facts)
			row.mutate(&input, &manifest, availability)
			result, err := ArtifactSupport([]Requirement{input}, manifest, availability)
			if err == nil || len(result) != 0 {
				t.Fatal("unsupported artifact inputs produced partial findings")
			}
		})
	}
}
