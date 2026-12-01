package runtimestate

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/base/timestamp"
)

const (
	codeBackendContract = "runtime.backend-contract-invalid"
	domainRuntime       = "runtime"
	severityError       = "error"
)

func contractDiagnostic(address, message string) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{Code: codeBackendContract, Domain: domainRuntime, Address: address, Message: message, Severity: severityError}
}

// workflowEvent is one normalized workflow history event.
type workflowEvent struct {
	EventType    string         `json:"event_type"`
	Timestamp    string         `json:"timestamp"`
	StepName     *string        `json:"step_name"`
	JoinStep     *string        `json:"join_step"`
	Outcome      *string        `json:"outcome"`
	Details      map[string]any `json:"details"`
	InvocationID *string        `json:"invocation_id"`
}

func workflowEventTypes() []string {
	return []string{
		"workflow_started", "step_started", "step_completed", "step_reported", "switch_case_selected", "call_started", "call_completed",
		"branch_entered", "branch_converged", eventWorkflowCompleted, eventWorkflowFailed, eventWorkflowCancelled, eventWorkflowTimedOut,
		eventCompensationRegistered, eventCompensationStarted, eventCompensationWorkflowStarted, eventCompensationWorkflowCompleted,
		eventCompensationWorkflowFailed, eventCompensationCompleted, eventCompensationFailed,
	}
}

func compensationEventTypes() []string {
	return []string{
		eventCompensationRegistered, eventCompensationStarted, eventCompensationWorkflowStarted, eventCompensationWorkflowCompleted,
		eventCompensationWorkflowFailed, eventCompensationCompleted, eventCompensationFailed,
	}
}

// terminalEvent returns the history event that a terminal status requires.
func terminalEvent(status string) string {
	return map[string]string{statusSucceeded: eventWorkflowCompleted, statusFailed: eventWorkflowFailed, statusCancelled: eventWorkflowCancelled, statusTimedOut: eventWorkflowTimedOut}[status]
}

// workflowContext is one workflow result with its compiled contracts and
// its current history.
type workflowContext struct {
	address   string
	result    resultContract
	execution executionContract
	state     workflowState
	history   []workflowEvent
}

// workflowResultDiagnostics checks each workflow result of a snapshot
// against its compiled contracts and its history.
func workflowResultDiagnostics(s snapshot) []diagnostic.Diagnostic {
	diagnostics := []diagnostic.Diagnostic{}
	for _, address := range s.OrchestrationResults.keys {
		context, found := s.workflowContext(address)
		diagnostics = append(diagnostics, found...)
		if context != nil {
			diagnostics = append(diagnostics, context.diagnostics()...)
		}
	}
	return diagnostics
}

func (s snapshot) workflowContext(address string) (*workflowContext, []diagnostic.Diagnostic) {
	entry, ok := s.Entries.values[address]
	if !ok || entry.Domain != "orchestration" || entry.ResourceType != "workflow" {
		return nil, []diagnostic.Diagnostic{contractDiagnostic(address, "Workflow orchestration results must correspond to a workflow entry in the runtime snapshot.")}
	}
	resultPayload, resultOK := entry.Payload["result_contract"].(map[string]any)
	if !resultOK {
		return nil, []diagnostic.Diagnostic{contractDiagnostic(address, "Workflow snapshot payload is missing compiled result_contract.")}
	}
	executionPayload, executionOK := entry.Payload["execution_contract"].(map[string]any)
	if !executionOK {
		return nil, []diagnostic.Diagnostic{contractDiagnostic(address, "Workflow snapshot payload is missing compiled execution_contract.")}
	}
	result, err := newResultContract(resultPayload)
	if err != nil {
		return nil, []diagnostic.Diagnostic{contractDiagnostic(address, "Workflow result_contract is invalid.")}
	}
	execution, err := newExecutionContract(executionPayload)
	if err != nil {
		return nil, []diagnostic.Diagnostic{contractDiagnostic(address, "Workflow execution_contract is invalid.")}
	}
	raw, _ := s.OrchestrationResults.values[address]
	state, err := parseWorkflowState(raw, true)
	if err != nil {
		return nil, []diagnostic.Diagnostic{contractDiagnostic(address, "Workflow result payload is invalid.")}
	}
	history, diagnostics := s.workflowHistory(address, raw)
	return &workflowContext{address: address, result: result, execution: execution, state: state, history: history}, diagnostics
}

// workflowHistory normalizes the history of one workflow and keeps only the
// events of the current invocation.
func (s snapshot) workflowHistory(address string, result json.RawMessage) ([]workflowEvent, []diagnostic.Diagnostic) {
	diagnostics := []diagnostic.Diagnostic{}
	history := []workflowEvent{}
	for _, raw := range s.OrchestrationHistory.values[address] {
		var event workflowEvent
		if decode(raw, &event) != nil || !slices.Contains(workflowEventTypes(), event.EventType) || event.Outcome != nil && !slices.Contains(workflowOutcomes(), *event.Outcome) {
			diagnostics = append(diagnostics, contractDiagnostic(address, "Workflow history payload is invalid."))
			continue
		}
		history = append(history, event)
	}
	diagnostics = append(diagnostics, workflowTimestampDiagnostics(address, history)...)
	if !slices.ContainsFunc(history, func(event workflowEvent) bool { return event.InvocationID != nil }) {
		return history, diagnostics
	}
	var run struct {
		RunID any `json:"run_id"`
	}
	_ = decode(result, &run)
	current := []workflowEvent{}
	for _, event := range history {
		if event.InvocationID != nil && run.RunID == *event.InvocationID {
			current = append(current, event)
		}
	}
	if len(current) == 0 {
		diagnostics = append(diagnostics, contractDiagnostic(address, "Workflow history has no current invocation."))
	}
	return current, diagnostics
}

// workflowTimestampDiagnostics requires valid, monotonic event timestamps.
func workflowTimestampDiagnostics(address string, history []workflowEvent) []diagnostic.Diagnostic {
	diagnostics := []diagnostic.Diagnostic{}
	var previous *timestamp.Time
	for _, event := range history {
		current, err := timestamp.ParseAssumingUTC(event.Timestamp)
		if err != nil {
			diagnostics = append(diagnostics, contractDiagnostic(address, "Workflow history event timestamp is invalid."))
			continue
		}
		if previous != nil && current.Instant().Before(previous.Instant()) {
			diagnostics = append(diagnostics, contractDiagnostic(address, "Workflow history timestamps must be monotonic."))
		}
		previous = &current
	}
	return diagnostics
}

func (c workflowContext) diagnostics() []diagnostic.Diagnostic {
	diagnostics := []diagnostic.Diagnostic{}
	if c.state.SchemaVersion != c.result.schemaVersion {
		diagnostics = append(diagnostics, contractDiagnostic(c.address, "Workflow result schema version does not match the compiled contract."))
	}
	if c.state.SchemaVersion != c.execution.schemaVersion {
		diagnostics = append(diagnostics, contractDiagnostic(c.address, "Workflow result schema version does not match the execution contract."))
	}
	if !workflowTerminal(c.state.Status) && c.state.CompensationStatus != statusNotRequired {
		diagnostics = append(diagnostics, contractDiagnostic(c.address, "Non-terminal workflows may not report compensation activity."))
	}
	if c.requiresCompensation() {
		diagnostics = append(diagnostics, contractDiagnostic(c.address, "Terminal workflow requires compensation activity for completed compensable steps."))
	}
	diagnostics = append(diagnostics, c.presenceDiagnostics()...)
	diagnostics = append(diagnostics, c.stepDiagnostics()...)
	return append(diagnostics, c.historyDiagnostics()...)
}

func (c workflowContext) requiresCompensation() bool {
	if c.execution.compensationMode != "automatic" || !slices.Contains(c.execution.compensationTriggers, c.state.Status) || c.state.CompensationStatus != statusNotRequired {
		return false
	}
	for name, target := range c.execution.compensationTargets {
		step, ok := c.state.Steps.values[name]
		if target != "" && ok && step.Lifecycle == statusCompleted && step.HasOutcome && step.Outcome == statusSucceeded {
			return true
		}
	}
	return false
}

func (c workflowContext) presenceDiagnostics() []diagnostic.Diagnostic {
	diagnostics := []diagnostic.Diagnostic{}
	unexpected, missing := []string{}, []string{}
	for _, name := range c.state.Steps.keys {
		if _, ok := c.result.observable[name]; !ok {
			unexpected = append(unexpected, name)
		}
	}
	for name := range c.result.observable {
		if _, ok := c.state.Steps.values[name]; !ok {
			missing = append(missing, name)
		}
	}
	slices.Sort(unexpected)
	slices.Sort(missing)
	if len(unexpected) > 0 {
		diagnostics = append(diagnostics, contractDiagnostic(c.address, "Workflow results include non-observable or undefined steps: "+strings.Join(unexpected, ", ")))
	}
	if len(missing) > 0 {
		diagnostics = append(diagnostics, contractDiagnostic(c.address, "Workflow results must include all observable steps: "+strings.Join(missing, ", ")))
	}
	return diagnostics
}

// stepDiagnostics applies each observable step contract, then the
// execution contract of each step.
func (c workflowContext) stepDiagnostics() []diagnostic.Diagnostic {
	diagnostics := []diagnostic.Diagnostic{}
	for _, name := range c.state.Steps.keys {
		contract, ok := c.result.observable[name]
		if !ok {
			continue
		}
		for _, violation := range contract.violations(c.state.Steps.values[name]) {
			diagnostics = append(diagnostics, contractDiagnostic(c.address+"."+name, violation))
		}
	}
	for _, name := range c.state.Steps.keys {
		step := c.state.Steps.values[name]
		contract, ok := c.execution.steps[name]
		if !ok {
			diagnostics = append(diagnostics, contractDiagnostic(c.address, "Workflow results reference an unknown step."))
			continue
		}
		if step.Lifecycle == statusCompleted && step.HasOutcome && contract.observable && !slices.Contains(contract.outcomes, step.Outcome) {
			diagnostics = append(diagnostics, contractDiagnostic(c.address+"."+name, "Completed step reports an outcome outside the execution contract domain."))
		}
	}
	return diagnostics
}

func (c workflowContext) historyDiagnostics() []diagnostic.Diagnostic {
	if len(c.history) == 0 {
		return nil
	}
	diagnostics := []diagnostic.Diagnostic{}
	if c.history[0].EventType != "workflow_started" {
		diagnostics = append(diagnostics, contractDiagnostic(c.address, "Workflow history must start with workflow_started."))
	}
	for _, event := range c.history {
		diagnostics = append(diagnostics, c.eventDiagnostics(event)...)
	}
	diagnostics = append(diagnostics, c.terminalDiagnostics()...)
	if c.state.Status == statusRunning && terminalEventType(c.history[len(c.history)-1].EventType) {
		diagnostics = append(diagnostics, contractDiagnostic(c.address, "Running workflows may not end history with a terminal event."))
	}
	return append(diagnostics, c.compensationDiagnostics()...)
}

func terminalEventType(eventType string) bool {
	return slices.Contains([]string{eventWorkflowCompleted, eventWorkflowFailed, eventWorkflowCancelled, eventWorkflowTimedOut}, eventType)
}

// eventDiagnostics checks the step, call, branch and compensation targets of
// one history event.
func (c workflowContext) eventDiagnostics(event workflowEvent) []diagnostic.Diagnostic {
	diagnostics := []diagnostic.Diagnostic{}
	step := derefOr(event.StepName)
	if _, known := c.execution.steps[step]; step != "" && !known {
		diagnostics = append(diagnostics, contractDiagnostic(c.address, "Workflow history references an unknown step."))
	}
	checks := []func(workflowEvent) string{c.switchProblem, c.callProblem, c.branchProblem, c.registrationProblem, c.compensationProblem}
	for _, check := range checks {
		if problem := check(event); problem != "" {
			diagnostics = append(diagnostics, contractDiagnostic(c.address, problem))
		}
	}
	return diagnostics
}

// stepTyped reports whether the event names a step of the given type.
func (c workflowContext) stepTyped(event workflowEvent, stepType string) bool {
	actual, typed := c.execution.stepTypes[derefOr(event.StepName)]
	return event.StepName != nil && typed && actual == stepType
}

func (c workflowContext) switchProblem(event workflowEvent) string {
	if event.EventType != "switch_case_selected" || c.stepTyped(event, "switch") {
		return ""
	}
	return "switch_case_selected events must reference a switch step."
}

func (c workflowContext) callProblem(event workflowEvent) string {
	if event.EventType != "call_started" && event.EventType != "call_completed" {
		return ""
	}
	if !c.stepTyped(event, "call") {
		return "Call events must reference a call step."
	}
	expected, actual := c.execution.callSteps[derefOr(event.StepName)], detailWorkflow(event)
	if expected != "" && actual != "" && actual != expected {
		return "The call event workflow does not match the call target."
	}
	return ""
}

func (c workflowContext) branchProblem(event workflowEvent) string {
	if event.EventType != "branch_converged" {
		return ""
	}
	if _, known := c.execution.joinOwners[derefOr(event.JoinStep)]; event.JoinStep != nil && known {
		return ""
	}
	return "branch_converged events must reference a known join_step."
}

func (c workflowContext) registrationProblem(event workflowEvent) string {
	if event.EventType != eventCompensationRegistered {
		return ""
	}
	if _, known := c.execution.compensationTargets[derefOr(event.StepName)]; event.StepName != nil && known {
		return ""
	}
	return "compensation_registered events must reference a compensable step."
}

func (c workflowContext) compensationProblem(event workflowEvent) string {
	if event.EventType != eventCompensationWorkflowStarted && event.EventType != eventCompensationWorkflowCompleted && event.EventType != eventCompensationWorkflowFailed {
		return ""
	}
	expected, known := c.execution.compensationTargets[derefOr(event.StepName)]
	if event.StepName == nil || !known {
		return "Compensation workflow events must reference a compensable step."
	}
	if actual := detailWorkflow(event); actual != "" && actual != expected {
		return "The compensation event workflow does not match the compensation target."
	}
	return ""
}

// detailWorkflow returns the text of the event's workflow_address detail.
func detailWorkflow(event workflowEvent) string {
	return pyrepr.Str(valueOr(event.Details, "workflow_address", ""))
}

func derefOr(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (c workflowContext) terminalDiagnostics() []diagnostic.Diagnostic {
	expected := terminalEvent(c.state.Status)
	if expected == "" {
		return nil
	}
	diagnostics := []diagnostic.Diagnostic{}
	terminal, compensation := []int{}, []int{}
	for index, event := range c.history {
		if event.EventType == expected {
			terminal = append(terminal, index)
		}
		if slices.Contains(compensationEventTypes(), event.EventType) {
			compensation = append(compensation, index)
		}
	}
	if len(terminal) == 0 {
		diagnostics = append(diagnostics, contractDiagnostic(c.address, "The workflow terminal status requires its terminal history event."))
	}
	if len(compensation) > 0 && len(terminal) > 0 && terminal[len(terminal)-1] > compensation[0] {
		diagnostics = append(diagnostics, contractDiagnostic(c.address, "Compensation events may only occur after the primary terminal workflow event."))
	}
	return diagnostics
}

func (c workflowContext) compensationDiagnostics() []diagnostic.Diagnostic {
	events := []workflowEvent{}
	for _, event := range c.history {
		if slices.Contains(compensationEventTypes(), event.EventType) {
			events = append(events, event)
		}
	}
	diagnostics := []diagnostic.Diagnostic{}
	status := c.state.CompensationStatus
	if status == statusNotRequired && len(events) > 0 {
		diagnostics = append(diagnostics, contractDiagnostic(c.address, "Workflows without compensation activity may not emit compensation events."))
	}
	if status == statusRunning && !slices.ContainsFunc(events, func(event workflowEvent) bool { return event.EventType == eventCompensationStarted }) {
		diagnostics = append(diagnostics, contractDiagnostic(c.address, "compensation_status=running requires a compensation_started history event."))
	}
	final := map[string]string{statusSucceeded: eventCompensationCompleted, statusFailed: eventCompensationFailed}[status]
	if final != "" && len(events) > 0 && events[len(events)-1].EventType != final {
		diagnostics = append(diagnostics, contractDiagnostic(c.address, "The compensation status requires its final compensation history event."))
	}
	return diagnostics
}
