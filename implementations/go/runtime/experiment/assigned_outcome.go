package experiment

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func latestOutcome(records []Decision, checksum string) (map[string]any, int) {
	var result map[string]any
	sequence := 0
	for _, record := range records {
		m := decisionMap(record)
		if record.SchemaVersion() == outcomeSchema && text(m, "outcome", "assignment_digest") == checksum && integer(m["sequence"]) > sequence {
			result, sequence = object(m["outcome"]), integer(m["sequence"])
		}
	}
	return result, sequence
}

type outcomeCut struct {
	previous map[string]any
	sequence int
	records  []Decision
}

func (c *coordinator) outcomeAssignment(records []Decision, checksum string) (trialSlot, map[string]any, map[string]any, error) {
	for _, record := range records {
		if record.SchemaVersion() != assignmentSchema {
			continue
		}
		a := object(decisionMap(record)["assignment"])
		if assignmentDigest(a) != checksum {
			continue
		}
		slot, found := c.assignmentSlot(text(a, termPlanEntryID))
		if !found {
			break
		}
		for _, attempt := range slotAttempts(records, c.id, slot.entry.PlanEntryID) {
			if text(attempt, termExecutionAttemptID) == text(a, termExecutionAttemptID) {
				return slot, a, attempt, nil
			}
		}
	}
	return trialSlot{}, nil, nil, integrity()
}

func (c *coordinator) Ingest(ctx context.Context, identity Identity, supplied binding.TrialOutcomeV1) (Progress, error) {
	if err := c.authorize(ctx, identity); err != nil {
		return Progress{}, err
	}
	outcome, err := checkedHandoff("trial-outcome-v1", supplied)
	if err != nil {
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
	slot, assignment, attempt, err := c.outcomeAssignment(records, text(outcome, "assignment_digest"))
	if err != nil {
		return Progress{}, err
	}
	t := slot.request(attempt)
	t.Identity = c.options.Identity
	prior, sequence := latestOutcome(records, text(outcome, "assignment_digest"))
	if !same(prior, outcome) {
		if err = c.retainOutcome(ctx, slot, t, assignment, outcome, outcomeCut{prior, sequence, records}); err != nil {
			return Progress{}, err
		}
		records, err = c.load(ctx)
		if err != nil {
			return Progress{}, err
		}
	}
	if text(outcome, "progress") == termCompleted && findAttemptDecision(records, terminalSchema, t.ExecutionAttemptID) == nil {
		if err = c.recordTerminal(ctx, slot, t, attemptObservations(records, t.ExecutionAttemptID), text(outcome, termCaptureState)); err != nil {
			return Progress{}, err
		}
	}
	return c.progress(text(outcome, "progress"), t), nil
}

func (c *coordinator) checkOutcome(slot trialSlot, t Trial, assignment, outcome map[string]any, records []Decision) ([]Decision, error) {
	start, err := time.Parse(time.RFC3339Nano, t.StartedAt)
	if err != nil {
		return nil, integrity()
	}
	known := attemptObservations(records, t.ExecutionAttemptID)
	candidates := []Decision{}
	facts := map[string]map[string]any{}
	for _, value := range array(outcome["facts"]) {
		fact := object(value)
		facts[text(fact, termObservation, "kind")] = object(fact[termObservation])
		d, checkErr := c.outcomeFact(slot, t, fact, known, start)
		if checkErr != nil {
			return nil, checkErr
		}
		if d != nil {
			candidates = append(candidates, d)
		}
	}
	if cleanup := facts[termCleanup]; cleanup != nil {
		execution := facts[termExecution]
		if execution == nil || !truth(execution["ceased"]) || text(cleanup, termReceipt, "trial_outcome") != text(execution, "state") {
			return nil, integrity()
		}
	}
	for _, value := range array(outcome["operations"]) {
		context := at(value, termReceipt, "context")
		if text(context, termActorID) != text(assignment, "owner_id") || text(context, "target_scope") != text(assignment, "target_scope") || text(context, "run_scope") != "run:"+t.RunID {
			return nil, integrity()
		}
	}
	return candidates, nil
}

func outcomeExtends(previous, candidate map[string]any) error {
	if previous == nil {
		return nil
	}
	for _, fact := range array(previous["facts"]) {
		if !slices.ContainsFunc(array(candidate["facts"]), func(value any) bool { return same(fact, value) }) {
			return integrity()
		}
	}
	if !operationsExtend(array(previous["operations"]), array(candidate["operations"])) {
		return integrity()
	}
	for _, field := range []string{termConfigurationState, termCaptureState, termRetryState} {
		if settled(text(previous, field)) && text(previous, field) != text(candidate, field) {
			return integrity()
		}
	}
	if text(previous, "progress") == termCompleted && text(candidate, "progress") != termCompleted {
		return integrity()
	}
	return nil
}

func settled(state string) bool {
	return state == termSucceeded || state == termFailed || state == termCancelled
}

func remoteRecordSource(records []Decision, attempts []map[string]any) (RecordSource, error) {
	source := RecordSource{OperationRefs: map[string][]string{}, OperationStates: map[string]string{}, OperationStatuses: map[string]binding.OperationStatusV1{}, PhaseStates: map[string]string{}}
	for _, attempt := range attempts {
		id := text(attempt, termExecutionAttemptID)
		assignment := retainedAssignment(records, id)
		outcome, _ := latestOutcome(records, assignmentDigest(assignment))
		source.OperationRefs[id] = []string{}
		for _, value := range array(outcome["operations"]) {
			var receipt binding.OperationReceiptV1
			var status binding.OperationStatusV1
			if convert(at(value, termReceipt), &receipt) != nil || convert(at(value, "status"), &status) != nil {
				return source, integrity()
			}
			operationID := text(value, termReceipt, "operation_id")
			source.OperationRefs[id] = append(source.OperationRefs[id], operationID)
			source.OperationReceipts = append(source.OperationReceipts, receipt)
			source.OperationStates[operationID] = text(value, "status", "state")
			source.OperationStatuses[operationID] = status
		}
		for phase, field := range map[string]string{"0": termConfigurationState, "1": termCaptureState, "4": termRetryState} {
			source.PhaseStates[id+":"+phase] = text(outcome, field)
		}
	}
	return source, nil
}

func (c *coordinator) retainOutcome(ctx context.Context, slot trialSlot, t Trial, assignment, outcome map[string]any, cut outcomeCut) error {
	if err := outcomeExtends(cut.previous, outcome); err != nil {
		return err
	}
	facts, checkErr := c.checkOutcome(slot, t, assignment, outcome, cut.records)
	if checkErr != nil {
		return checkErr
	}
	if missing(c.options.OutcomeVerifier) {
		return integrity()
	}
	var detached binding.TrialOutcomeV1
	if err := convert(outcome, &detached); err != nil {
		return err
	}
	_, err := ownerCall(ctx, c, "control", c.options.ExecutionBudget, func(work context.Context) (struct{}, error) {
		return struct{}{}, c.options.OutcomeVerifier.VerifyOutcome(work, copyTrial(t), detached)
	})
	if err != nil {
		return err
	}
	d, decisionErr := makeDecision(outcomeSchema, map[string]any{"outcome": outcome, "sequence": cut.sequence + 1})
	if decisionErr != nil {
		return decisionErr
	}
	if err = c.claimBatch(ctx, cut.records, append(facts, d)); err != nil {
		return err
	}
	return nil
}

//nolint:nilnil // An identical retained fact needs no new durable decision.
func (c *coordinator) outcomeFact(slot trialSlot, t Trial, fact map[string]any, known map[string]map[string]any, start time.Time) (Decision, error) { //nolint:ireturn // Only verified original facts become durable decisions.
	observation := object(fact[termObservation])
	kind := text(observation, "kind")
	when, parseErr := time.Parse(time.RFC3339Nano, text(fact, termObservedAt))
	o, decodeErr := observationFromMap(observation)
	if parseErr != nil || when.Before(start) || decodeErr != nil {
		return nil, integrity()
	}
	if err := c.validateObservedFacts(slot, t, kind, o, observation); err != nil {
		return nil, err
	}
	snapshot := "{}"
	if kind == termExecution {
		raw, marshalErr := json.Marshal(fact["execution_snapshot"])
		if marshalErr != nil {
			return nil, integrity()
		}
		snapshot = string(raw)
	}
	if retained := known[kind]; retained != nil {
		if !same(retained[termObservation], observation) || text(retained, termObservedAt) != text(fact, termObservedAt) || kind == termExecution && !same(json.RawMessage(text(retained, "snapshot_json")), fact["execution_snapshot"]) {
			return nil, integrity()
		}
		return nil, nil
	}
	d, makeErr := makeDecision(observationSchema, map[string]any{termExecutionAttemptID: t.ExecutionAttemptID, termObservation: observation, termObservedAt: fact[termObservedAt], "snapshot_json": snapshot})
	if makeErr != nil {
		return nil, makeErr
	}
	return d, nil
}

func operationsExtend(previous, candidate []any) bool {
	for _, prior := range previous {
		matched := false
		for _, next := range candidate {
			if text(prior, termReceipt, "operation_id") != text(next, termReceipt, "operation_id") {
				continue
			}
			matched = same(at(prior, termReceipt), at(next, termReceipt))
			if settled(text(prior, "status", "state")) {
				matched = matched && same(at(prior, "status"), at(next, "status"))
			}
		}
		if !matched {
			return false
		}
	}
	return true
}
