package control

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const (
	decisionStep = "decision"
	switchStep   = "switch"
)

type workflowPredicate struct {
	Assertions []string                 `json:"assertion_addresses"`
	Objectives []string                 `json:"objective_addresses"`
	Steps      []workflowStatePredicate `json:"step_state_predicates"`
}

type workflowStatePredicate struct {
	Step        string   `json:"step_name"`
	Outcomes    []string `json:"outcomes"`
	MinAttempts *int64   `json:"min_attempts"`
}

type workflowSwitchCase struct {
	Predicate workflowPredicate `json:"predicate"`
	Next      string            `json:"next_step"`
}

func (entry *workflowEntry) validBranchStep(step workflowStep) bool {
	if step.Kind == decisionStep {
		return step.Predicate != nil && entry.hasWorkflowStep(step.Then) && entry.hasWorkflowStep(step.Else)
	}
	return len(step.Cases) != 0 && entry.hasWorkflowStep(step.Default) &&
		!slices.ContainsFunc(step.Cases, func(item workflowSwitchCase) bool {
			return !entry.hasWorkflowStep(item.Next)
		})
}

func (entry *workflowEntry) hasWorkflowStep(name string) bool {
	_, found := entry.Steps[name]
	return found
}

type workflowObservations struct {
	addresses []string
	digests   map[string]string
	truths    map[string]bool
}

func workflowStepObservations(snapshot binding.RuntimeSnapshotV1, step workflowStep) (workflowObservations, error) {
	observed := workflowObservations{addresses: []string{}, digests: map[string]string{}, truths: map[string]bool{}}
	predicates := make([]workflowPredicate, 0, len(step.Cases)+1)
	if step.Predicate != nil {
		predicates = append(predicates, *step.Predicate)
	}
	for _, item := range step.Cases {
		predicates = append(predicates, item.Predicate)
	}
	for _, predicate := range predicates {
		for _, address := range slices.Concat(predicate.Assertions, predicate.Objectives) {
			if err := observed.add(snapshot, address); err != nil {
				return workflowObservations{}, err
			}
		}
	}
	return observed, nil
}

func (observed *workflowObservations) add(snapshot binding.RuntimeSnapshotV1, address string) error {
	if _, found := observed.truths[address]; found {
		return nil
	}
	truth, checksum, err := workflowObservation(snapshot, address)
	if err != nil {
		return err
	}
	observed.addresses = append(observed.addresses, address)
	observed.truths[address], observed.digests[address] = truth, checksum
	return nil
}

func workflowObservation(snapshot binding.RuntimeSnapshotV1, address string) (bool, string, error) {
	if strings.HasPrefix(address, "evaluation.assertion.") {
		assertions, _ := snapshot.PropositionTruthResults.Value()
		row := assertions[address]
		bound, _ := row.AssertionAddress.Value()
		truth, _ := row.AssertionOutcome.Value()
		if bound != address || truth != truthTrue && truth != "false" {
			return false, "", workflowUnavailable()
		}
		checksum, err := commitmentOf(row)
		return truth == truthTrue, checksum, err
	}
	evaluations, _ := snapshot.EvaluationResults.Value()
	row := evaluations[address]
	status, _ := row.Status.Value()
	raw, _ := row.Passed.Value()
	var passed *bool
	if status != stateReady || json.Unmarshal(raw, &passed) != nil || passed == nil {
		return false, "", workflowUnavailable()
	}
	checksum, err := commitmentOf(row)
	return *passed, checksum, err
}

func workflowPredicateMatches(predicate workflowPredicate, invocation workflowInvocation, truths map[string]bool) (bool, error) {
	matches := true
	for _, address := range slices.Concat(predicate.Assertions, predicate.Objectives) {
		truth, found := truths[address]
		if !found {
			return false, workflowUnavailable()
		}
		matches = matches && truth
	}
	for _, reference := range predicate.Steps {
		state := invocation.Steps[reference.Step]
		if state.Lifecycle != workflowCompleted || state.Outcome == nil {
			return false, workflowUnavailable()
		}
		matches = matches && slices.Contains(reference.Outcomes, *state.Outcome) &&
			(reference.MinAttempts == nil || state.Attempts >= *reference.MinAttempts)
	}
	return matches, nil
}

func selectWorkflowBranch(step workflowStep, invocation workflowInvocation, truths map[string]bool) (string, error) {
	if step.Kind == decisionStep {
		matches, err := workflowPredicateMatches(*step.Predicate, invocation, truths)
		if matches {
			return step.Then, nil
		}
		return step.Else, err
	}
	for _, item := range step.Cases {
		matches, err := workflowPredicateMatches(item.Predicate, invocation, truths)
		if err != nil {
			return "", err
		}
		if matches {
			return item.Next, nil
		}
	}
	return step.Default, nil
}
