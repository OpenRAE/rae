package control

import "slices"

const (
	objectiveStep      = "objective"
	parallelStep       = "parallel"
	joinStep           = "join"
	callStep           = "call"
	workflowCompleted  = "completed"
	workflowStepBudget = 4096
)

type workflowLocation struct {
	branch, step string
	barriers     []string
	waiting      bool
}

type workflowBarrier struct {
	parent   *workflowLocation
	branches map[string]bool
	pending  int
}

func (invocation *workflowInvocation) readyLocation() *workflowLocation {
	for _, location := range invocation.locations {
		if !location.waiting {
			return location
		}
	}
	return nil
}

func (invocation *workflowInvocation) enterParallel(location *workflowLocation, step workflowStep, attempt int64) error {
	if invocation.barriers[step.Name] != nil {
		return workflowUnavailable()
	}
	barrier := &workflowBarrier{parent: location, branches: make(map[string]bool, len(step.Branches)), pending: len(step.Branches)}
	ancestors := append(slices.Clone(location.barriers), step.Name)
	for _, branch := range step.Branches {
		id, err := commitmentOf([]string{invocation.ID, step.Name, branch})
		if err != nil {
			return err
		}
		if _, duplicate := barrier.branches[id]; duplicate {
			return workflowUnavailable()
		}
		barrier.branches[id] = false
		invocation.locations = append(invocation.locations, &workflowLocation{branch: id, step: branch, barriers: ancestors})
	}
	invocation.barriers[step.Name] = barrier
	invocation.Steps[step.Name] = workflowStepState{Lifecycle: stateRunning, Attempts: attempt}
	location.waiting = true
	return nil
}

func (invocation *workflowInvocation) arriveAtJoin(location *workflowLocation, step workflowStep, events []any) ([]any, error) {
	barrier := invocation.barriers[step.Parallel]
	if barrier == nil || !slices.Contains(location.barriers, step.Parallel) {
		return nil, workflowUnavailable()
	}
	arrived, exists := barrier.branches[location.branch]
	if !exists || arrived {
		return nil, workflowUnavailable()
	}
	location.waiting = true
	barrier.branches[location.branch] = true
	barrier.pending--
	if barrier.pending != 0 {
		return events, nil
	}
	events = invocation.settleBarrier(step.Parallel, stateSucceeded, events)
	converged := workflowEvent(*invocation, "branch_converged", runtimeDomain, nil, nil)
	converged["join_step"] = step.Name
	return append(events, converged), nil
}

func (invocation *workflowInvocation) settleBarrier(name, outcome string, events []any) []any {
	barrier := invocation.barriers[name]
	events = invocation.completeWorkflowStep(name, outcome, invocation.Steps[name].Attempts, events)
	for child, nested := range invocation.barriers {
		if child == name || slices.Contains(nested.parent.barriers, name) {
			delete(invocation.barriers, child)
		}
	}
	invocation.locations = slices.DeleteFunc(invocation.locations, func(location *workflowLocation) bool {
		return slices.Contains(location.barriers, name)
	})
	barrier.parent.waiting = false
	for _, location := range invocation.locations {
		if location.step == name {
			location.waiting = false
		}
	}
	return events
}

func (invocation *workflowInvocation) routeWorkflowLocations(workflow workflowEntry, events []any) ([]any, error) {
	for range workflowStepBudget {
		if invocation.Status != stateRunning {
			return events, nil
		}
		location := invocation.readyLocation()
		if location == nil {
			return events, nil
		}
		step := workflow.Steps[location.step]
		state := invocation.Steps[location.step]
		switch {
		case (step.Kind == parallelStep || step.Kind == callStep) && state.Lifecycle == stateRunning:
			location.waiting = true
		case state.Lifecycle == workflowCompleted && state.Outcome != nil:
			target := workflowNext(workflow, step, *state.Outcome)
			if target != "" {
				location.step = target
				continue
			}
			events = invocation.failWorkflowLocation(location, events)
		default:
			return events, nil
		}
	}
	return nil, workflowUnavailable()
}

func (invocation *workflowInvocation) failWorkflowLocation(location *workflowLocation, events []any) []any {
	if len(location.barriers) != 0 {
		return invocation.settleBarrier(location.barriers[len(location.barriers)-1], stateFailed, events)
	}
	invocation.Status, invocation.Terminal = stateFailed, new("unhandled workflow step failure")
	invocation.locations = nil
	return append(events, workflowEvent(*invocation, "workflow_failed", runtimeDomain, nil, nil))
}

func (invocation *workflowInvocation) completeWorkflowStep(name, outcome string, attempt int64, events []any) []any {
	state := invocation.Steps[name]
	state.Lifecycle, state.Outcome, state.Attempts = workflowCompleted, new(outcome), attempt
	invocation.Steps[name] = state
	if outcome == stateSucceeded && invocation.definition.Steps[name].Compensation != "" {
		invocation.completionOrder = append(invocation.completionOrder, name)
	}
	completed := workflowEvent(*invocation, "step_completed", runtimeDomain, nil, new(outcome))
	completed["step_name"] = name
	return append(events, completed)
}

func (invocation *workflowInvocation) endWorkflowLocation(location *workflowLocation, events []any) []any {
	invocation.locations = slices.DeleteFunc(invocation.locations, func(candidate *workflowLocation) bool { return candidate == location })
	if len(invocation.locations) == 0 {
		invocation.Status, invocation.Terminal = stateSucceeded, new("workflow completed")
		events = append(events, workflowEvent(*invocation, "workflow_completed", runtimeDomain, nil, nil))
	}
	return events
}
