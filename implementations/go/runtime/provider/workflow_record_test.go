package provider_test

import (
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestWorkflowCheckpointRequiresExactPredecessorAndResponse(t *testing.T) {
	record := makeRecord(t, workflowCheckpointFixture(t))
	reopened, err := provider.DecodeOperationRecord(record.JSON())
	if err != nil || !provider.RecordsEqual(record, reopened) {
		t.Fatalf("verified checkpoint was lost on reopen: %v", err)
	}
	for _, row := range []struct {
		name   string
		change func(*provider.OperationRecordData) error
	}{
		{"missing predecessor revision", func(data *provider.OperationRecordData) error {
			data.Workflow.PredecessorRevision = nil
			return nil
		}},
		{"different predecessor revision", func(data *provider.OperationRecordData) error {
			data.Workflow.PredecessorRevision = new(int64(2))
			return nil
		}},
		{"checkpoint changed into root", func(data *provider.OperationRecordData) error {
			data.Workflow.Kind = "root"
			return nil
		}},
		{"unknown workflow record kind", func(data *provider.OperationRecordData) error {
			data.Workflow.Kind = "unrecognized"
			return nil
		}},
		{"response has no provider invocation", func(data *provider.OperationRecordData) error {
			data.Workflow.Kind = "response"
			data.Workflow.PredecessorRevision = nil
			data.Workflow.DispatchStarted = nil
			return nil
		}},
		{"negative checkpoint sequence", func(data *provider.OperationRecordData) error {
			data.Workflow.Sequence = -1
			return nil
		}},
		{"different program in dispatch", func(data *provider.OperationRecordData) error {
			return setRecordFixtureField(&data.Workflow.Dispatch.ProgramDigest, commitment)
		}},
		{"response before dispatch", func(data *provider.OperationRecordData) error {
			data.Workflow.DispatchStarted = new(false)
			return nil
		}},
		{"binding changed after dispatch", func(data *provider.OperationRecordData) error {
			return setRecordFixtureField(&data.Workflow.Response.Observations, map[string]string{"foreign": commitment})
		}},
		{"continuation in an unfinished operation", func(data *provider.OperationRecordData) error {
			return setRecordFixtureField(&data.Status.State, "running")
		}},
		{"continuation in a different format", func(data *provider.OperationRecordData) error {
			data.Workflow.Continuation = json.RawMessage(`{"schema_version":"unrecognized"}`)
			return nil
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			data := provider.OperationData(record)
			if err := row.change(&data); err != nil {
				t.Fatal(err)
			}
			if candidate, err := provider.NewOperationRecord(data); err == nil || candidate != nil {
				t.Fatal("inconsistent workflow checkpoint was retained")
			}
		})
	}
}

func workflowCheckpointFixture(t *testing.T) provider.OperationRecordData {
	t.Helper()
	const fixtures = "../../../../contracts/fixtures/control-plane/"
	dispatchRaw, err := os.ReadFile(fixtures + "workflow-step-dispatch-v1/valid/objective.json")
	if err != nil {
		t.Fatal(err)
	}
	responseRaw, err := os.ReadFile(fixtures + "workflow-step-response-v1/valid/objective.json")
	if err != nil {
		t.Fatal(err)
	}
	var dispatch binding.WorkflowStepDispatchV1
	var response binding.WorkflowStepResponseV1
	decode(t, string(dispatchRaw), &dispatch)
	decode(t, string(responseRaw), &response)
	validator, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	digest, err := admission.WorkflowStepDispatchDigest(validator, dispatchRaw)
	if err != nil {
		t.Fatal(err)
	}
	if fieldErr := setRecordFixtureField(&response.DispatchDigest, digest); fieldErr != nil {
		t.Fatal(fieldErr)
	}
	root, _ := dispatch.RootOperationId.Value()
	program, _ := dispatch.ProgramDigest.Value()
	data := recordInput(t)
	data.Workflow = &provider.WorkflowState{Kind: "checkpoint", RootOperationID: root, ProgramDigest: program,
		Sequence: 1, PredecessorRevision: new(int64(1)), Dispatch: &dispatch, Response: &response, DispatchStarted: new(true),
		Continuation: json.RawMessage(`{"schema_version":"runtime-workflow-continuation/v1"}`)}
	scope, _ := data.Receipt.Context.Value()
	if fieldErr := setRecordFixtureField(&scope.ParentOperationId, root); fieldErr != nil {
		t.Fatal(fieldErr)
	}
	if fieldErr := setRecordFixtureField(&data.Receipt.Context, scope); fieldErr != nil {
		t.Fatal(fieldErr)
	}
	if fieldErr := setRecordFixtureField(&data.Status.Context, scope); fieldErr != nil {
		t.Fatal(fieldErr)
	}
	if fieldErr := setRecordFixtureField(&data.Status.State, "succeeded"); fieldErr != nil {
		t.Fatal(fieldErr)
	}
	return data
}

func TestWorkflowDispatchGrantBindsItsAuditAndCannotBeReplayed(t *testing.T) {
	data := workflowCheckpointFixture(t)
	data.Workflow.Continuation, data.Workflow.Response = nil, nil
	data.Workflow.DispatchStarted = new(false)
	if err := setRecordFixtureField(&data.Status.State, "running"); err != nil {
		t.Fatal(err)
	}
	before := makeRecord(t, data)
	data.Workflow.DispatchStarted = new(true)
	after := makeRecord(t, data)
	id, _ := after.Receipt().OperationId.Value()
	stamp, _ := after.Status().UpdatedAt.Value()
	event := provider.AuditEvent{Action: "operation_workflow_dispatch", OperationID: id, Target: "target:stub",
		Identity: "operator", Timestamp: stamp, Allowed: true}
	if err := provider.ValidateInvocationTransition(before, after, event); err != nil {
		t.Fatalf("confirmed workflow dispatch grant was refused: %v", err)
	}
	for _, row := range []struct {
		name   string
		change func(*provider.AuditEvent)
	}{
		{"wrong action", func(event *provider.AuditEvent) { event.Action = "operation_invocation" }},
		{"wrong operation", func(event *provider.AuditEvent) { event.OperationID = "another-operation" }},
		{"wrong target", func(event *provider.AuditEvent) { event.Target = "target:other" }},
		{"wrong identity", func(event *provider.AuditEvent) { event.Identity = "foreign" }},
		{"wrong cut", func(event *provider.AuditEvent) { event.Timestamp = "2026-01-02T00:00:00Z" }},
		{"refused", func(event *provider.AuditEvent) { event.Allowed = false }},
	} {
		t.Run(row.name, func(t *testing.T) {
			changed := event
			row.change(&changed)
			if err := provider.ValidateInvocationTransition(before, after, changed); !errors.Is(err, provider.ErrConflict) {
				t.Fatalf("different audit authorized the grant: %v", err)
			}
		})
	}
	if err := provider.ValidateInvocationTransition(after, after, event); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("consumed dispatch grant was replayed: %v", err)
	}
}
