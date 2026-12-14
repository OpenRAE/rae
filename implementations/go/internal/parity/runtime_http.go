package parity

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

const injectTriggerRoute = "POST /injects/trigger"
const executionPath = "/participant-executions/{execution_scope_ref}"
const executionControlRoute = "POST " + executionPath + "/control"
const resetAction = "reset"

// runtimeHTTPRoutes maps the participant execution and inject routes of
// issue #1795 to the runtime/control API.
func runtimeHTTPRoutes() map[string]participantHTTPRoute {
	return map[string]participantHTTPRoute{
		injectTriggerRoute: injectTrigger,
		"GET " + participantOperationPath + "/inject-occurrence":              injectRead(control.ControlPlane.InjectOccurrence),
		"GET " + participantOperationPath + "/inject-outcome":                 injectRead(control.ControlPlane.InjectOutcome),
		"GET " + participantOperationPath + "/inject-correlation":             injectRead(control.ControlPlane.InjectCorrelation),
		"GET " + participantOperationPath + "/inject-result":                  injectRead(control.ControlPlane.InjectResult),
		"GET " + participantOperationPath + "/inject-capture":                 injectRead(control.ControlPlane.InjectCapture),
		"GET " + participantOperationPath + "/inject-artifacts/{artifact_id}": injectArtifact,
		"GET " + executionPath: executionState,
		executionControlRoute:  executionControl,
	}
}

// receiptHTTPCase reports a route whose admitted response is a receipt with a
// fresh operation ID.
func receiptHTTPCase(c Case) bool {
	return c.Surface == "http" && (c.Command == injectTriggerRoute || c.Command == executionControlRoute ||
		strings.HasPrefix(c.Command, "POST "+participantPath+"/episodes/"))
}

func injectTrigger(f participantHTTPFixture, r *http.Request, raw []byte) (any, string, int, error) {
	var request binding.InjectTriggerRequestV1
	if status, err := decodePortableBody(raw, "inject-trigger-request-v1", &request); status != http.StatusOK {
		return nil, "", status, err
	}
	key, _ := request.RequestKey.Value()
	if retryKeyConflict(r, key) {
		return nil, "", http.StatusConflict, nil
	}
	receipt, err := f.plane.SubmitInject(r.Context(), f.identity, request)
	status, err := participantRefusalStatus(err)
	return receipt, "", status, err
}

func injectArtifact(f participantHTTPFixture, r *http.Request, _ []byte) (any, string, int, error) {
	content, found, err := f.plane.InjectArtifact(r.Context(), f.identity, r.PathValue("operation_id"), r.PathValue("artifact_id"))
	if err == nil && !found {
		return nil, "", http.StatusNotFound, nil
	}
	status, err := participantRuntimeStatus(err, http.StatusConflict)
	return octetBody(content), "", status, err
}

// executionState has no runtime/control reader. The reference route reads the
// execution-service state of the participant runtime.
// executionState maps the reference read: an authorization or operational
// refusal keeps its status, and every other refusal is not found.
func executionState(f participantHTTPFixture, r *http.Request, _ []byte) (any, string, int, error) {
	state, revision, err := f.plane.ParticipantExecutionState(r.Context(), f.identity, r.PathValue("execution_scope_ref"))
	switch category, _ := fault.CategoryOf(err); {
	case err == nil:
		return state, strconv.FormatInt(revision, 10), http.StatusOK, nil
	case category == fault.Authorization || category == fault.Operational:
		status, statusErr := participantRefusalStatus(err)
		return nil, "", status, statusErr
	default:
		return nil, "", http.StatusNotFound, nil
	}
}

func executionControl(f participantHTTPFixture, r *http.Request, raw []byte) (any, string, int, error) {
	request, status, err := executionControlRequest(r.PathValue("execution_scope_ref"), raw)
	if status != http.StatusOK {
		return nil, "", status, err
	}
	command, err := control.ParticipantCommand(control.ParticipantCommandInput{ExecutionControl: &request})
	if err != nil {
		status, err = participantRuntimeStatus(err, http.StatusConflict)
		return nil, "", status, err
	}
	receipt, err := f.plane.Submit(r.Context(), f.identity, control.Request{
		Command: command, IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	status, err = participantRefusalStatus(err)
	return receipt, "", status, err
}

type executionControlBody struct {
	Action             string       `json:"action"`
	ExpectedGeneration *json.Number `json:"expected_generation"`
	TimeoutSeconds     *json.Number `json:"timeout_seconds"`
}

// executionControlRequest applies the reference body model. The body has no
// other members. The action is known. The generation is a natural number. A
// present timeout is a positive integer.
func executionControlRequest(scope string, raw []byte) (binding.ParticipantExecutionControlV1, int, error) {
	var request binding.ParticipantExecutionControlV1
	var body executionControlBody
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	decoder.UseNumber()
	if decoder.Decode(&body) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		return request, http.StatusUnprocessableEntity, nil //nolint:nilerr // The HTTP result carries the body refusal.
	}
	if !executionAction(body.Action) || !naturalNumber(body.ExpectedGeneration, 0) ||
		body.TimeoutSeconds != nil && !naturalNumber(body.TimeoutSeconds, 1) {
		return request, http.StatusUnprocessableEntity, nil
	}
	fields := map[string]any{
		"schema_version": "participant-execution-control/v1", "execution_scope_ref": scope,
		"action": body.Action, "expected_generation": *body.ExpectedGeneration,
	}
	if body.TimeoutSeconds != nil {
		fields["timeout_seconds"] = *body.TimeoutSeconds
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return request, 0, err
	}
	if err = json.Unmarshal(encoded, &request); err != nil {
		return request, 0, err
	}
	return request, http.StatusOK, nil
}

func executionAction(action string) bool {
	switch action {
	case "start", "pause", "resume", "drain", resetAction, "teardown":
		return true
	default:
		return false
	}
}

// naturalNumber reports an integer JSON number at or above minimum.
func naturalNumber(number *json.Number, minimum int64) bool {
	if number == nil {
		return false
	}
	value, err := number.Int64()
	return err == nil && value >= minimum
}
