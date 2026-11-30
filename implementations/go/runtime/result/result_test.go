package result_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/result"
)

func TestAdmitProviderResponseBindsTheExactInvocation(t *testing.T) {
	validator, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	ctx := result.Context{Validator: validator, TargetScope: "target-1", RunScope: "run-1"}
	if err := ctx.Operation.OperationId.UnmarshalJSON([]byte(`"operation-1"`)); err != nil {
		t.Fatal(err)
	}
	readResponseFixture(t, "backend-operation-capabilities-v1/valid/provider.json", &ctx.InstalledCapabilities)
	readResponseFixture(t, "backend-operation-request-v1/valid/cancel-race.json", &ctx.Request)
	var control binding.BackendOperationControlV1
	readResponseFixture(t, "backend-operation-control-v1/valid/cancel-race-01.json", &control)
	ctx.ControlRequest = &control
	var response binding.BackendOperationResponseV1
	readResponseFixture(t, "backend-operation-response-v1/valid/cancel-race-02.json", &response)
	if value, err := result.AdmitResult(ctx, response); err != nil || value.ContractID() != "backend-operation-response-v1" {
		t.Fatalf("bound control response was refused: %v", err)
	}
	for _, test := range []struct {
		name   string
		change func(*result.Context)
	}{
		{"foreign target", func(candidate *result.Context) { candidate.TargetScope = "target-2" }},
		{"foreign run", func(candidate *result.Context) { candidate.RunScope = "run-2" }},
		{"missing control", func(candidate *result.Context) { candidate.ControlRequest = nil }},
		{"uninstalled provider", func(candidate *result.Context) {
			candidate.InstalledCapabilities = binding.BackendOperationCapabilitiesV1{}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			candidate := ctx
			test.change(&candidate)
			if _, err := result.AdmitResult(candidate, response); err == nil {
				t.Fatal("an unrelated response was admitted")
			}
		})
	}
}

func readResponseFixture(t *testing.T, name string, into any) {
	t.Helper()
	//nolint:gosec // The test supplies fixed paths to published contract fixtures.
	raw, err := os.ReadFile("../../../../contracts/fixtures/control-plane/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatal(err)
	}
}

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

func TestAdmitNativeResultChecksAndCopiesEvidence(t *testing.T) {
	validator, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	var snapshot binding.RuntimeSnapshotV1
	if decodeErr := json.Unmarshal([]byte(`{"schema_version":"runtime-snapshot/v1","entries":{}}`), &snapshot); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	ctx := result.Context{Validator: validator, Predecessor: snapshot}
	location := &diagnostic.Range{StartLine: 3, EndLine: 3}
	value := "present"
	input := runtimecontract.ApplyResult{Success: true, Snapshot: snapshot,
		Diagnostics: []diagnostic.Diagnostic{{Code: "runtime.example", Severity: "warning", Domain: "provisioning", Message: "One optional value is absent.", Range: location}},
		OperationalRealizationObservations: []runtimecontract.RealizationObservationDisclosure{{
			Address: "provision.node.host", FieldPath: "/configuration/state", ObservedValue: &value,
		}},
	}
	accepted, err := result.AdmitApplyResult(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	location.StartLine = 9
	value = "changed"
	if accepted.Diagnostics[0].Range.StartLine != 3 || *accepted.OperationalRealizationObservations[0].ObservedValue != "present" {
		t.Fatal("the native result retained backend-owned evidence")
	}
	checkInvalidNativeEvidence(t, ctx, input)
}

func checkInvalidNativeEvidence(t *testing.T, ctx result.Context, input runtimecontract.ApplyResult) {
	t.Helper()
	for _, findings := range [][]diagnostic.Diagnostic{
		{{Severity: "unknown", Code: "example", Domain: "provisioning", Message: "A finding."}},
		{{Severity: "error", Code: "", Domain: "provisioning", Message: "A finding."}},
		make([]diagnostic.Diagnostic, 1025),
	} {
		candidate := input
		candidate.Diagnostics = findings
		if _, err := result.AdmitApplyResult(ctx, candidate); err == nil {
			t.Fatal("invalid diagnostics were accepted")
		}
	}
	for _, observation := range []runtimecontract.RealizationObservationDisclosure{
		{Address: "host", FieldPath: "/configuration/state"},
		{Address: "provision.node.host", FieldPath: strings.Repeat("x", 2049)},
	} {
		candidate := input
		candidate.OperationalRealizationObservations = []runtimecontract.RealizationObservationDisclosure{observation}
		if _, err := result.AdmitApplyResult(ctx, candidate); err == nil {
			t.Fatal("invalid observation evidence was accepted")
		}
	}
}
