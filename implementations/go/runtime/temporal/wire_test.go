package temporal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"

	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/delivery"
)

type wireVector struct {
	Workflow string          `json:"workflow"`
	ID       string          `json:"id"`
	Queue    string          `json:"queue"`
	Attempts int32           `json:"attempts"`
	Payload  json.RawMessage `json:"payload"`
}

type pythonVectors struct {
	Capabilities binding.BackendOperationCapabilitiesV1 `json:"capabilities"`
	Admission    binding.BackendOperationResponseV1     `json:"admission"`
	Request      binding.BackendOperationRequestV1      `json:"request"`
	Control      binding.BackendOperationControlV1      `json:"control"`
	Starts       []wireVector                           `json:"starts"`
}

func readPythonVectors(t *testing.T) pythonVectors {
	t.Helper()
	// Recorded with the checked-out Python adapter, using the synthetic request
	// and control in test_issue_1360_backend_operations.py.
	data, err := os.ReadFile("testdata/python-wire-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors pythonVectors
	if err = json.Unmarshal(data, &vectors); err != nil {
		t.Fatal(err)
	}
	return vectors
}

type recordingClient struct {
	client.Client

	starts       []wireVector
	failure      error
	queryFailure error
	retained     json.RawMessage
}

//nolint:ireturn // This fixture implements the SDK client interface.
func (c *recordingClient) ExecuteWorkflow(_ context.Context, options client.StartWorkflowOptions, name any, args ...any) (client.WorkflowRun, error) {
	payload, err := json.Marshal(args[0])
	if err != nil {
		return nil, err
	}
	workflow, ok := name.(string)
	if !ok {
		return nil, errors.New("workflow name is not a string")
	}
	c.starts = append(c.starts, wireVector{Workflow: workflow, ID: options.ID, Queue: options.TaskQueue, Attempts: options.RetryPolicy.MaximumAttempts, Payload: payload})
	return nil, c.failure
}

//nolint:ireturn // This fixture implements the SDK client interface.
func (c *recordingClient) QueryWorkflow(_ context.Context, _, _, _ string, _ ...any) (converter.EncodedValue, error) {
	return recordedValue(c.retained), c.queryFailure
}

type recordedValue []byte

func (value recordedValue) HasValue() bool       { return len(value) > 0 }
func (value recordedValue) Get(target any) error { return json.Unmarshal(value, target) }

func TestPythonWireVectors(t *testing.T) {
	vectors := readPythonVectors(t)
	engine := &recordingClient{}
	cfg := DefaultConfiguration()
	cfg.WorkerIdentity = "worker-1"
	adapter, err := New(&temporalClient{sdk: engine, namespace: cfg.Namespace}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = adapter.Submit(t.Context(), vectors.Request); err != nil {
		t.Fatal(err)
	}
	if err = adapter.DeliverControl(t.Context(), vectors.Request, vectors.Control); err != nil {
		t.Fatal(err)
	}
	assertWireStarts(t, adapter, engine, vectors.Starts)
	assertWireReplay(t, adapter, engine, vectors)
}

func TestTemporalAdapterRejectsStartsAfterClose(t *testing.T) {
	fixture := readPythonVectors(t)
	config := DefaultConfiguration()
	config.WorkerIdentity = "worker-1"
	engine := &recordingClient{}
	adapter, err := New(&temporalClient{sdk: engine, namespace: config.Namespace}, config)
	if err != nil {
		t.Fatal(err)
	}
	sequence, err := decodeSequenceReference(fixture.Starts[2].Payload)
	if err != nil {
		t.Fatal(err)
	}
	if err = adapter.Close(); err != nil {
		t.Fatal(err)
	}
	_, operationErr := adapter.Submit(t.Context(), fixture.Request)
	_, sequenceErr := adapter.SubmitRuntime(t.Context(), sequence)
	controlErr := adapter.DeliverControl(t.Context(), fixture.Request, fixture.Control)
	for _, refused := range []error{operationErr, sequenceErr, controlErr} {
		if refused == nil || refused.Error() != "operational: temporal-delivery-unavailable" {
			t.Fatalf("closed adapter returned %v", refused)
		}
	}
	if len(engine.starts) != 0 {
		t.Fatalf("closed adapter sent %d starts", len(engine.starts))
	}
}

func TestTemporalReplayDoesNotExposeQueryFailure(t *testing.T) {
	fixture := readPythonVectors(t)
	config := DefaultConfiguration()
	config.WorkerIdentity = "worker-1"
	engine := &recordingClient{
		failure:      &serviceerror.WorkflowExecutionAlreadyStarted{},
		queryFailure: errors.New("private workflow query failure"),
		retained:     fixture.Starts[0].Payload,
	}
	adapter, err := New(&temporalClient{sdk: engine, namespace: config.Namespace}, config)
	if err != nil {
		t.Fatal(err)
	}
	if id, submitErr := adapter.Submit(t.Context(), fixture.Request); id != "" || submitErr == nil || submitErr.Error() != unavailable().Error() {
		t.Fatalf("failed replay query returned %q, %v", id, submitErr)
	}
}

func TestRuntimeStateQueueIsolation(t *testing.T) {
	cfg := DefaultConfiguration()
	cfg.WorkflowQueue, cfg.EffectQueue, cfg.ControlQueue = "custom-workflows", "custom-effects", "custom-controls"
	engine := &recordingClient{}
	connection := &temporalClient{sdk: engine, namespace: cfg.Namespace}
	adapter, err := New(connection, cfg)
	if err != nil {
		t.Fatal(err)
	}
	reference, err := decodeSequenceReference(readPythonVectors(t).Starts[2].Payload)
	if err != nil {
		t.Fatal(err)
	}
	for _, queue := range []string{cfg.WorkflowQueue, cfg.EffectQueue, cfg.ControlQueue} {
		t.Run(queue, func(t *testing.T) {
			reference.StateQueue = queue
			if _, err := adapter.SubmitRuntime(t.Context(), reference); err == nil || len(engine.starts) != 0 {
				t.Fatal("sequence submitted to a reserved queue")
			}
			options := RuntimeWorkerOptions{StateQueue: queue, WorkerIdentity: reference.WorkerID, Authority: &activityAuthorityFixture{}}
			if _, err := NewRuntimeWorker(connection, cfg, options); err == nil {
				t.Fatal("state worker accepted a reserved queue")
			}
		})
	}
}

func TestRuntimeSequenceWireLimits(t *testing.T) {
	fixture, err := delivery.DecodeSequence(readPythonVectors(t).Starts[2].Payload)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		name         string
		budget, poll int64
		valid        bool
	}{
		{"minimum", 1, 100, true},
		{"maximum", 300000, 60000, true},
		{"budget too small", 0, 100, false},
		{"budget too large", 300001, 100, false},
		{"poll too small", 1, 99, false},
		{"poll too large", 1, 60001, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			reference := fixture
			reference.ActivityBudget, reference.PollInterval = row.budget, row.poll
			assertSequenceWireLimit(t, reference, row.valid)
		})
	}
}

func TestRuntimeSequenceTextWireLimits(t *testing.T) {
	fixture, err := delivery.DecodeSequence(readPythonVectors(t).Starts[2].Payload)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []struct {
		name string
		max  int
		text func(*delivery.Sequence) *string
	}{
		{"execution_id", 256, func(reference *delivery.Sequence) *string { return &reference.ExecutionID }},
		{"scope_id", 256, func(reference *delivery.Sequence) *string { return &reference.ScopeID }},
		{"worker_id", 256, func(reference *delivery.Sequence) *string { return &reference.WorkerID }},
		{"state_queue", 128, func(reference *delivery.Sequence) *string { return &reference.StateQueue }},
	} {
		t.Run(field.name, func(t *testing.T) {
			for _, length := range []int{0, field.max, field.max + 1} {
				reference := fixture
				*field.text(&reference) = strings.Repeat("é", length)
				t.Logf("checking %s at %d characters", field.name, length)
				assertSequenceWireLimit(t, reference, length == field.max)
			}
		})
	}
}

func assertSequenceWireLimit(t *testing.T, reference delivery.Sequence, valid bool) {
	t.Helper()
	raw, err := json.Marshal(reference)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := delivery.DecodeSequence(raw)
	if (err == nil) != valid || valid && decoded != reference {
		t.Fatalf("sequence reference valid = %t, want %t: %v", err == nil, valid, err)
	}
}

func TestOperationReferenceWireLimits(t *testing.T) {
	fixture := readPythonVectors(t).Starts[0].Payload
	const maxInteger = int64(9007199254740991)
	for _, field := range []string{"operation_id", "invocation_id", "deployment_id", "worker_id"} {
		t.Run(field, func(t *testing.T) {
			assertOperationFieldLimit(t, fixture, field, strings.Repeat("é", 256), true)
			assertOperationFieldLimit(t, fixture, field, strings.Repeat("é", 257), false)
			assertOperationFieldLimit(t, fixture, field, "", false)
		})
	}
	for _, field := range []string{"owner_generation", "execution_generation", "execution_budget_ms", "control_budget_ms"} {
		t.Run(field, func(t *testing.T) {
			minimum := int64(0)
			if strings.HasSuffix(field, "_ms") {
				minimum = 1
			}
			assertOperationFieldLimit(t, fixture, field, minimum, true)
			assertOperationFieldLimit(t, fixture, field, minimum-1, false)
			assertOperationFieldLimit(t, fixture, field, maxInteger, true)
			assertOperationFieldLimit(t, fixture, field, maxInteger+1, false)
		})
	}
}

func assertOperationFieldLimit(t *testing.T, fixture json.RawMessage, field string, value any, valid bool) {
	t.Helper()
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(fixture, &payload); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	payload[field] = encoded
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeOperation(raw)
	if (err == nil) != valid {
		t.Fatalf("%s with %q decoded with error %v, want valid = %t", field, encoded, err, valid)
	}
	if valid {
		retained, err := json.Marshal(decoded)
		if err != nil || !equalJSON(retained, raw) {
			t.Fatalf("decoded operation reference changed %s: %v", field, err)
		}
	}
}

func assertWireStarts(t *testing.T, adapter Adapter, engine *recordingClient, vectors []wireVector) {
	t.Helper()
	for _, vector := range vectors[2:] {
		wire, err := decodeSequenceReference(vector.Payload)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = adapter.SubmitRuntime(t.Context(), wire); err != nil {
			t.Fatal(err)
		}
	}
	if len(engine.starts) != len(vectors) {
		t.Fatalf("got %d starts", len(engine.starts))
	}
	for index, got := range engine.starts {
		want := vectors[index]
		if got.Workflow != want.Workflow || got.Queue != want.Queue || got.ID != want.ID || got.Attempts != want.Attempts || !equalJSON(got.Payload, want.Payload) {
			t.Fatalf("start %d differs from reference:\n%+v\n%+v\n%s\n%s", index, got, want, got.Payload, want.Payload)
		}
	}
}

func assertWireReplay(t *testing.T, adapter Adapter, engine *recordingClient, vectors pythonVectors) {
	t.Helper()
	engine.failure = errors.New("synthetic lost reply")
	if _, err := adapter.Submit(t.Context(), vectors.Request); err == nil {
		t.Fatal("start claimed success without a reply")
	}
	engine.failure = serviceerror.NewWorkflowExecutionAlreadyStarted("duplicate", "", "")
	engine.retained = vectors.Starts[0].Payload
	if id, err := adapter.Submit(t.Context(), vectors.Request); err != nil || id != vectors.Starts[0].ID {
		t.Fatalf("replay = %q, %v", id, err)
	}
	different, err := decodeOperation(vectors.Starts[0].Payload)
	if err != nil {
		t.Fatal(err)
	}
	different.InvocationID = "different-invocation"
	changed, err := json.Marshal(different)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []struct {
		name    string
		payload json.RawMessage
	}{
		{name: "conflicting", payload: changed},
		{name: "malformed", payload: json.RawMessage(`{"foreign":true}`)},
		{name: "missing"},
	} {
		t.Run(invalid.name, func(t *testing.T) {
			engine.retained = invalid.payload
			if _, err := adapter.Submit(t.Context(), vectors.Request); err == nil {
				t.Fatal("invalid query admitted a replay")
			}
		})
	}
}

func equalJSON(left, right []byte) bool {
	a, leftErr := canonjson.JCS(left)
	b, rightErr := canonjson.JCS(right)
	return leftErr == nil && rightErr == nil && bytes.Equal(a, b)
}
