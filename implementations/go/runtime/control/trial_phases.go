package control

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/experiment"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type trialPhaseRow struct {
	Version  string                    `json:"schema_version"`
	Attempt  string                    `json:"execution_attempt_id"`
	Kind     string                    `json:"kind"`
	Payload  json.RawMessage           `json:"observation"`
	Snapshot binding.RuntimeSnapshotV1 `json:"snapshot"`
}

type trialCallback func(context.Context, TrialUnitRequest, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialObservation, error)

func (h *trialHost) Configure(ctx context.Context, input experiment.Trial) (experiment.Phase, error) {
	return h.applyTrialPhase(ctx, input, configurationPhase, "", func(ctx context.Context, request TrialUnitRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialObservation, error) {
		result, observation, err := h.services.Configure(ctx, request, snapshot)
		return result, observation, err
	})
}

func (h *trialHost) Capture(ctx context.Context, input experiment.Trial) (experiment.Phase, error) {
	return h.applyTrialPhase(ctx, input, capturePhase, "", func(ctx context.Context, request TrialUnitRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialObservation, error) {
		result, observation, err := h.services.Capture(ctx, request, snapshot)
		return result, observation, err
	})
}

func (h *trialHost) Cleanup(ctx context.Context, input experiment.Trial, reason string) (experiment.Phase, error) {
	return h.applyTrialPhase(ctx, input, cleanupPhase, reason, func(ctx context.Context, request TrialUnitRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialObservation, error) {
		result, observation, err := h.services.Cleanup(ctx, request, reason, snapshot)
		return result, observation, err
	})
}

func (h *trialHost) Stop(ctx context.Context, input experiment.Trial, reason string) (experiment.Phase, error) {
	return h.applyTrialPhase(ctx, input, failureStop, reason, func(ctx context.Context, request TrialUnitRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialObservation, error) {
		result, err := h.services.Stop(ctx, request, reason, snapshot)
		return result, nil, err
	})
}

func (h *trialHost) Cancel(ctx context.Context, input experiment.Trial) error {
	_, err := h.Stop(ctx, input, cancellationAction)
	return err
}

func (h *trialHost) PrepareRetry(ctx context.Context, input experiment.Trial) (experiment.Phase, error) {
	runtime, available := h.services.(RetryTrialRuntimeServices)
	if !available || !componentPresent(runtime) {
		return experiment.Phase{State: stateFailed}, nil
	}
	return h.applyTrialPhase(ctx, input, retryPhase, "", func(ctx context.Context, request TrialUnitRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, TrialObservation, error) {
		result, observation, err := runtime.PrepareRetry(ctx, request, snapshot)
		return result, observation, err
	})
}

func (h *trialHost) applyTrialPhase(ctx context.Context, input experiment.Trial, kind, reason string, work trialCallback) (experiment.Phase, error) {
	request, err := trialInput(input)
	if err != nil {
		return experiment.Phase{}, err
	}
	child, err := h.mountedRun(ctx, input)
	if err != nil {
		return experiment.Phase{}, err
	}
	key, err := trialPhaseKey(input.ExecutionAttemptID, kind)
	if err != nil {
		return experiment.Phase{}, err
	}
	bound, err := child.requestCommitment(compositionPhaseKind, map[string]any{
		runProgramKind: input.RunID, "entry": input.PlanEntryID, attemptKind: input.ExecutionAttemptID,
		keyPhase: kind, keyReason: reason, "instantiated_sdl_digest": request.InstantiatedSDLDigest,
	}, nil)
	if err != nil {
		return experiment.Phase{}, err
	}
	var payload json.RawMessage
	effect := effectRequest{
		kind: compositionPhaseKind, domain: orchestrationDomain, key: key, commitment: bound,
		apply: func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			applied, observation, workErr := work(ctx, request, snapshot)
			if workErr != nil || !applied.Success {
				return applied, workErr
			}
			if kind == failureStop {
				payload = json.RawMessage(`{}`)
				return applied, nil
			}
			check, workErr := encodeTrialObservation(observation)
			if workErr != nil {
				return runtimecontract.ApplyResult{}, workErr
			}
			if verifyErr := h.services.Verify(ctx, request, observation); verifyErr != nil {
				return runtimecontract.ApplyResult{}, verifyErr
			}
			payload = check
			return applied, nil
		},
		trial: func(applied runtimecontract.ApplyResult) (json.RawMessage, error) {
			row := trialPhaseRow{"raes-trial-phase-observation/v1", input.ExecutionAttemptID, kind, payload, applied.Snapshot}
			return json.Marshal(row)
		},
	}
	receipt, _, err := child.submitEffect(ctx, h.identity, effect)
	if err != nil {
		return experiment.Phase{}, err
	}
	return h.readTrialPhase(ctx, child, receipt, input.ExecutionAttemptID, kind)
}

func trialPhaseKey(attempt, kind string) (string, error) {
	key, err := commitmentOf([]string{attempt, kind})
	return "trial-phase:" + strings.TrimPrefix(key, "sha256:"), err
}

func (h *trialHost) readTrialPhase(ctx context.Context, child *runtimeOwner, receipt binding.OperationReceiptV1, attempt, kind string) (experiment.Phase, error) {
	id, _ := receipt.OperationId.Value()
	record, err := child.operation(context.WithoutCancel(ctx), h.identity, id)
	if err != nil {
		return experiment.Phase{}, err
	}
	state, _ := record.Status().State.Value()
	phase := experiment.Phase{State: string(state)}
	if state == stateAccepted || state == stateRunning {
		phase.State = statePending
	}
	if phase.State == stateSucceeded && kind != failureStop {
		observation, err := trialPhaseObservation(child, provider.OperationData(record).TrialObservation, attempt, kind)
		if err != nil {
			return experiment.Phase{}, err
		}
		phase.Observation = &observation
	}
	return phase, nil
}

func decodeTrialPhase(raw []byte) (trialPhaseRow, error) {
	var value trialPhaseRow
	if json.Unmarshal(raw, &value) != nil || value.Version != "raes-trial-phase-observation/v1" {
		return value, invalidJournalRecord()
	}
	return value, nil
}

type retryTrialWire struct {
	Ready                 bool                                 `json:"Ready"`
	ObligationResults     map[string]json.RawMessage           `json:"ObligationResults"`
	VerifiedCompensations []string                             `json:"VerifiedCompensations"`
	Evidence              []binding.ExperimentEvidenceRecordV1 `json:"Evidence"`
}

func encodeTrialObservation(observed TrialObservation) (json.RawMessage, error) {
	var transport any
	switch value := observed.(type) {
	case TrialConfigurationObservation:
		transport = map[string]any{"Configurations": value.Configurations, keyNativeEvidence: value.Evidence}
	case TrialCaptureObservation:
		transport = map[string]any{"Complete": value.Complete, keyNativeEvidence: value.Evidence}
	case TrialCleanupObservation:
		transport = map[string]any{"Receipt": value.Receipt, keyNativeEvidence: value.Evidence,
			"IdempotentEffects": value.IdempotentEffects, "VerifiedCompensations": value.VerifiedCompensations}
	case TrialRetryObservation:
		results := make(map[string]any)
		if admission.CheckFragmentBudget(fragmentValues(value.ObligationResults), snapshotLimits().MaxBytes) != nil {
			return nil, invalidJournalRecord()
		}
		for key, result := range value.ObligationResults {
			if admission.CheckFragment(result, admission.CleanupObligationResult) != nil {
				return nil, invalidJournalRecord()
			}
			results[key] = result.Document()
		}
		transport = map[string]any{"Ready": value.Ready, "ObligationResults": results,
			"VerifiedCompensations": value.VerifiedCompensations, keyNativeEvidence: value.Evidence}
	default:
		return nil, invalidJournalRecord()
	}
	if admission.CheckTransportTree(transport, snapshotLimits()) != nil {
		return nil, invalidJournalRecord()
	}
	return json.Marshal(transport)
}

func trialPhaseObservation(owner *runtimeOwner, raw []byte, attempt, kind string) (experiment.Observation, error) {
	row, err := decodeTrialPhase(raw)
	if err != nil || row.Attempt != attempt || row.Kind != kind {
		return experiment.Observation{}, invalidJournalRecord()
	}
	observed := experiment.Observation{Kind: kind, Snapshot: row.Snapshot}
	switch kind {
	case configurationPhase:
		var value TrialConfigurationObservation
		err = json.Unmarshal(row.Payload, &value)
		observed.Configurations, observed.Evidence = value.Configurations, value.Evidence
	case capturePhase:
		var value TrialCaptureObservation
		err = json.Unmarshal(row.Payload, &value)
		observed.Complete, observed.Evidence = value.Complete, value.Evidence
	case cleanupPhase:
		var value TrialCleanupObservation
		err = json.Unmarshal(row.Payload, &value)
		observed.CleanupReceipt = &value.Receipt
		observed.Evidence, observed.IdempotentEffects, observed.VerifiedCompensations = value.Evidence, value.IdempotentEffects, value.VerifiedCompensations
	case retryPhase:
		var value retryTrialWire
		if err = json.Unmarshal(row.Payload, &value); err == nil {
			observed.Evidence, observed.Reusable, observed.VerifiedCompensations = value.Evidence, value.Ready, value.VerifiedCompensations
			observed.ObligationResults, err = admitRetryFacts(owner, value.ObligationResults)
		}
	default:
		err = invalidJournalRecord()
	}
	return observed, err
}

func admitRetryFacts(owner *runtimeOwner, raw map[string]json.RawMessage) (map[string]admission.Fragment, error) {
	facts := make(map[string]admission.Fragment, len(raw))
	for key, payload := range raw {
		document, err := transportObject(payload)
		if err != nil {
			return nil, err
		}
		fact, err := admission.AdmitFragment(owner.validator, admission.CleanupObligationResult, document, snapshotLimits())
		if err != nil {
			return nil, err
		}
		facts[key] = fact
	}
	return facts, nil
}

func fragmentValues(in map[string]admission.Fragment) []admission.Fragment {
	out := make([]admission.Fragment, 0, len(in))
	for _, fragment := range in {
		out = append(out, fragment)
	}
	return out
}
