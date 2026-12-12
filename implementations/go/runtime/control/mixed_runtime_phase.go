package control

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

const mixedTransitionDenied = "runtime.mixed-composition-transition-denied"

// mixedStep is the current state, the admitted transition and its target phase.
type mixedStep struct {
	state, transition, target map[string]any
	nextID                    string
	revision                  json.Number
}

// mixedStepOf resolves a transition from the current phase and its target phase.
func (installed *mixedRuntimeInstallation) mixedStepOf(snapshot binding.RuntimeSnapshotV1, transitionID string) (mixedStep, error) {
	state, err := installed.state(snapshot)
	if err != nil {
		return mixedStep{}, err
	}
	transitions, _ := installed.document["transitions"].(map[string]any)
	transition, _ := transitions[transitionID].(map[string]any)
	if transition == nil || state[keyPhaseID] != transition["source_phase_id"] {
		return mixedStep{}, invalidCommand()
	}
	phases, _ := installed.document["phases"].(map[string]any)
	nextID, _ := transition["target_phase_id"].(string)
	target, _ := phases[nextID].(map[string]any)
	revision, ok := state[keyPhaseRevision].(json.Number)
	if target == nil || !ok {
		return mixedStep{}, invalidTarget()
	}
	return mixedStep{state: state, transition: transition, target: target, nextID: nextID, revision: revision}, nil
}

// stampMixedEvents links each event to the history head and the trigger and
// records the evaluation order and references.
func stampMixedEvents(events []map[string]any, state, transition map[string]any, evaluation MixedTransitionEvaluation) {
	for _, event := range events {
		event["predecessor_event_id"], event[keyControlEventRef] = state["history_head"], transition["trigger_ref"]
		event[keyOrderRef] = evaluation.OrderRef
		event[keyEvidenceRefs], event["provenance_refs"] = append([]string{}, evaluation.EvidenceRefs...), append([]string{}, evaluation.ProvenanceRefs...)
		event["mapping_loss_refs"] = []string{}
	}
}

// mixedRefusalEvent builds the failure event of a refused transition and
// gives its terminal state. A permitted transition with a failed handoff
// takes the order and evidence of the handoff.
func (installed *mixedRuntimeInstallation) mixedRefusalEvent(state map[string]any, operation string, revision json.Number, evaluation *MixedTransitionEvaluation, handoff *mixedHandoff) (map[string]any, string) {
	event := installed.mixedFailureEvent(state, operation, revision)
	terminal := stateFailed
	if handoff != nil {
		terminal = handoff.state
		if evaluation.Permitted {
			evaluation.OrderRef = handoff.orderRef
			evaluation.EvidenceRefs = uniqueRefs(evaluation.EvidenceRefs, handoff.evidence)
		}
	}
	if terminal == stateIndeterminate {
		event[keyDisposition] = "indeterminate"
	}
	return event, terminal
}

// mixedPhaseEvent builds the committed phase transition event at the next revision.
func (installed *mixedRuntimeInstallation) mixedPhaseEvent(nextID string, target map[string]any, operation string, revision json.Number) (map[string]any, error) {
	number, err := revision.Int64()
	if err != nil {
		return nil, invalidCommand()
	}
	next, err := schedulingAdd(number, 1)
	if err != nil {
		return nil, err
	}
	event := installed.mixedPhaseFields(nextID, target, decimal(next))
	event[keyEventID], event["event_kind"], event[keyDisposition] = "composition:"+operation+":phase", "phase-transition", controlCommitted
	return event, nil
}

// advanceMixedComposition evaluates one admitted transition. A membership
// change commits only after its installed native handoff succeeds. It gives
// the result and the terminal state.
func (p *runtimeOwner) advanceMixedComposition(ctx context.Context, snapshot binding.RuntimeSnapshotV1, transitionID, operation string,
	invocation *mixedInvocation) (runtimecontract.ApplyResult, string, error) {
	installed := p.mixedRuntime
	step, err := installed.mixedStepOf(snapshot, transitionID)
	if err != nil {
		return runtimecontract.ApplyResult{}, "", err
	}
	state, transition, nextID, target, revision := step.state, step.transition, step.nextID, step.target, step.revision
	evaluation, err := p.evaluateMixedTransition(ctx, transitionID, transition, snapshot, invocation)
	if err != nil {
		return runtimecontract.ApplyResult{}, "", err
	}
	handoff := p.executeMixedHandoff(ctx, evaluation, invocation)
	needsHandoff := !sameMembers(state[keyActiveComponentIDs], target[keyActiveComponentIDs])
	if needsHandoff && handoff == nil {
		// Without an installed handoff the membership change is unbound.
		handoff = &mixedHandoff{state: stateFailed, orderRef: "order:handoff-unbound"}
	}
	var events []map[string]any
	terminal := stateSucceeded
	if !evaluation.Permitted || needsHandoff && handoff.state != stateSucceeded {
		var event map[string]any
		event, terminal = installed.mixedRefusalEvent(state, operation, revision, &evaluation, handoff)
		events = []map[string]any{event}
	} else {
		event, eventErr := installed.mixedPhaseEvent(nextID, target, operation, revision)
		if eventErr != nil {
			return runtimecontract.ApplyResult{}, "", eventErr
		}
		events = []map[string]any{event}
	}
	stampMixedEvents(events, state, transition, evaluation)
	if events[0]["event_kind"] == "phase-transition" && needsHandoff {
		event := maps.Clone(events[0])
		event[keyEventID], event["event_kind"], event["predecessor_event_id"] = "composition:"+operation+":handoff", handoffKind, events[0][keyEventID]
		event[keyComponentID], event[keyOrderRef], event[keyEvidenceRefs] = handoff.destination, handoff.orderRef, append([]string{}, handoff.evidence...)
		events = append(events, event)
	}
	next, err := installed.appendEvents(snapshot, events)
	if err != nil {
		return runtimecontract.ApplyResult{}, "", err
	}
	if terminal != stateSucceeded {
		return mixedTransitionRefusal(next, installed.runID), terminal, nil
	}
	return runtimecontract.ApplyResult{Success: true, Snapshot: next}, terminal, nil
}

// mixedHandoff is the resolution of one native ownership transfer.
type mixedHandoff struct {
	state, orderRef string
	evidence        []string
	destination     any
}

// executeMixedHandoff runs the installed handoff only for a permitted
// transition. A refused transition dispatches nothing.
func (p *runtimeOwner) executeMixedHandoff(ctx context.Context, evaluation MixedTransitionEvaluation, invocation *mixedInvocation) *mixedHandoff {
	if invocation == nil {
		return nil
	}
	if evaluation.Permitted {
		p.runMixedInvocation(ctx, invocation)
	} else {
		invocation.state = stateFailed
		if invocation.uncertain {
			invocation.state = stateIndeterminate
		} else {
			invocation.confirmNoDispatch()
		}
	}
	return invocation.handoffResolution()
}

// handoffResolution reads the order and evidence of the retained stages.
func (m *mixedInvocation) handoffResolution() *mixedHandoff {
	out := &mixedHandoff{state: m.state, orderRef: "order:handoff-refused", evidence: []string{}}
	granted := false
	for _, report := range m.ledger.MixedReports {
		stage := mixedStage(report)
		if stage["stage"] == "time-grant" && !granted {
			out.orderRef, _ = stage[keyOrderRef].(string)
			granted = true
		}
		out.evidence = uniqueRefs(out.evidence, textList(stage[keyEvidenceRefs]))
	}
	if m.state == stateSucceeded {
		subject, _ := mixedSubject(m.native)
		out.destination = subject["destination_component_id"]
	}
	return out
}

// uniqueRefs appends the refs not yet present, in their first order.
func uniqueRefs(base []string, extra ...[]string) []string {
	out := []string{}
	for _, ref := range slices.Concat(append([][]string{base}, extra...)...) {
		if !slices.Contains(out, ref) {
			out = append(out, ref)
		}
	}
	return out
}

func (installed *mixedRuntimeInstallation) mixedFailureEvent(state map[string]any, operation string, revision json.Number) map[string]any {
	phaseID, _ := state[keyPhaseID].(string)
	phases, _ := installed.document["phases"].(map[string]any)
	phase, _ := phases[phaseID].(map[string]any)
	event := installed.mixedPhaseFields(phaseID, phase, revision)
	event[keyEventID], event["event_kind"], event[keyDisposition] = "composition:"+operation+":failure", "failure", "denied"
	return event
}

// evaluateMixedTransition calls the admitted evaluator with a detached snapshot.
// A failed or invalid result becomes a bounded denial without foreign detail.
func (p *runtimeOwner) evaluateMixedTransition(ctx context.Context, transitionID string, transition map[string]any, snapshot binding.RuntimeSnapshotV1,
	invocation *mixedInvocation) (MixedTransitionEvaluation, error) {
	evaluatorRef, _ := transition["evaluator_ref"].(string)
	evaluator := p.mixedRuntime.transitions[evaluatorRef]
	detached, err := isolatedSnapshot(snapshot)
	if err != nil {
		return MixedTransitionEvaluation{}, err
	}
	evaluate := func(ctx context.Context) (MixedTransitionEvaluation, error) {
		return evaluator.EvaluateMixedTransition(ctx, transitionID, detached)
	}
	var evaluation MixedTransitionEvaluation
	var callErr error
	if invocation != nil {
		// A portable handoff spends one finite invocation budget.
		evaluation, callErr = mixedCall(ctx, p, invocation, execution.Control, p.supervision.Admission, true, evaluate)
	} else {
		evaluation, callErr = boundedCall(ctx, p, execution.Control, p.supervision.Admission, evaluate)
	}
	if callErr != nil {
		evaluation = MixedTransitionEvaluation{Attempts: 1, OrderRef: "order:evaluator-failed"}
	}
	if !validMixedTransitionEvaluation(transition, evaluation) {
		evaluation = MixedTransitionEvaluation{Attempts: 1, OrderRef: "order:evaluator-invalid"}
	}
	return evaluation, nil
}

func mixedTransitionRefusal(snapshot binding.RuntimeSnapshotV1, runID string) runtimecontract.ApplyResult {
	denial := mixedDenial(runID)
	return runtimecontract.ApplyResult{Snapshot: snapshot, Diagnostics: []diagnostic.Diagnostic{{
		Code: denial.Code, Domain: denial.Domain, Address: denial.Address, Severity: denial.Severity, Message: denial.Message,
	}}}
}

func mixedDenial(runID string) portableDiagnostic {
	return portableDiagnostic{mixedTransitionDenied, runtimeDomain, "/mixed-composition." + runID,
		"The admitted phase transition or required executable handoff did not permit progression.", severityError}
}

// sameMembers compares two component lists as sets.
func sameMembers(left, right any) bool {
	members := func(value any) []string {
		out := []string{}
		items, _ := value.([]any)
		for _, item := range items {
			text, _ := item.(string)
			out = append(out, text)
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	return slices.Equal(members(left), members(right))
}

func validMixedTransitionEvaluation(transition map[string]any, evaluation MixedTransitionEvaluation) bool {
	limit, ok := transition["progress_bound"].(json.Number)
	if !ok {
		return false
	}
	bound, err := limit.Int64()
	if err != nil || evaluation.Attempts < 1 || int64(evaluation.Attempts) > bound || !resourceReference(evaluation.OrderRef) {
		return false
	}
	if admission.CheckTransportTree(map[string]any{keyOrderRef: evaluation.OrderRef, keyEvidenceRefs: evaluation.EvidenceRefs, "provenance_refs": evaluation.ProvenanceRefs}, snapshotLimits()) != nil {
		return false
	}
	for _, ref := range mixedEvidenceReferences(transition) {
		if !slices.Contains(evaluation.EvidenceRefs, ref) {
			return false
		}
	}
	for _, refs := range [][]string{evaluation.EvidenceRefs, evaluation.ProvenanceRefs} {
		for _, ref := range refs {
			if !resourceReference(ref) {
				return false
			}
		}
	}
	return true
}
