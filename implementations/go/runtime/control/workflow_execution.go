package control

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/result"
)

type workflowStepState struct {
	Lifecycle  string            `json:"lifecycle"`
	Outcome    *string           `json:"outcome"`
	Attempts   int64             `json:"attempts"`
	Provenance []json.RawMessage `json:"attempt_provenance,omitzero"`
}

type workflowInvocation struct {
	Status               string                        `json:"workflow_status"`
	ID                   string                        `json:"run_id"`
	Started              string                        `json:"started_at"`
	Updated              string                        `json:"updated_at"`
	Terminal             *string                       `json:"terminal_reason"`
	SchemaVersion        string                        `json:"state_schema_version"`
	Steps                map[string]workflowStepState  `json:"steps"`
	Compensation         string                        `json:"compensation_status"`
	CompensationStarted  *string                       `json:"compensation_started_at"`
	CompensationUpdated  *string                       `json:"compensation_updated_at"`
	CompensationFailures []workflowCompensationFailure `json:"compensation_failures,omitzero"`

	locations         []*workflowLocation
	barriers          map[string]*workflowBarrier
	expires           time.Time
	apparatusStart    time.Time
	definition        workflowEntry
	parent            *workflowInvocation
	call              string
	dispatches        int
	completionOrder   []string
	compensationQueue []string
	compensationChild *workflowInvocation
	compensates       bool
}

type workflowDriver struct {
	owner    *runtimeOwner
	identity Identity
	root     provider.OperationRecord
	state    provider.SnapshotState
	sequence int64
	digest   string

	definitions map[string]workflowEntry
	invocations []*workflowInvocation
	latest      map[string]*workflowInvocation
	deadline    time.Time
	installed   bool
	pending     provider.OperationRecord
}

func (p *runtimeOwner) submitWorkflow(ctx context.Context, identity Identity, request effectRequest) (binding.OperationReceiptV1, error) {
	claim, err := p.bindClaim(identity, orchestrationDomain, request.key, request.commitment)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	root, err := p.newClaim(claim, stateRunning)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	rootID, _ := root.Receipt().OperationId.Value()
	data := provider.OperationData(root)
	data.Workflow = &provider.WorkflowState{RootOperationID: rootID, Kind: workflowRootKind, ProgramDigest: request.workflow.digest}
	root, err = provider.NewOperationRecord(data)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	root, baseline, replay, err := p.claimEffect(ctx, root, &request)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	driver := workflowDriver{owner: p, identity: identity, root: root, state: baseline, digest: request.workflow.digest}
	if replay {
		restored, err := driver.tryResume(ctx, request)
		if err != nil {
			return binding.OperationReceiptV1{}, err
		}
		if !restored {
			return root.Receipt(), nil
		}
	}
	defer func() {
		p.mutation.Lock()
		p.inFlight = false
		p.mutation.Unlock()
	}()
	if err := prepareEffectObservations(ctx, &request); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	outcome := driver.run(ctx, request)
	p.mutation.Lock()
	defer p.mutation.Unlock()
	if _, err := p.commit(ctx, driver.state, root, outcome); err != nil {
		p.poisoned.Store(true)
		return binding.OperationReceiptV1{}, err
	}
	return root.Receipt(), nil
}

func (driver *workflowDriver) run(ctx context.Context, request effectRequest) settlement {
	p := driver.owner
	now := clock.Read(p.clock)
	if driver.deadline.IsZero() {
		driver.deadline = now.Add(p.supervision.Execution)
	}
	ctx, cancel := context.WithTimeout(ctx, min(p.supervision.Execution, driver.deadline.Sub(now)))
	defer cancel()
	if !driver.installed {
		if err := driver.checkWorkflowObserver(ctx, request); err != nil {
			return effectRefusal(stateFailed, "backend-augmentation-preparation-invalid", "The runtime refused the workflow observation plan before dispatch.")
		}
		terminal, err := driver.install(ctx, request)
		if err != nil {
			return workflowUncertain()
		}
		if terminal != "" {
			return effectRefusal(terminal, "workflow-installation-stopped", "The backend did not complete setup for the workflow.")
		}
	}
	success, err := driver.executeWorkflows(ctx, request.workflow, driver.deadline)
	if err != nil {
		return workflowUncertain()
	}
	if !success {
		if driver.onlyCancelledRoots() {
			return effectRefusal(stateCancelled, "workflow-cancelled", "The workflow was cancelled.")
		}
		return effectRefusal(stateFailed, "workflow-failed", "At least one workflow did not complete successfully.")
	}
	observation, err := p.collectObservations(ctx, driver.state.Snapshot, request.observations)
	if err != nil {
		return workflowUncertain()
	}
	return settlement{state: stateSucceeded, observation: observation}
}

func (driver *workflowDriver) onlyCancelledRoots() bool {
	cancelled := false
	for _, invocation := range driver.invocations {
		if invocation.parent != nil || invocation.Status == stateSucceeded {
			continue
		}
		if invocation.Status != stateCancelled {
			return false
		}
		cancelled = true
	}
	return cancelled
}

func workflowUncertain() settlement {
	return effectRefusal(stateIndeterminate, "workflow-indeterminate", "The runtime could not establish the workflow effect.")
}

func (driver *workflowDriver) install(ctx context.Context, request effectRequest) (string, error) {
	program := request.workflow
	claim, err := driver.checkpointClaim(ctx, nil)
	if err != nil {
		return "", err
	}
	working := driver.state.Snapshot
	operations, _ := program.install.Operations.Value()
	if len(operations) != 0 {
		claim, err = driver.consumeWorkflowDispatch(ctx, claim)
		if err != nil {
			return "", err
		}
		installed := driver.applyWorkflowInstallation(ctx, program.install, request.materialization, claim)
		definitive := componentPresent(driver.owner.target.components.Operations) || request.materialization != nil
		if definitive && (installed.state == stateFailed || installed.state == stateCancelled) {
			return installed.state, driver.checkpointCommit(ctx, claim, installed)
		}
		if installed.applied == nil || !installed.applied.Success {
			return "", driver.refuseCheckpoint(ctx, claim, workflowUnavailable())
		}
		working = installed.applied.Snapshot
	}
	next, changed, err := installWorkflowEntries(working, program.entries)
	if err != nil {
		return "", driver.refuseCheckpoint(ctx, claim, err)
	}
	outcome := settlement{state: stateSucceeded, applied: &runtimecontract.ApplyResult{Success: true, Snapshot: next, ChangedAddresses: changed}}
	driver.installed = true
	return "", driver.checkpointCommit(ctx, claim, outcome)
}

func (driver *workflowDriver) applyWorkflowInstallation(ctx context.Context, plan binding.OrchestrationPlanV1,
	materialization *materializationPhase, checkpoint provider.OperationRecord) settlement {
	p := driver.owner
	budget, err := p.planExecutionBudget(plan)
	if err != nil {
		return effectRefusal(stateFailed, "execution-policy-unsupported", "The runtime could not enforce the workflow setup policy.")
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	if componentPresent(p.target.components.Operations) {
		outcome, deliveryErr := driver.runProviderWorkflowEffect(ctx, plan, driver.deadline, materialization)
		if deliveryErr != nil {
			return workflowUncertain()
		}
		return outcome
	}
	effect := effectRequest{kind: orchestrationDomain, plan: plan, materialization: materialization, executionBudget: budget, apply: func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
		if !clock.Read(p.clock).Before(driver.deadline) {
			return runtimecontract.ApplyResult{}, workflowUnavailable()
		}
		return p.target.components.Orchestrator.Start(ctx, plan, snapshot)
	}}
	return p.executeClaimedEffect(ctx, driver.state.Snapshot, checkpoint, effect)
}

func (driver *workflowDriver) begin(ctx context.Context, workflow workflowEntry, invocation workflowInvocation) error {
	p := driver.owner
	if err := p.enterWorkflowBoundary(ctx); err != nil {
		return err
	}
	defer p.leaveWorkflowBoundary()
	event := workflowEvent(invocation, "workflow_started", runtimeDomain, nil, nil)
	if err := driver.checkpointWorkflowState(ctx, workflow.Address, invocation, event); err != nil {
		return err
	}
	if p.workflowActive == nil {
		p.workflowActive = make(map[string]bool)
	}
	p.workflowActive[workflow.Address] = true
	return nil
}

func (driver *workflowDriver) stepAtBoundary(ctx context.Context, root string, workflow workflowEntry, location *workflowLocation,
	invocation *workflowInvocation, deadline time.Time) error {
	p := driver.owner
	if err := p.enterWorkflowBoundary(context.WithoutCancel(ctx)); err != nil {
		return err
	}
	defer p.leaveWorkflowBoundary()
	current, err := p.loadSnapshot(context.WithoutCancel(ctx))
	if err != nil {
		return err
	}
	if !sameWire(current, driver.state) {
		return driver.adoptWorkflowStop(ctx, current, workflow, invocation)
	}
	now := clock.Read(p.clock)
	if now.Before(invocation.apparatusStart) && workflow.policy.budget > 0 {
		return workflowUnavailable()
	}
	deadline, status, reason := invocation.workflowDeadline(deadline)
	if status != "" && !now.Before(deadline) {
		return driver.expireWorkflow(ctx, invocation, now, status, reason)
	}
	if location == nil {
		return workflowUnavailable()
	}
	deadline, err = driver.workflowStepDeadline(workflow, location.step, now, deadline)
	if err != nil {
		return err
	}
	budget := deadline.Sub(now).Truncate(time.Millisecond)
	if budget <= 0 || ctx.Err() != nil || invocation.dispatches >= workflowStepBudget {
		return workflowUnavailable()
	}
	invocation.dispatches++
	return driver.step(ctx, root, workflow, location, invocation, deadline, budget)
}

func (driver *workflowDriver) expireWorkflow(ctx context.Context, invocation *workflowInvocation, now time.Time, status, reason string) error {
	ctx = context.WithoutCancel(ctx)
	if err := driver.retireUnusedWorkflowDispatch(ctx); err != nil {
		return err
	}
	invocation.Status, invocation.Terminal = status, new(reason)
	invocation.Updated = referenceTimestamp(now)
	invocation.locations = nil
	event := workflowEvent(*invocation, "workflow_"+status, runtimeDomain, nil, nil)
	if status == workflowTimedOut {
		event["details"] = map[string]int64{"timeout_seconds": invocation.definition.Timeout}
	}
	updates, err := driver.completeWorkflowCalls(invocation, []workflowUpdate{{invocation, []any{event}}})
	if err != nil {
		return err
	}
	claim, err := driver.checkpointClaim(ctx, nil)
	if err != nil {
		return err
	}
	return driver.commitWorkflowUpdates(ctx, claim, updates, nil)
}

func (driver *workflowDriver) retireUnusedWorkflowDispatch(ctx context.Context) error {
	if driver.pending == nil {
		return nil
	}
	record := driver.pending
	driver.pending = nil
	driver.sequence++
	return driver.checkpointCommit(ctx, record, settlement{state: stateCancelled})
}

func (driver *workflowDriver) checkpointWorkflowState(ctx context.Context, address string, invocation workflowInvocation, event any) error {
	claim, err := driver.checkpointClaim(ctx, nil)
	if err != nil {
		return err
	}
	next, err := renderWorkflow(driver.state.Snapshot, address, invocation, []any{event})
	if err != nil {
		return driver.refuseCheckpoint(ctx, claim, err)
	}
	applied := runtimecontract.ApplyResult{Success: true, Snapshot: next, ChangedAddresses: []string{address}}
	return driver.checkpointCommit(ctx, claim, settlement{state: stateSucceeded, applied: &applied})
}

func (driver *workflowDriver) step(ctx context.Context, root string, workflow workflowEntry, location *workflowLocation,
	invocation *workflowInvocation, deadline time.Time, budget time.Duration) error {
	p := driver.owner
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	step, exists := workflow.Steps[location.step]
	if !exists {
		return workflowUnavailable()
	}
	state := invocation.Steps[step.Name]
	observations, err := workflowStepObservations(driver.state.Snapshot, step)
	if err != nil {
		return err
	}
	target := workflowDispatchLocation{invocation: invocation.ID, branch: location.branch}
	dispatch, err := driver.workflowDispatch(root, workflow, step, target, state.Attempts+1, budget.Milliseconds(), observations)
	if err != nil {
		return err
	}
	claim, err := driver.checkpointClaim(ctx, &dispatch)
	if err != nil {
		return err
	}
	allowed, err := driver.fenceWorkflowDispatch(ctx, claim, workflow, invocation, deadline)
	if err != nil || !allowed {
		return err
	}
	claim, err = driver.consumeWorkflowDispatch(ctx, claim)
	if err != nil {
		return err
	}
	response, accepted, err := driver.finishWorkflowDispatch(ctx, claim, invocation, step, dispatch, deadline, budget)
	if err != nil || !accepted {
		return err
	}
	invocation.Updated = referenceTimestamp(clock.Read(p.clock))
	events, err := workflowStepResult(invocation, location, step, state.Attempts+1, dispatch, response, observations.truths)
	if err != nil {
		return driver.refuseCheckpoint(ctx, claim, err)
	}
	return driver.publishWorkflowStep(ctx, root, claim, step, invocation, events, response)
}

func (driver *workflowDriver) finishWorkflowDispatch(ctx context.Context, claim provider.OperationRecord, invocation *workflowInvocation,
	step workflowStep, dispatch binding.WorkflowStepDispatchV1, deadline time.Time, budget time.Duration) (binding.WorkflowStepResponseV1, bool, error) {
	p := driver.owner
	p.leaveWorkflowBoundary()
	response, terminal, callErr := driver.routeWorkflowDispatch(ctx, dispatch, deadline, budget)
	settlementCtx := context.WithoutCancel(ctx)
	_ = p.enterWorkflowBoundary(settlementCtx)
	current, err := p.loadSnapshot(settlementCtx)
	if err != nil {
		return response, false, err
	}
	verified := callErr == nil && (terminal != "" || p.validateWorkflowAttempt(driver.state.Snapshot, step, dispatch, response))
	if !verified {
		driver.state = current
		return response, false, driver.refuseCheckpoint(settlementCtx, claim, workflowUnavailable())
	}
	if !sameWire(current, driver.state) {
		if err := driver.adoptWorkflowStop(settlementCtx, current, invocation.definition, invocation); err != nil {
			return response, false, err
		}
		if invocation.Status != stateRunning {
			return response, false, driver.checkpointCommit(settlementCtx, claim, settlement{state: stateCancelled})
		}
	}
	if terminal != "" {
		return response, false, driver.commitProviderWorkflowStop(settlementCtx, claim, invocation, terminal)
	}
	return response, true, nil
}

func (driver *workflowDriver) fenceWorkflowDispatch(ctx context.Context, claim provider.OperationRecord, workflow workflowEntry,
	invocation *workflowInvocation, deadline time.Time) (bool, error) {
	p := driver.owner
	p.leaveWorkflowBoundary()
	uncancelled := context.WithoutCancel(ctx)
	_ = p.enterWorkflowBoundary(uncancelled)
	current, err := p.loadSnapshot(uncancelled)
	if err != nil {
		return false, err
	}
	if !sameWire(current, driver.state) {
		if err := driver.adoptWorkflowStop(ctx, current, workflow, invocation); err != nil {
			return false, err
		}
		return false, driver.checkpointCommit(uncancelled, claim, settlement{state: stateCancelled})
	}
	if ctx.Err() != nil || !clock.Read(p.clock).Before(deadline) {
		if err := driver.checkpointCommit(uncancelled, claim, settlement{state: stateCancelled}); err != nil {
			return false, err
		}
		return false, workflowUnavailable()
	}
	return true, nil
}

func (driver *workflowDriver) publishWorkflowStep(ctx context.Context, root string, claim provider.OperationRecord, step workflowStep,
	invocation *workflowInvocation, events []any, response binding.WorkflowStepResponseV1) error {
	events, err := invocation.routeWorkflowLocations(invocation.definition, events)
	if err != nil {
		return driver.refuseCheckpoint(ctx, claim, err)
	}
	updates := []workflowUpdate{{invocation, events}}
	if step.Kind == callStep {
		child, callErr := driver.newWorkflowInvocation(root, driver.definitions[step.Callee], invocation, step.Name)
		if callErr != nil {
			return driver.refuseCheckpoint(ctx, claim, callErr)
		}
		start := workflowEvent(*child, "workflow_started", runtimeDomain, nil, nil)
		updates = append(updates, workflowUpdate{child, []any{start}})
	}
	updates, err = driver.completeWorkflowCalls(invocation, updates)
	if err != nil {
		return driver.refuseCheckpoint(ctx, claim, err)
	}
	return driver.commitWorkflowUpdates(ctx, claim, updates, &response)
}

func (p *runtimeOwner) dispatchWorkflowStep(ctx context.Context, dispatch binding.WorkflowStepDispatchV1,
	deadline time.Time, budget time.Duration) (binding.WorkflowStepResponseV1, error) {
	response, err := boundedCall(ctx, p, execution.Effect, budget, func(ctx context.Context) (binding.WorkflowStepResponseV1, error) {
		var detached binding.WorkflowStepDispatchV1
		if encodeErr := encodeTo(dispatch, &detached); encodeErr != nil {
			return binding.WorkflowStepResponseV1{}, encodeErr
		}
		if !clock.Read(p.clock).Before(deadline) {
			return binding.WorkflowStepResponseV1{}, workflowUnavailable()
		}
		return p.target.components.Orchestrator.DispatchStep(ctx, detached)
	})
	if err != nil {
		return binding.WorkflowStepResponseV1{}, err
	}
	return result.AdmitStepResult(ctx, result.Context{Validator: p.validator}, dispatch, response)
}

func workflowStepResult(invocation *workflowInvocation, location *workflowLocation, step workflowStep, attempt int64,
	dispatch binding.WorkflowStepDispatchV1, response binding.WorkflowStepResponseV1, truths map[string]bool) ([]any, error) {
	events := []any{workflowEvent(*invocation, "step_started", runtimeDomain, &dispatch, nil)}
	outcome := workflowOutcome(response)
	var value *string
	if outcome != "" {
		value = new(outcome)
	}
	events = append(events, workflowEvent(*invocation, "step_reported", "backend", &dispatch, value))
	switch step.Kind {
	case endStep:
		return invocation.endWorkflowLocation(location, events), nil
	case decisionStep, switchStep:
		return applyWorkflowBranch(invocation, location, step, truths, events)
	case parallelStep:
		return events, invocation.enterParallel(location, step, attempt)
	case joinStep:
		return invocation.arriveAtJoin(location, step, events)
	case callStep:
		invocation.Steps[step.Name] = workflowStepState{Lifecycle: stateRunning, Attempts: attempt}
		location.waiting = true
		return append(events, workflowCallEvent(*invocation, "call_started", step.Name, step.Callee)), nil
	default:
		if provenance, present := response.AttemptProvenance.Value(); present {
			state := invocation.Steps[step.Name]
			state.Provenance = append(state.Provenance, provenance)
			invocation.Steps[step.Name] = state
		}
		return applyWorkflowAttempt(invocation, step, attempt, outcome, events), nil
	}
}

func applyWorkflowBranch(invocation *workflowInvocation, location *workflowLocation, step workflowStep, truths map[string]bool, events []any) ([]any, error) {
	next, err := selectWorkflowBranch(step, *invocation, truths)
	if err != nil {
		return nil, err
	}
	location.step = next
	if step.Kind == switchStep {
		event := workflowEvent(*invocation, "switch_case_selected", runtimeDomain, nil, nil)
		event["step_name"] = step.Name
		events = append(events, event)
	}
	return events, nil
}

func applyWorkflowAttempt(invocation *workflowInvocation, step workflowStep, attempt int64, outcome string, events []any) []any {
	if step.Kind == retryPhase && outcome == stateFailed {
		if attempt < *step.Attempts {
			state := invocation.Steps[step.Name]
			state.Lifecycle, state.Attempts = stateRunning, attempt
			invocation.Steps[step.Name] = state
			return events
		}
		outcome = "exhausted"
	}
	return invocation.completeWorkflowStep(step.Name, outcome, attempt, events)
}

func workflowNext(workflow workflowEntry, step workflowStep, outcome string) string {
	switch outcome {
	case stateSucceeded:
		if step.Kind == parallelStep {
			return workflow.Steps[step.Join].Next
		}
		return step.OnSuccess
	case "exhausted":
		return step.OnExhausted
	default:
		return step.OnFailure
	}
}

func workflowOutcome(response binding.WorkflowStepResponseV1) string {
	var outcome string
	raw, _ := response.Outcome.Value()
	_ = json.Unmarshal(raw, &outcome)
	return outcome
}

type workflowDispatchLocation struct {
	invocation string
	branch     string
}

func (driver *workflowDriver) workflowDispatch(root string, workflow workflowEntry, step workflowStep,
	location workflowDispatchLocation, attempt, millis int64, observations workflowObservations) (binding.WorkflowStepDispatchV1, error) {
	var carrier binding.WorkflowStepDispatchV1
	id, err := commitmentOf([]any{root, driver.sequence, location.branch, step.Name, attempt})
	if err != nil {
		return carrier, err
	}
	err = encodeTo(map[string]any{keySchemaVersion: "workflow-step-dispatch/v1", "dispatch_id": id,
		"program_digest": driver.digest, "root_operation_id": root, keyInvocationID: location.invocation, keyWorkflowAddress: workflow.Address,
		"branch_id": location.branch, "step_name": step.Name, "step_type": step.Kind, attemptKind: attempt,
		"predecessor_revision": driver.state.Revision, "remaining_budget_ms": millis, "execution_mode": step.executionMode(),
		"objective_address": step.Objective, "procedure_ref": step.Procedure, "scaffold_refs": append([]string{}, step.Scaffold...),
		"allowed_action_families": append([]string{}, step.ActionFamilies...), "tool_affordance_refs": append([]string{}, step.Tools...),
		"capability_refs": append([]string{}, step.Capabilities...), "fact_binding_refs": append([]string{}, step.FactBindings...),
		"observation_addresses": observations.addresses, "observation_digests": observations.digests,
	}, &carrier)
	if err != nil {
		return carrier, err
	}
	if policy := workflow.effectiveWorkflowPolicy(step.Name); policy.wire != nil {
		if err := setField(&carrier.ExecutionPolicy, policy.wire); err != nil {
			return carrier, err
		}
	}
	if pending := workflowCheckpointRecord(driver.pending); pending != nil && pending.Dispatch != nil {
		carrier.RemainingBudgetMs = pending.Dispatch.RemainingBudgetMs
		if !sameWire(carrier, *pending.Dispatch) {
			return carrier, provider.ErrConflict
		}
	}
	return carrier, nil
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (driver *workflowDriver) checkpointClaim(ctx context.Context, dispatch *binding.WorkflowStepDispatchV1) (provider.OperationRecord, error) {
	p := driver.owner
	rootID, _ := driver.root.Receipt().OperationId.Value()
	driver.sequence++
	if pending := workflowCheckpointRecord(driver.pending); pending != nil {
		if pending.Sequence != driver.sequence || !sameWire(pending.Dispatch, dispatch) {
			return nil, provider.ErrConflict
		}
		claim := driver.pending
		driver.pending = nil
		return claim, nil
	}
	identity := "workflow-checkpoint:" + rootID + ":" + strconv.FormatInt(driver.sequence, 10)
	commitment, err := commitmentOf(map[string]any{checkpointKind: identity, "program": driver.digest, "dispatch": dispatch})
	if err != nil {
		return nil, err
	}
	claim, err := p.bindClaim(driver.identity, compositionPhaseKind, identity, requestCommitment{valueFree: commitment})
	if err != nil {
		return nil, err
	}
	claim.domain, claim.scope.ParentOperationID = orchestrationDomain, &rootID
	record, err := p.newClaim(claim, stateRunning)
	if err != nil {
		return nil, err
	}
	data := provider.OperationData(record)
	data.Workflow = &provider.WorkflowState{RootOperationID: rootID, Kind: checkpointKind, ProgramDigest: driver.digest,
		Sequence: driver.sequence, PredecessorRevision: new(driver.state.Revision), Dispatch: dispatch, DispatchStarted: new(false)}
	sealed, err := provider.NewOperationRecord(data)
	if err != nil {
		return nil, err
	}
	p.mutation.Lock()
	defer p.mutation.Unlock()
	if readyErr := p.lifecycleReady(); readyErr != nil {
		return nil, readyErr
	}
	current, err := p.loadSnapshot(ctx)
	if err != nil || !sameWire(current, driver.state) {
		return nil, provider.ErrStaleBaseSnapshot
	}
	claimed, err := storeCall(ctx, p, func(ctx context.Context) (provider.OperationRecord, error) {
		return p.store.ClaimRecord(ctx, sealed, provider.ClaimOptions{})
	})
	if err != nil || !provider.RecordsEqual(sealed, claimed) {
		return nil, provider.ErrConflict
	}
	return claimed, nil
}

func (driver *workflowDriver) checkpointCommit(ctx context.Context, record provider.OperationRecord, outcome settlement) error {
	p := driver.owner
	var invalid error
	if outcome.applied != nil {
		if invalid = p.checkWorkflowSnapshot(outcome.applied.Snapshot); invalid != nil {
			outcome = workflowUncertain()
		}
	}
	if outcome.state == stateSucceeded && outcome.applied != nil {
		outcome.workflowContinuation, invalid = driver.workflowContinuation()
		if invalid != nil {
			outcome = workflowUncertain()
		}
	}
	p.mutation.Lock()
	defer p.mutation.Unlock()
	current, err := p.commit(ctx, driver.state, record, outcome)
	if err != nil {
		return err
	}
	driver.state = current
	return invalid
}

func (driver *workflowDriver) refuseCheckpoint(ctx context.Context, record provider.OperationRecord, cause error) error {
	if err := driver.checkpointCommit(ctx, record, workflowUncertain()); err != nil {
		return err
	}
	return cause
}

func workflowEvent(invocation workflowInvocation, event, origin string, dispatch *binding.WorkflowStepDispatchV1, outcome *string) map[string]any {
	document := map[string]any{keyEventType: event, keyTimestamp: invocation.Updated, keyInvocationID: invocation.ID, "origin": origin}
	if dispatch != nil {
		document["step_name"], _ = dispatch.StepName.Value()
		document["branch_name"], _ = dispatch.BranchId.Value()
		document["dispatch_id"], _ = dispatch.DispatchId.Value()
		document[attemptKind], _ = dispatch.Attempt.Value()
	}
	if outcome != nil {
		document[responseOutcome] = *outcome
	}
	return document
}
