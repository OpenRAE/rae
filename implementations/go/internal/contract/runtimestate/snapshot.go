package runtimestate

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

// snapshotEntry is one resource entry of a runtime snapshot.
type snapshotEntry struct {
	Address      string         `json:"address"`
	Domain       string         `json:"domain"`
	ResourceType string         `json:"resource_type"`
	Payload      map[string]any `json:"payload"`
}

// snapshot is a runtime snapshot that passed its schema gate. Each object
// keeps its member order.
type snapshot struct {
	Entries              object[snapshotEntry]     `json:"entries"`
	OrchestrationResults object[json.RawMessage]   `json:"orchestration_results"`
	OrchestrationHistory object[[]json.RawMessage] `json:"orchestration_history"`
	EvaluationResults    object[json.RawMessage]   `json:"evaluation_results"`
	EvaluationHistory    object[[]json.RawMessage] `json:"evaluation_history"`
	EpisodeResults       object[json.RawMessage]   `json:"participant_episode_results"`
	EpisodeHistory       object[[]json.RawMessage] `json:"participant_episode_history"`
	ClosureRecords       object[[]any]             `json:"participant_episode_closure_records"`
	Autonomous           object[autonomousState]   `json:"participant_autonomous_execution_states"`
	TimeModel            timeModelState            `json:"time_model_state"`
	Metadata             map[string]any            `json:"metadata"`
	SharedRecords        object[map[string]any]    `json:"shared_state_records"`
	SharedHistory        object[[]map[string]any]  `json:"shared_state_history"`
	BehaviorHistory      object[[]map[string]any]  `json:"participant_behavior_history"`
	JointActions         object[map[string]any]    `json:"joint_action_records"`
	TimeContexts         object[map[string]any]    `json:"time_management_contexts"`
	Information          object[[]json.RawMessage] `json:"information_state_history"`
}

// Snapshot is a runtime snapshot that passed its schema gate. Its methods
// return the findings of one rule family each, in the reference order of
// that family.
type Snapshot struct{ document snapshot }

// ParseSnapshot reads a runtime snapshot that passed its schema gate. It
// fails only for bytes that are not a JSON object of the snapshot shape.
func ParseSnapshot(data []byte) (Snapshot, error) {
	var document snapshot
	if err := decode(data, &document); err != nil {
		return Snapshot{}, errState
	}
	return Snapshot{document: document}, nil
}

// AutonomousStateFindings checks the identity, addresses and action
// accounting of each autonomous scheduler readback.
func (s Snapshot) AutonomousStateFindings() []Finding { return autonomousFindings(s.document) }

// AutonomousRuntimeFindings binds each autonomous scheduler readback to its
// shared clock and its live participant episode.
func (s Snapshot) AutonomousRuntimeFindings() []Finding { return autonomousRuntimeFindings(s.document) }

// WorkflowDiagnostics checks each workflow result against its compiled
// contracts and its history.
func (s Snapshot) WorkflowDiagnostics() []diagnostic.Diagnostic {
	return workflowResultDiagnostics(s.document)
}

// EvaluationDiagnostics checks each evaluation result against its compiled
// contracts and its history.
func (s Snapshot) EvaluationDiagnostics() []diagnostic.Diagnostic {
	return evaluationResultDiagnostics(s.document)
}

// EpisodeFindings checks participant episode results, their histories and
// the agreement of each result with its history head.
func (s Snapshot) EpisodeFindings() []Finding { return episodeFindings(s.document) }

// ClosureFindings checks that each episode closure record closes over a
// realized terminal event.
func (s Snapshot) ClosureFindings() []Finding { return closureFindings(s.document) }

// SharedStateFindings checks reserved metadata keys, shared-state records
// and the shared-state references of behavior events.
func (s Snapshot) SharedStateFindings() []Finding { return sharedFindings(s.document) }

// ConcurrencyFindings checks joint action records and time-management
// contexts.
func (s Snapshot) ConcurrencyFindings() []Finding { return concurrencyFindings(s.document) }

// InformationFindings checks information-state history identity and
// lineage. A nil check reports that each record needs its trusted context.
func (s Snapshot) InformationFindings(check ContextCheck) []Finding {
	return informationFindings(s.document, check)
}
