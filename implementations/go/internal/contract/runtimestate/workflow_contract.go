package runtimestate

import (
	"errors"
	"math/big"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
)

var errContract = errors.New("runtimestate: invalid compiled contract")

// stepContract is the semantic contract of one workflow-visible step.
type stepContract struct {
	stepType   string
	observable bool
	outcomes   []string
	fixed      *big.Int
}

// newStepContract reads a compiled step contract with the reference
// conversions of free-form payload members.
func newStepContract(payload map[string]any) (stepContract, error) {
	contract := stepContract{stepType: pyrepr.Str(valueOr(payload, "step_type", "")), observable: pyrepr.Truthy(valueOr(payload, "state_observable", false))}
	outcomes, ok := pyrepr.Items(valueOr(payload, "observable_outcomes", []any{}))
	if !ok {
		return stepContract{}, errContract
	}
	for _, outcome := range outcomes {
		contract.outcomes = append(contract.outcomes, pyrepr.Str(outcome))
	}
	if fixed := valueOr(payload, "fixed_attempts", nil); fixed != nil {
		value, ok := pyrepr.Int(fixed)
		if !ok {
			return stepContract{}, errContract
		}
		contract.fixed = value
	}
	return contract, nil
}

// violations returns the semantic violations of one step state.
func (c stepContract) violations(step workflowStepState) []string {
	result := brokenMessages(rule{step.Attempts.Sign() < 0, "attempts must be >= 0"})
	if !slices.Contains(workflowLifecycles(), step.Lifecycle) {
		return append(result, "lifecycle is invalid")
	}
	completed := step.Lifecycle == statusCompleted
	result = append(result, brokenMessages(
		rule{!completed && step.HasOutcome, "non-completed steps may not report an outcome"},
		rule{step.Lifecycle == statusPending && step.Attempts.Sign() != 0, "pending steps must report 0 attempts"},
		rule{step.Lifecycle == statusRunning && c.observable && step.Attempts.Sign() < 1, "running observable steps must report at least 1 attempt"},
		rule{completed && c.observable && (!step.HasOutcome || !slices.Contains(c.outcomes, step.Outcome)), "completed observable steps must report an allowed outcome"},
	)...)
	if c.fixed == nil {
		return result
	}
	attempts := step.Attempts
	return append(result, brokenMessages(
		rule{completed && attempts.Cmp(c.fixed) != 0, "completed steps must report exactly " + c.fixed.String() + " attempts"},
		rule{!completed && attempts.Cmp(c.fixed) > 0, "steps may not exceed " + c.fixed.String() + " attempts"},
	)...)
}

// resultContract is the compiled result contract of a workflow.
type resultContract struct {
	schemaVersion string
	observable    map[string]stepContract
}

func newResultContract(payload map[string]any) (resultContract, error) {
	steps, ok := valueOr(payload, "observable_steps", map[string]any{}).(map[string]any)
	if !ok {
		return resultContract{}, errContract
	}
	contract := resultContract{schemaVersion: pyrepr.Str(valueOr(payload, fieldStateSchemaVersion, workflowSchemaVersion)), observable: map[string]stepContract{}}
	for name, value := range steps {
		fields, ok := value.(map[string]any)
		if !ok {
			return resultContract{}, errContract
		}
		step, err := newStepContract(fields)
		if err != nil || !step.observable {
			return resultContract{}, errContract
		}
		contract.observable[name] = step
	}
	if contract.schemaVersion == "" {
		return resultContract{}, errContract
	}
	return contract, nil
}

// executionContract is the compiled execution contract of a workflow.
type executionContract struct {
	schemaVersion                    string
	steps                            map[string]stepContract
	stepTypes, joinOwners, callSteps map[string]string
	compensationMode                 string
	compensationTriggers             []string
	compensationTargets              map[string]string
}

func newExecutionContract(payload map[string]any) (executionContract, error) {
	contract := executionContract{
		schemaVersion:    pyrepr.Str(valueOr(payload, fieldStateSchemaVersion, workflowSchemaVersion)),
		compensationMode: pyrepr.Str(valueOr(payload, "compensation_mode", "disabled")),
	}
	if timeout := valueOr(payload, "timeout_seconds", nil); timeout != nil {
		value, ok := pyrepr.Int(timeout)
		if !ok || value.Sign() <= 0 {
			return executionContract{}, errContract
		}
	}
	var err error
	if contract.steps, err = stepContracts(payload); err != nil {
		return executionContract{}, err
	}
	if err = contract.readMappings(payload); err != nil {
		return executionContract{}, err
	}
	for _, field := range []string{"compensation_triggers", "observable_steps"} {
		values, ok := pyrepr.Items(valueOr(payload, field, []any{}))
		if !ok {
			return executionContract{}, errContract
		}
		if field == "compensation_triggers" {
			for _, value := range values {
				contract.compensationTriggers = append(contract.compensationTriggers, pyrepr.Str(value))
			}
		}
	}
	if contract.schemaVersion == "" {
		return executionContract{}, errContract
	}
	return contract, nil
}

// stepContracts reads the step contracts of an execution contract.
func stepContracts(payload map[string]any) (map[string]stepContract, error) {
	steps, ok := valueOr(payload, "steps", map[string]any{}).(map[string]any)
	if !ok {
		return nil, errContract
	}
	result := map[string]stepContract{}
	for name, value := range steps {
		fields, isObject := value.(map[string]any)
		if !isObject {
			return nil, errContract
		}
		step, err := newStepContract(fields)
		if err != nil {
			return nil, err
		}
		result[name] = step
	}
	return result, nil
}

// readMappings reads the step-type, control-edge, join, call and
// compensation-target mappings.
func (c *executionContract) readMappings(payload map[string]any) error {
	var err error
	if c.stepTypes, err = textMapping(payload, "step_types"); err != nil {
		return err
	}
	if _, ok := valueOr(payload, "control_edges", map[string]any{}).(map[string]any); !ok {
		return errContract
	}
	if c.joinOwners, err = textMapping(payload, "join_owners"); err != nil {
		return err
	}
	if c.callSteps, err = textMapping(payload, "call_steps"); err != nil {
		return err
	}
	c.compensationTargets, err = textMapping(payload, "compensation_targets")
	return err
}

// textMapping reads an object member and converts each value to text.
func textMapping(payload map[string]any, field string) (map[string]string, error) {
	values, ok := valueOr(payload, field, map[string]any{}).(map[string]any)
	if !ok {
		return nil, errContract
	}
	result := map[string]string{}
	for key, value := range values {
		result[key] = pyrepr.Str(value)
	}
	return result, nil
}
