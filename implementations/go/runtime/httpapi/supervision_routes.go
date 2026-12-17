package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

func supervisionRoutes() map[string]routeFunc {
	return map[string]routeFunc{
		"POST /execution/stop":                                             stopExecution,
		"POST /operations/{operation_id}/controls":                         submitControl,
		"GET /operations/{operation_id}/controls/{control_id}":             readControl,
		"POST /operations/{operation_id}/absence-resolution":               resolveAbsence,
		"GET /operations/{operation_id}/invocation":                        readInvocation,
		"POST /operations/{operation_id}/invocation/grant":                 grantInvocation,
		"POST /operations/{operation_id}/invocation/observations":          recordObservation,
		"POST /operations/{operation_id}/invocation/controls/{control_id}": claimControl,
		"POST /operations/{operation_id}/invocation/responses":             publishResponse,
		"POST /operations/{operation_id}/invocation/indeterminate":         markIndeterminate,
	}
}

func supervisionResult(body any, err error) (any, string, int, error) {
	status := 200
	if err != nil {
		category, known := fault.CategoryOf(err)
		if !known {
			return nil, "", 500, err
		}
		status = 409
		switch category {
		case fault.Authorization, fault.NotFound:
			status = 404
		case fault.Operational:
			status = 503
		case fault.InvalidInput, fault.Conflict, fault.EvidenceIntegrity:
			status = 409
		}
	}
	return body, "", status, nil
}

func stopExecution(f routeContext, r *http.Request, _ []byte) (any, string, int, error) {
	if err := f.plane.StopAdmission(r.Context(), f.identity); err != nil {
		return supervisionResult(nil, err)
	}
	return nil, "", 204, nil
}
func submitControl(f routeContext, r *http.Request, raw []byte) (any, string, int, error) {
	var command binding.BackendOperationControlV1
	if !portableBody(raw, "backend-operation-control-v1", &command) {
		return nil, "", 422, nil
	}
	bound, _ := command.Binding.Value()
	id, _ := bound.OperationId.Value()
	if id != r.PathValue("operation_id") {
		return nil, "", 409, nil
	}
	result, err := f.plane.SubmitOperationControl(r.Context(), f.identity, command)
	return supervisionResult(result, err)
}
func readControl(f routeContext, r *http.Request, _ []byte) (any, string, int, error) {
	response, err := f.plane.ControlResponse(r.Context(), f.identity, r.PathValue("operation_id"), r.PathValue("control_id"))
	return supervisionResult(response, err)
}
func resolveAbsence(f routeContext, r *http.Request, raw []byte) (any, string, int, error) {
	var body struct {
		ControlID string `json:"control_id"`
	}
	if !decodeBody(raw, &body) || !contextString(body.ControlID) {
		return nil, "", 422, nil
	}
	result, err := f.plane.ResolveBackendAbsence(r.Context(), f.identity, r.PathValue("operation_id"), body.ControlID, r.Header.Get(idempotencyKeyHeader))
	return supervisionResult(result, err)
}

//nolint:ireturn // WorkerAuthority is the approved runtime protocol.
func workerFor(f routeContext, r *http.Request) (execution.WorkerAuthority, execution.EngineReference, error) {
	reference, err := control.WorkerReference(r.Context(), f.plane, f.identity, r.PathValue("operation_id"))
	if err != nil {
		return nil, reference, err
	}
	worker, err := f.plane.WorkerAuthority(r.Context(), f.identity)
	return worker, reference, err
}
func readInvocation(f routeContext, r *http.Request, _ []byte) (any, string, int, error) {
	worker, reference, err := workerFor(f, r)
	if err != nil {
		return supervisionResult(nil, err)
	}
	request, err := worker.Request(r.Context(), reference)
	return supervisionResult(request, err)
}
func grantInvocation(f routeContext, r *http.Request, raw []byte) (any, string, int, error) {
	var body struct {
		Binding      json.RawMessage                        `json:"binding"`
		Capabilities binding.BackendOperationCapabilitiesV1 `json:"capabilities"`
		Admission    binding.BackendOperationResponseV1     `json:"admission"`
	}
	if !decodeBody(raw, &body) || !portableCarrier("backend-operation-capabilities-v1", body.Capabilities) || !portableCarrier("backend-operation-response-v1", body.Admission) {
		return nil, "", 422, nil
	}
	return withBoundWorker(f, r, body.Binding, func(worker execution.WorkerAuthority, reference execution.EngineReference) (any, error) {
		grant, err := worker.Claim(r.Context(), reference, body.Capabilities, body.Admission)
		return map[string]any{schemaVersionKey: "raes-invocation-grant/v1", "request": grant.Request, "remaining_budget_ms": grant.RemainingBudget.Milliseconds()}, err
	})
}
func recordObservation(f routeContext, r *http.Request, raw []byte) (any, string, int, error) {
	var command binding.BackendOperationControlV1
	if !portableBody(raw, "backend-operation-control-v1", &command) {
		return nil, "", 422, nil
	}
	bound, _ := command.Binding.Value()
	id, _ := bound.OperationId.Value()
	if id != r.PathValue("operation_id") {
		return nil, "", 409, nil
	}
	grant, err := control.RecordWorkerObservation(r.Context(), f.plane, f.identity, command)
	return supervisionResult(controlGrant(grant), err)
}
func claimControl(f routeContext, r *http.Request, _ []byte) (any, string, int, error) {
	worker, reference, err := workerFor(f, r)
	if err != nil {
		return supervisionResult(nil, err)
	}
	grant, err := worker.ClaimControl(r.Context(), reference, r.PathValue("control_id"))
	return supervisionResult(controlGrant(grant), err)
}
func controlGrant(grant execution.ControlDeliveryGrant) any {
	return map[string]any{schemaVersionKey: "raes-control-grant/v1", controlLane: grant.Control, "remaining_budget_ms": grant.RemainingBudget.Milliseconds()}
}
func publishResponse(f routeContext, r *http.Request, raw []byte) (any, string, int, error) {
	var response binding.BackendOperationResponseV1
	if !portableBody(raw, "backend-operation-response-v1", &response) {
		return nil, "", 422, nil
	}
	bound, _ := response.Binding.Value()
	body, err := json.Marshal(bound)
	if err != nil {
		return nil, "", 500, err
	}
	return withBoundWorker(f, r, body, func(worker execution.WorkerAuthority, reference execution.EngineReference) (any, error) {
		return worker.Publish(r.Context(), reference, response)
	})
}
func markIndeterminate(f routeContext, r *http.Request, raw []byte) (any, string, int, error) {
	return withBoundWorker(f, r, raw, func(worker execution.WorkerAuthority, reference execution.EngineReference) (any, error) {
		return worker.Indeterminate(r.Context(), reference)
	})
}

func withBoundWorker(f routeContext, r *http.Request, raw json.RawMessage, call func(execution.WorkerAuthority, execution.EngineReference) (any, error)) (any, string, int, error) {
	var pathBinding struct {
		OperationID string `json:"operation_id"`
	}
	if json.Unmarshal(raw, &pathBinding) != nil || pathBinding.OperationID == "" {
		return nil, "", 422, nil //nolint:nilerr // The fixed HTTP status carries the request-validation refusal.
	}
	if pathBinding.OperationID != r.PathValue("operation_id") {
		return nil, "", 409, nil
	}
	worker, reference, err := workerFor(f, r)
	if err != nil {
		return supervisionResult(nil, err)
	}
	request, err := worker.Request(r.Context(), reference)
	if err != nil {
		return supervisionResult(nil, err)
	}
	bound, _ := request.Binding.Value()
	if !sameJSON(raw, bound) {
		return nil, "", 409, nil
	}
	result, err := call(worker, reference)
	return supervisionResult(result, err)
}

type sequenceBody struct {
	SchemaVersion  *string `json:"schema_version"`
	EngineID       string  `json:"engine_id"`
	Kind           string  `json:"kind"`
	ExecutionID    string  `json:"execution_id"`
	ScopeID        string  `json:"scope_id"`
	RequestDigest  string  `json:"request_digest"`
	WorkerID       string  `json:"worker_id"`
	StateQueue     string  `json:"state_queue"`
	ActivityBudget *int64  `json:"activity_budget_ms"`
	PollInterval   *int64  `json:"poll_interval_ms"`
}

func runtimeProgress(f routeContext, r *http.Request, raw []byte) (any, string, int, error) {
	body := sequenceBody{SchemaVersion: new("raes-runtime-sequence/v1"), ActivityBudget: new(int64(60_000)), PollInterval: new(int64(1000))}
	if !decodeBody(raw, &body) || body.SchemaVersion == nil || body.ActivityBudget == nil || body.PollInterval == nil || *body.SchemaVersion != "raes-runtime-sequence/v1" || body.Kind != "run" && body.Kind != "experiment" || !sha256Digest(body.EngineID) || !sha256Digest(body.RequestDigest) || !contextString(body.ExecutionID) || !contextString(body.ScopeID) || !contextString(body.WorkerID) || !contextString(body.StateQueue) || len([]rune(body.StateQueue)) > 128 || *body.ActivityBudget < 1 || *body.ActivityBudget > 300_000 || *body.PollInterval < 100 || *body.PollInterval > 60_000 {
		return nil, "", 422, nil
	}
	result, err := f.plane.AdvanceSequence(r.Context(), f.identity, execution.RuntimeSequenceReference{SchemaVersion: *body.SchemaVersion, EngineID: body.EngineID, Kind: body.Kind, ExecutionID: body.ExecutionID, ScopeID: body.ScopeID, RequestDigest: body.RequestDigest, WorkerID: body.WorkerID, StateQueue: body.StateQueue, ActivityBudget: time.Duration(*body.ActivityBudget) * time.Millisecond, PollInterval: time.Duration(*body.PollInterval) * time.Millisecond})
	return supervisionResult(result, err)
}
func sha256Digest(value string) bool {
	if len(value) != 71 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	for _, char := range value[7:] {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}
