package experiment

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/trial"
)

// AssignedTrial executes one original entry through its installed runtime owner.
type AssignedTrial interface {
	Assignment() binding.AssignedTrialV1
	Request() Trial
	Advance(ctx context.Context, identity Identity, control *binding.AssignedTrialControlV1) (Progress, error)
	Outcome(ctx context.Context, identity Identity) (binding.TrialOutcomeV1, error)
	ExecuteTrial(ctx context.Context, identity Identity, request Trial) (Observation, error)
	assignedTrial()
}

type assignedTrial struct {
	coordinator *coordinator
	assignment  map[string]any
	slot        trialSlot
	trial       Trial
	gate        sync.Mutex
	progress    atomic.Value
}

func (*assignedTrial) assignedTrial() {
	// This marker seals the worker handle to its native owner.
}

// BindAssigned re-admits original inputs and installs one worker without a worker experiment.
func BindAssigned(ctx context.Context, supplied binding.AssignedTrialV1, options Options) (AssignedTrial, error) { //nolint:ireturn // Only this owner mints the bound execution handle.
	a, err := checkedHandoff("assigned-trial-v1", supplied)
	if err != nil {
		return nil, err
	}
	if options.Identity.ActorID != text(a, "owner_id") {
		return nil, fault.New(fault.Authorization, "assigned-trial-owner-mismatch", nil)
	}
	if err = validateOptions(options); err != nil {
		return nil, err
	}
	if options.TargetScope != text(a, "target_scope") {
		return nil, integrity()
	}
	options.Inputs, err = assignedInputs(a, options.Inputs)
	if err != nil {
		return nil, err
	}
	plan := object(a[termPlan])
	id := text(plan, "plan_id")
	if origin := object(plan["replacement_origin"]); origin != nil {
		id = text(origin, "root_plan_id")
	}
	options.Identity = normalizedIdentity(options.Identity)
	options.Replacement, options.Archive = nil, nil
	schedule, err := trial.PlanBatchSchedule(options.Inputs.Plan)
	if err != nil {
		return nil, err
	}
	c := &coordinator{worker: true, options: options, id: id, schedule: schedule, gate: make(chan struct{}, 1), deadlines: map[string]*attemptDeadline{}}
	if err = c.authorize(ctx, options.Identity); err != nil {
		return nil, err
	}
	slot, err := c.assignedSlot(ctx, a)
	if err != nil {
		return nil, err
	}
	c.slots = []trialSlot{slot}
	attempt, err := c.retainAssignment(ctx, a, slot)
	if err != nil {
		return nil, err
	}
	t := slot.request(decisionMap(attempt))
	t.Identity = options.Identity
	bound := &assignedTrial{coordinator: c, assignment: a, slot: slot, trial: t}
	bound.progress.Store(termProgress)
	return bound, nil
}

func (b *assignedTrial) Assignment() binding.AssignedTrialV1 {
	var a binding.AssignedTrialV1
	_ = convert(b.assignment, &a)
	return a
}
func (b *assignedTrial) Request() Trial { return copyTrial(b.trial) }

func (b *assignedTrial) Advance(ctx context.Context, identity Identity, supplied *binding.AssignedTrialControlV1) (Progress, error) {
	c := b.coordinator
	if err := c.authorize(ctx, identity); err != nil {
		return Progress{}, err
	}
	if !b.gate.TryLock() {
		return Progress{}, fault.New(fault.Conflict, "assigned-trial-progress-busy", nil)
	}
	defer b.gate.Unlock()
	prepare, err := b.applyControl(ctx, supplied)
	if err != nil {
		return Progress{}, err
	}
	records, err := c.load(ctx)
	if err != nil {
		return Progress{}, err
	}
	cancelled := experimentCancelled(records, c.id)
	terminal := findAttemptDecision(records, terminalSchema, b.trial.ExecutionAttemptID)
	if terminal == nil {
		state, advanceErr := c.advanceTrial(ctx, b.slot, b.trial, records, cancelled)
		if advanceErr != nil {
			return Progress{}, advanceErr
		}
		records, err = c.load(ctx)
		if err != nil {
			return Progress{}, err
		}
		terminal = findAttemptDecision(records, terminalSchema, b.trial.ExecutionAttemptID)
		if terminal == nil {
			b.progress.Store(state)
			return c.progress(state, b.trial), nil
		}
	}
	if prepare && !cancelled {
		if err = b.prepareRetry(ctx, records, terminal); err != nil {
			return Progress{}, err
		}
	}
	b.progress.Store(termCompleted)
	return c.progress(termCompleted, b.trial), nil
}

func (b *assignedTrial) Outcome(ctx context.Context, identity Identity) (binding.TrialOutcomeV1, error) {
	var result binding.TrialOutcomeV1
	c := b.coordinator
	if err := c.authorize(ctx, identity); err != nil {
		return result, err
	}
	records, err := c.load(ctx)
	if err != nil {
		return result, err
	}
	facts, states := assignedFacts(records, b.trial.ExecutionAttemptID)
	source, err := ownerCall(ctx, c, "control", c.options.ExecutionBudget, func(work context.Context) (RecordSource, error) {
		return c.options.Host.Records(work, copyTrial(b.trial))
	})
	if err != nil {
		return result, err
	}
	for phase, field := range map[string]string{"0": termConfigurationState, "1": termCaptureState, "4": termRetryState} {
		if state := source.PhaseStates[b.trial.ExecutionAttemptID+":"+phase]; state != "" {
			// Pending native phases have no settled state in the published carrier.
			if state == termPending || state == termProgress {
				state = termUnobserved
			}
			states[field] = state
		}
	}
	operations, err := assignedOperations(source, b.trial.ExecutionAttemptID)
	if err != nil {
		return result, err
	}
	slices.SortFunc(facts, func(a, b any) int {
		return strings.Compare(text(a, termObservation, "kind"), text(b, termObservation, "kind"))
	})
	progress, _ := b.progress.Load().(string)
	if findAttemptDecision(records, terminalSchema, b.trial.ExecutionAttemptID) != nil {
		progress = termCompleted
	}
	states[termSchemaVersion], states["assignment_digest"], states["progress"], states["facts"], states["operations"] = "trial-outcome/v1", assignmentDigest(b.assignment), progress, facts, operations
	view, err := checkedHandoff("trial-outcome-v1", states)
	if err != nil {
		return result, err
	}
	return result, convert(view, &result)
}

func (b *assignedTrial) ExecuteTrial(ctx context.Context, identity Identity, request Trial) (Observation, error) {
	if request.RunID != b.trial.RunID || request.Attempt != b.trial.Attempt || request.StartedAt != b.trial.StartedAt || request.Deadline != b.trial.Deadline || !same(request.Identity, b.trial.Identity) || request.PlanEntryID != b.trial.PlanEntryID || request.ExecutionAttemptID != b.trial.ExecutionAttemptID || request.Realization.SnapshotDigest != b.trial.Realization.SnapshotDigest || !same(request.Plan, b.trial.Plan) || !same(request.Realization.ProvisioningPlan, b.trial.Realization.ProvisioningPlan) || !same(request.Realization.OrchestrationPlan, b.trial.Realization.OrchestrationPlan) || !same(request.Realization.EvaluationPlan, b.trial.Realization.EvaluationPlan) {
		return Observation{}, integrity()
	}
	for range 16 {
		progress, err := b.Advance(ctx, identity, nil)
		if err != nil {
			return Observation{}, err
		}
		if progress.State == termCompleted {
			records, err := b.coordinator.load(ctx)
			if err != nil {
				return Observation{}, err
			}
			terminal := findAttemptDecision(records, terminalSchema, b.trial.ExecutionAttemptID)
			if terminal == nil {
				return Observation{}, integrity()
			}
			return b.coordinator.terminalResult(ctx, b.slot, b.trial, text(terminal, termCaptureStatus), truth(terminal["reusable"]))
		}
		if progress.State != termProgress {
			break
		}
	}
	return Observation{}, fault.New(fault.Conflict, "assigned-trial-pending", nil)
}

func assignedInputs(a map[string]any, inputs trial.RealizationInputs) (trial.RealizationInputs, error) {
	original, err := transportView(inputs.Plan)
	if err != nil {
		return inputs, err
	}
	plan := object(a[termPlan])
	id, checksum := text(plan, "plan_id"), text(plan, "plan_digest")
	if origin := object(plan["replacement_origin"]); origin != nil {
		id, checksum = text(origin, "root_plan_id"), text(origin, "root_plan_digest")
	} else if !same(original, plan) {
		return inputs, integrity()
	}
	if text(original, "plan_id") != id || text(original, "plan_digest") != checksum {
		return inputs, integrity()
	}
	inputs, err = detachInputs(inputs)
	if err != nil {
		return inputs, err
	}
	if err = convert(plan, &inputs.Plan); err != nil {
		return inputs, err
	}
	return inputs, nil
}

func (c *coordinator) assignedSlot(ctx context.Context, a map[string]any) (trialSlot, error) {
	var err error
	var slot trialSlot
	found := false
	for _, entry := range c.schedule.Entries {
		if entry.PlanEntryID == text(a, termPlanEntryID) {
			slot, err = c.planSlot(ctx, c.options.Inputs.Plan, object(a[termPlan]), entry, "")
			found = true
			break
		}
	}
	if !found || err != nil {
		return trialSlot{}, integrity()
	}
	refs := make([]any, len(slot.realization.ProcessorPlanRefs))
	for i, ref := range slot.realization.ProcessorPlanRefs {
		refs[i] = ref.Document()
	}
	if slot.realization.SnapshotDigest != text(a, "instantiated_sdl_digest") || !same(refs, a["processor_plan_refs"]) {
		return trialSlot{}, integrity()
	}
	return slot, nil
}

func (c *coordinator) retainAssignment(ctx context.Context, a map[string]any, slot trialSlot) (Decision, error) { //nolint:ireturn // Reconcile the original durable authorization before binding.
	attempt, err := makeDecision(attemptSchema, map[string]any{termExperimentID: c.id, termPlanEntryID: slot.entry.PlanEntryID, termRunID: slot.entry.RunID, termAttempt: a[termAttempt], termExecutionAttemptID: a[termExecutionAttemptID], termStartedAt: a[termStartedAt], termDeadline: a[termDeadline]})
	if err != nil {
		return nil, err
	}
	records, err := c.load(ctx)
	if err != nil {
		return nil, err
	}
	if prior := retainedAssignment(records, text(a, termExecutionAttemptID)); prior != nil {
		if !same(prior, a) {
			return nil, integrity()
		}
	} else {
		d, makeErr := makeDecision(assignmentSchema, map[string]any{"assignment": a})
		if makeErr != nil {
			return nil, makeErr
		}
		if err = c.claimBatch(ctx, records, []Decision{attempt, d}); err != nil {
			return nil, err
		}
	}
	return attempt, nil
}

func (b *assignedTrial) applyControl(ctx context.Context, supplied *binding.AssignedTrialControlV1) (bool, error) {
	prepare := false
	if supplied != nil {
		control, err := checkedHandoff("assigned-trial-control-v1", *supplied)
		if err != nil || text(control, "assignment_digest") != assignmentDigest(b.assignment) {
			return false, integrity()
		}
		if truth(control["cancelled"]) {
			if err = b.coordinator.retainAssignedCancellation(ctx); err != nil {
				return false, err
			}
		}
		prepare = truth(control["prepare_retry"])
	}
	return prepare, nil
}

func (b *assignedTrial) prepareRetry(ctx context.Context, records []Decision, terminal map[string]any) error {
	c := b.coordinator
	retry := remoteRetry(b.slot, b.trial, records)
	policy := text(cleanupPlan(b.slot, b.trial), "retry_policy", "after_effect_policy")
	if !retry.needed || !truth(terminal["reusable"]) || !slices.Contains([]string{termReset, termCompensate}, policy) {
		return integrity()
	}
	_, _, err := c.retry(ctx, b.slot, b.trial, records, terminal)
	if err != nil {
		return err
	}
	return nil
}

func assignedFacts(records []Decision, attempt string) ([]any, map[string]any) {
	facts := []any{}
	states := map[string]any{termConfigurationState: termUnobserved, termCaptureState: termUnobserved, termRetryState: termUnobserved}
	for _, record := range records {
		if record.SchemaVersion() != observationSchema {
			continue
		}
		m := decisionMap(record)
		if text(m, termExecutionAttemptID) != attempt {
			continue
		}
		fact := map[string]any{termObservation: m[termObservation], termObservedAt: m[termObservedAt], "execution_snapshot": nil}
		kind := text(m, termObservation, "kind")
		if kind == termExecution {
			fact["execution_snapshot"] = json.RawMessage(text(m, "snapshot_json"))
		}
		if field, ok := map[string]string{termConfiguration: termConfigurationState, termCapture: termCaptureState, termRetry: termRetryState}[kind]; ok {
			states[field] = termSucceeded
		}
		facts = append(facts, fact)
	}
	return facts, states
}

func assignedOperations(source RecordSource, attempt string) ([]any, error) {
	operations := []any{}
	for _, receipt := range source.OperationReceipts {
		id, _ := receipt.OperationId.Value()
		if !slices.Contains(source.OperationRefs[attempt], id) {
			continue
		}
		status, ok := source.OperationStatuses[id]
		if !ok {
			return nil, integrity()
		}
		operations = append(operations, map[string]any{termReceipt: receipt, "status": status})
	}
	return operations, nil
}

func (c *coordinator) retainAssignedCancellation(ctx context.Context) error {
	records, err := c.load(ctx)
	if err != nil {
		return err
	}
	if experimentCancelled(records, c.id) {
		return nil
	}
	_, claimErr := c.claim(ctx, cancelSchema, map[string]any{termExperimentID: c.id, termActorID: c.options.Identity.ActorID})
	if claimErr == nil {
		return nil
	}
	// Another authorized worker may have retained the same experiment cancellation.
	retained, readErr := c.load(ctx)
	if readErr == nil && experimentCancelled(retained, c.id) {
		return nil
	}
	return claimErr
}
