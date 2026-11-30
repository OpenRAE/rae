package result_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/result"
)

func TestAdmitNativeResultDetachesValues(t *testing.T) {
	validator, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	var snapshot binding.RuntimeSnapshotV1
	if decodeErr := json.Unmarshal([]byte(`{"schema_version":"runtime-snapshot/v1","entries":{},"metadata":{"name":"snapshot"}}`), &snapshot); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	change := []string{"provision.node.host"}
	fields := []any{"one"}
	detail := map[string]any{"field": fields}
	ctx := result.Context{Validator: validator}
	input := runtimecontract.ApplyResult{Success: true, Snapshot: snapshot, Details: detail, ChangedAddresses: change}
	accepted, err := result.AdmitApplyResult(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	change[0] = "override"
	fields[0] = "override"
	metadata, _ := snapshot.Metadata.Value()
	metadata["name"] = json.RawMessage(`"override"`)
	copiedMetadata, _ := accepted.Snapshot.Metadata.Value()
	copiedFields, ok := accepted.Details["field"].([]any)
	if accepted.ChangedAddresses[0] != "provision.node.host" || string(copiedMetadata["name"]) != `"snapshot"` ||
		!ok || len(copiedFields) != 1 || copiedFields[0] != "one" {
		t.Fatal("backend retained mutable access to an admitted result")
	}
	for _, changed := range [][]string{
		{"invalid"}, {"provision.node.host", "provision.node.host"},
	} {
		input.ChangedAddresses = changed
		if _, err := result.AdmitApplyResult(ctx, input); err == nil {
			t.Fatalf("accepted invalid changed addresses: %v", changed)
		}
	}
	input.ChangedAddresses = nil
	input.Details = map[string]any{"detail": strings.Repeat("x", 8<<20+1)}
	if _, err := result.AdmitApplyResult(ctx, input); err == nil {
		t.Fatal("accepted an excessive scalar")
	}
}
