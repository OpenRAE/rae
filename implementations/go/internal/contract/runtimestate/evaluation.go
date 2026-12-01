package runtimestate

import (
	"encoding/json"
	"math/big"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/base/timestamp"
)

const (
	evaluationSchemaVersion = "evaluation-result-state/v1"
	evaluationResultsRoot   = "runtime.apply.evaluation-results"
)

func evaluationStatuses() []string {
	return []string{statusPending, statusRunning, statusReady, statusFailed}
}

func evaluationEventTypes() []string {
	return []string{"evaluation_started", "evaluation_updated", eventEvaluationReady, eventEvaluationFailed}
}

// evaluationValues are the result values of an evaluation state or event.
// A nil value is absent.
type evaluationValues struct {
	status   string
	passed   *bool
	score    *big.Rat
	maxScore *big.Rat
}

// holds applies the shared value rules: only a ready status reports values,
// a ready status reports passed or score, and max_score needs score.
func (v evaluationValues) holds() bool {
	if v.status != statusReady && (v.passed != nil || v.score != nil || v.maxScore != nil) {
		return false
	}
	if v.status == statusReady && v.passed == nil && v.score == nil {
		return false
	}
	return v.maxScore == nil || v.score != nil
}

// evaluationState is an evaluation result that passed the state rules.
type evaluationState struct {
	evaluationValues

	schemaVersion, resourceType string
}

// readValues reads the status and value members. A dumped document has its
// model types, so an integral max_score keeps its integer meaning.
func readValues(fields map[string]any, dumped bool) (evaluationValues, bool) {
	values := evaluationValues{status: pyrepr.Str(fields[fieldStatus])}
	if !slices.Contains(evaluationStatuses(), values.status) {
		return values, false
	}
	if passed, ok := fields["passed"].(bool); ok {
		values.passed = &passed
	}
	if number, ok := fields["score"].(json.Number); ok {
		values.score = rational(number)
	}
	if number, ok := fields["max_score"].(json.Number); ok && (pyrepr.IsInteger(number) || dumped && integral(number)) {
		values.maxScore = rational(number)
	}
	refs, ok := fields["evidence_refs"]
	if !ok {
		return values, true
	}
	list, isList := refs.([]any)
	if !isList {
		return values, false
	}
	for _, ref := range list {
		if _, isText := ref.(string); !isText {
			return values, false
		}
	}
	return values, true
}

func rational(number json.Number) *big.Rat {
	value, ok := new(big.Rat).SetString(number.String())
	if !ok {
		return nil
	}
	return value
}

// integral reports whether a JSON number has no fractional part.
func integral(number json.Number) bool {
	value := rational(number)
	return value != nil && value.IsInt()
}

// CheckEvaluationResult reports whether an evaluation result envelope
// satisfies the evaluation state rules.
func CheckEvaluationResult(data []byte) error {
	_, err := parseEvaluationState(data, false)
	return err
}

func parseEvaluationState(data []byte, dumped bool) (evaluationState, error) {
	var fields map[string]any
	if decode(data, &fields) != nil || fields == nil {
		return evaluationState{}, errState
	}
	for _, key := range []string{fieldStateSchemaVersion, "resource_type", "run_id", fieldStatus, "observed_at", fieldUpdatedAt} {
		if _, present := fields[key]; !present && (!dumped || key != fieldStateSchemaVersion) {
			return evaluationState{}, errState
		}
	}
	values, ok := readValues(fields, dumped)
	if !ok || !values.holds() {
		return evaluationState{}, errState
	}
	state := evaluationState{evaluationValues: values, schemaVersion: pyrepr.Str(valueOr(fields, fieldStateSchemaVersion, evaluationSchemaVersion)), resourceType: pyrepr.Str(fields["resource_type"])}
	for _, key := range []string{"resource_type", "run_id", "observed_at", fieldUpdatedAt} {
		if pyrepr.Str(fields[key]) == "" {
			return evaluationState{}, errState
		}
	}
	if state.schemaVersion == "" || state.score != nil && state.maxScore != nil && state.score.Cmp(state.maxScore) > 0 {
		return evaluationState{}, errState
	}
	return state, nil
}

// evaluationEvent is one normalized evaluation history event.
type evaluationEvent struct {
	evaluationValues

	eventType string
}

func parseEvaluationEvent(data []byte) (evaluationEvent, error) {
	var fields map[string]any
	if decode(data, &fields) != nil || fields == nil {
		return evaluationEvent{}, errState
	}
	for _, key := range []string{"event_type", "timestamp", fieldStatus} {
		if _, present := fields[key]; !present {
			return evaluationEvent{}, errState
		}
	}
	event := evaluationEvent{eventType: pyrepr.Str(fields["event_type"])}
	values, ok := readValues(fields, true)
	if !ok || !slices.Contains(evaluationEventTypes(), event.eventType) || pyrepr.Str(fields["timestamp"]) == "" || !values.holds() {
		return evaluationEvent{}, errState
	}
	event.evaluationValues = values
	return event, nil
}

// evaluationResultContract is the compiled result contract.
type evaluationResultContract struct {
	schemaVersion, resourceType string
	passed, score               bool
	fixedMax                    *big.Rat
}

func newEvaluationResultContract(payload map[string]any) (evaluationResultContract, error) {
	contract := evaluationResultContract{
		schemaVersion: pyrepr.Str(valueOr(payload, fieldStateSchemaVersion, evaluationSchemaVersion)), resourceType: pyrepr.Str(valueOr(payload, "resource_type", "")),
		passed: pyrepr.Truthy(valueOr(payload, "supports_passed", false)), score: pyrepr.Truthy(valueOr(payload, "supports_score", false)),
	}
	if fixed, present := payload["fixed_max_score"]; present && fixed != nil {
		number, ok := fixed.(json.Number)
		if !ok || !pyrepr.IsInteger(number) {
			return evaluationResultContract{}, errContract
		}
		contract.fixedMax = rational(number)
		if contract.fixedMax.Sign() < 0 || !contract.score {
			return evaluationResultContract{}, errContract
		}
	}
	if contract.schemaVersion == "" || contract.resourceType == "" {
		return evaluationResultContract{}, errContract
	}
	return contract, nil
}

// evaluationExecutionContract is the compiled execution contract.
type evaluationExecutionContract struct {
	schemaVersion        string
	statuses, eventTypes []string
	requiresStart        bool
}

func newEvaluationExecutionContract(payload map[string]any) (evaluationExecutionContract, error) {
	contract := evaluationExecutionContract{
		schemaVersion: pyrepr.Str(valueOr(payload, fieldStateSchemaVersion, evaluationSchemaVersion)),
		requiresStart: pyrepr.Truthy(valueOr(payload, "requires_start_event", true)),
	}
	for _, field := range []struct {
		name     string
		fallback []string
		target   *[]string
	}{{"allowed_statuses", evaluationStatuses(), &contract.statuses}, {"history_event_types", evaluationEventTypes(), &contract.eventTypes}} {
		raw, present := payload[field.name]
		if !present {
			*field.target = field.fallback
			continue
		}
		values, ok := pyrepr.Items(raw)
		if !ok {
			return evaluationExecutionContract{}, errContract
		}
		for _, value := range values {
			*field.target = append(*field.target, pyrepr.Str(value))
		}
	}
	if contract.schemaVersion == "" || pyrepr.Str(valueOr(payload, "resource_type", "")) == "" {
		return evaluationExecutionContract{}, errContract
	}
	return contract, nil
}

// evaluationResultDiagnostics checks each evaluation result of a snapshot
// against its compiled contracts and its history.
func evaluationResultDiagnostics(s snapshot) []diagnostic.Diagnostic {
	observable := map[string]snapshotEntry{}
	for _, address := range s.Entries.keys {
		entry := s.Entries.values[address]
		_, result := entry.Payload["result_contract"].(map[string]any)
		_, execution := entry.Payload["execution_contract"].(map[string]any)
		if entry.Domain == "evaluation" && result && execution {
			observable[address] = entry
		}
	}
	diagnostics := []diagnostic.Diagnostic{}
	missing := []string{}
	for address := range observable {
		if _, present := s.EvaluationResults.values[address]; !present {
			missing = append(missing, address)
		}
	}
	slices.Sort(missing)
	if len(missing) > 0 {
		diagnostics = append(diagnostics, contractDiagnostic(evaluationResultsRoot, "Evaluation results must include all observable evaluation addresses: "+strings.Join(missing, ", ")))
	}
	for _, address := range s.EvaluationResults.keys {
		diagnostics = append(diagnostics, s.evaluationDiagnostics(address, observable)...)
	}
	return diagnostics
}

func (s snapshot) evaluationDiagnostics(address string, observable map[string]snapshotEntry) []diagnostic.Diagnostic {
	entry, ok := observable[address]
	if !ok {
		return []diagnostic.Diagnostic{contractDiagnostic(address, "Evaluation results must correspond to an observable evaluation entry in the runtime snapshot.")}
	}
	resultPayload, _ := entry.Payload["result_contract"].(map[string]any)
	result, err := newEvaluationResultContract(resultPayload)
	if err != nil {
		return []diagnostic.Diagnostic{contractDiagnostic(address, "Evaluation result_contract is invalid.")}
	}
	executionPayload, _ := entry.Payload["execution_contract"].(map[string]any)
	execution, err := newEvaluationExecutionContract(executionPayload)
	if err != nil {
		return []diagnostic.Diagnostic{contractDiagnostic(address, "Evaluation execution_contract is invalid.")}
	}
	raw, _ := s.EvaluationResults.values[address]
	state, err := parseEvaluationState(raw, true)
	if err != nil {
		return []diagnostic.Diagnostic{contractDiagnostic(address, "Evaluation result payload is invalid.")}
	}
	events, present := s.EvaluationHistory.values[address]
	if !present {
		return []diagnostic.Diagnostic{contractDiagnostic(address, "Evaluation results must include a history stream for each observable address.")}
	}
	history, diagnostics := normalizeEvaluationHistory(address, events)
	return append(diagnostics, evaluationContextDiagnostics(address, result, execution, state, history)...)
}

func normalizeEvaluationHistory(address string, events []json.RawMessage) ([]evaluationEvent, []diagnostic.Diagnostic) {
	diagnostics := []diagnostic.Diagnostic{}
	history := []evaluationEvent{}
	stamps := []string{}
	for _, raw := range events {
		event, err := parseEvaluationEvent(raw)
		if err != nil {
			diagnostics = append(diagnostics, contractDiagnostic(address, "Evaluation history payload is invalid."))
			continue
		}
		var fields struct {
			Timestamp any `json:"timestamp"`
		}
		_ = decode(raw, &fields)
		history = append(history, event)
		stamps = append(stamps, pyrepr.Str(fields.Timestamp))
	}
	var previous *timestamp.Time
	for _, stamp := range stamps {
		current, err := timestamp.ParseAssumingUTC(stamp)
		if err != nil {
			diagnostics = append(diagnostics, contractDiagnostic(address, "Evaluation history event timestamp is invalid."))
			continue
		}
		if previous != nil && current.Instant().Before(previous.Instant()) {
			diagnostics = append(diagnostics, contractDiagnostic(address, "Evaluation history timestamps must be monotonic."))
		}
		previous = &current
	}
	return history, diagnostics
}

func evaluationContextDiagnostics(address string, result evaluationResultContract, execution evaluationExecutionContract, state evaluationState, history []evaluationEvent) []diagnostic.Diagnostic {
	diagnostics := []diagnostic.Diagnostic{}
	problems := []bool{
		state.schemaVersion != result.schemaVersion,
		state.schemaVersion != execution.schemaVersion,
		state.resourceType != result.resourceType,
		state.schemaVersion != result.schemaVersion,
		!result.passed && state.passed != nil,
		result.passed && state.status == statusReady && state.passed == nil,
		!result.score && (state.score != nil || state.maxScore != nil),
		result.score && state.status == statusReady && state.score == nil,
		result.fixedMax != nil && state.status == statusReady && (state.maxScore == nil || state.maxScore.Cmp(result.fixedMax) != 0),
		!slices.Contains(execution.statuses, state.status),
	}
	for _, problem := range problems {
		if problem {
			diagnostics = append(diagnostics, contractDiagnostic(address, "The evaluation result does not satisfy its compiled contracts."))
		}
	}
	if len(history) == 0 {
		return diagnostics
	}
	return append(diagnostics, evaluationHistoryContextDiagnostics(address, execution, state, history)...)
}

// evaluationHistoryContextDiagnostics checks a nonempty evaluation history
// against the execution contract and the result status.
func evaluationHistoryContextDiagnostics(address string, execution evaluationExecutionContract, state evaluationState, history []evaluationEvent) []diagnostic.Diagnostic {
	diagnostics := []diagnostic.Diagnostic{}
	if execution.requiresStart && history[0].eventType != "evaluation_started" {
		diagnostics = append(diagnostics, contractDiagnostic(address, "Evaluation history must start with evaluation_started."))
	}
	for _, event := range history {
		if !slices.Contains(execution.eventTypes, event.eventType) {
			diagnostics = append(diagnostics, contractDiagnostic(address, "An evaluation history event type is outside the execution contract."))
		}
		if !slices.Contains(execution.statuses, event.status) {
			diagnostics = append(diagnostics, contractDiagnostic(address, "An evaluation history status is outside the execution contract."))
		}
	}
	final := map[string]string{statusReady: eventEvaluationReady, statusFailed: eventEvaluationFailed}[state.status]
	last := history[len(history)-1].eventType
	if final != "" && last != final {
		diagnostics = append(diagnostics, contractDiagnostic(address, "The evaluation result status requires its final history event."))
	}
	if state.status == statusRunning && (last == eventEvaluationReady || last == eventEvaluationFailed) {
		diagnostics = append(diagnostics, contractDiagnostic(address, "Running evaluation results may not end history with a terminal event."))
	}
	return diagnostics
}
