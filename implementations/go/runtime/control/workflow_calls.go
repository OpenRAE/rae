package control

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type workflowUpdate struct {
	invocation *workflowInvocation
	events     []any
}

func (driver *workflowDriver) executeWorkflows(ctx context.Context, program *workflowProgram, deadline time.Time) (bool, error) {
	p := driver.owner
	defer func() {
		_ = p.enterWorkflowBoundary(context.WithoutCancel(ctx))
		p.workflowActive = nil
		p.leaveWorkflowBoundary()
	}()
	if driver.latest == nil {
		driver.definitions, driver.latest = program.definitions, make(map[string]*workflowInvocation)
	}
	if err := driver.bindActiveWorkflows(ctx); err != nil {
		return false, err
	}
	root, _ := driver.root.Receipt().OperationId.Value()
	for _, definition := range program.roots {
		if driver.hasStartedWorkflow(definition.Address) {
			continue
		}
		invocation, err := driver.newWorkflowInvocation(root, definition, nil, "")
		if err != nil {
			return false, err
		}
		if err := driver.begin(ctx, definition, *invocation); err != nil {
			return false, err
		}
	}
	return driver.driveInvocations(ctx, root, deadline)
}

func (driver *workflowDriver) hasStartedWorkflow(address string) bool {
	return slices.ContainsFunc(driver.invocations, func(invocation *workflowInvocation) bool {
		return invocation.parent == nil && invocation.definition.Address == address
	})
}

func (driver *workflowDriver) bindActiveWorkflows(ctx context.Context) error {
	p := driver.owner
	if err := p.enterWorkflowBoundary(ctx); err != nil {
		return err
	}
	defer p.leaveWorkflowBoundary()
	p.workflowActive = make(map[string]bool, len(driver.latest))
	for address := range driver.latest {
		p.workflowActive[address] = true
	}
	return nil
}

func (driver *workflowDriver) driveInvocations(ctx context.Context, root string, deadline time.Time) (bool, error) {
	for {
		invocation, location := driver.nextWorkflowInvocation(deadline)
		if invocation == nil {
			break
		}
		if err := driver.stepAtBoundary(ctx, root, invocation.definition, location, invocation, deadline); err != nil {
			return false, err
		}
	}
	failed := false
	for _, invocation := range driver.invocations {
		if invocation.Status == stateRunning {
			return false, workflowUnavailable()
		}
		failed = failed || invocation.parent == nil && invocation.Status != stateSucceeded
	}
	return !failed, nil
}

func (driver *workflowDriver) nextWorkflowInvocation(deadline time.Time) (*workflowInvocation, *workflowLocation) {
	now := clock.Read(driver.owner.clock)
	if invocation, location := driver.nextWorkflowOfKind(now, deadline, true); invocation != nil {
		return invocation, location
	}
	return driver.nextWorkflowOfKind(now, deadline, false)
}

func (driver *workflowDriver) nextWorkflowOfKind(now, deadline time.Time, compensates bool) (*workflowInvocation, *workflowLocation) {
	for _, invocation := range driver.invocations {
		if invocation.Status != stateRunning || invocation.compensates != compensates {
			continue
		}
		expires, status, _ := invocation.workflowDeadline(deadline)
		if status != "" && !now.Before(expires) {
			return invocation, nil
		}
		if location := invocation.readyLocation(); location != nil {
			return invocation, location
		}
	}
	return nil, nil
}

func (driver *workflowDriver) newWorkflowInvocation(root string, definition workflowEntry, parent *workflowInvocation,
	call string) (*workflowInvocation, error) {
	if len(driver.invocations) >= workflowStepBudget {
		return nil, workflowUnavailable()
	}
	ownerID, entry := "", definition.Address
	if parent != nil {
		ownerID, entry = parent.ID, call
	}
	id, err := commitmentOf([]string{workflowInvocationDomain, root, ownerID, entry})
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(driver.invocations, func(item *workflowInvocation) bool { return item.ID == id }) {
		return nil, workflowUnavailable()
	}
	start := clock.Read(driver.owner.clock)
	stamp := referenceTimestamp(start)
	invocation := &workflowInvocation{Status: stateRunning, ID: id, Started: stamp, Updated: stamp,
		SchemaVersion: "workflow-step-state/v1", Steps: make(map[string]workflowStepState), Compensation: workflowNoCompensation,
		CompensationFailures: []workflowCompensationFailure{},
		locations:            []*workflowLocation{{branch: id, step: definition.Start}},
		barriers:             make(map[string]*workflowBarrier), definition: definition, parent: parent, call: call}
	invocation.apparatusStart = start.Truncate(time.Microsecond)
	for name, step := range definition.Steps {
		switch step.Kind {
		case objectiveStep, retryPhase, parallelStep, callStep:
			invocation.Steps[name] = workflowStepState{Lifecycle: statePending}
		}
	}
	if definition.Timeout > 0 {
		invocation.expires = start.Add(time.Duration(definition.Timeout) * time.Second)
	}
	driver.invocations = append(driver.invocations, invocation)
	driver.latest[definition.Address] = invocation
	return invocation, nil
}

func waitingForWorkflowCall(parent *workflowInvocation, step string) bool {
	return parent.Status == stateRunning &&
		slices.ContainsFunc(parent.locations, func(location *workflowLocation) bool { return location.step == step && location.waiting })
}

func workflowCallEvent(invocation workflowInvocation, name, step, callee string) any {
	event := workflowEvent(invocation, name, runtimeDomain, nil, nil)
	event["step_name"] = step
	event["details"] = map[string]string{keyWorkflowAddress: callee}
	return event
}

func (driver *workflowDriver) completeWorkflowCalls(invocation *workflowInvocation, updates []workflowUpdate) ([]workflowUpdate, error) {
	for child := invocation; child.Status != stateRunning; child = child.parent {
		var err error
		updates, err = driver.advanceWorkflowCompensation(child, updates)
		if err != nil {
			return nil, err
		}
		parent := child.parent
		if child.compensates || parent == nil || !waitingForWorkflowCall(parent, child.call) {
			break
		}
		events, err := completeWorkflowCall(parent, child)
		if err != nil {
			return nil, err
		}
		updates = append(updates, workflowUpdate{parent, events})
	}
	return updates, nil
}

func completeWorkflowCall(parent, child *workflowInvocation) ([]any, error) {
	outcome := stateFailed
	if child.Status == stateSucceeded {
		outcome = stateSucceeded
	}
	parent.Updated = child.Updated
	events := parent.completeWorkflowStep(child.call, outcome, parent.Steps[child.call].Attempts, nil)
	events = append(events, workflowCallEvent(*parent, "call_completed", child.call, child.definition.Address))
	for _, location := range parent.locations {
		if location.step == child.call {
			location.waiting = false
		}
	}
	return parent.routeWorkflowLocations(parent.definition, events)
}

func (driver *workflowDriver) commitWorkflowUpdates(ctx context.Context, claim provider.OperationRecord, updates []workflowUpdate,
	response *binding.WorkflowStepResponseV1) error {
	working := driver.state.Snapshot
	changed := make([]string, 0, len(updates))
	for _, update := range updates {
		address := update.invocation.definition.Address
		latest := driver.latest[address]
		next, err := renderWorkflow(working, address, *latest, update.events)
		if err != nil {
			return driver.refuseCheckpoint(ctx, claim, err)
		}
		working = next
		changed = append(changed, address)
	}
	slices.Sort(changed)
	applied := runtimecontract.ApplyResult{Success: true, Snapshot: working, ChangedAddresses: slices.Compact(changed)}
	if err := driver.checkpointCommit(ctx, claim, settlement{state: stateSucceeded, applied: &applied, workflowResponse: response}); err != nil {
		return err
	}
	for _, update := range updates {
		driver.owner.workflowActive[update.invocation.definition.Address] = true
	}
	return nil
}

func (driver *workflowDriver) adoptWorkflowStop(ctx context.Context, current provider.SnapshotState, definition workflowEntry,
	invocation *workflowInvocation) error {
	candidates := driver.latest
	if candidates == nil {
		candidates = map[string]*workflowInvocation{definition.Address: invocation}
	}
	stops, err := driver.checkedWorkflowStops(current, candidates)
	if err != nil {
		return err
	}
	driver.state = current
	for _, stop := range stops {
		stop.invocation.Status, stop.invocation.locations = stateCancelled, nil
		stop.invocation.Updated, stop.invocation.Terminal = stop.stamp, &stop.reason
		if stop.compensationPending {
			stop.invocation.Compensation = statePending
			stop.invocation.CompensationUpdated = new(stop.stamp)
		}
	}
	var updates []workflowUpdate
	for _, stop := range stops {
		updates, err = driver.completeWorkflowCalls(stop.invocation, updates)
		if err != nil {
			return err
		}
	}
	if len(updates) == 0 {
		return nil
	}
	ctx = context.WithoutCancel(ctx)
	claim, err := driver.checkpointClaim(ctx, nil)
	if err != nil {
		return err
	}
	return driver.commitWorkflowUpdates(ctx, claim, updates, nil)
}

type committedWorkflowStop struct {
	invocation          *workflowInvocation
	reason              string
	stamp               string
	compensationPending bool
}

func (driver *workflowDriver) checkedWorkflowStops(current provider.SnapshotState, candidates map[string]*workflowInvocation) ([]committedWorkflowStop, error) {
	var stopped []committedWorkflowStop
	results, _ := current.Snapshot.OrchestrationResults.Value()
	rebuilt := driver.state.Snapshot
	for _, address := range slices.Sorted(maps.Keys(candidates)) {
		candidate := candidates[address]
		row := results[address]
		id, _ := row.RunId.Value()
		status, _ := row.WorkflowStatus.Value()
		if candidate.Status != stateRunning || id != candidate.ID || status != stateCancelled {
			continue
		}
		var stop committedWorkflowStop
		stop.invocation = candidate
		stop.stamp, _ = row.UpdatedAt.Value()
		compensation, _ := row.CompensationStatus.Value()
		stop.compensationPending = compensation == statePending
		reason, _ := row.TerminalReason.Value()
		if err := json.Unmarshal(reason, &stop.reason); err != nil {
			return nil, provider.ErrStaleBaseSnapshot
		}
		var err error
		rebuilt, err = cancelledWorkflowSnapshot(rebuilt, address, id, stop.reason, stop.stamp)
		if err != nil {
			return nil, err
		}
		stopped = append(stopped, stop)
	}
	if len(stopped) == 0 || current.Revision-driver.state.Revision != int64(len(stopped)) || !sameWire(rebuilt, current.Snapshot) {
		return nil, provider.ErrStaleBaseSnapshot
	}
	return stopped, nil
}
