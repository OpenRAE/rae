package control

import (
	"encoding/json"
	"math/big"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

// SchedulingBinding retains a compiler-issued model for the scheduling owner.
type SchedulingBinding interface{ schedulingBinding() }

type schedulingInstallation struct {
	model    processor.RuntimeModel
	policies []scheduledPolicy
}

func (*schedulingInstallation) schedulingBinding() {
	// Seal installed scheduling bindings to this package.
}

// scheduledPolicy projects compiler-owned facts at the runtime boundary.
// The original payload remains the authority for commitment and replay.
type scheduledPolicy struct {
	Address        string                  `json:"address"`
	Participants   []string                `json:"participant_addresses"`
	Implementation string                  `json:"participant_implementation_ref"`
	Clock          string                  `json:"clock_address"`
	Progression    string                  `json:"progression_policy_address"`
	Constraints    []string                `json:"temporal_constraint_addresses"`
	Actions        []string                `json:"action_contract_addresses"`
	Targets        []string                `json:"target_addresses"`
	Observation    string                  `json:"observation_boundary_address"`
	Selection      string                  `json:"selection_strategy"`
	Attempts       json.Number             `json:"max_action_attempts"`
	Capacity       json.Number             `json:"max_in_flight"`
	Failure        string                  `json:"failure_policy"`
	Profile        string                  `json:"profile"`
	WorkWindows    []string                `json:"work_window_addresses"`
	PauseWindows   []string                `json:"pause_window_addresses"`
	Stochastic     string                  `json:"stochastic_control_ref"`
	TimingMinimum  json.Number             `json:"timing_minimum_ticks"`
	TimingMaximum  json.Number             `json:"timing_maximum_ticks"`
	OutsideWindow  string                  `json:"outside_window_disposition"`
	EmptyEligible  string                  `json:"empty_eligible_disposition"`
	CandidateIDs   []string                `json:"action_candidate_ids"`
	Weights        []json.Number           `json:"action_candidate_weights"`
	Dependencies   [][]string              `json:"action_candidate_dependencies"`
	RetryFailures  [][]string              `json:"action_candidate_retry_failure_classes"`
	MaxRetries     []json.Number           `json:"action_candidate_max_retries"`
	Cooldowns      []json.Number           `json:"action_candidate_cooldown_ticks"`
	MaxOccurrences json.Number             `json:"max_occurrences"`
	MaxBurst       json.Number             `json:"max_burst_size"`
	Bindings       []json.RawMessage       `json:"temporal_bindings"`
	EvidenceRefs   []string                `json:"observation_boundary_evidence_refs"`
	Execution      []executionBinding      `json:"execution_bindings"`
	Tools          []invocationToolBinding `json:"invocation_tool_bindings"`

	raw json.RawMessage
}

// scheduledPolicyOf reads the autonomous execution policy of one behavior
// specification. A specification without a policy is not found.
func scheduledPolicyOf(resource processor.Resource, model processor.CompiledTimeModel) (scheduledPolicy, bool, error) {
	var specification struct {
		Execution json.RawMessage `json:"autonomous_execution"`
	}
	if json.Unmarshal(resource.Payload.JSON(), &specification) != nil {
		return scheduledPolicy{}, false, invalidCommand()
	}
	if len(specification.Execution) == 0 || string(specification.Execution) == jsonNull {
		return scheduledPolicy{}, false, nil
	}
	raw := specification.Execution
	var policy scheduledPolicy
	if json.Unmarshal(raw, &policy) != nil {
		return scheduledPolicy{}, false, invalidCommand()
	}
	if err := checkScheduledPolicy(policy, model); err != nil {
		return scheduledPolicy{}, false, err
	}
	policy.raw = raw
	return policy, true, nil
}

// checkScheduledPolicy checks the addresses, positive limits and profile of
// one policy against the time model.
func checkScheduledPolicy(policy scheduledPolicy, model processor.CompiledTimeModel) error {
	if !address.Valid(policy.Address) || !address.Valid(policy.Clock) || len(policy.Participants) == 0 || len(policy.Actions) == 0 {
		return invalidCommand()
	}
	if !slices.ContainsFunc(model.Clocks, func(clock processor.Clock) bool { return clock.Address == policy.Clock }) {
		return invalidCommand()
	}
	for _, n := range []json.Number{policy.Attempts, policy.Capacity} {
		value, err := n.Int64()
		if err != nil || value < 1 {
			return invalidCommand()
		}
	}
	switch policy.Profile {
	case autonomousV1:
		_, _, err := schedulingCadence(policy, model)
		return err
	case "participant-autonomous-execution/v2", autonomousV3:
		return nil
	default:
		return invalidCommand()
	}
}

// NewSchedulingBinding admits the compiled model without starting any work.
//
//nolint:ireturn // The embedding API uses a sealed installation.
func NewSchedulingBinding(model processor.RuntimeModel) (SchedulingBinding, error) {
	owned, err := processor.AdmitRuntimeModel(model)
	if err != nil {
		return nil, invalidCommand()
	}
	view := owned.View()
	if !view.HasTimeModel {
		return nil, invalidCommand()
	}
	out := &schedulingInstallation{model: owned}
	for _, resource := range view.ParticipantResources {
		if resource.Kind != "behavior-specification" {
			continue
		}
		policy, found, err := scheduledPolicyOf(resource, view.TimeModel)
		if err != nil {
			return nil, err
		}
		if found {
			out.policies = append(out.policies, policy)
		}
	}
	if len(out.policies) == 0 {
		return nil, invalidCommand()
	}
	return out, nil
}

func schedulingUnavailable() error {
	return fault.New(fault.Conflict, "runtime-scheduling-unavailable", nil)
}

// schedulingCoordinate is the shared clock reader for initialization, due work and reset.
func schedulingCoordinate(snapshot binding.RuntimeSnapshotV1, clock string) (int64, int64, error) {
	raw, ok := snapshot.TimeModelState.Value()
	if !ok || len(raw) == 0 {
		return 0, 0, schedulingUnavailable()
	}
	var state struct {
		Clocks map[string]struct {
			Coordinate struct {
				Segment *json.Number `json:"segment"`
				Tick    *json.Number `json:"tick"`
			} `json:"coordinate"`
		} `json:"clocks"`
	}
	// transportObject bounds and checks the raw JSON before decoding coordinates.
	if _, err := transportObject(snapshot); err != nil || json.Unmarshal(raw, &state) != nil {
		return 0, 0, schedulingUnavailable()
	}
	coordinate, found := state.Clocks[clock]
	if !found || coordinate.Coordinate.Segment == nil || coordinate.Coordinate.Tick == nil {
		return 0, 0, schedulingUnavailable()
	}
	segment, se := coordinate.Coordinate.Segment.Int64()
	tick, te := coordinate.Coordinate.Tick.Int64()
	if se != nil || te != nil || segment < 0 {
		return 0, 0, schedulingUnavailable()
	}
	return segment, tick, nil
}

func schedulingCadence(policy scheduledPolicy, model processor.CompiledTimeModel) (int64, int64, error) {
	var cadence *processor.TemporalConstraint
	for i := range model.Constraints {
		constraint := &model.Constraints[i]
		if constraint.Kind != "cadence" || !slices.Contains(policy.Constraints, constraint.Address) {
			continue
		}
		if cadence != nil {
			return 0, 0, invalidCommand()
		}
		cadence = constraint
	}
	if cadence == nil || cadence.CadenceTicks == nil || cadence.ClockAddress != policy.Clock {
		return 0, 0, invalidCommand()
	}
	period, err := cadence.CadenceTicks.Int64()
	if err != nil || period < 1 {
		return 0, 0, invalidCommand()
	}
	start, err := optionalTick(cadence.StartTick)
	if err != nil {
		return 0, 0, invalidCommand()
	}
	return start, period, nil
}

func optionalTick(value *json.Number) (int64, error) {
	if value == nil {
		return 0, nil
	}
	return value.Int64()
}

// nextSchedulingCadence preserves the authored cadence when release is delayed.
func nextSchedulingCadence(start, period, current int64) (int64, error) {
	if start < 0 || period < 1 || current < 0 {
		return 0, invalidCommand()
	}
	if current <= start {
		return start, nil
	}
	distance := new(big.Int).Sub(big.NewInt(current), big.NewInt(start))
	distance.Add(distance, big.NewInt(period-1))
	distance.Quo(distance, big.NewInt(period))
	distance.Mul(distance, big.NewInt(period))
	distance.Add(distance, big.NewInt(start))
	if !distance.IsInt64() {
		return 0, invalidCommand()
	}
	return distance.Int64(), nil
}

// supportsCapacity reports whether a component without controlled
// concurrent admission runs only policies of capacity one.
func (installation *schedulingInstallation) supportsCapacity(component backend.AutonomousParticipantRuntime) bool {
	if parallel, ok := component.(backend.ControlledAutonomousParticipantRuntime); ok && componentPresent(parallel) {
		return true
	}
	for _, policy := range installation.policies {
		if capacity, _ := policy.Capacity.Int64(); capacity > 1 {
			return false
		}
	}
	return true
}

// sharedParticipantModel gives the one compiled model of the installed
// participant bindings. The outcome, scheduling, episode, mixed control and
// inject delivery bindings must all use that model. It reports false when two
// of them use different models, and nil when none is installed.
//
//nolint:ireturn // Each binding retains the processor-owned model interface.
func sharedParticipantModel(options Options) (processor.RuntimeModel, bool) {
	models := []processor.RuntimeModel{options.Participants.OutcomeModel}
	if installed, ok := options.Scheduling.(*schedulingInstallation); ok && installed != nil {
		models = append(models, installed.model)
	}
	if installed, ok := options.ParticipantEpisodes.(*participantEpisodeInstallation); ok && installed != nil {
		models = append(models, installed.model)
	}
	if installed, ok := options.MixedControl.(*mixedControlInstallation); ok && installed != nil {
		models = append(models, installed.model)
	}
	if installed, ok := options.InjectDelivery.(*injectDeliveryInstallation); ok && installed != nil {
		models = append(models, installed.model)
	}
	var shared processor.RuntimeModel
	for _, model := range models {
		switch {
		case model == nil:
		case shared == nil:
			shared = model
		case model != shared:
			return nil, false
		}
	}
	return shared, true
}

func admitSchedulingBinding(target *runtimeTarget, options Options) (*schedulingInstallation, error) {
	if options.Scheduling == nil {
		return nil, nil //nolint:nilnil // No scheduling binding was supplied.
	}
	installed, ok := options.Scheduling.(*schedulingInstallation)
	if !ok || installed == nil || target == nil {
		return nil, invalidCommand()
	}
	component, ok := target.components.Participant.(backend.AutonomousParticipantRuntime)
	if !ok || !componentPresent(component) {
		return nil, invalidCommand()
	}
	if _, same := sharedParticipantModel(options); !same {
		return nil, invalidCommand()
	}
	support, err := processor.ParticipantSupport(installed.model, target.manifest, nil)
	if err != nil || len(support.Execution) != 0 || len(support.Tools) != 0 {
		return nil, invalidCommand()
	}
	if err = requireToolHosting(target.manifest, component); err != nil {
		return nil, err
	}
	if !installed.supportsCapacity(component) {
		return nil, invalidCommand()
	}
	return installed, nil
}
