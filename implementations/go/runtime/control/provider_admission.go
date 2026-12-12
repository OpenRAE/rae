package control

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type providerCommand struct {
	artifact, digest, attempt string
	policies                  []admission.Fragment
	budget                    time.Duration
	workflow                  *binding.WorkflowStepDispatchV1
}

func (p *runtimeOwner) providerCommand(request effectRequest) (providerCommand, error) {
	document, err := transportObject(request.plan)
	step, workflow := request.plan.(binding.WorkflowStepDispatchV1)
	if purpose := document["purpose"]; err != nil || !workflow && purpose != nil && purpose != executionPhase {
		return providerCommand{}, invalidCommand()
	}
	artifact, _ := document[keyOperationID].(string)
	if artifact != "" && !validReference(artifact) {
		return providerCommand{}, invalidCommand()
	}
	digest, err := commitmentOf(map[string]any{keyDomain: request.kind, keyPlan: document})
	if err != nil {
		return providerCommand{}, err
	}
	mac := hmac.New(sha256.New, p.commandKey[:])
	mac.Write([]byte("raes-native-command/v1\x00" + digest))
	command := providerCommand{artifact: artifact, digest: "sha256:" + hex.EncodeToString(mac.Sum(nil)), budget: p.supervision.Execution}
	command.attempt, _ = document["inventory_attempt_id"].(string)
	if workflow {
		return p.bindProviderStepCommand(command, step, document)
	}
	err = p.admitOrdinaryPlanPolicies(&command, document)
	return command, err
}

func (p *runtimeOwner) admitOrdinaryPlanPolicies(command *providerCommand, document map[string]any) error {
	operations, _ := document["operations"].([]any)
	for _, item := range operations {
		operation, _ := item.(map[string]any)
		if err := p.admitProviderPolicies(command, operation); err != nil {
			return err
		}
	}
	return nil
}

func (p *runtimeOwner) planExecutionBudget(plan any) (time.Duration, error) {
	document, err := transportObject(plan)
	if err != nil {
		return 0, err
	}
	command := providerCommand{budget: p.supervision.Execution}
	err = p.admitOrdinaryPlanPolicies(&command, document)
	return command.budget, err
}

func (p *runtimeOwner) bindProviderStepCommand(command providerCommand, step binding.WorkflowStepDispatchV1, document map[string]any) (providerCommand, error) {
	budget, _ := document["remaining_budget_ms"].(json.Number)
	milliseconds, err := budget.Int64()
	artifact, _ := step.DispatchId.Value()
	if err != nil || milliseconds < 1 || milliseconds > 1<<31-1 || !validReference(artifact) {
		return providerCommand{}, invalidCommand()
	}
	command.artifact, command.workflow = artifact, &step
	command.budget = min(command.budget, time.Duration(milliseconds)*time.Millisecond)
	if err := p.admitProviderPolicies(&command, document); err != nil {
		return providerCommand{}, err
	}
	return command, nil
}

func (p *runtimeOwner) admitProviderPolicies(command *providerCommand, operation map[string]any) error {
	policies, _ := operation["execution_policy_scopes"].([]any)
	for _, candidate := range append([]any{operation["execution_policy"]}, policies...) {
		if candidate == nil {
			continue
		}
		effective, budget, err := p.admitApparatusPolicy(candidate)
		if err != nil {
			return err
		}
		if budget != 0 {
			command.budget = min(command.budget, budget)
		}
		command.policies = append(command.policies, effective)
	}
	return nil
}

//nolint:ireturn // The shared admission owner returns a sealed policy.
func (p *runtimeOwner) admitApparatusPolicy(candidate any) (admission.Fragment, time.Duration, error) {
	effective, err := admission.AdmitFragment(p.validator, admission.OperationExecutionPolicy, candidate, snapshotLimits())
	if err != nil {
		return nil, 0, err
	}
	body, _ := effective.Document().(map[string]any)
	policy, _ := body["policy"].(map[string]any)
	retry, _ := policy[retryPhase].(map[string]any)
	if policy["response"] != terminateAction || policy["validity"] != "preserve" ||
		policy["clock_basis"] != "apparatus" || policy["on_exhausted"] != terminateAction ||
		retry["max_attempts"] != json.Number("1") {
		return nil, 0, fault.New(fault.Conflict, "runtime-provider-policy-unsupported", nil)
	}
	budget, present := policy["budget_ms"].(json.Number)
	if !present {
		return effective, 0, nil
	}
	milliseconds, err := budget.Int64()
	if err != nil || milliseconds < 1 || milliseconds > 1<<31-1 {
		return nil, 0, invalidCommand()
	}
	return effective, time.Duration(milliseconds) * time.Millisecond, nil
}

func (p *runtimeOwner) newProviderRequest(record provider.OperationRecord, command providerCommand, baseline provider.SnapshotState,
	inject *binding.InjectOccurrenceV1) (binding.BackendOperationRequestV1, error) {
	receipt := record.Receipt()
	id, _ := receipt.OperationId.Value()
	authority, _ := receipt.Context.Value()
	submitted, _ := receipt.SubmittedAt.Value()
	kind, _ := receipt.Domain.Value()
	guarantees := extendGuarantees(make([]string, 0, len(p.guarantees)), p.guarantees...)
	budget := command.budget.Milliseconds()
	contract, artifact, boundDigest := string(kind)+"-plan-v1", id, command.digest
	var requirementRefs any = []any{}
	if inject != nil {
		document, err := normalizedInjectOccurrence(*inject)
		if err != nil {
			return binding.BackendOperationRequestV1{}, err
		}
		boundDigest, err = commitmentOf(document)
		if err != nil {
			return binding.BackendOperationRequestV1{}, err
		}
		trigger, _ := inject.Request.Value()
		artifact, _ = trigger.OccurrenceId.Value()
		contract = "inject-occurrence-v1"
		if refs, present := inject.EvidenceRequirements.Value(); present {
			requirementRefs = refs
		}
		guarantees = extendGuarantees(guarantees, "effect-observation", "cessation-evidence")
	}
	worker := "local:" + p.deployment
	if p.workerID != "" {
		worker = p.workerID
	}
	var request binding.BackendOperationRequestV1
	attempt := command.attempt
	if attempt == "" {
		attempt = "attempt:" + operationID()
	}
	document := map[string]any{
		keySchemaVersion: "backend-operation-request/v1",
		keyBinding: map[string]any{
			keyOperationID: id, keyInvocationID: operationID(), keyAttemptID: attempt,
			"worker_id": worker, "deployment_id": p.deployment, "owner_generation": p.generation,
			keyExecutionGeneration: 1, "backend_id": p.target.name, "baseline_revision": strconv.FormatInt(baseline.Revision, 10),
			"context": authority, "effect_scope": map[string]any{keyKind: "target-run", "addresses": []string{}, "independence": nil},
		},
		"command":          map[string]any{keyContractID: contract, keyArtifactID: artifact, keyDigest: boundDigest},
		"requirement_refs": requirementRefs, keyRequiredGuarantees: guarantees,
		keyBudget: map[string]any{keyOriginID: "execution:" + id, keyStartedAt: submitted, keyLimitMS: budget, keyRemainingMS: budget},
	}
	if command.workflow != nil {
		document["workflow_step"] = command.workflow
		document["command"] = map[string]any{keyContractID: "workflow-step-dispatch-v1", keyArtifactID: command.artifact, keyDigest: command.digest}
	}
	err := encodeTo(document, &request)
	return request, err
}

func extendGuarantees(existing []string, required ...string) []string {
	for _, guarantee := range required {
		if !slices.Contains(existing, guarantee) {
			existing = append(existing, guarantee)
		}
	}
	return existing
}

type providerAdmissionContext struct{ request, capabilities, response []byte }

func (c providerAdmissionContext) OperationRequest() []byte      { return c.request }
func (c providerAdmissionContext) InstalledCapabilities() []byte { return c.capabilities }
func (c providerAdmissionContext) AdmissionResponse() []byte     { return c.response }

type providerWillingness struct {
	capabilityDigest string
	response         binding.BackendOperationResponseV1
}

func beginProviderBudget(limit time.Duration) func() time.Duration {
	elapsed := clock.StartElapsed()
	return func() time.Duration { return (limit - elapsed()).Truncate(time.Millisecond) }
}

func (p *runtimeOwner) providerWillingness(ctx context.Context, request binding.BackendOperationRequestV1, command providerCommand, remaining func() time.Duration) (providerWillingness, error) {
	operations := p.target.components.Operations
	caps, err := boundedCall(ctx, p, execution.Control, min(remaining(), p.supervision.Admission), operations.OperationCapabilities)
	if err != nil || admission.CheckTransport(caps, snapshotLimits()) != nil {
		return providerWillingness{}, invalidCommand()
	}
	requestBody, err := json.Marshal(request)
	if err != nil || p.validator.CheckPortable("backend-operation-request-v1", requestBody, snapshotLimits()) != nil {
		return providerWillingness{}, invalidCommand()
	}
	var detached binding.BackendOperationRequestV1
	if decodeErr := json.Unmarshal(requestBody, &detached); decodeErr != nil {
		return providerWillingness{}, decodeErr
	}
	response, err := boundedCall(ctx, p, execution.Control, min(remaining(), p.supervision.Admission), func(ctx context.Context) (binding.BackendOperationResponseV1, error) {
		return operations.CheckOperation(ctx, detached)
	})
	if err != nil || admission.CheckTransport(response, snapshotLimits()) != nil {
		return providerWillingness{}, invalidCommand()
	}
	return p.checkProviderWillingness(requestBody, caps, response, command)
}

func (p *runtimeOwner) checkProviderWillingness(requestBody []byte, caps binding.BackendOperationCapabilitiesV1,
	response binding.BackendOperationResponseV1, command providerCommand) (providerWillingness, error) {
	if admission.CheckTransport(caps, snapshotLimits()) != nil || admission.CheckTransport(response, snapshotLimits()) != nil {
		return providerWillingness{}, invalidCommand()
	}
	capabilities, err := json.Marshal(caps)
	if err != nil {
		return providerWillingness{}, err
	}
	body, err := json.Marshal(response)
	if err != nil || json.Unmarshal(body, &response) != nil {
		return providerWillingness{}, invalidCommand()
	}
	authority := providerAdmissionContext{requestBody, capabilities, body}
	if _, err := p.validator.Validate("backend-operation-capabilities-v1", capabilities, snapshotLimits(), authority); err != nil {
		return providerWillingness{}, err
	}
	if err := p.checkProviderPolicy(caps, command.policies); err != nil {
		return providerWillingness{}, err
	}
	var message struct {
		CapabilityDigest string `json:"capability_digest"`
	}
	rawMessage, _ := response.Message.Value()
	if err := json.Unmarshal(rawMessage, &message); err != nil || message.CapabilityDigest == "" {
		return providerWillingness{}, invalidCommand()
	}
	return providerWillingness{message.CapabilityDigest, response}, nil
}

func (p *runtimeOwner) checkProviderPolicy(caps binding.BackendOperationCapabilitiesV1, policies []admission.Fragment) error {
	if len(policies) == 0 {
		return nil
	}
	var support admission.Fragment
	body, present := caps.ExecutionPolicy.Value()
	if present {
		document, err := transportObject(body)
		if err != nil {
			return err
		}
		support, err = admission.AdmitFragment(p.validator, admission.OperationPolicyCapabilities, document, snapshotLimits())
		if err != nil {
			return err
		}
	}
	for _, policy := range policies {
		if gaps, err := admission.ExecutionPolicyCapabilityGaps(policy, support); err != nil || len(gaps) != 0 {
			return fault.New(fault.Conflict, "runtime-provider-policy-unsupported", nil)
		}
	}
	return nil
}
