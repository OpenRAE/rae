package control

import "slices"

const (
	workflowAutomaticCompensation = "automatic"
	workflowNoCompensation        = "not_required"
	workflowCompensationPrefix    = "compensation:"
)

type workflowCompensationPolicy struct {
	Mode     string   `json:"compensation_mode"`
	Triggers []string `json:"compensation_triggers"`
	Order    string   `json:"compensation_ordering"`
	Failure  string   `json:"compensation_failure_policy"`
}

func (policy workflowCompensationPolicy) valid() bool {
	switch policy.Mode {
	case "", "disabled":
		return true
	case workflowAutomaticCompensation:
		return len(policy.Triggers) != 0 && (policy.Order == "" || policy.Order == "reverse_completion") &&
			(policy.Failure == "" || policy.Failure == "fail_workflow" || policy.Failure == "record_and_continue")
	default:
		return false
	}
}

type workflowCompensationFailure struct {
	Step    string `json:"step_name"`
	Address string `json:"workflow_address"`
}

func (driver *workflowDriver) advanceWorkflowCompensation(invocation *workflowInvocation, updates []workflowUpdate) ([]workflowUpdate, error) {
	if invocation.compensates {
		return driver.finishCompensationInvocation(invocation, updates)
	}
	policy := invocation.definition.Compensation
	if policy.Mode != workflowAutomaticCompensation ||
		(invocation.Compensation != workflowNoCompensation && invocation.Compensation != statePending) ||
		len(invocation.completionOrder) == 0 || !slices.Contains(policy.Triggers, invocation.Status) {
		return updates, nil
	}
	invocation.Compensation = stateRunning
	invocation.CompensationStarted = new(invocation.Updated)
	invocation.compensationQueue = slices.Clone(invocation.completionOrder)
	slices.Reverse(invocation.compensationQueue)
	events := []any{workflowEvent(*invocation, "compensation_started", runtimeDomain, nil, nil)}
	return driver.continueWorkflowCompensation(invocation, updates, events)
}

func (driver *workflowDriver) finishCompensationInvocation(child *workflowInvocation, updates []workflowUpdate) ([]workflowUpdate, error) {
	parent := child.parent
	if parent.compensationChild != child || len(parent.compensationQueue) == 0 {
		return nil, workflowUnavailable()
	}
	step := parent.compensationQueue[0]
	parent.compensationQueue = parent.compensationQueue[1:]
	parent.compensationChild = nil
	parent.Updated = child.Updated
	kind := "compensation_workflow_completed"
	if child.Status != stateSucceeded {
		kind = "compensation_workflow_failed"
		parent.CompensationFailures = append(parent.CompensationFailures, workflowCompensationFailure{step, child.definition.Address})
		if parent.definition.Compensation.Failure != "record_and_continue" {
			parent.compensationQueue = nil
		}
	}
	events := []any{workflowCallEvent(*parent, kind, step, child.definition.Address)}
	return driver.continueWorkflowCompensation(parent, updates, events)
}

func (driver *workflowDriver) continueWorkflowCompensation(parent *workflowInvocation, updates []workflowUpdate, events []any) ([]workflowUpdate, error) {
	parent.CompensationUpdated = new(parent.Updated)
	if len(parent.compensationQueue) == 0 {
		return settleWorkflowCompensation(parent, updates, events), nil
	}
	step := parent.compensationQueue[0]
	address := parent.definition.Steps[step].Compensation
	root, _ := driver.root.Receipt().OperationId.Value()
	child, err := driver.newWorkflowInvocation(root, driver.definitions[address], parent, workflowCompensationPrefix+step)
	if err != nil {
		return nil, err
	}
	child.compensates, parent.compensationChild = true, child
	events = append(events, workflowCallEvent(*parent, "compensation_registered", step, address),
		workflowCallEvent(*parent, "compensation_workflow_started", step, address))
	start := workflowEvent(*child, "workflow_started", runtimeDomain, nil, nil)
	return append(updates, workflowUpdate{parent, events}, workflowUpdate{child, []any{start}}), nil
}

func settleWorkflowCompensation(parent *workflowInvocation, updates []workflowUpdate, events []any) []workflowUpdate {
	parent.Compensation = stateSucceeded
	kind := "compensation_completed"
	if len(parent.CompensationFailures) != 0 {
		parent.Compensation = stateFailed
		kind = "compensation_failed"
	}
	events = append(events, workflowEvent(*parent, kind, runtimeDomain, nil, nil))
	return append(updates, workflowUpdate{parent, events})
}
