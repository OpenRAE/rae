package control

import (
	"encoding/json"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func (TrialConfigurationObservation) trialObservation() {
	// This marker keeps the configuration variant in the sealed TrialObservation interface.
}

func (TrialExecutionObservation) trialObservation() {
	// This marker keeps the execution variant in the sealed TrialObservation interface.
}

func (TrialCaptureObservation) trialObservation() {
	// This marker keeps the capture variant in the sealed TrialObservation interface.
}

func (TrialCleanupObservation) trialObservation() {
	// This marker keeps the cleanup variant in the sealed TrialObservation interface.
}

func (TrialRetryObservation) trialObservation() {
	// This marker keeps the retry variant in the sealed TrialObservation interface.
}

// AdmitTrialUnitRequest admits the exact plan entry and its processor outputs.
func AdmitTrialUnitRequest(input TrialUnitRequest) (TrialUnitRequest, error) {
	if !validTrialID(input.PlanEntryID) || !validTrialID(input.ExecutionAttemptID) ||
		!strings.HasPrefix(input.InstantiatedSDLDigest, digest.Prefix) ||
		!digest.Valid(input.InstantiatedSDLDigest) || strings.ToLower(input.InstantiatedSDLDigest) != input.InstantiatedSDLDigest {
		return TrialUnitRequest{}, invalidCommand()
	}
	validator, err := contractOwner()
	if err != nil {
		return TrialUnitRequest{}, err
	}
	limits := ingress.Limits{MaxBytes: 32 << 20, MaxDepth: 64}
	raw, err := trialCarrier(input.Plan, limits)
	if err != nil {
		return TrialUnitRequest{}, err
	}
	if _, err := validator.Validate("admitted-trial-plan-v1", raw, limits, nil); err != nil {
		return TrialUnitRequest{}, invalidCommand()
	}
	entries, _ := input.Plan.Entries.Value()
	entry, found := entries[input.PlanEntryID]
	run, _ := entry.RunId.Value()
	planID, _ := input.Plan.PlanId.Value()
	if !found || input.ExecutionAttemptID == run || input.ExecutionAttemptID == input.PlanEntryID || input.ExecutionAttemptID == planID {
		return TrialUnitRequest{}, invalidCommand()
	}
	out := TrialUnitRequest{
		PlanEntryID: input.PlanEntryID, ExecutionAttemptID: input.ExecutionAttemptID,
		InstantiatedSDLDigest: input.InstantiatedSDLDigest,
	}
	if err := json.Unmarshal(raw, &out.Plan); err != nil {
		return TrialUnitRequest{}, invalidCommand()
	}
	for _, phase := range []struct {
		name          string
		input, output any
	}{
		{provisioningDomain, input.ProvisioningPlan, &out.ProvisioningPlan},
		{orchestrationDomain, input.OrchestrationPlan, &out.OrchestrationPlan},
		{evaluationDomain, input.EvaluationPlan, &out.EvaluationPlan},
	} {
		raw, err := trialCarrier(phase.input, snapshotLimits())
		if err != nil || validator.CheckPortable(phase.name+"-plan-v1", raw, snapshotLimits()) != nil ||
			!trialPhaseBound(phase.name, raw, run, input.PlanEntryID) || json.Unmarshal(raw, phase.output) != nil {
			return TrialUnitRequest{}, invalidCommand()
		}
	}
	return out, nil
}

func validTrialID(value string) bool {
	return validReference(value) && strings.TrimSpace(value) == value
}

func trialCarrier(input any, limits ingress.Limits) ([]byte, error) {
	if admission.CheckTransport(input, limits) != nil {
		return nil, invalidCommand()
	}
	raw, err := json.Marshal(input)
	if err != nil || len(raw) > limits.MaxBytes {
		return nil, invalidCommand()
	}
	return raw, nil
}

func trialPhaseBound(phase string, raw []byte, run, entry string) bool {
	scope := struct {
		Purpose       string `json:"purpose"`
		RunID         string `json:"run_id"`
		Instantiation string `json:"instantiation_id"`
	}{Purpose: executionPhase}
	return json.Unmarshal(raw, &scope) == nil && scope.Purpose == executionPhase &&
		(phase == orchestrationDomain || (scope.RunID == run && scope.Instantiation == entry))
}

// RunID returns the admitted run of this trial entry.
func (request TrialUnitRequest) RunID() (string, error) {
	admitted, err := AdmitTrialUnitRequest(request)
	if err != nil {
		return "", err
	}
	entries, _ := admitted.Plan.Entries.Value()
	run, _ := entries[admitted.PlanEntryID].RunId.Value()
	return run, nil
}

// ParticipantConfigurations returns detached admitted participant settings.
func (request TrialUnitRequest) ParticipantConfigurations() ([]binding.ParticipantConfigurationResultV1, error) {
	admitted, err := AdmitTrialUnitRequest(request)
	if err != nil {
		return nil, err
	}
	entries, _ := admitted.Plan.Entries.Value()
	configurations, _ := entries[admitted.PlanEntryID].ParticipantConfigurations.Value()
	out := make([]binding.ParticipantConfigurationResultV1, 0, len(configurations))
	for _, configuration := range configurations {
		var row binding.ParticipantConfigurationResultV1
		if err := encodeTo(configuration, &row); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, nil
}

// ExecutionControls returns the admitted cleanup, retry, and execution policy.
//
//nolint:ireturn // Only the admission package mints the sealed fragment.
func (request TrialUnitRequest) ExecutionControls() (admission.Fragment, error) {
	admitted, err := AdmitTrialUnitRequest(request)
	if err != nil {
		return nil, err
	}
	entries, _ := admitted.Plan.Entries.Value()
	controls, _ := entries[admitted.PlanEntryID].ExecutionControls.Value()
	body, err := json.Marshal(controls)
	if err != nil {
		return nil, invalidCommand()
	}
	document, err := ingress.Parse(body, snapshotLimits(), ingress.Object)
	if err != nil {
		return nil, invalidCommand()
	}
	validator, err := contractOwner()
	if err != nil {
		return nil, err
	}
	return admission.AdmitFragment(validator, admission.TrialExecutionControls, document, snapshotLimits())
}

// CleanupPlan resolves the cleanup plan bound to the admitted entry.
func (request TrialUnitRequest) CleanupPlan() (binding.TrialCleanupPlanV1, error) {
	admitted, err := AdmitTrialUnitRequest(request)
	if err != nil {
		return binding.TrialCleanupPlanV1{}, err
	}
	entries, _ := admitted.Plan.Entries.Value()
	controls, _ := entries[admitted.PlanEntryID].ExecutionControls.Value()
	ref, _ := controls.CleanupPlanRef.Value()
	plans, _ := admitted.Plan.CleanupPlans.Value()
	plan, found := plans[ref]
	if !found {
		return binding.TrialCleanupPlanV1{}, invalidCommand()
	}
	var output binding.TrialCleanupPlanV1
	if err := encodeTo(plan, &output); err != nil {
		return binding.TrialCleanupPlanV1{}, err
	}
	return output, nil
}
