package control

import (
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/experiment"
)

type archivedAttempt struct {
	Entry string `json:"plan_entry_id"`
	ID    string `json:"execution_attempt_id"`
}

type archivedTrialObservation struct {
	Attempt string `json:"execution_attempt_id"`
	Facts   struct {
		Kind     string                               `json:"kind"`
		Evidence []binding.ExperimentEvidenceRecordV1 `json:"evidence"`
		Receipt  *binding.TrialCleanupReceiptV1       `json:"receipt"`
	} `json:"observation"`
}

func trialRequestFromSource(source experiment.RecordSource) (TrialUnitRequest, error) {
	var attempt archivedAttempt
	if len(source.Attempts) == 0 || json.Unmarshal(source.Attempts[len(source.Attempts)-1].JSON(), &attempt) != nil {
		return TrialUnitRequest{}, invalidJournalRecord()
	}
	return trialInput(experiment.Trial{Plan: source.Plan, PlanEntryID: attempt.Entry, ExecutionAttemptID: attempt.ID, Realization: source.Realization})
}

func trialSourceResults(source experiment.RecordSource) ([]TrialUnitResult, error) {
	results := make([]TrialUnitResult, 0, len(source.Attempts))
	for _, raw := range source.Attempts {
		var attempt archivedAttempt
		if json.Unmarshal(raw.JSON(), &attempt) != nil || attempt.ID == "" {
			return nil, invalidJournalRecord()
		}
		result, err := trialSourceResult(source, attempt.ID)
		if err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, nil
}

func trialSourceResult(source experiment.RecordSource, attempt string) (TrialUnitResult, error) {
	result := TrialUnitResult{ExecutionSnapshot: source.ExecutionSnapshots[attempt]}
	for _, row := range source.Observations {
		var observed archivedTrialObservation
		if json.Unmarshal(row.JSON(), &observed) != nil {
			return TrialUnitResult{}, invalidJournalRecord()
		}
		if observed.Attempt != attempt {
			continue
		}
		if observed.Facts.Kind == cleanupPhase {
			if observed.Facts.Receipt == nil {
				return TrialUnitResult{}, invalidJournalRecord()
			}
			result.CleanupReceipt = *observed.Facts.Receipt
			result.CleanupEvidence = append(result.CleanupEvidence, observed.Facts.Evidence...)
		} else {
			result.Evidence = append(result.Evidence, observed.Facts.Evidence...)
		}
	}
	for _, receipt := range source.OperationReceipts {
		id, _ := receipt.OperationId.Value()
		if slices.Contains(source.OperationRefs[attempt], id) {
			result.OperationReceipts = append(result.OperationReceipts, receipt)
		}
	}
	return result, nil
}
