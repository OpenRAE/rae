package admission

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestNativePlanCommitmentPreservesOpaqueNulls(t *testing.T) {
	raw, err := os.ReadFile("../../runtime/conformance/testdata/materialization-live-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Plan map[string]any `json:"plan"`
	}
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	operation := object(array(reference.Plan["operations"])[0])
	object(operation["payload"])["private-null"] = nil
	owner := boundTestOwner(t)
	projected, err := nativePlanCommitmentProjection(owner, termProvisioningPlanV1, reference.Plan)
	if err != nil {
		t.Fatal(err)
	}
	payload := object(at(array(at(projected, "operations"))[0], "payload"))
	if child, present := payload["private-null"]; !present || child != nil {
		t.Fatal("native model omissions erased an opaque payload null")
	}
}

func TestAugmentationBindingUsesTheSameIndependentNativeCommitments(t *testing.T) {
	raw, err := os.ReadFile("../../runtime/conformance/testdata/materialization-live-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Plan         json.RawMessage           `json:"plan"`
		Manifest     binding.BackendManifestV2 `json:"manifest"`
		Previous     binding.RuntimeSnapshotV1 `json:"predecessor"`
		Materialized struct {
			Document map[string]any `json:"document"`
		} `json:"materialized"`
	}
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	owner := boundTestOwner(t)
	normalized, err := NormalizeBackendManifest(owner, reference.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	target, err := materializationJSON(augmentationJSON(normalized))
	if err != nil {
		t.Fatal(err)
	}
	provenance := at(reference.Materialized.Document, "materialization_provenance")
	commitment, err := jsonDigest(map[string]any{termProfile: termBackendAugmentationScopeV1, termPlan: at(provenance, "plan_digest"), termPredecessor: at(provenance, "predecessor_digest"), termManifest: target})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := owner.low.Defaulted(termProvisioningPlanV1, reference.Plan, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64})
	if err != nil {
		t.Fatal(err)
	}
	if err = augmentationBinding(owner, map[string]any{"binding_digest": commitment}, plan, termProvisioningPlanV1, reference.Manifest, reference.Previous); err != nil {
		t.Fatal("augmentation and materialization disagreed on the native source commitments")
	}
}

func TestMaterializationPredecessorKeepsExplicitOwnerState(t *testing.T) {
	owner := boundTestOwner(t)
	for _, raw := range []string{`{}`, `{"metadata":{}}`, `{"entries":null}`, `{"entries":[]}`} {
		if _, err := owner.materializationPredecessor([]byte(raw)); err == nil {
			t.Fatal("missing owner state was reconstructed from defaults")
		}
	}
	if _, err := owner.materializationPredecessor([]byte(`{"entries":{}}`)); err != nil {
		t.Fatal("explicit empty state lost supported optional defaults:", err)
	}
}
