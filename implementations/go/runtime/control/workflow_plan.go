package control

import (
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const (
	workflowRootKind = "root"
	workflowTimedOut = "timed_out"
)

type workflowProgram struct {
	install binding.OrchestrationPlanV1
	entries []workflowEntry
	digest  string

	definitions map[string]workflowEntry
	roots       []workflowEntry
}

type workflowEntry struct {
	Address      string
	Action       string
	Payload      map[string]json.RawMessage
	Ordering     []string
	Refresh      []string
	Start        string
	Steps        map[string]workflowStep
	Timeout      int64
	Compensation workflowCompensationPolicy
	policy       workflowExecutionPolicy
	stepPolicies map[string]workflowExecutionPolicy
}

type workflowStep struct {
	Name           string               `json:"name"`
	Kind           string               `json:"step_type"`
	Mode           string               `json:"execution_mode"`
	Objective      string               `json:"objective_address"`
	Procedure      string               `json:"procedure_ref"`
	Scaffold       []string             `json:"scaffold_refs"`
	ActionFamilies []string             `json:"allowed_action_families"`
	Tools          []string             `json:"tool_affordance_refs"`
	Capabilities   []string             `json:"capability_refs"`
	FactBindings   []string             `json:"fact_binding_refs"`
	OnSuccess      string               `json:"on_success"`
	OnFailure      string               `json:"on_failure"`
	OnExhausted    string               `json:"on_exhausted"`
	Attempts       *int64               `json:"max_attempts"`
	Compensation   string               `json:"compensation_workflow_address"`
	Predicate      *workflowPredicate   `json:"predicate"`
	Then           string               `json:"then_step"`
	Else           string               `json:"else_step"`
	Cases          []workflowSwitchCase `json:"switch_cases"`
	Default        string               `json:"default_step"`
	Branches       []string             `json:"branches"`
	Join           string               `json:"join_step"`
	Parallel       string               `json:"owning_parallel_step"`
	Next           string               `json:"next_step"`
	Callee         string               `json:"called_workflow_address"`
}

func (p *runtimeOwner) workflowProgram(plan binding.OrchestrationPlanV1) (*workflowProgram, error) {
	program := &workflowProgram{install: plan}
	operations, _ := plan.Operations.Value()
	ordinary := operations[:0:0]
	workflowAddresses := make(map[string]bool)
	for _, op := range operations {
		kind, _ := op.ResourceType.Value()
		if kind != workflowKind {
			ordinary = append(ordinary, op)
			continue
		}
		address, _ := op.Address.Value()
		action, _ := op.Action.Value()
		payload, _ := op.Payload.Value()
		ordering, _ := op.OrderingDependencies.Value()
		refresh, _ := op.RefreshDependencies.Value()
		if workflowAddresses[address] {
			return nil, workflowUnavailable()
		}
		workflowAddresses[address] = true
		entry := workflowEntry{Address: address, Action: action, Payload: payload, Ordering: ordering, Refresh: refresh}
		scopes, _ := op.ExecutionPolicyScopes.Value()
		if err := p.admitWorkflowEntry(&entry, op, declared(op.ExecutionPolicy) || len(scopes) != 0); err != nil {
			return nil, err
		}
		program.entries = append(program.entries, entry)
	}
	if len(program.entries) == 0 {
		return nil, nil //nolint:nilnil // An orchestration plan without workflows has no step program.
	}
	if !program.indexDefinitions() {
		return nil, workflowUnavailable()
	}
	if !p.supportsWorkflowDispatch(len(program.entries)) {
		return nil, workflowUnavailable()
	}
	if err := setField(&program.install.Operations, ordinary); err != nil {
		return nil, err
	}
	startup, _ := plan.StartupOrder.Value()
	startup = slices.DeleteFunc(slices.Clone(startup), func(address string) bool { return workflowAddresses[address] })
	if err := setField(&program.install.StartupOrder, startup); err != nil {
		return nil, err
	}
	if err := setField(&program.install.ObservationDemands, []any{}); err != nil {
		return nil, err
	}
	var err error
	program.digest, err = commitmentOf(plan)
	return program, err
}

func (p *runtimeOwner) admitWorkflowEntry(entry *workflowEntry, operation any, hasPolicy bool) error {
	if entry.Action == actionDelete {
		return nil
	}
	if !entry.loadExecutable() {
		return workflowUnavailable()
	}
	if hasPolicy {
		return p.loadWorkflowPolicies(entry, operation)
	}
	return nil
}

func (p *runtimeOwner) supportsWorkflowDispatch(entries int) bool {
	versions, _ := p.target.manifest.SupportedContractVersions.Value()
	return entries <= 256 && !componentPresent(p.distributed) && (len(p.guarantees) == 0 || componentPresent(p.target.components.Operations)) &&
		slices.Contains(versions, "workflow-step-dispatch-v1") && slices.Contains(versions, "workflow-step-response-v1")
}

func (entry *workflowEntry) loadExecutable() bool {
	if !address.Valid(entry.Address) || json.Unmarshal(entry.Payload["start_step"], &entry.Start) != nil ||
		json.Unmarshal(entry.Payload["control_steps"], &entry.Steps) != nil || len(entry.Steps) == 0 || len(entry.Steps) > 1024 {
		return false
	}
	var contract struct {
		workflowCompensationPolicy

		Timeout *int64 `json:"timeout_seconds"`
	}
	if json.Unmarshal(entry.Payload["execution_contract"], &contract) != nil || !contract.valid() {
		return false
	}
	entry.Compensation = contract.workflowCompensationPolicy
	if contract.Timeout != nil {
		entry.Timeout = *contract.Timeout
		if entry.Timeout < 1 || entry.Timeout > 86400 {
			return false
		}
	}
	if _, found := entry.Steps[entry.Start]; !found {
		return false
	}
	for name, step := range entry.Steps {
		if !entry.validExecutableStep(name, step) {
			return false
		}
	}
	return true
}

func (entry *workflowEntry) validExecutableStep(name string, step workflowStep) bool {
	if step.Name != name || !validReference(name) || !step.validExecutionMode() ||
		step.Compensation != "" && !address.Valid(step.Compensation) {
		return false
	}
	switch step.Kind {
	case objectiveStep, retryPhase, endStep:
	case decisionStep, switchStep:
		return entry.validBranchStep(step)
	case parallelStep:
		if !entry.validParallelStep(step) {
			return false
		}
	case joinStep:
		parent := entry.Steps[step.Parallel]
		return parent.Kind == parallelStep && parent.Join == step.Name && entry.hasWorkflowStep(step.Next)
	case callStep:
		if !address.Valid(step.Callee) {
			return false
		}
	default:
		return false
	}
	if step.Kind == retryPhase && (step.Attempts == nil || *step.Attempts < 1 || *step.Attempts > 1024) {
		return false
	}
	return entry.validOutcomeEdges(step)
}

func (step workflowStep) validExecutionMode() bool {
	switch step.executionMode() {
	case scriptedWorkflow:
		return true
	case "objective", "scaffolded":
		return step.Kind == objectiveStep || step.Kind == retryPhase
	default:
		return false
	}
}

func (entry *workflowEntry) validOutcomeEdges(step workflowStep) bool {
	for _, target := range []string{step.OnSuccess, step.OnFailure, step.OnExhausted} {
		if _, exists := entry.Steps[target]; target != "" && !exists {
			return false
		}
	}
	return true
}

func (entry *workflowEntry) validParallelStep(step workflowStep) bool {
	join := entry.Steps[step.Join]
	return join.Kind == joinStep && join.Parallel == step.Name && len(step.Branches) != 0 &&
		!slices.ContainsFunc(step.Branches, func(name string) bool { return !entry.hasWorkflowStep(name) })
}

func (program *workflowProgram) indexDefinitions() bool {
	program.definitions = make(map[string]workflowEntry, len(program.entries))
	for _, entry := range program.entries {
		if entry.Action != actionDelete {
			program.definitions[entry.Address] = entry
		}
	}
	callees, ok := program.referencedDefinitions()
	if !ok {
		return false
	}
	for _, entry := range program.entries {
		if entry.Action != actionDelete && entry.Action != actionUnchanged && !callees[entry.Address] {
			program.roots = append(program.roots, entry)
		}
	}
	return true
}

func (program *workflowProgram) referencedDefinitions() (map[string]bool, bool) {
	callees := make(map[string]bool)
	for _, entry := range program.definitions {
		for _, step := range entry.Steps {
			if !program.addReferencedDefinition(callees, step.Callee) || !program.addReferencedDefinition(callees, step.Compensation) {
				return nil, false
			}
		}
	}
	return callees, true
}

func (program *workflowProgram) addReferencedDefinition(callees map[string]bool, address string) bool {
	if address == "" {
		return true
	}
	if _, found := program.definitions[address]; !found {
		return false
	}
	callees[address] = true
	return true
}

func workflowUnavailable() error {
	return fault.New(fault.Conflict, "runtime-workflow-program-unavailable", nil)
}
