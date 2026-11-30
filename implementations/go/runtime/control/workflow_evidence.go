package control

import (
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const scriptedWorkflow = "scripted"

type workflowAttemptEvidence struct {
	Step       string   `json:"step_name"`
	Mode       string   `json:"execution_mode"`
	ID         string   `json:"attempt_id"`
	Objective  string   `json:"objective_address"`
	Procedure  string   `json:"procedure_ref"`
	Scaffold   []string `json:"exposed_scaffold_refs"`
	Families   []string `json:"allowed_action_families"`
	Family     string   `json:"selected_action_family"`
	Affordance string   `json:"selected_affordance_ref"`
	Outcome    string   `json:"outcome"`
	TruthRefs  []string `json:"assertion_truth_refs"`
	Evidence   []string `json:"evidence_refs"`
}

func (step workflowStep) executionMode() string {
	if step.Mode == "" {
		return scriptedWorkflow
	}
	return step.Mode
}

func (p *runtimeOwner) validateWorkflowAttempt(snapshot binding.RuntimeSnapshotV1, step workflowStep, dispatch binding.WorkflowStepDispatchV1,
	response binding.WorkflowStepResponseV1) bool {
	outcome := workflowOutcome(response)
	raw, present := response.AttemptProvenance.Value()
	executable := step.Kind == objectiveStep || step.Kind == retryPhase
	if !executable {
		return outcome == "" && !present
	}
	if outcome != stateSucceeded && outcome != stateFailed {
		return false
	}
	mode := step.executionMode()
	if !present {
		return mode == scriptedWorkflow
	}
	var attempt workflowAttemptEvidence
	id, _ := dispatch.DispatchId.Value()
	if json.Unmarshal(raw, &attempt) != nil || !attempt.matches(step, id, outcome) {
		return false
	}
	return mode == scriptedWorkflow || outcome != stateSucceeded || p.checkObjectiveAttempt(snapshot, step.Objective, attempt)
}

func (attempt workflowAttemptEvidence) matches(step workflowStep, id, outcome string) bool {
	return attempt.Step == step.Name && attempt.Mode == step.executionMode() && attempt.ID == id &&
		attempt.Objective == step.Objective && attempt.Procedure == step.Procedure && attempt.Outcome == outcome &&
		slices.Equal(attempt.Scaffold, step.Scaffold) && slices.Equal(attempt.Families, step.ActionFamilies) &&
		workflowSelectionAllowed(step.ActionFamilies, attempt.Family, outcome) &&
		workflowSelectionAllowed(step.Tools, attempt.Affordance, outcome)
}

func workflowSelectionAllowed(options []string, selected, outcome string) bool {
	return len(options) == 0 || (selected == "" && outcome != stateSucceeded) || slices.Contains(options, selected)
}

func (p *runtimeOwner) checkObjectiveAttempt(snapshot binding.RuntimeSnapshotV1, objective string, attempt workflowAttemptEvidence) bool {
	entries, _ := snapshot.Entries.Value()
	payload, err := truthEntryPayload(entries[objective], objective, objectiveStep)
	if err != nil {
		return false
	}
	required, ready := objectiveSuccessThreshold(payload)
	if !ready {
		return false
	}
	assertions, _ := payload["success_addresses"].([]any)
	results, _ := snapshot.PropositionTruthResults.Value()
	selected, evidence := make(map[string]bool), make(map[string]bool)
	for _, value := range assertions {
		address, _ := value.(string)
		result := results[address]
		id, _ := result.ResultId.Value()
		if id == "" || !slices.Contains(attempt.TruthRefs, id) {
			continue
		}
		if selected[id] || p.admittedAssertionOutcome(snapshot, address) != truthTrue {
			return false
		}
		selected[id] = true
		refs, _ := result.EvidenceRefs.Value()
		for _, ref := range refs {
			evidence[ref] = true
		}
	}
	return len(selected) >= required && len(selected) == len(attempt.TruthRefs) &&
		!slices.ContainsFunc(attempt.Evidence, func(ref string) bool { return !evidence[ref] })
}

func objectiveSuccessThreshold(payload map[string]any) (int, bool) {
	assertions, _ := payload["success_addresses"].([]any)
	spec, _ := payload["spec"].(map[string]any)
	success, _ := spec["success"].(map[string]any)
	if len(assertions) == 0 || success == nil {
		return 0, false
	}
	switch success["mode"] {
	case nil, "all_of":
		return len(assertions), true
	case "any_of":
		return 1, true
	case "at_least":
		raw, _ := success["threshold"].(json.Number)
		limit, err := raw.Int64()
		return int(limit), err == nil && limit > 0 && limit <= int64(len(assertions))
	default:
		return 0, false
	}
}
