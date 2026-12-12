package control

import (
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

func (p *runtimeOwner) initializeSchedulingResourcePolicies(snapshot binding.RuntimeSnapshotV1) (binding.RuntimeSnapshotV1, error) {
	var pools []binding.ParticipantResourcePoolCapacityV1
	parsed := false
	for _, policy := range p.scheduling.policies {
		if policy.Profile != autonomousV3 {
			continue
		}
		if !parsed {
			var err error
			if pools, err = p.configuredResourcePools(policy.Address); err != nil {
				return snapshot, err
			}
			parsed = true
		}
		generation, err := schedulingServiceGeneration(snapshot, policy.Address)
		if err != nil {
			return snapshot, err
		}
		if snapshot, err = initializeSchedulingResources(snapshot, []scheduledPolicy{policy}, pools, generation); err != nil {
			return snapshot, err
		}
	}
	return snapshot, nil
}

// configuredResourcePools reads the configured pools of the participant
// runtime. The reference reports absent resource capabilities. Empty
// configured pools leave each demand without capacity.
func (p *runtimeOwner) configuredResourcePools(policyAddress string) ([]binding.ParticipantResourcePoolCapacityV1, error) {
	capabilities, _ := p.target.manifest.Capabilities.Value()
	raw, _ := capabilities.ParticipantRuntime.Value()
	var configured struct {
		Budgets *struct {
			Pools []binding.ParticipantResourcePoolCapacityV1 `json:"configured_pools"`
		} `json:"resource_budgets"`
	}
	if json.Unmarshal(raw, &configured) != nil || configured.Budgets == nil {
		return nil, refuseResourceAt(resourceCapabilityMissing, participantDomain, policyAddress)
	}
	return configured.Budgets.Pools, nil
}

// schedulingServiceGeneration returns the generation of the execution
// service of the policy, or zero before the service exists.
func schedulingServiceGeneration(snapshot binding.RuntimeSnapshotV1, policyAddress string) (int64, error) {
	services, _ := snapshot.ParticipantExecutionServices.Value()
	service, exists := services[policyAddress]
	if !exists {
		return 0, nil
	}
	return resourceFieldNumber(service.Generation)
}

func (p *runtimeOwner) schedulingMeasurementRequirements(policy scheduledPolicy) ([]admission.Fragment, error) {
	requirements := []admission.Fragment{}
	if policy.Profile != autonomousV3 {
		return requirements, nil
	}
	document, err := transportObject(policy.raw)
	if err != nil {
		return nil, err
	}
	for _, demand := range schedulingObjects(document["resource_demands"]) {
		id, _ := demand[keyBudgetID].(string)
		payload := map[string]any{keyBudgetStateRef: policy.Address + ".resource-budget-state." + id, keyResourceKind: demand[keyResourceKind], keyUnit: demand[keyUnit], keyMeterProfileRef: demand[keyMeterProfileRef], keyReserved: demand["reservation"]}
		requirement, err := admission.AdmitFragment(p.validator, admission.ParticipantResourceMeasurement, payload, snapshotLimits())
		if err != nil {
			return nil, err
		}
		requirements = append(requirements, requirement)
	}
	return requirements, nil
}

func reserveSchedulingActionResources(snapshot binding.RuntimeSnapshotV1, input runtimecontract.ParticipantActionInput) (binding.RuntimeSnapshotV1, error) {
	if len(input.ResourceMeasurementRequirements) == 0 {
		return snapshot, nil
	}
	if input.ExecutionGeneration == nil || input.ExecutionScopeRef == nil {
		return snapshot, resourceReservationConflict()
	}
	demands := make([]resourceReservationDemand, 0, len(input.ResourceMeasurementRequirements))
	for _, requirement := range input.ResourceMeasurementRequirements {
		if admission.CheckFragment(requirement, admission.ParticipantResourceMeasurement) != nil {
			return snapshot, invalidCommand()
		}
		document, _ := requirement.Document().(map[string]any)
		ref, _ := document[keyBudgetStateRef].(string)
		amount, valid := document[keyReserved].(json.Number)
		if !valid {
			return snapshot, resourceReservationConflict()
		}
		demands = append(demands, resourceReservationDemand{ref, amount})
	}
	return reserveSchedulingResources(snapshot, *input.ExecutionScopeRef, demands, input.ActionInstanceID, *input.ExecutionGeneration)
}

func schedulingMeasuredResources(input runtimecontract.ParticipantActionInput, outcome admission.Fragment) (map[string]json.Number, []string, bool) {
	if outcome == nil || input.ExecutionGeneration == nil {
		return nil, nil, false
	}
	document, _ := outcome.Document().(map[string]any)
	measurements := schedulingObjects(document["resource_measurements"])
	if len(measurements) != len(input.ResourceMeasurementRequirements) {
		return nil, nil, false
	}
	expected := map[string]map[string]any{}
	for _, requirement := range input.ResourceMeasurementRequirements {
		row, _ := requirement.Document().(map[string]any)
		ref, _ := row[keyBudgetStateRef].(string)
		if _, exists := expected[ref]; exists {
			return nil, nil, false
		}
		expected[ref] = row
	}
	values := map[string]json.Number{}
	evidence := []string{}
	for _, measurement := range measurements {
		ref, _ := measurement[keyBudgetStateRef].(string)
		requirement, exists := expected[ref]
		if !exists {
			return nil, nil, false
		}
		delete(expected, ref)
		measured, ok := matchedMeasurement(input, measurement, requirement)
		if !ok {
			return nil, nil, false
		}
		values[ref] = measured
		if evidence, ok = appendMeasurementEvidence(evidence, measurement); !ok {
			return nil, nil, false
		}
	}
	// Evidence and bounds belong to the commit, which refuses an invalid vector.
	return values, evidence, len(expected) == 0
}

// matchedMeasurement returns the measured quantity of a measurement that
// matches the operation, generation and meter of its requirement.
func matchedMeasurement(input runtimecontract.ParticipantActionInput, measurement, requirement map[string]any) (json.Number, bool) {
	generation, ok := measurement[keyExecutionGeneration].(json.Number)
	if !ok || generation != decimal(*input.ExecutionGeneration) || measurement[keyOperationID] != input.ActionInstanceID {
		return "", false
	}
	for _, field := range []string{keyResourceKind, keyUnit, keyMeterProfileRef} {
		if !sameWire(measurement[field], requirement[field]) {
			return "", false
		}
	}
	measured, ok := measurement[accountingMeasured].(json.Number)
	return measured, ok
}

// appendMeasurementEvidence adds the new evidence references of one
// measurement. An invalid reference fails the vector.
func appendMeasurementEvidence(evidence []string, measurement map[string]any) ([]string, bool) {
	refs, _ := measurement[keyEvidenceRefs].([]any)
	for _, ref := range refs {
		text, ok := ref.(string)
		if !ok || !resourceReference(text) {
			return nil, false
		}
		if !slices.Contains(evidence, text) {
			evidence = append(evidence, text)
		}
	}
	return evidence, true
}
