package result

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

func invalidResult() error {
	return fault.New(fault.EvidenceIntegrity, "runtime-result-invalid", nil)
}

func limits() ingress.Limits { return ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64} }

type responseContext struct{ request, control []byte }

func (c responseContext) OperationRequest() []byte { return c.request }
func (c responseContext) OperationControl() []byte { return c.control }

// AdmitResult checks that a response belongs to the exact admitted request.
func AdmitResult(context Context, result binding.BackendOperationResponseV1) (validation.Value, error) {
	if context.Validator == nil || !sameOperation(context) {
		return validation.Value{}, invalidResult()
	}
	request, err := encodeCarrier(context.Request)
	if err != nil {
		return validation.Value{}, err
	}
	var control []byte
	if context.ControlRequest != nil {
		control, err = encodeCarrier(*context.ControlRequest)
		if err != nil {
			return validation.Value{}, err
		}
	}
	response, err := encodeCarrier(result)
	if err != nil {
		return validation.Value{}, err
	}
	out, err := context.Validator.Validate("backend-operation-response-v1", response, limits(), responseContext{request, control})
	if err != nil {
		return validation.Value{}, invalidResult()
	}
	return out, nil
}

func sameOperation(c Context) bool {
	request, _ := c.Request.Binding.Value()
	bindingContext, _ := request.Context.Value()
	boundOperation, _ := request.OperationId.Value()
	operation, _ := c.Operation.OperationId.Value()
	requestTarget, _ := bindingContext.TargetScope.Value()
	requestRun, _ := bindingContext.RunScope.Value()
	installed, _ := c.InstalledCapabilities.BackendId.Value()
	requestBackend, _ := request.BackendId.Value()
	return operation != "" && operation == boundOperation &&
		requestTarget != "" && requestTarget == c.TargetScope &&
		requestRun != "" && requestRun == c.RunScope && installed != "" && installed == requestBackend
}

func encodeCarrier(carrier any) ([]byte, error) {
	if admission.CheckTransport(carrier, limits()) != nil {
		return nil, invalidResult()
	}
	raw, err := json.Marshal(carrier)
	if err != nil {
		return nil, invalidResult()
	}
	return raw, nil
}

// AdmitApplyResult checks and detaches a native result before publication.
func AdmitApplyResult(context Context, result runtimecontract.ApplyResult) (runtimecontract.ApplyResult, error) {
	if context.Validator == nil || admission.CheckPreparedSnapshot(result.Snapshot) != nil ||
		!validChangedAddresses(result.ChangedAddresses) || !validDiagnostics(result) {
		return runtimecontract.ApplyResult{}, invalidResult()
	}
	raw, err := encodeCarrier(result.Snapshot)
	if err != nil || context.Validator.CheckPortable("runtime-snapshot-v1", raw, limits()) != nil ||
		!appendOnlyHistory(context.Predecessor, result.Snapshot) || runtimecontract.CheckSnapshotResults(raw) != nil {
		return runtimecontract.ApplyResult{}, invalidResult()
	}
	details, err := copyDetails(result.Details)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	observations, err := copyObservations(result.OperationalRealizationObservations)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	materialization, err := copyMaterialization(result.MaterializationAttestation)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	var snapshot binding.RuntimeSnapshotV1
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return runtimecontract.ApplyResult{}, invalidResult()
	}
	out := result
	out.Snapshot, out.Details = snapshot, details
	out.OperationalRealizationObservations, out.MaterializationAttestation = observations, materialization
	out.ChangedAddresses = slices.Clone(result.ChangedAddresses)
	out.Diagnostics = slices.Clone(result.Diagnostics)
	for i, diagnostic := range out.Diagnostics {
		if diagnostic.Range != nil {
			out.Diagnostics[i].Range = new(*diagnostic.Range)
		}
	}
	return out, nil
}

func validChangedAddresses(changed []string) bool {
	if len(changed) > 16384 {
		return false
	}
	seen := make(map[string]bool, len(changed))
	for _, candidate := range changed {
		if !address.Valid(candidate) || seen[candidate] {
			return false
		}
		seen[candidate] = true
	}
	return true
}

func validDiagnostics(result runtimecontract.ApplyResult) bool {
	if len(result.Diagnostics) > 1024 {
		return false
	}
	for _, finding := range result.Diagnostics {
		switch finding.Severity {
		case "error", "warning", "info":
		default:
			return false
		}
		if strings.TrimSpace(finding.Code) == "" || strings.TrimSpace(finding.Domain) == "" || strings.TrimSpace(finding.Message) == "" ||
			!utf8.ValidString(finding.Code) || !utf8.ValidString(finding.Message) ||
			len(finding.Code) > 1024 || len(finding.Message) > 65536 {
			return false
		}
	}
	return true
}

func copyDetails(details map[string]any) (map[string]any, error) {
	if details == nil {
		return nil, nil //nolint:nilnil // An optional native result may omit details.
	}
	const limit = 64 << 20
	bounds := ingress.Limits{MaxBytes: limit, MaxDepth: 64}
	if admission.CheckTransportTree(details, bounds) != nil {
		return nil, invalidResult()
	}
	data, err := json.Marshal(details)
	if err != nil || len(data) > limit {
		return nil, invalidResult()
	}
	document, err := ingress.Parse(data, bounds, ingress.Object)
	if err != nil {
		return nil, invalidResult()
	}
	out, ok := document.(map[string]any)
	if !ok {
		return nil, invalidResult()
	}
	return out, nil
}

func copyMaterialization(submission *runtimecontract.MaterializationSubmission) (*runtimecontract.MaterializationSubmission, error) {
	if submission == nil {
		return nil, nil //nolint:nilnil // An effect may have no materialization attestation.
	}
	detached, err := runtimecontract.NewMaterializationSubmission(submission.SDL)
	if err != nil || detached.ContractID != submission.ContractID {
		return nil, invalidResult()
	}
	return &detached, nil
}

func copyObservations(observations []runtimecontract.RealizationObservationDisclosure) ([]runtimecontract.RealizationObservationDisclosure, error) {
	if len(observations) > 16384 {
		return nil, invalidResult()
	}
	for _, item := range observations {
		if !address.Valid(item.Address) || len(item.FieldPath) > 2048 {
			return nil, invalidResult()
		}
	}
	//nolint:musttag // JSON detaches the contract carrier in memory.
	data, err := json.Marshal(observations)
	if err != nil || len(data) > limits().MaxBytes {
		return nil, invalidResult()
	}
	var detached []runtimecontract.RealizationObservationDisclosure
	//nolint:musttag // JSON detaches the contract carrier in memory.
	if err := json.Unmarshal(data, &detached); err != nil {
		return nil, invalidResult()
	}
	return detached, nil
}

func appendOnlyHistory(before, after binding.RuntimeSnapshotV1) bool {
	return extends(before.OrchestrationHistory, after.OrchestrationHistory) &&
		extends(before.EvaluationHistory, after.EvaluationHistory) &&
		extends(before.ParticipantEpisodeHistory, after.ParticipantEpisodeHistory) &&
		extends(before.ParticipantBehaviorHistory, after.ParticipantBehaviorHistory) &&
		extends(before.ParticipantOutcomeHistory, after.ParticipantOutcomeHistory) &&
		extends(before.ParticipantControlHistory, after.ParticipantControlHistory) &&
		extends(before.ParticipantControlEvaluationHistory, after.ParticipantControlEvaluationHistory) &&
		extends(before.ParticipantCrossingHistory, after.ParticipantCrossingHistory) &&
		extends(before.ParticipantEpisodeClosureRecords, after.ParticipantEpisodeClosureRecords) &&
		extends(before.MixedCompositionHistory, after.MixedCompositionHistory) &&
		extends(before.SharedStateHistory, after.SharedStateHistory) &&
		extends(before.InformationStateHistory, after.InformationStateHistory) &&
		preserves(before.ParticipantResourceBudgetEvents, after.ParticipantResourceBudgetEvents)
}

func preserves[T any](before, after binding.Field[map[string]T]) bool {
	prior, _ := before.Value()
	next, _ := after.Value()
	for key, record := range prior {
		candidate, found := next[key]
		if !found || !sameWire(record, candidate) {
			return false
		}
	}
	return true
}

func extends[T any](before, after binding.Field[map[string][]T]) bool {
	prior, _ := before.Value()
	next, _ := after.Value()
	for key, history := range prior {
		candidate, found := next[key]
		if !found || len(candidate) < len(history) ||
			!slices.EqualFunc(history, candidate[:len(history)], sameWire[T]) {
			return false
		}
	}
	return true
}

func sameWire[T any](left, right T) bool {
	a, leftErr := json.Marshal(left)
	b, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && bytes.Equal(a, b)
}

// AdmitStepResult checks the response's identity and commitment to one dispatch.
func AdmitStepResult(ctx context.Context, validation Context, request binding.WorkflowStepDispatchV1, response binding.WorkflowStepResponseV1) (binding.WorkflowStepResponseV1, error) {
	if err := ctx.Err(); err != nil {
		return binding.WorkflowStepResponseV1{}, err
	}
	if validation.Validator == nil {
		return binding.WorkflowStepResponseV1{}, invalidResult()
	}
	dispatch, err := encodeCarrier(request)
	if err != nil {
		return binding.WorkflowStepResponseV1{}, err
	}
	commitment, err := admission.WorkflowStepDispatchDigest(validation.Validator, dispatch)
	raw, responseErr := encodeCarrier(response)
	actual, _ := response.DispatchDigest.Value()
	requestID, _ := request.DispatchId.Value()
	responseID, _ := response.DispatchId.Value()
	expected, _ := request.ObservationDigests.Value()
	observations, _ := response.Observations.Value()
	if err != nil || responseErr != nil || actual != commitment || responseID != requestID || !maps.Equal(observations, expected) ||
		validation.Validator.CheckPortable("workflow-step-response-v1", raw, limits()) != nil {
		return binding.WorkflowStepResponseV1{}, invalidResult()
	}
	var out binding.WorkflowStepResponseV1
	if err := json.Unmarshal(raw, &out); err != nil {
		return binding.WorkflowStepResponseV1{}, invalidResult()
	}
	return out, nil
}
