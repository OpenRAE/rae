package runtimestate

import (
	"encoding/json"
	"errors"
	"math/big"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
)

var errState = errors.New("runtimestate: invalid state")

// workflowStepState is one workflow-visible step of a workflow result.
type workflowStepState struct {
	Lifecycle, Outcome string
	HasOutcome         bool
	Attempts           *big.Int
}

// workflowState is a workflow result that passed the reference state rules.
type workflowState struct {
	SchemaVersion, Status, RunID, CompensationStatus string
	TerminalReason                                   *string
	CompensationStarted, CompensationUpdated         *string
	CompensationFailures                             int
	Steps                                            object[workflowStepState]
}

const workflowSchemaVersion = "workflow-step-state/v1"

func workflowStatuses() []string {
	return []string{statusPending, statusRunning, statusSucceeded, statusFailed, statusCancelled, statusTimedOut}
}

func workflowCompensationStatuses() []string {
	return []string{statusNotRequired, statusPending, statusRunning, statusSucceeded, statusFailed}
}

// CheckWorkflowResult reports whether a workflow result envelope satisfies
// the workflow state rules: step lifecycles, outcomes and attempts, attempt
// provenance, the terminal reason and compensation activity.
func CheckWorkflowResult(data []byte) error {
	_, err := parseWorkflowState(data, false)
	return err
}

// parseWorkflowState reads and checks a workflow result. A dumped result has
// every default member; a supplied envelope must name its required members.
func parseWorkflowState(data []byte, dumped bool) (workflowState, error) {
	var raw object[json.RawMessage]
	if decode(data, &raw) != nil {
		return workflowState{}, errState
	}
	if !dumped && !hasAll(raw, fieldStateSchemaVersion, "workflow_status", "run_id", "started_at", fieldUpdatedAt, "compensation_status", "compensation_failures", "steps") {
		return workflowState{}, errState
	}
	var document struct {
		SchemaVersion       any             `json:"state_schema_version"`
		Status              any             `json:"workflow_status"`
		RunID               any             `json:"run_id"`
		StartedAt           any             `json:"started_at"`
		UpdatedAt           any             `json:"updated_at"`
		TerminalReason      any             `json:"terminal_reason"`
		CompensationStatus  any             `json:"compensation_status"`
		CompensationStarted any             `json:"compensation_started_at"`
		CompensationUpdated any             `json:"compensation_updated_at"`
		CompensationFailure any             `json:"compensation_failures"`
		Steps               json.RawMessage `json:"steps"`
	}
	if decode(data, &document) != nil {
		return workflowState{}, errState
	}
	state := workflowState{
		SchemaVersion: pyrepr.Str(document.SchemaVersion), Status: pyrepr.Str(document.Status), RunID: pyrepr.Str(document.RunID),
		CompensationStatus: pyrepr.Str(document.CompensationStatus), TerminalReason: optionalText(document.TerminalReason),
		CompensationStarted: optionalText(document.CompensationStarted), CompensationUpdated: optionalText(document.CompensationUpdated),
	}
	failures := document.CompensationFailure
	if !hasAll(raw, "compensation_failures") {
		failures = []any{}
	}
	count, iterable := mappingCount(failures)
	if !iterable {
		return workflowState{}, errState
	}
	state.CompensationFailures = count
	if !slices.Contains(workflowStatuses(), state.Status) || !slices.Contains(workflowCompensationStatuses(), state.CompensationStatus) {
		return workflowState{}, errState
	}
	if state.SchemaVersion == "" || state.RunID == "" || pyrepr.Str(document.StartedAt) == "" || pyrepr.Str(document.UpdatedAt) == "" {
		return workflowState{}, errState
	}
	steps, err := parseWorkflowSteps(document.Steps, dumped)
	if err != nil {
		return workflowState{}, err
	}
	state.Steps = steps
	if !workflowTerminalHolds(state) || !workflowCompensationHolds(state) {
		return workflowState{}, errState
	}
	return state, nil
}

// mappingCount counts the object items of an iterable value, as the
// reference keeps only the mapping items of compensation failures.
func mappingCount(value any) (int, bool) {
	items, iterable := pyrepr.Items(value)
	count := 0
	for _, item := range items {
		if _, mapping := item.(map[string]any); mapping {
			count++
		}
	}
	return count, iterable
}

func hasAll(raw object[json.RawMessage], keys ...string) bool {
	for _, key := range keys {
		if _, present := raw.values[key]; !present {
			return false
		}
	}
	return true
}

// optionalText returns nil for null and the text form otherwise.
func optionalText(value any) *string {
	if value == nil {
		return nil
	}
	result := pyrepr.Str(value)
	return &result
}

func parseWorkflowSteps(data json.RawMessage, dumped bool) (object[workflowStepState], error) {
	var raw object[json.RawMessage]
	if len(data) == 0 && dumped {
		return object[workflowStepState]{values: map[string]workflowStepState{}}, nil
	}
	if decode(data, &raw) != nil {
		return object[workflowStepState]{}, errState
	}
	steps := object[workflowStepState]{values: map[string]workflowStepState{}}
	for _, name := range raw.keys {
		step, err := parseWorkflowStep(raw.values[name], dumped)
		if err != nil {
			return steps, err
		}
		steps.keys = append(steps.keys, name)
		steps.values[name] = step
	}
	return steps, nil
}

func workflowLifecycles() []string { return []string{statusPending, statusRunning, statusCompleted} }
func workflowOutcomes() []string   { return []string{statusSucceeded, statusFailed, "exhausted"} }

// parseWorkflowStep reads and checks one step state.
func parseWorkflowStep(data json.RawMessage, dumped bool) (workflowStepState, error) {
	var raw object[json.RawMessage]
	if decode(data, &raw) != nil {
		return workflowStepState{}, errState
	}
	if !dumped && !hasAll(raw, "lifecycle", "outcome", "attempts") {
		return workflowStepState{}, errState
	}
	var document struct {
		Lifecycle  any             `json:"lifecycle"`
		Outcome    any             `json:"outcome"`
		Attempts   any             `json:"attempts"`
		Provenance json.RawMessage `json:"attempt_provenance"`
	}
	if decode(data, &document) != nil {
		return workflowStepState{}, errState
	}
	step := workflowStepState{Lifecycle: pyrepr.Str(document.Lifecycle)}
	if document.Outcome != nil {
		step.Outcome, step.HasOutcome = pyrepr.Str(document.Outcome), true
	}
	count, ok := nonNegativeInteger(document.Attempts)
	if !ok || !validStepVocabulary(step) {
		return workflowStepState{}, errState
	}
	step.Attempts = count
	ids, err := parseAttemptProvenance(document.Provenance)
	if err != nil || big.NewInt(int64(len(ids))).Cmp(count) > 0 || len(unique(ids)) != len(ids) {
		return workflowStepState{}, errState
	}
	if step.Lifecycle != statusCompleted && step.HasOutcome || step.Lifecycle == statusPending && count.Sign() != 0 {
		return workflowStepState{}, errState
	}
	return step, nil
}

// validStepVocabulary checks the lifecycle and the optional outcome of a
// step.
func validStepVocabulary(step workflowStepState) bool {
	return (!step.HasOutcome || slices.Contains(workflowOutcomes(), step.Outcome)) && slices.Contains(workflowLifecycles(), step.Lifecycle)
}

// parseAttemptProvenance checks each governed attempt record and returns
// the attempt IDs.
func parseAttemptProvenance(data json.RawMessage) ([]string, error) {
	if len(data) == 0 || string(data) == "null" {
		return nil, nil
	}
	var records []map[string]any
	if decode(data, &records) != nil {
		return nil, errState
	}
	ids := []string{}
	for _, record := range records {
		if !validAttempt(record) {
			return nil, errState
		}
		ids = append(ids, pyrepr.Str(valueOr(record, "attempt_id", "")))
	}
	return ids, nil
}

// validAttempt checks one attempt provenance record.
func validAttempt(record map[string]any) bool {
	if record == nil {
		return false
	}
	for _, field := range []string{"step_name", "execution_mode", "attempt_id"} {
		if strings.TrimSpace(pyrepr.Str(valueOr(record, field, ""))) == "" {
			return false
		}
	}
	if !slices.Contains([]string{"scripted", "objective", "scaffolded"}, pyrepr.Str(valueOr(record, "execution_mode", ""))) {
		return false
	}
	outcome := pyrepr.Str(valueOr(record, "outcome", ""))
	if !slices.Contains([]string{"", statusSucceeded, statusFailed, "exhausted"}, outcome) {
		return false
	}
	lists := map[string][]string{}
	for _, field := range []string{"exposed_scaffold_refs", "allowed_action_families", "fact_versions", "evidence_refs", "assertion_truth_refs"} {
		values, ok := stringList(valueOr(record, field, []any{}))
		if !ok {
			return false
		}
		lists[field] = values
	}
	return outcome != statusSucceeded || len(lists["evidence_refs"]) > 0 && len(lists["assertion_truth_refs"]) > 0
}

// stringList returns unique nonempty strings. Other items fail.
func stringList(value any) ([]string, bool) {
	list, ok := value.([]any)
	if !ok {
		return nil, false
	}
	result := []string{}
	for _, item := range list {
		entry, ok := item.(string)
		if !ok || entry == "" || slices.Contains(result, entry) {
			return nil, false
		}
		result = append(result, entry)
	}
	return result, true
}

func valueOr(record map[string]any, key string, fallback any) any {
	if value, present := record[key]; present {
		return value
	}
	return fallback
}

func unique(values []string) []string {
	result := []string{}
	for _, value := range values {
		if !slices.Contains(result, value) {
			result = append(result, value)
		}
	}
	return result
}

func workflowTerminal(status string) bool {
	return status == statusSucceeded || status == statusFailed || status == statusCancelled || status == statusTimedOut
}

func workflowTerminalHolds(state workflowState) bool {
	if workflowTerminal(state.Status) {
		return state.TerminalReason != nil
	}
	return state.TerminalReason == nil
}

func workflowCompensationHolds(state workflowState) bool {
	if !workflowTerminal(state.Status) && (state.CompensationStatus != statusNotRequired || state.CompensationStarted != nil || state.CompensationUpdated != nil) {
		return false
	}
	if state.CompensationStatus == statusNotRequired && (state.CompensationStarted != nil || state.CompensationUpdated != nil || state.CompensationFailures > 0) {
		return false
	}
	return state.CompensationStatus != statusRunning || state.CompensationStarted != nil
}
