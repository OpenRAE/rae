package control

import (
	"context"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func (p *runtimeOwner) admitInjectOutcome(ctx context.Context, effect effectRequest, attempt providerAttempt,
	response binding.BackendOperationResponseV1) settlement {
	refused := effectRefusal(stateIndeterminate, "inject-result-invalid", "The runtime refused the inject result evidence.")
	body, _ := response.Message.Value()
	var message providerOutcome
	if json.Unmarshal(body, &message) != nil || message.Result != nil && message.Result.Contract != "associated-artifact-manifest-v1" {
		return refused
	}
	effects, err := transportObject(message.Effects)
	if err != nil || effects["residual_state"] != nil {
		return refused
	}
	resolved, err := p.resolveInjectOutcome(ctx, *effect.inject, attempt, response)
	if err != nil || resolved.Manifest.ContractID() != "associated-artifact-manifest-v1" ||
		admission.CheckTransport(resolved.Outcome, snapshotLimits()) != nil {
		return refused
	}
	outcome := p.finishInjectEvidence(message.State, response, resolved, refused)
	if effect.capture && outcome.injectEvidence != nil {
		p.captureInjectOutcome(ctx, attempt, effect.observations, &outcome)
	}
	return outcome
}

func (p *runtimeOwner) resolveInjectOutcome(ctx context.Context, occurrence binding.InjectOccurrenceV1, attempt providerAttempt,
	response binding.BackendOperationResponseV1) (ResolvedInjectOutcome, error) {
	observationBudget := beginProviderBudget(p.supervision.Observation)
	return boundedCall(ctx, p, execution.Effect, min(attempt.remaining(), observationBudget()), func(ctx context.Context) (ResolvedInjectOutcome, error) {
		requestCopy, responseCopy, evidenceErr := detachProviderEvidence(attempt.request, response)
		if evidenceErr != nil {
			return ResolvedInjectOutcome{}, evidenceErr
		}
		verified, evidenceErr := p.evidence.ValidateEffects(ctx, requestCopy, responseCopy)
		if evidenceErr != nil || !verified {
			return ResolvedInjectOutcome{}, invalidCommand()
		}
		requestCopy, responseCopy, evidenceErr = detachProviderEvidence(attempt.request, response)
		if evidenceErr != nil {
			return ResolvedInjectOutcome{}, evidenceErr
		}
		var occurrenceCopy binding.InjectOccurrenceV1
		if encodeErr := encodeTo(occurrence, &occurrenceCopy); encodeErr != nil {
			return ResolvedInjectOutcome{}, encodeErr
		}
		return p.inject.ResolveOutcome(ctx, occurrenceCopy, requestCopy, responseCopy)
	})
}

func (p *runtimeOwner) captureInjectOutcome(ctx context.Context, attempt providerAttempt, steps []observationStep, outcome *settlement) {
	limited, cancel := context.WithTimeout(ctx, attempt.remaining())
	defer cancel()
	outcome.injectEvidence.CaptureState = stateFailed
	if limited.Err() != nil {
		return
	}
	captured, err := p.collectObservations(limited, attempt.baseline.Snapshot, steps)
	if err != nil {
		return
	}
	if captured == nil {
		captured = &completedObservation{}
	}
	outcome.observation = captured
	outcome.injectEvidence.CaptureState = stateSucceeded
}

func (p *runtimeOwner) finishInjectEvidence(state string, response binding.BackendOperationResponseV1, resolved ResolvedInjectOutcome,
	refused settlement) settlement {
	var retainedResponse binding.BackendOperationResponseV1
	bound, _ := resolved.Outcome.Response.Value()
	if encodeTo(bound, &retainedResponse) != nil || !sameWire(retainedResponse, response) {
		return refused
	}
	manifest, err := admission.LoadAssociatedManifest(p.validator, resolved.Manifest.JSON(), snapshotLimits())
	if err != nil {
		return refused
	}
	var release *string
	if state != stateIndeterminate {
		schemas, err := supervisionSchemas()
		if err != nil {
			return refused
		}
		raw, err := json.Marshal(resolved.Outcome)
		if err != nil {
			return refused
		}
		normalized, err := schemas.Defaulted("inject-occurrence-outcome-v1", raw, snapshotLimits())
		if err != nil {
			return refused
		}
		digest, err := commitmentOf(normalized)
		if err != nil {
			return refused
		}
		release = &digest
	}
	return settlement{state: state, release: release, injectOutcome: &resolved.Outcome,
		injectEvidence: &provider.RetainedInjectEvidence{Manifest: manifest, Contents: resolved.Contents}}
}
