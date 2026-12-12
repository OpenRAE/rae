package control

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

const (
	nativeOperationPolicy = "native-operation"
	workflowStepPolicy    = "workflow-step"
	workflowBudgetReason  = "workflow apparatus budget exhausted"
)

type workflowExecutionPolicy struct {
	wire   json.RawMessage
	budget time.Duration
}

func (p *runtimeOwner) loadWorkflowPolicies(entry *workflowEntry, operation any) error {
	fields, err := transportObject(operation)
	if err != nil {
		return err
	}
	scopes, _ := fields["execution_policy_scopes"].([]any)
	if fields["execution_policy"] == nil && len(scopes) == 0 {
		return nil
	}
	var name string
	if json.Unmarshal(entry.Payload["name"], &name) != nil || name == "" {
		return workflowUnavailable()
	}
	pointerToken := strings.NewReplacer("~", "~0", "/", "~1")
	scope := "/workflows/" + pointerToken.Replace(name)
	steps := make(map[string]string, len(entry.Steps))
	for name := range entry.Steps {
		steps[scope+"/steps/"+pointerToken.Replace(name)] = name
	}
	entry.stepPolicies = make(map[string]workflowExecutionPolicy)
	for _, candidate := range append([]any{fields["execution_policy"]}, scopes...) {
		if candidate != nil {
			if err := p.bindWorkflowPolicy(entry, scope, steps, candidate); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *runtimeOwner) bindWorkflowPolicy(entry *workflowEntry, scope string, steps map[string]string, candidate any) error {
	effective, budget, err := p.admitApparatusPolicy(candidate)
	if err != nil {
		return err
	}
	document := effective.Document()
	wire, err := json.Marshal(document)
	if err != nil {
		return err
	}
	fields, _ := document.(map[string]any)
	boundScope, _ := fields[keyScope].(string)
	policy := workflowExecutionPolicy{wire: wire, budget: budget}
	switch fields["retry_unit"] {
	case nativeOperationPolicy:
		if boundScope != scope || entry.policy.wire != nil {
			return workflowUnavailable()
		}
		entry.policy = policy
	case workflowStepPolicy:
		name, found := steps[boundScope]
		if !found || entry.stepPolicies[name].wire != nil {
			return workflowUnavailable()
		}
		entry.stepPolicies[name] = policy
	default:
		return workflowUnavailable()
	}
	return nil
}

func (entry *workflowEntry) effectiveWorkflowPolicy(step string) workflowExecutionPolicy {
	if policy, found := entry.stepPolicies[step]; found {
		return policy
	}
	return entry.policy
}

func (invocation *workflowInvocation) workflowDeadline(limit time.Time) (deadline time.Time, status, reason string) {
	deadline = limit
	if !invocation.expires.IsZero() && !invocation.expires.After(deadline) {
		deadline, status, reason = invocation.expires, workflowTimedOut, "workflow timed out"
	}
	if budget := invocation.definition.policy.budget; budget > 0 {
		expires := invocation.apparatusStart.Add(budget)
		if !expires.After(deadline) {
			deadline, status, reason = expires, stateFailed, workflowBudgetReason
		}
	}
	return deadline, status, reason
}

func (driver *workflowDriver) workflowStepDeadline(entry workflowEntry, step string, now, deadline time.Time) (time.Time, error) {
	if policy, found := entry.stepPolicies[step]; found && policy.budget > 0 {
		if expires := now.Add(policy.budget); expires.Before(deadline) {
			deadline = expires
		}
	}
	pending := workflowCheckpointRecord(driver.pending)
	if pending == nil || pending.Dispatch == nil {
		return deadline, nil
	}
	submitted, _ := driver.pending.Receipt().SubmittedAt.Value()
	raw, _ := pending.Dispatch.RemainingBudgetMs.Value()
	started, startErr := time.Parse(time.RFC3339Nano, submitted)
	millis, budgetErr := strconv.ParseInt(string(raw), 10, 32)
	if startErr != nil || budgetErr != nil || millis < 1 || now.Before(started) {
		return time.Time{}, invalidJournalRecord()
	}
	if expires := started.Add(time.Duration(millis) * time.Millisecond); expires.Before(deadline) {
		deadline = expires
	}
	return deadline, nil
}
