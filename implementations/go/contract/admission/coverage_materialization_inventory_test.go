package admission

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

type unavailableMaterializationInventory struct {
	MaterializationInventoryContext
}

func (unavailableMaterializationInventory) MaterializationExecutionSnapshot() MaterializationExecutionSnapshot {
	panic("private owner failure")
}

func TestMaterializationInventoryFailsClosedWhenContextIsUnavailable(t *testing.T) {
	owner := boundTestOwner(t)
	fixture := materializationInventoryCases(t)[1]
	context := materializationInventoryTestFixture(t, owner, fixture)
	invocation := validation.Invocation{Instance: inventoryReport(t, fixture.Current.FullDocument)}
	for _, input := range []MaterializationInventoryContext{nil, unavailableMaterializationInventory{context}} {
		admitted, report, err := AdmitRuntimeDescendantInventory(owner, input)
		if err == nil || admitted.Entries.Present() || report.AttemptId.Present() || strings.Contains(err.Error(), "private owner") {
			t.Fatalf("unavailable context yielded trusted output: %v", err)
		}
		invocation.Context = input
		if err = owner.materializationDescendants(invocation); err == nil || strings.Contains(err.Error(), "private owner") {
			t.Fatalf("unavailable contextual validation yielded %v", err)
		}
	}
}

func TestMaterializationInventoryValidatesCandidateAgainstTrustedCompilation(t *testing.T) {
	owner := boundTestOwner(t)
	fixture := materializationInventoryCases(t)[1]
	context := materializationInventoryTestFixture(t, owner, fixture)
	invocation := validation.Invocation{Context: context, Instance: inventoryReport(t, fixture.Current.FullDocument)}
	requireNoError(t, owner.materializationDescendants(invocation))
	invocation.Instance = []any{}
	if err := owner.materializationDescendants(invocation); err == nil {
		t.Fatal("invalid inventory candidate was admitted")
	}
	candidate := inventoryReport(t, fixture.Current.FullDocument)
	candidate["sequence"] = json.Number("3")
	invocation.Instance = candidate
	if err := owner.materializationDescendants(invocation); err == nil {
		t.Fatal("sequence claimed by candidate replaced the trusted compilation")
	}
	context.snapshot.Plan = validation.Value{}
	if err := owner.materializationDescendants(invocation); err == nil {
		t.Fatal("report was admitted without its bound plan")
	}
}

func TestMaterializationInventoryRefusesChangedLineageAndExecution(t *testing.T) {
	owner := boundTestOwner(t)
	fixture := materializationInventoryCases(t)[1]
	for _, test := range []struct {
		name   string
		mutate func(*testing.T, *materializationInventoryTestContext)
	}{
		{"producer substitution", inventoryCompilationChange(func(document map[string]any) {
			object(at(document, "materialization_provenance", "producer"))["manifest_digest"] = digest.SHA256([]byte("other producer"))
		})},
		{"origin omission", inventoryCompilationChange(func(document map[string]any) {
			object(at(document, "materialization_provenance"))["origins"] = []any{}
		})},
		{"lineage rollback", inventoryCompilationChange(func(document map[string]any) {
			object(at(document, "materialization_provenance", "inventory"))["sequence"] = jsonOne
		})},
		{"resource omission", func(_ *testing.T, context *materializationInventoryTestContext) {
			context.current.Resources = context.current.Resources[:len(context.current.Resources)-1]
		}},
		{"missing collection authority", func(_ *testing.T, context *materializationInventoryTestContext) {
			context.original.NodeCollection = nil
		}},
		{"missing target envelope", func(_ *testing.T, context *materializationInventoryTestContext) {
			context.envelope = validation.Value{}
		}},
		{"changed augmentation authority", inventoryCompilationChange(func(document map[string]any) {
			document["augmentation_scope"] = map[string]any{"default": "closed", "scopes": []any{}}
		})},
		{"invented selection", inventoryCompilationChange(func(document map[string]any) {
			object(at(document, "materialization_provenance", "inventory"))["backend_selections"] = []any{
				map[string]any{"address": "provision.node.leaf", "field_path": "nodes.leaf.missing", "requirement_kind": "missing"},
			}
		})},
		{"descendant contract unavailable", func(t *testing.T, context *materializationInventoryTestContext) {
			t.Helper()
			manifest, err := materializationJSON(context.snapshot.Manifest.JSON())
			requireNoError(t, err)
			var remaining []any
			for _, version := range array(at(manifest, "supported_contract_versions")) {
				if version != termBackendRuntimeDescendantsV1 {
					remaining = append(remaining, version)
				}
			}
			object(manifest)["supported_contract_versions"] = remaining
			context.snapshot.Manifest, err = owner.Validate(termBackendManifestV2, controlJSON(t, manifest), ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}, nil)
			requireNoError(t, err)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			context := materializationInventoryTestFixture(t, owner, fixture)
			test.mutate(t, context)
			admitted, report, err := AdmitRuntimeDescendantInventory(owner, context)
			if err == nil || admitted.Entries.Present() || report.AttemptId.Present() {
				t.Fatalf("changed inventory yielded trusted projection: %v", err)
			}
		})
	}
}

func inventoryReport(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	document, err := materializationJSON(raw)
	requireNoError(t, err)
	return object(at(document, "materialization_provenance", "inventory"))
}

func inventoryCompilationChange(change func(map[string]any)) func(*testing.T, *materializationInventoryTestContext) {
	return func(t *testing.T, context *materializationInventoryTestContext) {
		t.Helper()
		for _, raw := range []*[]byte{&context.current.Document, &context.current.FullDocument} {
			document, err := materializationJSON(*raw)
			requireNoError(t, err)
			change(object(document))
			*raw = controlJSON(t, document)
		}
	}
}
