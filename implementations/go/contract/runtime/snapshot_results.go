package runtime

import (
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/runtimestate"
)

// CheckSnapshotResults validates workflow and evaluation results, shared
// operational state and the replay of participant outcome history.
// The snapshot must have passed the bounded runtime-snapshot-v1 schema check.
func CheckSnapshotResults(data []byte) error {
	snapshot, err := runtimestate.ParseSnapshot(data)
	if err != nil || len(snapshot.WorkflowDiagnostics()) != 0 || len(snapshot.EvaluationDiagnostics()) != 0 ||
		len(snapshot.SharedStateFindings()) != 0 || CheckParticipantOutcomeHistory(data) != nil {
		return fault.New(fault.EvidenceIntegrity, "runtime-snapshot-result-invalid", nil)
	}
	return nil
}
