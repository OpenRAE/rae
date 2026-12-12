package control

import (
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

const actionContractKind = "action-contract"

// actionTemporalContract is the shared-time part of one authored temporal contract.
type actionTemporalContract struct {
	Binding json.RawMessage `json:"shared_time_binding"`
}

// requireTemporalDrivers ports Python reference_participant_driver_diagnostics
// without its mixed-control rule, which the Go mixed runtime owns. A plan is
// refused when an autonomous policy needs a clock driver that DriveClocks
// does not run, or when one of its shared-time actions has no installed
// execution driver. An authored autonomous execution policy or the installed
// delivery tool driver drives an action.
func (p *runtimeOwner) requireTemporalDrivers(model processor.RuntimeModel) error {
	driven := p.deliveryToolDriverActions(model)
	shared := []string{}
	for _, resource := range model.View().ParticipantResources {
		switch resource.Kind {
		case behaviorSpecificationKind:
			actions, err := autonomousDrivenActions(resource, model.View().TimeModel)
			if err != nil {
				return err
			}
			driven = append(driven, actions...)
		case actionContractKind:
			bound, err := sharedTimeAction(resource)
			if err != nil {
				return err
			}
			if bound {
				shared = append(shared, resource.Address)
			}
		}
	}
	for _, action := range shared {
		if !slices.Contains(driven, action) {
			return fault.New(fault.Conflict, "runtime-participant-temporal-driver-unsupported", nil)
		}
	}
	return nil
}

// autonomousDrivenActions returns the actions that the autonomous execution
// policy of a behavior specification drives. The runtime must drive its clock.
func autonomousDrivenActions(resource processor.Resource, timeModel processor.CompiledTimeModel) ([]string, error) {
	var specification struct {
		Execution *struct {
			Actions     []string `json:"action_contract_addresses"`
			Clock       string   `json:"clock_address"`
			Progression string   `json:"progression_policy_address"`
		} `json:"autonomous_execution"`
	}
	if json.Unmarshal(resource.Payload.JSON(), &specification) != nil {
		return nil, invalidCommand()
	}
	if specification.Execution == nil {
		return nil, nil
	}
	if !clockDriverSupported(timeModel, specification.Execution.Clock, specification.Execution.Progression) {
		return nil, fault.New(fault.Conflict, "runtime-participant-clock-driver-unsupported", nil)
	}
	return specification.Execution.Actions, nil
}

// sharedTimeAction reports whether an action contract binds a temporal
// contract to shared time.
func sharedTimeAction(resource processor.Resource) (bool, error) {
	var action struct {
		Spec struct {
			Temporal []actionTemporalContract `json:"temporal_contracts"`
		} `json:"spec"`
	}
	if json.Unmarshal(resource.Payload.JSON(), &action) != nil {
		return false, invalidCommand()
	}
	return slices.ContainsFunc(action.Spec.Temporal, func(temporal actionTemporalContract) bool {
		return len(temporal.Binding) != 0 && string(temporal.Binding) != jsonNull
	}), nil
}

// clockDriverSupported ports the Python clock rule: an externally paced
// progression, or a wall-paced progression of a clock that the runtime does
// not own, has no transition driver.
func clockDriverSupported(model processor.CompiledTimeModel, clockAddress, progressionAddress string) bool {
	progression := slices.IndexFunc(model.ProgressionPolicies, func(policy processor.TimePolicy) bool { return policy.Address == progressionAddress })
	clock := slices.IndexFunc(model.Clocks, func(clock processor.Clock) bool { return clock.Address == clockAddress })
	if progression < 0 || clock < 0 {
		return false
	}
	switch model.ProgressionPolicies[progression].AdvancementMode {
	case "externally_paced":
		return false
	case "real_time", "dilated":
		return model.Clocks[clock].AuthorityKind == runtimeAuthority
	}
	return true
}

// deliveryToolDriverActions ports Python delivery_tool_driver_actions. It
// returns the actions that the installed delivery tool driver can run for
// the exact model: a relation that reaches the delivery participant, has
// targets and matches exactly one installed execution offer.
func (p *runtimeOwner) deliveryToolDriverActions(model processor.RuntimeModel) []string {
	executor, resolver, err := p.deliveryInvocationRuntime()
	if err != nil || !componentPresent(executor) || !componentPresent(resolver) || !sameWire(p.delivery.model.Document(), model.Document()) {
		return nil
	}
	configuration, _, err := deliveryToolClaim(p.target.manifest)
	if err != nil {
		return nil
	}
	implementations := []string{}
	for _, offer := range configuration.offers {
		if !slices.Contains(implementations, offer.Implementation) {
			implementations = append(implementations, offer.Implementation)
		}
	}
	deliveries, _ := model.Document()["participant_inject_deliveries"].(map[string]any)
	driven := []string{}
	for _, document := range deliveries {
		var delivery injectDeliverySpec
		if encodeTo(document, &delivery) != nil {
			return nil
		}
		for _, implementation := range implementations {
			driven = append(driven, executableDeliveryTools(model, delivery, implementation, configuration)...)
		}
	}
	return driven
}

// executableDeliveryTools ports the Python _binding_executable test for one
// delivery and one implementation.
func executableDeliveryTools(model processor.RuntimeModel, delivery injectDeliverySpec, implementation string, configuration deliveryToolConfiguration) []string {
	raw, rawTemporal, err := processor.ParticipantInvocationTools(model, delivery.Specification, implementation, configuration.maxActions, configuration.maxConcurrent)
	var bindings []invocationToolBinding
	var temporal []map[string]any
	if err != nil || json.Unmarshal(raw, &bindings) != nil || json.Unmarshal(rawTemporal, &temporal) != nil {
		return nil
	}
	executable := []string{}
	for _, binding := range bindings {
		if slices.Contains(binding.Participants, delivery.Participant) && len(binding.Targets) != 0 &&
			len(matchingDeliveryToolOffers(configuration.offers, temporal, binding.Action, implementation, binding.Targets)) == 1 {
			executable = append(executable, binding.Action)
		}
	}
	return executable
}
