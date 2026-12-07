package control

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

type resultArtifact struct {
	Contract string `json:"contract_id"`
	Digest   string `json:"digest"`
}

type providerOutcome struct {
	State   string          `json:"proposed_state"`
	Result  *resultArtifact `json:"result"`
	Effects json.RawMessage `json:"effects"`
}

func (p *runtimeOwner) admitProviderOutcome(ctx context.Context, effect effectRequest, attempt providerAttempt, response binding.BackendOperationResponseV1) settlement {
	unknown := effectRefusal(stateIndeterminate, "backend-effect-unobservable", "The runtime could not establish the backend effect.")
	body, _ := response.Message.Value()
	var message providerOutcome
	if json.Unmarshal(body, &message) != nil || message.State == stateIndeterminate {
		return unknown
	}
	verified, err := boundedCall(ctx, p, execution.Effect, min(attempt.remaining(), p.supervision.Observation), func(ctx context.Context) (bool, error) {
		requestCopy, responseCopy, err := detachProviderEvidence(attempt.request, response)
		if err != nil {
			return false, err
		}
		return p.evidence.ValidateEffects(ctx, requestCopy, responseCopy)
	})
	if err != nil || !verified {
		return unknown
	}
	out, reference, absent := admittedProviderEffects(message, unknown)
	if out.release == nil || absent {
		return out
	}
	if step := attempt.command.workflow; step != nil {
		admitted, err := p.resolveProviderStep(ctx, attempt, response, reference, *step)
		if err != nil {
			return unknown
		}
		out.providerStepResponse = &admitted
		return out
	}
	if reference == nil || reference.Contract != "runtime-snapshot-v1" {
		return unknown
	}
	return p.finishProviderOutcome(ctx, effect, attempt, response, reference.Digest, out, unknown)
}

func admittedProviderEffects(message providerOutcome, unknown settlement) (settlement, *resultArtifact, bool) {
	effects, err := transportObject(message.Effects)
	if err != nil {
		return unknown, nil, false
	}
	release, err := commitmentOf(effects)
	if err != nil {
		return unknown, nil, false
	}
	out := settlement{state: message.State, release: &release}
	if message.Result != nil {
		return out, message.Result, false
	}
	if effects["effect"] == "absent" && message.State != stateSucceeded {
		return out, nil, true
	}
	var residual resultArtifact
	if raw := effects["residual_state"]; raw != nil && encodeTo(raw, &residual) == nil {
		return out, &residual, false
	}
	return out, nil, false
}

func (p *runtimeOwner) finishProviderOutcome(ctx context.Context, effect effectRequest, attempt providerAttempt,
	response binding.BackendOperationResponseV1, digest string, out, unknown settlement) settlement {
	admitted, err := p.resolveProviderSnapshot(ctx, effect, attempt, response, digest)
	before := attempt.baseline.Snapshot
	if err != nil || out.state == stateSucceeded && !admitted.Success || !effect.resultMatches(before, admitted) || effect.checkPreparedDelivery(before, admitted) != nil {
		return unknown
	}
	findings, err := admitBackendFindings(effect.plan, admitted.Diagnostics)
	if err != nil {
		return unknown
	}
	reportContext, cancelReport := context.WithTimeout(ctx, attempt.remaining())
	defer cancelReport()
	if verifyErr := p.checkProvisioningReadback(reportContext, effect, before, &admitted); verifyErr != nil {
		return unknown
	}
	reportErr := p.finishMaterialization(reportContext, effect, before, &admitted)
	if reportErr != nil {
		failed := effect.failedMaterialization(before, admitted)
		if failed.state == stateFailed {
			failed.release = out.release
		}
		failed.diagnostics = slices.Concat(effect.preparationNotices, findings, failed.diagnostics)
		return failed
	}
	if sanitizeErr := effect.sanitizePreparedSnapshot(&admitted); sanitizeErr != nil {
		return unknown
	}
	if admitted.Success {
		observation, cancel := context.WithTimeout(ctx, attempt.remaining())
		out.observation, err = p.collectObservations(observation, admitted.Snapshot, effect.observations)
		cancel()
		if err != nil {
			return unknown
		}
	}
	out.applied = &admitted
	out.diagnostics = slices.Concat(effect.preparationNotices, findings)
	return out
}

func (p *runtimeOwner) resolveProviderSnapshot(ctx context.Context, effect effectRequest, attempt providerAttempt, response binding.BackendOperationResponseV1,
	expectedDigest string) (runtimecontract.ApplyResult, error) {
	proposal, err := boundedCall(ctx, p, execution.Effect, min(attempt.remaining(), p.supervision.Observation),
		func(ctx context.Context) (runtimecontract.ApplyResult, error) {
			requestCopy, responseCopy, err := detachProviderEvidence(attempt.request, response)
			if err != nil {
				return runtimecontract.ApplyResult{}, err
			}
			snapshot, err := isolatedSnapshot(attempt.baseline.Snapshot)
			if err != nil {
				return runtimecontract.ApplyResult{}, err
			}
			return p.evidence.ResolveResult(ctx, requestCopy, responseCopy, snapshot)
		})
	if err != nil || admission.CheckPreparedSnapshot(proposal.Snapshot) != nil {
		return runtimecontract.ApplyResult{}, invalidCommand()
	}
	if !effect.isInventoryRefresh() {
		if projectionErr := p.projectAccountResult(effect.plan, attempt.baseline.Snapshot, &proposal); projectionErr != nil {
			return runtimecontract.ApplyResult{}, projectionErr
		}
	}
	snapshot, err := transportObject(proposal.Snapshot)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	actual, err := commitmentOf(snapshot)
	if err != nil || actual != expectedDigest {
		return runtimecontract.ApplyResult{}, invalidCommand()
	}
	return p.admitRuntimeResult(attempt.baseline.Snapshot, proposal)
}

func detachProviderEvidence(request binding.BackendOperationRequestV1, response binding.BackendOperationResponseV1) (
	binding.BackendOperationRequestV1, binding.BackendOperationResponseV1, error) {
	var requestCopy binding.BackendOperationRequestV1
	var responseCopy binding.BackendOperationResponseV1
	if err := encodeTo(request, &requestCopy); err != nil {
		return requestCopy, responseCopy, err
	}
	err := encodeTo(response, &responseCopy)
	return requestCopy, responseCopy, err
}
