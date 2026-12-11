package temporal

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"go.temporal.io/sdk/activity"
	sdkclient "go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"
)

func TestWorkflowContracts(t *testing.T) {
	vectors := readPythonVectors(t)
	t.Run("operation", func(t *testing.T) {
		var suite testsuite.WorkflowTestSuite
		env := suite.NewTestWorkflowEnvironment()
		env.SetStartWorkflowOptions(sdkclient.StartWorkflowOptions{ID: vectors.Starts[0].ID})
		calls := 0
		env.RegisterActivityWithOptions(func(context.Context, operationReference) (string, error) { calls++; return "running", nil }, activity.RegisterOptions{Name: invokeName})
		env.RegisterActivityWithOptions(func(context.Context, operationReference) (string, error) { return "succeeded", nil }, activity.RegisterOptions{Name: observeName})
		env.ExecuteWorkflow(operationWorkflow, vectors.Starts[0].Payload)
		checkWorkflowState(t, env, "succeeded")
		if calls != 1 {
			t.Fatalf("effect calls = %d", calls)
		}
		query, err := env.QueryWorkflow(operationQuery)
		var got json.RawMessage
		if err != nil || query.Get(&got) != nil || !equalJSON(got, vectors.Starts[0].Payload) {
			t.Fatalf("query differs: %s, %v", got, err)
		}
	})
	t.Run("experiment", func(t *testing.T) {
		var suite testsuite.WorkflowTestSuite
		env := suite.NewTestWorkflowEnvironment()
		env.SetStartWorkflowOptions(sdkclient.StartWorkflowOptions{ID: vectors.Starts[3].ID})
		env.RegisterActivityWithOptions(func(context.Context, json.RawMessage) (string, error) { return "completed", nil }, activity.RegisterOptions{Name: advanceName})
		env.ExecuteWorkflow(experimentWorkflow, vectors.Starts[3].Payload)
		checkWorkflowState(t, env, "completed")
	})
}

func checkWorkflowState(t *testing.T, env *testsuite.TestWorkflowEnvironment, want string) {
	t.Helper()
	var state string
	if err := env.GetWorkflowResult(&state); err != nil || state != want {
		t.Fatalf("workflow state = %q, %v, want %q", state, err, want)
	}
}

func TestSequenceRollover(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	vector := readPythonVectors(t).Starts[2]
	env.SetStartWorkflowOptions(sdkclient.StartWorkflowOptions{ID: vector.ID})
	reference := vector.Payload
	calls := 0
	env.RegisterActivityWithOptions(func(context.Context, json.RawMessage) (string, error) { calls++; return progressState, nil }, activity.RegisterOptions{Name: advanceName})
	env.ExecuteWorkflow(runWorkflow, reference)
	rollover, ok := errors.AsType[*workflow.ContinueAsNewError](env.GetWorkflowError())
	if !ok || calls != 128 {
		t.Fatalf("rollover after %d calls: %v", calls, env.GetWorkflowError())
	}
	var carried json.RawMessage
	if err := converter.GetDefaultDataConverter().FromPayloads(rollover.Input, &carried); err != nil || !equalJSON(reference, carried) {
		t.Fatalf("rollover changed the runtime reference: %s, %v", carried, err)
	}
}

func TestUnrecognizedActivityStateCannotCompleteWorkflow(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	vector := readPythonVectors(t).Starts[2]
	env.SetStartWorkflowOptions(sdkclient.StartWorkflowOptions{ID: vector.ID})
	env.RegisterActivityWithOptions(func(context.Context, json.RawMessage) (string, error) { return "unexpected-status", nil }, activity.RegisterOptions{Name: advanceName})
	env.ExecuteWorkflow(runWorkflow, vector.Payload)
	if env.GetWorkflowError() == nil {
		t.Fatal("unknown activity state completed a run")
	}
}

func TestWorkflowExecutionIdentity(t *testing.T) {
	vectors := readPythonVectors(t)
	for _, entry := range []struct {
		vector   wireVector
		workflow func(workflow.Context, json.RawMessage) (string, error)
	}{
		{vectors.Starts[1], supervisionWorkflow},
		{vectors.Starts[2], runWorkflow},
		{vectors.Starts[3], experimentWorkflow},
	} {
		t.Run(entry.vector.Workflow, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetStartWorkflowOptions(sdkclient.StartWorkflowOptions{ID: "wrong-workflow"})
			env.SetOnActivityStartedListener(func(*activity.Info, context.Context, converter.EncodedValues) {
				t.Error("mismatched execution scheduled an activity")
			})
			env.ExecuteWorkflow(entry.workflow, entry.vector.Payload)
			if err := env.GetWorkflowError(); !executionMismatch(err) {
				t.Fatalf("mismatched execution was not refused: %v", err)
			}
		})
	}
}

func TestWorkflowDoesNotSettleARefusedExecution(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterActivityWithOptions(func(context.Context, json.RawMessage) (string, error) {
		return "", executionMismatchError()
	}, activity.RegisterOptions{Name: invokeName})
	env.RegisterActivityWithOptions(func(context.Context, json.RawMessage) (string, error) {
		t.Error("refused execution attempted settlement")
		return indeterminateState, nil
	}, activity.RegisterOptions{Name: indeterminateName})
	env.ExecuteWorkflow(operationWorkflow, readPythonVectors(t).Starts[0].Payload)
	if err := env.GetWorkflowError(); !executionMismatch(err) {
		t.Fatalf("execution refusal was not retained: %v", err)
	}
}
