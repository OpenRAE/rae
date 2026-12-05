package control

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	workflowContinuationVersion = "runtime-workflow-continuation/v1"
	workflowInvocationDomain    = "workflow-invocation/v1"
)

type retainedWorkflowContinuation struct {
	Version     string                       `json:"schema_version"`
	Deadline    time.Time                    `json:"deadline"`
	Installed   bool                         `json:"installed"`
	Invocations []retainedWorkflowInvocation `json:"invocations"`
}

type retainedWorkflowInvocation struct {
	State             workflowInvocation                 `json:"state"`
	Address           string                             `json:"address"`
	Parent            string                             `json:"parent"`
	Call              string                             `json:"call"`
	Expires           time.Time                          `json:"expires"`
	Dispatches        int                                `json:"dispatches"`
	Locations         []retainedWorkflowLocation         `json:"locations"`
	Barriers          map[string]retainedWorkflowBarrier `json:"barriers"`
	CompletionOrder   []string                           `json:"completion_order"`
	Compensation      []string                           `json:"compensation_queue"`
	CompensationChild string                             `json:"compensation_child"`
	Compensates       bool                               `json:"compensates"`
}

type retainedWorkflowLocation struct {
	Branch   string   `json:"branch"`
	Step     string   `json:"step"`
	Barriers []string `json:"barriers"`
	Waiting  bool     `json:"waiting"`
}

type retainedWorkflowBarrier struct {
	Parent   string          `json:"parent"`
	Branches map[string]bool `json:"branches"`
}

func (driver *workflowDriver) workflowContinuation() (json.RawMessage, error) {
	continuation := retainedWorkflowContinuation{
		Version: workflowContinuationVersion, Deadline: driver.deadline, Installed: driver.installed,
		Invocations: make([]retainedWorkflowInvocation, 0, len(driver.invocations)),
	}
	for _, invocation := range driver.invocations {
		continuation.Invocations = append(continuation.Invocations, retainWorkflowInvocation(invocation))
	}
	raw, err := json.Marshal(continuation)
	if err != nil || len(raw) > snapshotLimits().MaxBytes {
		return nil, invalidJournalRecord()
	}
	return raw, nil
}

func retainWorkflowInvocation(invocation *workflowInvocation) retainedWorkflowInvocation {
	row := retainedWorkflowInvocation{State: *invocation, Address: invocation.definition.Address, Call: invocation.call,
		Expires: invocation.expires, Dispatches: invocation.dispatches, CompletionOrder: invocation.completionOrder,
		Compensation: invocation.compensationQueue, Compensates: invocation.compensates}
	if invocation.parent != nil {
		row.Parent = invocation.parent.ID
	}
	if child := invocation.compensationChild; child != nil {
		row.CompensationChild = child.ID
	}
	for _, location := range invocation.locations {
		row.Locations = append(row.Locations, retainedWorkflowLocation{location.branch, location.step, location.barriers, location.waiting})
	}
	row.Barriers = make(map[string]retainedWorkflowBarrier, len(invocation.barriers))
	for name, barrier := range invocation.barriers {
		row.Barriers[name] = retainedWorkflowBarrier{barrier.parent.branch, barrier.branches}
	}
	return row
}

func (driver *workflowDriver) restoreWorkflowContinuation(raw []byte, program *workflowProgram) error {
	var saved retainedWorkflowContinuation
	if json.Unmarshal(raw, &saved) != nil || saved.Version != workflowContinuationVersion || saved.Deadline.IsZero() ||
		!saved.Installed || len(saved.Invocations) > workflowStepBudget {
		return invalidJournalRecord()
	}
	driver.deadline, driver.installed = saved.Deadline, true
	driver.definitions, driver.latest = program.definitions, make(map[string]*workflowInvocation)
	identities := make(map[string]*workflowInvocation, len(saved.Invocations))
	for _, row := range saved.Invocations {
		if err := driver.restoreWorkflowInvocation(row, identities); err != nil {
			return err
		}
	}
	root, _ := driver.root.Receipt().OperationId.Value()
	if !linkRestoredWorkflowInvocations(root, program, saved.Invocations, identities) || !driver.recoveredWorkflowProjectionMatches() {
		return invalidJournalRecord()
	}
	return nil
}

func (driver *workflowDriver) restoreWorkflowInvocation(row retainedWorkflowInvocation, identities map[string]*workflowInvocation) error {
	definition, found := driver.definitions[row.Address]
	if !found || !validReference(row.State.ID) || identities[row.State.ID] != nil || row.Dispatches < 0 || row.Dispatches > workflowStepBudget {
		return invalidJournalRecord()
	}
	invocation := &row.State
	invocation.definition, invocation.expires, invocation.dispatches, invocation.call = definition, row.Expires, row.Dispatches, row.Call
	started, err := time.Parse(time.RFC3339Nano, invocation.Started)
	if err != nil {
		return invalidJournalRecord()
	}
	invocation.apparatusStart = started
	invocation.compensates, invocation.compensationQueue, invocation.completionOrder = row.Compensates, row.Compensation, row.CompletionOrder
	if err := restoreWorkflowLocations(row, invocation); err != nil {
		return err
	}
	identities[invocation.ID] = invocation
	driver.latest[row.Address] = invocation
	driver.invocations = append(driver.invocations, invocation)
	return nil
}

func restoreWorkflowLocations(row retainedWorkflowInvocation, invocation *workflowInvocation) error {
	locations := make(map[string]*workflowLocation, len(row.Locations))
	for _, location := range row.Locations {
		if !validReference(location.Branch) || locations[location.Branch] != nil || !invocation.definition.hasWorkflowStep(location.Step) {
			return invalidJournalRecord()
		}
		bound := &workflowLocation{location.Branch, location.Step, location.Barriers, location.Waiting}
		locations[bound.branch] = bound
		invocation.locations = append(invocation.locations, bound)
	}
	invocation.barriers = make(map[string]*workflowBarrier, len(row.Barriers))
	for name, saved := range row.Barriers {
		parent := locations[saved.Parent]
		if parent == nil || invocation.definition.Steps[name].Kind != parallelStep {
			return invalidJournalRecord()
		}
		barrier := &workflowBarrier{parent: parent, branches: saved.Branches}
		for _, arrived := range saved.Branches {
			if !arrived {
				barrier.pending++
			}
		}
		invocation.barriers[name] = barrier
	}
	return nil
}

func linkRestoredWorkflowInvocations(root string, program *workflowProgram, rows []retainedWorkflowInvocation, identities map[string]*workflowInvocation) bool {
	restored := make(map[string]*workflowInvocation, len(rows))
	for _, row := range rows {
		invocation := identities[row.State.ID]
		invocation.parent = restored[row.Parent]
		invocation.compensationChild = identities[row.CompensationChild]
		if !restoredWorkflowIdentity(root, program, row, invocation) || !restoredCompensationChild(root, row, invocation) {
			return false
		}
		restored[invocation.ID] = invocation
	}
	return true
}

func restoredWorkflowIdentity(root string, program *workflowProgram, row retainedWorkflowInvocation, invocation *workflowInvocation) bool {
	if row.Parent == "" {
		if row.Call != "" || row.Compensates || !slices.ContainsFunc(program.roots, func(entry workflowEntry) bool { return entry.Address == row.Address }) {
			return false
		}
	} else if invocation.parent == nil || !restoredWorkflowCall(row, invocation.parent.definition) {
		return false
	}
	step := row.Address
	if row.Parent != "" {
		step = row.Call
	}
	id, err := commitmentOf([]string{workflowInvocationDomain, root, row.Parent, step})
	return err == nil && id == row.State.ID
}

func restoredWorkflowCall(row retainedWorkflowInvocation, parent workflowEntry) bool {
	if row.Compensates {
		step, found := strings.CutPrefix(row.Call, workflowCompensationPrefix)
		return found && parent.Steps[step].Compensation == row.Address
	}
	call := parent.Steps[row.Call]
	return call.Kind == callStep && call.Callee == row.Address
}

func restoredCompensationChild(root string, row retainedWorkflowInvocation, invocation *workflowInvocation) bool {
	if row.CompensationChild == "" {
		return true
	}
	child := invocation.compensationChild
	if child == nil || !child.compensates || len(row.Compensation) == 0 || child.call != workflowCompensationPrefix+row.Compensation[0] {
		return false
	}
	want, err := commitmentOf([]string{workflowInvocationDomain, root, invocation.ID, child.call})
	return err == nil && child.ID == want
}

func (driver *workflowDriver) recoveredWorkflowProjectionMatches() bool {
	results, _ := driver.state.Snapshot.OrchestrationResults.Value()
	for address, invocation := range driver.latest {
		if !sameCarrier(*invocation, results[address]) {
			return false
		}
	}
	return true
}

func workflowCheckpointRecord(record provider.OperationRecord) *provider.WorkflowState {
	if record == nil {
		return nil
	}
	return provider.OperationData(record).Workflow
}
