package temporal

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	sdktemporal "go.temporal.io/sdk/temporal"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/delivery"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

func TestRuntimeStateActivityHandlesAuthorityErrors(t *testing.T) {
	executor, err := execution.NewLocal(1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := executor.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	fixture := readPythonVectors(t).Starts[2]
	reference, err := delivery.DecodeSequence(fixture.Payload)
	if err != nil {
		t.Fatal(err)
	}
	const detail = "synthetic authority detail"
	for _, row := range []struct {
		name, state, wantState string
		authorityErr           error
		wantFailure            bool
	}{
		{name: "lost response", authorityErr: fault.New(fault.Operational, "authority-unavailable", errors.New(detail)), wantState: unavailableState},
		{name: "refused", authorityErr: fault.New(fault.Authorization, "authority-refused", errors.New(detail)), wantFailure: true},
		{name: "unexpected failure", authorityErr: errors.New(detail), wantFailure: true},
		{name: "unrecognized progress", state: detail, wantFailure: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			authority := &runtimeActivityAuthorityFixture{state: row.state, err: row.authorityErr}
			options := RuntimeWorkerOptions{StateQueue: reference.StateQueue, WorkerIdentity: reference.WorkerID, Authority: authority}
			state, activityErr := advanceRuntimeActivity(t.Context(), executor, options, fixture.Payload, fixture.ID)
			if state != row.wantState || (activityErr != nil) != row.wantFailure || authority.calls != 1 {
				t.Fatal("the state activity returned the wrong outcome or skipped authority")
			}
			if row.wantFailure {
				assertTemporalFailureRedacted(t, activityErr)
			}
		})
	}
}

type runtimeActivityAuthorityFixture struct {
	execution.WorkerAuthority

	state string
	err   error
	calls int
}

func (fixture *runtimeActivityAuthorityFixture) AdvanceRuntime(context.Context, execution.RuntimeSequenceReference) (string, error) {
	fixture.calls++
	return fixture.state, fixture.err
}

func TestActivityAuthority(t *testing.T) {
	fixture := readPythonVectors(t)
	cfg := DefaultConfiguration()
	cfg.WorkerIdentity = "worker-1"
	authority := &activityAuthorityFixture{request: fixture.Request}
	provider := &activityProviderFixture{vectors: fixture}
	activities, err := newOperationActivities(cfg, WorkerOptions{Provider: provider, EffectAuthority: authority, ControlAuthority: authority}, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := errors.Join(activities.calls.Close(), activities.jobs.Close()); err != nil {
			t.Error(err)
		}
	})
	payload := fixture.Starts[0].Payload
	foreign := strings.Replace(string(payload), "worker-1", "worker-2", 1)
	if _, err := activities.invoke(t.Context(), json.RawMessage(foreign), fixture.Starts[0].ID); err == nil || authority.requests != 0 {
		t.Fatal("foreign reference reached worker authority")
	}
	if state, err := activities.invoke(t.Context(), payload, fixture.Starts[0].ID); err != nil || state != "running" || provider.starts != 1 {
		t.Fatalf("valid delivery: %q, %d starts, %v", state, provider.starts, err)
	}
	if _, err := activities.invoke(t.Context(), payload, "wrong-workflow"); !executionMismatch(err) || provider.starts != 1 || authority.settlements != 0 {
		t.Fatalf("mismatched execution reached a provider or settlement: %v", err)
	}
	if _, err := activities.indeterminate(t.Context(), payload, "wrong-workflow"); !executionMismatch(err) || authority.settlements != 0 {
		t.Fatalf("mismatched execution reached settlement: %v", err)
	}
	if state, err := activities.invoke(t.Context(), payload, fixture.Starts[0].ID); err != nil || state != indeterminateState || provider.starts != 1 {
		t.Fatalf("redelivery: %q, %d starts, %v", state, provider.starts, err)
	}
	secret := "synthetic provider detail must stay out of Temporal history"
	authority.failure = errors.New(secret)
	if _, err := activities.supervise(t.Context(), fixture.Starts[1].Payload, fixture.Starts[1].ID); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("activity failure leaked its cause or succeeded: %v", err)
	}
}

type activityAuthorityFixture struct {
	execution.WorkerAuthority

	request               binding.BackendOperationRequestV1
	control               binding.BackendOperationControlV1
	requests, settlements int
	observations          int
	consumed              bool
	failure               error
}

func (fixture *activityAuthorityFixture) Request(context.Context, execution.EngineReference) (binding.BackendOperationRequestV1, error) {
	fixture.requests++
	return fixture.request, fixture.failure
}

func (fixture *activityAuthorityFixture) Claim(context.Context, execution.EngineReference, binding.BackendOperationCapabilitiesV1, binding.BackendOperationResponseV1) (execution.InvocationGrant, error) {
	if fixture.consumed {
		return execution.InvocationGrant{}, errors.New("grant already consumed")
	}
	fixture.consumed = true
	return execution.InvocationGrant{Request: fixture.request, RemainingBudget: 500 * time.Millisecond}, nil
}

func (fixture *activityAuthorityFixture) Publish(context.Context, execution.EngineReference, binding.BackendOperationResponseV1) (binding.OperationStatusV1, error) {
	return fixtureStatus("running")
}

func (fixture *activityAuthorityFixture) Indeterminate(context.Context, execution.EngineReference) (binding.OperationStatusV1, error) {
	fixture.settlements++
	return fixtureStatus(indeterminateState)
}

func fixtureStatus(state string) (binding.OperationStatusV1, error) {
	var value binding.OperationStatusV1
	err := value.State.UnmarshalJSON([]byte(`"` + state + `"`))
	return value, err
}

type activityProviderFixture struct {
	backend.OperationProvider

	vectors     pythonVectors
	starts      int
	cancels     int
	cancelError error
}

func (fixture *activityProviderFixture) OperationCapabilities(context.Context) (binding.BackendOperationCapabilitiesV1, error) {
	return fixture.vectors.Capabilities, nil
}
func (fixture *activityProviderFixture) CheckOperation(context.Context, binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	return fixture.vectors.Admission, nil
}
func (fixture *activityProviderFixture) StartOperation(_ context.Context, request binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	fixture.starts++
	reference, err := decodeOperation(fixture.vectors.Starts[0].Payload)
	if err != nil {
		return binding.BackendOperationResponseV1{}, err
	}
	bound, _ := request.Binding.Value()
	encoded, err := json.Marshal(map[string]any{"schema_version": "backend-operation-response/v1", "binding": bound, "request_digest": reference.RequestDigest,
		"sequence": 2, "message": map[string]any{"kind": "acknowledgement", "disposition": "accepted", "reason": nil}})
	var response binding.BackendOperationResponseV1
	if err != nil {
		return response, err
	}
	return response, json.Unmarshal(encoded, &response)
}

func TestActivityTimeoutRetainsPhysicalCapacity(t *testing.T) {
	executor, err := execution.NewLocal(1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := executor.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	entered, release := make(chan struct{}), make(chan struct{})
	releaseCallback := sync.OnceFunc(func() { close(release) })
	defer releaseCallback()
	done := make(chan error, 1)
	go func() {
		_, err := runJob(t.Context(), executor, execution.Effect, 100*time.Millisecond, func(context.Context) (string, error) {
			close(entered)
			<-release
			return "running", nil
		})
		done <- err
	}()
	<-entered
	if err := <-done; err == nil {
		t.Fatal("blocked callback did not time out")
	}
	succeeding := func(context.Context) (string, error) { return "succeeded", nil }
	if _, err := runJob(t.Context(), executor, execution.Effect, time.Second, succeeding); err == nil {
		t.Fatal("timed-out effect released the physical slot early")
	}
	if state, err := runJob(t.Context(), executor, execution.Control, time.Second, succeeding); err != nil || state != "succeeded" {
		t.Fatalf("control lane was blocked: %q, %v", state, err)
	}
	releaseCallback()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for executor.PendingCalls() != 0 {
		select {
		case <-ctx.Done():
			t.Fatal("the exited callback kept its effect slot")
		case <-ticker.C:
		}
	}
	if state, err := runJob(ctx, executor, execution.Effect, time.Second, succeeding); err != nil || state != "succeeded" {
		t.Fatalf("the effect slot could not be reused: %q, %v", state, err)
	}
}

func TestCancellationGrantBindingDefaults(t *testing.T) {
	fixture := readPythonVectors(t)
	cfg := DefaultConfiguration()
	cfg.WorkerIdentity = "worker-1"
	authority := &activityAuthorityFixture{request: fixture.Request, control: fixture.Control}
	component := &activityProviderFixture{vectors: fixture}
	activities, err := newOperationActivities(cfg, WorkerOptions{Provider: component, EffectAuthority: authority, ControlAuthority: authority}, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := errors.Join(activities.calls.Close(), activities.jobs.Close()); closeErr != nil {
			t.Error(closeErr)
		}
	})
	if _, err = activities.supervise(t.Context(), fixture.Starts[1].Payload, fixture.Starts[1].ID); err != nil || component.cancels != 1 {
		t.Fatalf("equivalent defaulted grant delivered %d times: %v", component.cancels, err)
	}
	t.Run("wrong observation action", func(t *testing.T) {
		operation := fixture.Starts[0]
		state, observeErr := activities.observe(t.Context(), operation.Payload, operation.ID)
		if observeErr != nil || state != indeterminateState || authority.observations != 1 || component.cancels != 1 {
			t.Fatalf("wrong observation grant gave %q, %v, %d grants, %d cancellation calls", state, observeErr, authority.observations, component.cancels)
		}
	})
	bound, _ := fixture.Control.Binding.Value()
	if err = bound.BackendId.UnmarshalJSON([]byte(`"foreign"`)); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(bound)
	if err != nil {
		t.Fatal(err)
	}
	if err = authority.control.Binding.UnmarshalJSON(raw); err != nil {
		t.Fatal(err)
	}
	if _, err = activities.supervise(t.Context(), fixture.Starts[1].Payload, fixture.Starts[1].ID); err == nil || component.cancels != 1 {
		t.Fatalf("changed binding delivered another control: %v", err)
	}
}

func TestCancellationProviderFailureIsRedacted(t *testing.T) {
	fixture := readPythonVectors(t)
	cfg := DefaultConfiguration()
	cfg.WorkerIdentity = "worker-1"
	authority := &activityAuthorityFixture{request: fixture.Request, control: fixture.Control}
	privateError := sdktemporal.NewApplicationErrorWithCause("private provider message", "private provider type",
		errors.New("private provider cause"), "private provider details")
	component := &activityProviderFixture{vectors: fixture, cancelError: privateError}
	activities, err := newOperationActivities(cfg, WorkerOptions{Provider: component, EffectAuthority: authority, ControlAuthority: authority}, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := errors.Join(activities.calls.Close(), activities.jobs.Close()); closeErr != nil {
			t.Error(closeErr)
		}
	})
	state, err := activities.supervise(t.Context(), fixture.Starts[1].Payload, fixture.Starts[1].ID)
	if state != "" || err == nil || component.cancels != 1 {
		t.Fatalf("cancellation delivered %d times, state %q, error %v", component.cancels, state, err)
	}
	assertTemporalFailureRedacted(t, err)
}

func assertTemporalFailureRedacted(t *testing.T, err error) {
	t.Helper()
	serialized := sdktemporal.GetDefaultFailureConverter().ErrorToFailure(err)
	info := serialized.GetApplicationFailureInfo()
	if serialized.GetMessage() != "Temporal activity outcome could not be established" || serialized.GetCause() != nil ||
		info.GetType() != "delivery-failed" || !info.GetNonRetryable() || info.GetDetails() != nil {
		t.Fatal("Temporal activity failure retained private information")
	}
}

func TestControlGrantExpiresBeforeBackendEntry(t *testing.T) {
	executor, err := execution.NewLocal(1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := executor.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	reads := 0
	remaining := func() time.Duration {
		reads++
		if reads == 1 {
			return time.Second
		}
		return 0
	}
	providerCalled := false
	_, err = callGranted(t.Context(), executor, execution.Control, remaining, func(context.Context) (binding.BackendOperationResponseV1, error) {
		providerCalled = true
		return binding.BackendOperationResponseV1{}, nil
	})
	if err == nil || providerCalled {
		t.Fatalf("expired grant reached the backend: %v", err)
	}
}

func (fixture *activityAuthorityFixture) ClaimControl(context.Context, execution.EngineReference, string) (execution.ControlDeliveryGrant, error) {
	return execution.ControlDeliveryGrant{Control: fixture.control, RemainingBudget: 500 * time.Millisecond}, nil
}

func (fixture *activityAuthorityFixture) Observation(context.Context, execution.EngineReference) (execution.ControlDeliveryGrant, error) {
	fixture.observations++
	return execution.ControlDeliveryGrant{Control: fixture.control, RemainingBudget: 500 * time.Millisecond}, nil
}

func (fixture *activityProviderFixture) CancelOperation(_ context.Context, control binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	fixture.cancels++
	var response binding.BackendOperationResponseV1
	if fixture.cancelError != nil {
		return response, fixture.cancelError
	}
	bound, _ := control.Binding.Value()
	id, _ := control.ControlId.Value()
	requestDigest, _ := control.RequestDigest.Value()
	controlDigest, err := delivery.CanonicalDigest(control)
	if err != nil {
		return response, err
	}
	raw, err := json.Marshal(map[string]any{"schema_version": "backend-operation-response/v1", "binding": bound, "request_digest": requestDigest,
		"sequence": 3, "message": map[string]any{"kind": "control", "control_id": id, "control_digest": controlDigest, "disposition": "accepted"}})
	if err != nil {
		return response, err
	}
	return response, json.Unmarshal(raw, &response)
}
