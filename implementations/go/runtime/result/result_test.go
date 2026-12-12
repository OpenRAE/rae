package result_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/result"
)

func TestAdmitWorkflowStepResponseRequiresAnExactDispatch(t *testing.T) {
	validator, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	var dispatch binding.WorkflowStepDispatchV1
	var response binding.WorkflowStepResponseV1
	readResponseFixture(t, "workflow-step-dispatch-v1/valid/objective.json", &dispatch)
	readResponseFixture(t, "workflow-step-response-v1/valid/objective.json", &response)
	// The Python constructor includes the default null remaining budget in the dispatch digest.
	legacyDigest, _ := response.DispatchDigest.Value()
	const dispatchDigest = "sha256:19b0f95290807bb461aea936d162eeb0b09d68085c11ea05c76502dab9a2229b"
	if decodeErr := response.DispatchDigest.UnmarshalJSON([]byte(`"` + dispatchDigest + `"`)); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	owner := result.Context{Validator: validator}
	if _, err := result.AdmitStepResult(t.Context(), owner, dispatch, response); err != nil {
		t.Fatalf("the reference response was refused: %v", err)
	}
	for _, row := range []struct {
		name   string
		change func(*binding.WorkflowStepResponseV1) error
	}{
		{"different dispatch identity", func(r *binding.WorkflowStepResponseV1) error {
			return r.DispatchId.UnmarshalJSON([]byte(`"different-dispatch"`))
		}},
		{"different observations", func(r *binding.WorkflowStepResponseV1) error {
			return r.Observations.UnmarshalJSON([]byte(`{"foreign":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`))
		}},
		{"digest without constructor default", func(r *binding.WorkflowStepResponseV1) error {
			return r.DispatchDigest.UnmarshalJSON([]byte(`"` + legacyDigest + `"`))
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			candidate := response
			if err := row.change(&candidate); err != nil {
				t.Fatal(err)
			}
			if _, err := result.AdmitStepResult(t.Context(), owner, dispatch, candidate); err == nil {
				t.Fatal("an unrelated step response was admitted")
			}
		})
	}
	if _, err := result.AdmitStepResult(t.Context(), result.Context{}, dispatch, response); err == nil {
		t.Fatal("step response was admitted without its validator")
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := result.AdmitStepResult(cancelled, owner, dispatch, response); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled step admission returned %v", err)
	}
}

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
		{"invalid"}, {"provision.node.host", "provision.node.host"}, make([]string, 16385),
	} {
		input.ChangedAddresses = changed
		if _, err := result.AdmitApplyResult(ctx, input); err == nil {
			t.Fatalf("accepted an invalid batch of %d changed addresses", len(changed))
		}
	}
	input.ChangedAddresses = nil
	input.Details = map[string]any{"detail": strings.Repeat("x", 8<<20+1)}
	if _, err := result.AdmitApplyResult(ctx, input); err == nil {
		t.Fatal("accepted an excessive scalar")
	}
}

func TestAdmitNativeResultPreservesRetainedHistoriesAndBudgetEvents(t *testing.T) {
	validator, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	var baseline binding.RuntimeSnapshotV1
	readResponseFixture(t, "../snapshots/runtime-snapshot-v1/valid/reference.json", &baseline)
	var event json.RawMessage
	readResponseFixture(t, "../participant-runtime/participant-resource-budget-event-v1/valid/token-commit-event.json", &event)
	var identity struct {
		ID string `json:"event_id"`
	}
	if decodeErr := json.Unmarshal(event, &identity); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	raw, err := json.Marshal(map[string]json.RawMessage{identity.ID: event})
	if err != nil {
		t.Fatal(err)
	}
	if err := baseline.ParticipantResourceBudgetEvents.UnmarshalJSON(raw); err != nil {
		t.Fatal(err)
	}
	ctx := result.Context{Validator: validator, Predecessor: baseline}
	if _, err := result.AdmitApplyResult(ctx, runtimecontract.ApplyResult{Success: true, Snapshot: baseline}); err != nil {
		t.Fatalf("reference histories were refused unchanged: %v", err)
	}
	t.Run("orchestration history", func(t *testing.T) {
		candidate := baseline
		if err := candidate.OrchestrationHistory.UnmarshalJSON([]byte(`{}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := result.AdmitApplyResult(ctx, runtimecontract.ApplyResult{Success: true, Snapshot: candidate}); err == nil {
			t.Fatal("native result erased retained orchestration history")
		}
	})
	t.Run("budget events", func(t *testing.T) {
		candidate := baseline
		if err := candidate.ParticipantResourceBudgetEvents.UnmarshalJSON([]byte(`{}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := result.AdmitApplyResult(ctx, runtimecontract.ApplyResult{Success: true, Snapshot: candidate}); err == nil {
			t.Fatal("native result erased retained budget events")
		}
	})
}

func TestAdmitNativeResultProtectsSharedState(t *testing.T) {
	const stateAddress = "hosts.web01.service.http"
	var record map[string]any
	readResponseFixture(t, "../participant-runtime/participant-shared-state-record-v1/valid/serialized-service-state-commit.json", &record)
	validator, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	empty := backendResultSnapshot(t, nil)
	t.Run("reserved metadata", func(t *testing.T) {
		candidate := backendResultSnapshot(t, map[string]any{
			"metadata": map[string]any{"shared_state_records": map[string]any{stateAddress: record}},
		})
		checkSharedStateResultRefusal(t, validator, empty, candidate, stateAddress)
	})
	t.Run("history rewrite", func(t *testing.T) {
		original := backendResultSnapshot(t, map[string]any{
			"shared_state_records": map[string]any{stateAddress: record},
			"shared_state_history": map[string]any{stateAddress: []any{record}},
		})
		rewritten := maps.Clone(record)
		rewritten["revision"] = "rev9"
		candidate := backendResultSnapshot(t, map[string]any{
			"shared_state_records": map[string]any{stateAddress: rewritten},
			"shared_state_history": map[string]any{stateAddress: []any{rewritten}},
		})
		for _, snapshot := range []binding.RuntimeSnapshotV1{original, candidate} {
			owner := result.Context{Validator: validator, Predecessor: empty}
			if _, err := result.AdmitApplyResult(owner, runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}); err != nil {
				t.Fatalf("standalone shared-state snapshot was refused: %v", err)
			}
		}
		checkSharedStateResultRefusal(t, validator, original, candidate, stateAddress)
	})
}

func backendResultSnapshot(t *testing.T, fields map[string]any) binding.RuntimeSnapshotV1 {
	t.Helper()
	document := map[string]any{"schema_version": "runtime-snapshot/v1", "entries": map[string]any{}}
	maps.Copy(document, fields)
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot binding.RuntimeSnapshotV1
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func checkSharedStateResultRefusal(t *testing.T, validator *admission.Validator,
	baseline, candidate binding.RuntimeSnapshotV1, stateAddress string) {
	t.Helper()
	owner := result.Context{Validator: validator, Predecessor: baseline}
	out, err := result.AdmitApplyResult(owner, runtimecontract.ApplyResult{
		Success: true, Snapshot: candidate, ChangedAddresses: []string{stateAddress},
	})
	failure, ok := errors.AsType[*fault.Error](err)
	if !ok || failure.Category() != fault.EvidenceIntegrity || failure.Code() != "runtime-result-invalid" ||
		out.Success || out.Snapshot.SchemaVersion.Present() || len(out.ChangedAddresses) != 0 {
		t.Fatalf("backend shared-state result was not rejected before publication: %v", err)
	}
}

func TestAdmitNativeResultRequiresCompiledResultContracts(t *testing.T) {
	validator, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	var baseline binding.RuntimeSnapshotV1
	readResponseFixture(t, "../snapshots/runtime-snapshot-v1/valid/reference.json", &baseline)
	ctx := result.Context{Validator: validator, Predecessor: baseline}
	for _, address := range []string{"orchestration.workflow.response", "evaluation.objective.validate"} {
		t.Run(address, func(t *testing.T) {
			candidate := snapshotWithoutResultContract(t, validator, baseline, address)
			if _, err := result.AdmitApplyResult(ctx, runtimecontract.ApplyResult{Success: true, Snapshot: candidate}); err == nil {
				t.Fatal("accepted a result without its compiled contract")
			}
		})
	}
}

func snapshotWithoutResultContract(t *testing.T, validator *admission.Validator, candidate binding.RuntimeSnapshotV1, address string) binding.RuntimeSnapshotV1 {
	t.Helper()
	original, _ := candidate.Entries.Value()
	entries := maps.Clone(original)
	delete(entries, address)
	rawEntries, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	if decodeErr := candidate.Entries.UnmarshalJSON(rawEntries); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	raw, err := json.Marshal(candidate)
	if err != nil {
		t.Fatal(err)
	}
	bounds := ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}
	if checkErr := validator.CheckPortable("runtime-snapshot-v1", raw, bounds); checkErr != nil {
		t.Fatalf("the candidate must pass the schema check: %v", checkErr)
	}
	return candidate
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
	submission, err := runtimecontract.NewMaterializationSubmission([]byte("name: materialization-fixture"))
	if err != nil {
		t.Fatal(err)
	}
	input := runtimecontract.ApplyResult{Success: true, Snapshot: snapshot,
		Diagnostics: []diagnostic.Diagnostic{{Code: "runtime.example", Severity: "warning", Domain: "provisioning", Message: "One optional value is absent.", Range: location}},
		OperationalRealizationObservations: []runtimecontract.RealizationObservationDisclosure{{
			Address: "provision.node.host", FieldPath: "/configuration/state", ObservedValue: &value,
		}},
		MaterializationAttestation: &submission,
	}
	accepted, err := result.AdmitApplyResult(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	location.StartLine = 9
	value = "changed"
	submission.SDL[0] = 'N'
	if accepted.Diagnostics[0].Range.StartLine != 3 || *accepted.OperationalRealizationObservations[0].ObservedValue != "present" ||
		string(accepted.MaterializationAttestation.SDL) != "name: materialization-fixture" {
		t.Fatal("the native result retained backend-owned evidence")
	}
	checkInvalidNativeEvidence(t, ctx, input)
	submission.ContractID = "runtime-snapshot-v1"
	if _, err := result.AdmitApplyResult(ctx, input); err == nil {
		t.Fatal("native result accepted evidence tagged with a different contract")
	}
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
	for _, observations := range [][]runtimecontract.RealizationObservationDisclosure{
		{{Address: "host", FieldPath: "/configuration/state"}},
		{{Address: "provision.node.host", FieldPath: strings.Repeat("x", 2049)}},
		make([]runtimecontract.RealizationObservationDisclosure, 16385),
		largeObservationEvidence(),
	} {
		candidate := input
		candidate.OperationalRealizationObservations = observations
		if _, err := result.AdmitApplyResult(ctx, candidate); err == nil {
			t.Fatal("invalid observation evidence was accepted")
		}
	}
}

func largeObservationEvidence() []runtimecontract.RealizationObservationDisclosure {
	value := strings.Repeat("x", 1<<20)
	observations := make([]runtimecontract.RealizationObservationDisclosure, 8)
	for i := range observations {
		observations[i] = runtimecontract.RealizationObservationDisclosure{
			Address: "provision.node.host", FieldPath: "/configuration/state", ObservedValue: &value,
		}
	}
	return observations
}

// TestAdmitNativeResultReplaysParticipantOutcomeHistory ports the ACT-618
// backend boundary case: a native result whose snapshot holds an outcome
// report that does not replay is refused.
func TestAdmitNativeResultReplaysParticipantOutcomeHistory(t *testing.T) {
	validator, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../contract/runtime/testdata/participant-outcome-replay.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Cases []struct {
			Name     string                    `json:"name"`
			Snapshot binding.RuntimeSnapshotV1 `json:"snapshot"`
			Findings []json.RawMessage         `json:"findings"`
		} `json:"cases"`
	}
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	ctx := result.Context{Validator: validator}
	for _, item := range reference.Cases {
		t.Run(item.Name, func(t *testing.T) {
			_, err := result.AdmitApplyResult(ctx, runtimecontract.ApplyResult{Success: true, Snapshot: item.Snapshot})
			if refused := err != nil; refused != (len(item.Findings) != 0) {
				t.Fatalf("admission error = %v, want refusal %t", err, len(item.Findings) != 0)
			}
		})
	}
}
