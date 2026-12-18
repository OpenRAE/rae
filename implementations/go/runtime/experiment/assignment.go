package experiment

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

func checkedHandoff(contract string, value any) (map[string]any, error) {
	if checkRuntimeValue(value) != nil {
		return nil, integrity()
	}
	raw, err := json.Marshal(value)
	if err != nil || len(raw) > 16<<20 {
		return nil, integrity()
	}
	raw, err = defaultedHandoff(contract, raw)
	if err != nil {
		return nil, err
	}
	owner, err := experimentOwner()
	if err != nil {
		return nil, err
	}
	// A portable outcome carries observations, not the live snapshot owner's
	// contextual authority. The installed native evidence reader supplies that
	// authority at ingestion, after the exact request and observation joins.
	if contract == "trial-outcome-v1" {
		if err = owner.CheckPortable(contract, raw, runtimeIngress()); err != nil {
			return nil, integrity()
		}
		return transportView(json.RawMessage(raw))
	}
	admitted, err := owner.Validate(contract, raw, runtimeIngress(), nil)
	if err != nil {
		return nil, integrity()
	}
	return transportView(json.RawMessage(admitted.JSON()))
}

func assignmentDigest(assignment map[string]any) string {
	raw, err := canonical(assignment)
	if err != nil {
		return ""
	}
	return digest.SHA256(raw)
}

func assignedEntry(records []Decision, entry string) bool {
	for _, record := range records {
		if record.SchemaVersion() == assignmentSchema && text(decisionMap(record), "assignment", termPlanEntryID) == entry {
			return true
		}
	}
	return false
}

func retainedAssignment(records []Decision, attempt string) map[string]any {
	for _, record := range records {
		if record.SchemaVersion() == assignmentSchema {
			value := object(decisionMap(record)["assignment"])
			if text(value, termExecutionAttemptID) == attempt {
				return value
			}
		}
	}
	return nil
}

func experimentCancelled(records []Decision, id string) bool {
	return slices.ContainsFunc(records, func(record Decision) bool {
		return record.SchemaVersion() == cancelSchema && text(decisionMap(record), termExperimentID) == id
	})
}

func (c *coordinator) claimBatch(ctx context.Context, records, candidates []Decision) error {
	journal, ok := c.options.Journal.(AtomicJournal)
	if !ok || missing(journal) {
		return fault.New(fault.Conflict, "experiment-atomic-journal-required", nil)
	}
	ids := make([]string, len(records))
	for i, record := range records {
		ids[i] = record.ID()
	}
	_, err := ownerCall(ctx, c, "store", c.options.StoreBudget, func(work context.Context) (struct{}, error) {
		return struct{}{}, journal.ClaimBatch(work, candidates, ids)
	})
	return err
}

func (c *coordinator) Assign(ctx context.Context, identity Identity, entryID, ownerID string, parallelism int) (binding.AssignedTrialV1, error) {
	var result binding.AssignedTrialV1
	if err := c.authorize(ctx, identity); err != nil {
		return result, err
	}
	if !identityString(ownerID) || strings.TrimSpace(ownerID) != ownerID || !strings.HasPrefix(c.options.TargetScope, "target:") || parallelism < c.schedule.AdmittedParallelismFloor || parallelism > c.schedule.AdmittedParallelismCeiling {
		return result, invalidOptions()
	}
	release, err := c.acquire(ctx)
	if err != nil {
		return result, err
	}
	defer release()
	records, err := c.load(ctx)
	if err != nil {
		return result, err
	}
	if err = c.restoreChildren(ctx, records); err != nil {
		return result, err
	}
	slot, found := c.assignmentSlot(entryID)
	if !found {
		return result, fault.New(fault.NotFound, "experiment-entry-not-found", nil)
	}
	attempt, existing, err := c.assignmentAttempt(slot, records, ownerID, parallelism)
	if err != nil {
		return result, err
	}
	if existing != nil {
		return result, convert(existing, &result)
	}
	if experimentCancelled(records, c.id) {
		return result, fault.New(fault.Conflict, "experiment-assignment-cancelled", nil)
	}
	if err = c.assignmentCapacity(records, entryID, parallelism); err != nil {
		return result, err
	}
	candidates := []Decision{}
	if attempt == nil {
		d, startErr := c.firstAssignedAttempt(slot, records)
		if startErr != nil {
			return result, startErr
		}
		attempt = decisionMap(d)
		candidates = append(candidates, d)
	}
	return c.publishAssignment(ctx, slot, attempt, ownerID, parallelism, records, candidates)
}

func (c *coordinator) publishAssignment(ctx context.Context, slot trialSlot, attempt map[string]any, ownerID string, parallelism int, records, candidates []Decision) (binding.AssignedTrialV1, error) {
	var result binding.AssignedTrialV1
	entryID := slot.entry.PlanEntryID
	refs := make([]any, len(slot.realization.ProcessorPlanRefs))
	for i, ref := range slot.realization.ProcessorPlanRefs {
		refs[i] = ref.Document()
	}
	assignment, err := checkedHandoff("assigned-trial-v1", map[string]any{
		termSchemaVersion: "assigned-trial/v1", termPlan: slot.plan, termPlanEntryID: entryID,
		termExecutionAttemptID: attempt[termExecutionAttemptID], termAttempt: attempt[termAttempt],
		termStartedAt: attempt[termStartedAt], termDeadline: attempt[termDeadline], "target_scope": c.options.TargetScope,
		"owner_id": ownerID, "owner_generation": 1, "instantiated_sdl_digest": slot.realization.SnapshotDigest,
		"processor_plan_refs": refs, "effective_parallelism": parallelism,
	})
	if err != nil {
		return result, err
	}
	d, err := makeDecision(assignmentSchema, map[string]any{"assignment": assignment})
	if err != nil {
		return result, err
	}
	if err = c.claimBatch(ctx, records, append(candidates, d)); err != nil {
		return result, err
	}
	return result, convert(assignment, &result)
}

func (c *coordinator) assignmentSlot(entry string) (trialSlot, bool) {
	for _, slot := range c.slotSnapshot() {
		if slot.entry.PlanEntryID == entry {
			return slot, true
		}
	}
	return trialSlot{}, false
}

func (c *coordinator) assignmentCapacity(records []Decision, entry string, parallelism int) error {
	if c.occupiedEntries(records, entry) >= parallelism {
		return fault.New(fault.Conflict, "experiment-assignment-capacity-occupied", nil)
	}
	return nil
}

func (c *coordinator) occupiedEntries(records []Decision, entry string) int {
	occupied := 0
	for _, slot := range c.slotSnapshot() {
		if slot.entry.PlanEntryID == entry {
			continue
		}
		attempts := slotAttempts(records, c.id, slot.entry.PlanEntryID)
		if len(attempts) == 0 {
			continue
		}
		terminal := findAttemptDecision(records, terminalSchema, text(attempts[len(attempts)-1], termExecutionAttemptID))
		if terminal == nil || !truth(terminal["reusable"]) || c.assignmentUnsettled(records, slot, attempts[len(attempts)-1]) {
			occupied++
		}
	}
	return occupied
}

func (c *coordinator) attemptCandidate(slot trialSlot, ordinal int) (Decision, error) { //nolint:ireturn // Only the native owner mints durable decisions.
	now := c.now()
	seconds := integer(at(slot.view, "entries", slot.entry.PlanEntryID, "execution_controls", "attempt_timeout_seconds"))
	if seconds < 1 || int64(seconds) > 253402300799-now.Unix() {
		return nil, integrity()
	}
	return makeDecision(attemptSchema, map[string]any{termExperimentID: c.id, termPlanEntryID: slot.entry.PlanEntryID,
		termRunID: slot.entry.RunID, termAttempt: ordinal, termExecutionAttemptID: attemptID(c.id, slot.entry.PlanEntryID, ordinal),
		termStartedAt: runtimeTimestamp(now), termDeadline: runtimeTimestamp(time.Unix(now.Unix()+int64(seconds), int64(now.Nanosecond())).UTC())})
}

func (c *coordinator) advanceAssignedSlot(ctx context.Context, slot trialSlot, records []Decision, cancelled bool) (Progress, bool, error) {
	attempts := slotAttempts(records, c.id, slot.entry.PlanEntryID)
	if len(attempts) == 0 {
		if cancelled {
			return Progress{}, false, nil
		}
		progress := c.progress("ready", slot.request(nil))
		progress.ExecutionAttemptID = nil
		return progress, true, nil
	}
	t := slot.request(attempts[len(attempts)-1])
	if retainedAssignment(records, t.ExecutionAttemptID) == nil {
		return c.progress("ready", t), true, nil
	}
	terminal := findAttemptDecision(records, terminalSchema, t.ExecutionAttemptID)
	if terminal == nil {
		return c.progress(termPending, t), true, nil
	}
	progress, err := c.continueAssigned(ctx, slot, t, records, terminal)
	return progress, progress.State != termCompleted, err
}

func (c *coordinator) assignmentUnsettled(records []Decision, slot trialSlot, attempt map[string]any) bool {
	if assignedOperationsUnsettled(records, text(attempt, termExecutionAttemptID)) {
		return true
	}
	retry := remoteRetry(slot, slot.request(attempt), records)
	return retry.needed && (!experimentCancelled(records, c.id) || retryPreparationUnsettled(retry, records, text(attempt, termExecutionAttemptID)))
}

func retryPreparationUnsettled(retry assignmentRetry, records []Decision, attempt string) bool {
	return retry.state == termCleanupFailed || retry.state == termIndeterminate ||
		retry.state == termPending && attemptObservations(records, attempt)[termRetry] != nil
}

func assignedOperationsUnsettled(records []Decision, attempt string) bool {
	a := retainedAssignment(records, attempt)
	outcome, _ := latestOutcome(records, assignmentDigest(a))
	for _, operation := range array(outcome["operations"]) {
		if !settled(text(operation, "status", "state")) {
			return true
		}
	}
	return false
}

type assignmentRetry struct {
	needed, ready, prepare bool
	state                  string
}

func remoteRetry(slot trialSlot, t Trial, records []Decision) assignmentRetry {
	known := attemptObservations(records, t.ExecutionAttemptID)
	policy := at(cleanupPlan(slot, t), "retry_policy")
	if text(known[termExecution], termObservation, "state") != termFailed || t.Attempt >= integer(at(policy, "max_attempts")) || !truth(at(known[termExecution], termObservation, "ceased")) {
		return assignmentRetry{}
	}
	if truth(at(known[termExecution], termObservation, "effects_absent")) {
		return assignmentRetry{needed: true, ready: true}
	}
	switch text(policy, "after_effect_policy") {
	case "idempotent":
		ready := truth(at(known[termCleanup], termObservation, "idempotent_effects"))
		return assignmentRetry{needed: ready, ready: ready}
	case termReset, termCompensate:
		assignment := retainedAssignment(records, t.ExecutionAttemptID)
		outcome, _ := latestOutcome(records, assignmentDigest(assignment))
		return remotePreparation(text(outcome, termRetryState), truth(at(known[termRetry], termObservation, "ready")))
	}
	return assignmentRetry{}
}

func remotePreparation(state string, ready bool) assignmentRetry {
	switch state {
	case "", termUnobserved:
		return assignmentRetry{needed: true, prepare: true, state: termPending}
	case termIndeterminate:
		return assignmentRetry{needed: true, prepare: true, state: termIndeterminate}
	case termSucceeded:
		if ready {
			return assignmentRetry{needed: true, ready: true}
		}
	}
	return assignmentRetry{needed: true, state: termCleanupFailed}
}

func (c *coordinator) AssignmentControl(ctx context.Context, identity Identity, checksum string) (binding.AssignedTrialControlV1, error) {
	var result binding.AssignedTrialControlV1
	if err := c.authorize(ctx, identity); err != nil {
		return result, err
	}
	release, err := c.acquire(ctx)
	if err != nil {
		return result, err
	}
	defer release()
	records, err := c.load(ctx)
	if err != nil {
		return result, err
	}
	if err = c.restoreChildren(ctx, records); err != nil {
		return result, err
	}
	slot, _, attempt, err := c.outcomeAssignment(records, checksum)
	if err != nil {
		return result, err
	}
	cancelled := experimentCancelled(records, c.id)
	retry := remoteRetry(slot, slot.request(attempt), records)
	terminal := findAttemptDecision(records, terminalSchema, text(attempt, termExecutionAttemptID))
	prepare := retry.prepare && !cancelled && terminal != nil && truth(terminal["reusable"])
	err = convert(map[string]any{termSchemaVersion: "assigned-trial-control/v1", "assignment_digest": checksum, "cancelled": cancelled, "prepare_retry": prepare}, &result)
	return result, err
}

func (c *coordinator) AdvanceSelected(ctx context.Context, identity Identity, entryID string) (Progress, error) {
	if err := c.authorize(ctx, identity); err != nil {
		return Progress{}, err
	}
	release, err := c.acquire(ctx)
	if err != nil {
		return Progress{}, err
	}
	defer release()
	records, err := c.load(ctx)
	if err != nil {
		return Progress{}, err
	}
	if err = c.restoreChildren(ctx, records); err != nil {
		return Progress{}, err
	}
	slot, found := c.assignmentSlot(entryID)
	if !found || (!assignedEntry(records, entryID) && !assignedEntry(records, slot.root)) {
		return Progress{}, integrity()
	}
	attempts := slotAttempts(records, c.id, entryID)
	if len(attempts) == 0 {
		progress := c.progress("ready", slot.request(nil))
		progress.ExecutionAttemptID = nil
		if experimentCancelled(records, c.id) {
			progress.State = termCancelled
		}
		return progress, nil
	}
	t := slot.request(attempts[len(attempts)-1])
	if retainedAssignment(records, t.ExecutionAttemptID) == nil {
		return c.progress("ready", t), nil
	}
	terminal := findAttemptDecision(records, terminalSchema, t.ExecutionAttemptID)
	if terminal == nil {
		return c.progress(termPending, t), nil
	}
	return c.continueAssigned(ctx, slot, t, records, terminal)
}

func (c *coordinator) continueAssigned(ctx context.Context, slot trialSlot, t Trial, records []Decision, terminal map[string]any) (Progress, error) {
	if !truth(terminal["reusable"]) {
		return c.progress(termCleanupFailed, t), nil
	}
	// Completed execution does not settle every carried operation. Keep the
	// original attempt's fence before allocating any retry or replacement.
	if assignedOperationsUnsettled(records, t.ExecutionAttemptID) {
		return c.progress(termPending, t), nil
	}
	cancelled := experimentCancelled(records, c.id)
	retry := remoteRetry(slot, t, records)
	if retryPreparationUnsettled(retry, records, t.ExecutionAttemptID) {
		return c.progress(retry.state, t), nil
	}
	if !cancelled && retry.needed {
		if !retry.ready {
			return c.progress(retry.state, t), nil
		}
		d, makeErr := c.attemptCandidate(slot, t.Attempt+1)
		if makeErr != nil {
			return Progress{}, makeErr
		}
		if err := c.claimBatch(ctx, records, []Decision{d}); err != nil {
			return Progress{}, err
		}
		return c.progress("ready", slot.request(decisionMap(d))), nil
	}
	return c.replaceAssigned(ctx, slot, t, records, !cancelled)
}

func (c *coordinator) replaceAssigned(ctx context.Context, slot trialSlot, t Trial, records []Decision, allow bool) (Progress, error) {
	_, err := c.replace(ctx, slot, t, records, allow)
	if err != nil {
		return Progress{}, err
	}
	records, err = c.load(ctx)
	if err != nil {
		return Progress{}, err
	}
	if err = c.restoreChildren(ctx, records); err != nil {
		return Progress{}, err
	}
	if !allow {
		return c.progress(termCompleted, t), nil
	}
	for _, child := range c.slotSnapshot() {
		if child.root != slot.root || len(slotAttempts(records, c.id, child.entry.PlanEntryID)) != 0 {
			continue
		}
		p := c.progress("ready", child.request(nil))
		p.ExecutionAttemptID = nil
		return p, nil
	}

	return c.progress(termCompleted, t), nil
}

func (c *coordinator) assignmentAttempt(slot trialSlot, records []Decision, owner string, parallelism int) (map[string]any, map[string]any, error) {
	attempts := slotAttempts(records, c.id, slot.entry.PlanEntryID)
	if len(attempts) == 0 {
		return nil, nil, nil
	}
	attempt := attempts[len(attempts)-1]
	assignment := retainedAssignment(records, text(attempt, termExecutionAttemptID))
	if assignment != nil {
		if text(assignment, "owner_id") != owner || integer(assignment["effective_parallelism"]) != parallelism {
			return nil, nil, fault.New(fault.Conflict, "experiment-assignment-conflict", nil)
		}
		return attempt, assignment, nil
	}
	if !assignedEntry(records, slot.entry.PlanEntryID) {
		return nil, nil, fault.New(fault.Conflict, "experiment-entry-already-local", nil)
	}
	return attempt, nil, nil
}

func (c *coordinator) firstAssignedAttempt(slot trialSlot, records []Decision) (Decision, error) { //nolint:ireturn // Only the native owner mints durable decisions.
	for _, prior := range c.slotSnapshot() {
		if prior.entry.PlanEntryID == slot.entry.PlanEntryID {
			break
		}
		if len(slotAttempts(records, c.id, prior.entry.PlanEntryID)) == 0 {
			return nil, fault.New(fault.Conflict, "experiment-assignment-order", nil)
		}
	}
	return c.attemptCandidate(slot, 1)
}

var handoffSchemas = sync.OnceValues(func() (*validation.Validator, error) { return validation.New(nil) }) //nolint:gochecknoglobals // Cache only immutable published schemas, never handoff data.

func defaultedHandoff(contract string, raw []byte) ([]byte, error) {
	schemas, err := handoffSchemas()
	if err != nil {
		return nil, err
	}
	document, err := schemas.Defaulted(contract, raw, runtimeIngress())
	if err != nil {
		return nil, integrity()
	}
	// Carried plans and observations keep their original representation. Apply
	// only this carrier's defaults; their owning validators check nested values.
	original, err := transportView(json.RawMessage(raw))
	if err != nil {
		return nil, err
	}
	for key, value := range object(document) {
		if _, present := original[key]; !present {
			original[key] = value
		}
	}
	normalized, err := json.Marshal(original)
	if err != nil || len(normalized) > 16<<20 {
		return nil, integrity()
	}
	return normalized, nil
}
