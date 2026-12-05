package control

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type workflowTestOrchestrator struct {
	backend.Orchestrator

	store          *startupStore
	steps          []string
	invocations    []string
	observations   map[string]string
	tamper         bool
	failStep       string
	afterStep      func()
	requireGrant   bool
	lostResponse   bool
	objectiveTruth string
	refuseSetup    bool
}

func (b *workflowTestOrchestrator) Start(ctx context.Context, plan binding.OrchestrationPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	if b.refuseSetup {
		return runtimecontract.ApplyResult{Snapshot: snapshot}, nil
	}
	return b.Orchestrator.Start(ctx, plan, snapshot)
}

func (b *workflowTestOrchestrator) DispatchStep(ctx context.Context, request binding.WorkflowStepDispatchV1) (binding.WorkflowStepResponseV1, error) {
	for _, record := range b.store.records {
		data := provider.OperationData(record)
		state, _ := data.Status.State.Value()
		if state == "running" && data.Workflow != nil && data.Workflow.Dispatch != nil && sameCarrier(*data.Workflow.Dispatch, request) {
			if b.requireGrant && !hasWorkflowDispatchGrant(record, b.store.events) {
				return binding.WorkflowStepResponseV1{}, provider.ErrConflict
			}
			name, _ := request.StepName.Value()
			invocation, _ := request.InvocationId.Value()
			b.steps = append(b.steps, name)
			b.invocations = append(b.invocations, invocation)
			return b.stepResponse(ctx, request)
		}
	}
	return binding.WorkflowStepResponseV1{}, provider.ErrConflict
}

func hasWorkflowDispatchGrant(record provider.OperationRecord, events []provider.AuditEvent) bool {
	id, _ := record.Receipt().OperationId.Value()
	return slices.ContainsFunc(events, func(event provider.AuditEvent) bool {
		return event.OperationID == id && event.Action == workflowDispatchAudit && event.Allowed
	})
}

func (b *workflowTestOrchestrator) stepResponse(ctx context.Context, request binding.WorkflowStepDispatchV1) (binding.WorkflowStepResponseV1, error) {
	if b.lostResponse {
		return binding.WorkflowStepResponseV1{}, provider.ErrConflict
	}
	if b.afterStep != nil {
		defer b.afterStep()
	}
	response, err := b.Orchestrator.DispatchStep(ctx, request)
	name, _ := request.StepName.Value()
	mode, _ := request.ExecutionMode.Value()
	if err == nil && b.objectiveTruth != "" && mode == "objective" {
		err = workflowTestObjectiveSuccess(&response, b.objectiveTruth)
	}
	if err == nil && b.failStep == name {
		err = setField(&response.Outcome, "failed")
	}
	observations, _ := request.ObservationDigests.Value()
	if err != nil || len(observations) == 0 {
		return response, err
	}
	b.observations = maps.Clone(observations)
	if b.tamper {
		for address := range observations {
			observations[address] = digest.SHA256([]byte("different observation"))
		}
		err = setField(&response.Observations, observations)
	}
	return response, err
}

func workflowTestObjectiveSuccess(response *binding.WorkflowStepResponseV1, truth string) error {
	raw, _ := response.AttemptProvenance.Value()
	provenance, err := transportObject(raw)
	if err != nil {
		return err
	}
	provenance["outcome"] = "succeeded"
	provenance["assertion_truth_refs"] = []string{truth}
	provenance["evidence_refs"] = []string{"evidence:health"}
	if err := setField(&response.AttemptProvenance, provenance); err != nil {
		return err
	}
	return setField(&response.Outcome, "succeeded")
}

const workflowTestSource = `name: workflow
nodes:
  server: {type: compute}
entities:
  blue: {role: blue}
propositions:
  health:
    description: declared runtime
    subjects: [nodes.server]
    basis: declared_state
    predicate: {kind: presence, property: runtime, semantic_ref: urn:raes:declared-property:runtime, operator: exists}
assertions:
  result: {proposition: health, role: postcondition}
objectives:
  first: {owner: blue, success: {assertions: [result]}}
workflows:
  flow:
    start: execute
    steps:
      execute: {type: objective, objective: first, on_success: finish}
      finish: {type: end}
`

func TestRuntimeWorkflowClaimsStepBeforeDispatch(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, workflowTestSource)
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store, requireGrant: true}
	owner.target.components.Orchestrator = component
	identity := startupIdentity("operator")
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	command, err := PlanCommand(registered, Orchestration, false)
	if err != nil {
		t.Fatal(err)
	}
	request := Request{Command: command, IdempotencyKey: "workflow"}
	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	state, _ := store.records[id].Status().State.Value()
	results, _ := store.snapshot.Snapshot.OrchestrationResults.Value()
	result := results["orchestration.workflow.flow"]
	workflowState, _ := result.WorkflowStatus.Value()
	if state != "succeeded" || workflowState != "succeeded" || len(component.steps) != 2 || component.steps[0] != "execute" || component.steps[1] != "finish" {
		t.Fatalf("operation %q, workflow %q, dispatched %v", state, workflowState, component.steps)
	}
	retained, err := owner.Submit(t.Context(), identity, request)
	if err != nil || !sameCarrier(retained, receipt) || len(component.steps) != 2 {
		t.Fatalf("retry did not retain the original workflow receipt: %v", err)
	}
}

type refusingWorkflowDispatchStore struct {
	*startupStore

	refuseGrant bool
	refusals    int
}

//nolint:ireturn // Only an admitted store operation can return the sealed record.
func (store *refusingWorkflowDispatchStore) ClaimRecord(ctx context.Context, record provider.OperationRecord,
	options provider.ClaimOptions) (provider.OperationRecord, error) {
	checkpoint := workflowCheckpointRecord(record)
	if !store.refuseGrant && checkpoint != nil && checkpoint.Dispatch != nil {
		store.refusals++
		return nil, provider.ErrConflict
	}
	return store.startupStore.ClaimRecord(ctx, record, options)
}

func (store *refusingWorkflowDispatchStore) CommitInvocationTransition(ctx context.Context, before, after provider.OperationRecord,
	event provider.AuditEvent) (provider.SnapshotState, error) {
	checkpoint := workflowCheckpointRecord(after)
	if store.refuseGrant && event.Action == workflowDispatchAudit && checkpoint != nil && checkpoint.Dispatch != nil {
		store.refusals++
		return provider.SnapshotState{}, provider.ErrConflict
	}
	return store.startupStore.CommitInvocationTransition(ctx, before, after, event)
}

func TestRuntimeWorkflowNeverDispatchesWithoutConfirmedCheckpointAndGrant(t *testing.T) {
	for _, row := range []struct {
		name, state string
		refuseGrant bool
	}{
		{"checkpoint refused", stateIndeterminate, false},
		{"dispatch grant refused", stateRunning, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner, store, plan := plannerRuntimeSource(t, workflowTestSource)
			refusing := &refusingWorkflowDispatchStore{startupStore: store, refuseGrant: row.refuseGrant}
			owner.store = refusing
			component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store, requireGrant: true}
			owner.target.components.Orchestrator = component
			command := workflowFixtureCommand(t, owner, plan)
			_, err := owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command})
			if category, _ := fault.CategoryOf(err); (category == fault.EvidenceIntegrity) != row.refuseGrant ||
				(err != nil) != row.refuseGrant || owner.poisoned.Load() != row.refuseGrant {
				t.Fatalf("unconfirmed grant yielded %v and stopped=%t", err, owner.poisoned.Load())
			}
			if refusing.refusals != 1 || len(component.steps) != 0 {
				t.Fatalf("unconfirmed dispatch made %d refusals and steps %v", refusing.refusals, component.steps)
			}
			assertNoWorkflowDispatchGrant(t, store, row.state)
		})
	}
}

func assertNoWorkflowDispatchGrant(t *testing.T, store *startupStore, wantState string) {
	t.Helper()
	var state string
	for _, record := range store.records {
		checkpoint := workflowCheckpointRecord(record)
		if checkpoint != nil && checkpoint.Kind == workflowRootKind {
			observed, _ := record.Status().State.Value()
			state = string(observed)
		}
		if checkpoint == nil || checkpoint.Dispatch == nil {
			continue
		}
		if checkpoint.Response != nil || hasWorkflowDispatchGrant(record, store.events) ||
			checkpoint.DispatchStarted == nil || *checkpoint.DispatchStarted {
			t.Fatal("an unconfirmed dispatch left a grant or response in the ledger")
		}
	}
	if state != wantState {
		t.Fatalf("the workflow root settled as %q, expected %q", state, wantState)
	}
}

func TestRuntimeWorkflowSetupWithoutEvidenceStaysIndeterminate(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, workflowTestSource+"events:\n  setup: {description: Prepare the fixture.}\n")
	component := &workflowTestOrchestrator{
		Orchestrator: owner.target.components.Orchestrator, store: store, refuseSetup: true,
	}
	if state := submitWorkflowFixture(t, owner, component, plan); state != "indeterminate" || len(component.steps) != 0 {
		t.Fatalf("uncertain setup ended in %q with steps %v", state, component.steps)
	}
	for _, record := range store.records {
		if workflow := workflowCheckpointRecord(record); workflow != nil && workflow.Kind == "checkpoint" {
			status, _ := record.Status().State.Value()
			if status != "indeterminate" {
				t.Fatalf("uncertain setup checkpoint settled in %q", status)
			}
		}
	}
}

func TestRuntimeWorkflowRetryKeepsSeparateDispatchAndHistory(t *testing.T) {
	for _, limit := range []int{1, 2, 4} {
		t.Run(strconv.Itoa(limit), func(t *testing.T) {
			source := strings.Replace(workflowTestSource, "type: objective, objective: first, on_success: finish",
				"type: retry, objective: first, max_attempts: "+strconv.Itoa(limit)+", on_success: finish, on_exhausted: finish", 1)
			owner, store, plan := plannerRuntimeSource(t, source)
			component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store, failStep: "execute"}
			state := submitWorkflowFixture(t, owner, component, plan)
			want := append(slices.Repeat([]string{"execute"}, limit), "finish")
			if state != "succeeded" || !slices.Equal(component.steps, want) {
				t.Fatalf("bounded retry yielded state %q and steps %v", state, component.steps)
			}
			checkRuntimeWorkflowRetryHistory(t, store, limit)
		})
	}
}

func checkRuntimeWorkflowRetryHistory(t *testing.T, store *startupStore, limit int) {
	t.Helper()
	history, _ := store.snapshot.Snapshot.OrchestrationHistory.Value()
	witnesses := map[string]string{}
	tries := 0
	for _, event := range history["orchestration.workflow.flow"] {
		step, _ := event.StepName.Value()
		if string(step) != `"execute"` {
			continue
		}
		rawID, _ := event.DispatchId.Value()
		id := string(rawID)
		kind, _ := event.EventType.Value()
		switch kind {
		case "step_started":
			if id == "" || witnesses[id] != "" {
				t.Fatal("a retry reused dispatch authority")
			}
			witnesses[id] = "started"
		case "step_reported":
			if witnesses[id] != "started" {
				t.Fatal("a retry report did not match its dispatch")
			}
			witnesses[id] = "reported"
			tries++
		}
	}
	if tries != limit || len(witnesses) != tries {
		t.Fatalf("expected %d dispatch and response pairs, got %v", limit, witnesses)
	}
}

func TestRuntimeWorkflowSelectsScriptedBranchFromRetainedState(t *testing.T) {
	for _, example := range []struct {
		name, decision string
	}{
		{"decision", "      choose: {type: decision, when: {steps: [{step: execute, outcomes: [failed]}]}, then: other, else: finish}\n"},
		{"switch", "      choose:\n        type: switch\n        cases:\n" +
			"          - {when: {steps: [{step: execute, outcomes: [succeeded]}]}, next: finish}\n" +
			"          - {when: {steps: [{step: execute, outcomes: [succeeded]}]}, next: other}\n" +
			"        default: other\n"},
	} {
		t.Run(example.name, func(t *testing.T) {
			owner, store, plan := plannerRuntimeSource(t, branchWorkflowSource(example.decision))
			component, state := submitBranchWorkflow(t, owner, store, plan, false)
			if state != "succeeded" || !slices.Equal(component.steps, []string{"execute", "choose", "finish"}) {
				t.Fatalf("workflow state %q with steps %v", state, component.steps)
			}
		})
	}
}

func TestRuntimeWorkflowBindsBranchObservationToDispatch(t *testing.T) {
	const objective = "evaluation.objective.first"
	const decision = "      choose: {type: decision, when: {objectives: [first]}, then: finish, else: other}\n"
	for _, test := range []struct {
		name, state string
		ready       bool
		tamper      bool
		steps       []string
	}{
		{"ready", "succeeded", true, false, []string{"execute", "choose", "finish"}},
		{"missing", "indeterminate", false, false, []string{"execute"}},
		{"tampered", "indeterminate", true, true, []string{"execute", "choose"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			owner, store, plan := plannerRuntimeSource(t, branchWorkflowSource(decision))
			checkBranchObservation(t, owner, store, plan, objective, test.ready, test.tamper, test.state, test.steps)
		})
	}
}

func TestRuntimeWorkflowBranchesUseOnlyBoundBooleanAssertions(t *testing.T) {
	for _, row := range []struct {
		name, fixture, outcome, want string
		wrongKey                     bool
	}{
		{"affirmative assertion", "positive-observed", "", "matched", false},
		{"observed absence satisfies its assertion", "negative-observed", "", "matched", false},
		{"false assertion", "positive-observed", "false", "fallback", false},
		{"unsupported assertion", "unsupported", "", "", false},
		{"conflicting assertion", "ambiguous-conflicting", "", "", false},
		{"assertion under the wrong key", "positive-observed", "", "", true},
	} {
		t.Run(row.name, func(t *testing.T) {
			checkWorkflowAssertionBranch(t, row.fixture, row.outcome, row.want, row.wrongKey)
		})
	}
}

func checkWorkflowAssertionBranch(t *testing.T, fixture, outcome, want string, wrongKey bool) {
	t.Helper()
	var assertion map[string]any
	loadInjectFixture(t, "proposition-truth-result-v1/valid/"+fixture+".json", &assertion)
	address, _ := assertion["assertion_address"].(string)
	if wrongKey {
		address = "evaluation.assertion.unrelated"
	}
	if outcome != "" {
		assertion["assertion_outcome"] = outcome
	}
	var snapshot binding.RuntimeSnapshotV1
	if err := setField(&snapshot.PropositionTruthResults, map[string]any{address: assertion}); err != nil {
		t.Fatal(err)
	}
	predicate := workflowPredicate{Assertions: []string{address}}
	step := workflowStep{Kind: switchStep, Cases: []workflowSwitchCase{
		{Predicate: predicate, Next: "matched"},
		{Predicate: predicate, Next: "later-match"},
	}, Default: "fallback"}
	observations, err := workflowStepObservations(snapshot, step)
	if want == "" {
		if err == nil || len(observations.addresses) != 0 {
			t.Fatal("an unbound or indeterminate assertion was used for branching")
		}
		return
	}
	if err != nil || !slices.Equal(observations.addresses, []string{address}) || observations.digests[address] == "" {
		t.Fatalf("bound assertion did not enter the dispatch exactly once: %v", err)
	}
	next, err := selectWorkflowBranch(step, workflowInvocation{}, observations.truths)
	if err != nil || next != want {
		t.Fatalf("assertion selected %q, want %q: %v", next, want, err)
	}
}

func checkBranchObservation(t *testing.T, owner *runtimeOwner, store *startupStore, plan planning.ExecutionPlan,
	objective string, ready, tamper bool, wantState string, wantSteps []string) {
	t.Helper()
	want := map[string]string{}
	if ready {
		applyWorkflowFixturePhases(t, owner, store, plan)
		passed, checksum, err := workflowObservation(store.snapshot.Snapshot, objective)
		if err != nil || !passed {
			t.Fatalf("the evaluation did not retain a passing objective: %v", err)
		}
		want[objective] = checksum
	}
	component, state := submitBranchWorkflow(t, owner, store, plan, tamper)
	if state != wantState || !slices.Equal(component.steps, wantSteps) || !maps.Equal(component.observations, want) {
		t.Fatalf("workflow state %q with steps %v and observations %v", state, component.steps, component.observations)
	}
}

func branchWorkflowSource(decision string) string {
	source := strings.Replace(workflowTestSource, "on_success: finish", "on_success: choose", 1)
	return source + decision + "      other: {type: end}\n"
}

func submitBranchWorkflow(t *testing.T, owner *runtimeOwner, store *startupStore, plan planning.ExecutionPlan, tamper bool) (*workflowTestOrchestrator, string) {
	t.Helper()
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store, tamper: tamper}
	return component, submitWorkflowFixture(t, owner, component, plan)
}

func submitWorkflowFixture(t *testing.T, owner *runtimeOwner, component *workflowTestOrchestrator, plan planning.ExecutionPlan) string {
	t.Helper()
	owner.target.components.Orchestrator = component
	command := workflowFixtureCommand(t, owner, plan)
	receipt, err := owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	state, _ := component.store.records[id].Status().State.Value()
	return string(state)
}

//nolint:ireturn // Commands use the runtime-owned sealed interface.
func workflowFixtureCommand(t *testing.T, owner *runtimeOwner, plan planning.ExecutionPlan) Command {
	t.Helper()
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	command, err := PlanCommand(registered, Orchestration, false)
	if err != nil {
		t.Fatal(err)
	}
	return command
}

func TestRuntimeWorkflowParallelBranchScheduling(t *testing.T) {
	const shared = `      execute: {type: parallel, branches: [a, b], join: barrier}
      a: {type: objective, objective: first, on_success: shared}
      b: {type: objective, objective: first, on_success: shared}
      shared: {type: objective, objective: first, on_success: barrier}
      barrier: {type: join, next: finish}
      finish: {type: end}
`
	const nested = `      execute: {type: parallel, branches: [inner, other], join: outer_join}
      inner: {type: parallel, branches: [a, b], join: inner_join}
      a: {type: objective, objective: first, on_success: inner_join}
      b: {type: objective, objective: first, on_success: inner_join}
      inner_join: {type: join, next: outer_join}
      other: {type: objective, objective: first, on_success: outer_join}
      outer_join: {type: join, next: finish}
      finish: {type: end}
`
	const failure = `      execute: {type: parallel, branches: [a, b], join: barrier, on_failure: recover}
      a: {type: objective, objective: first, on_success: barrier}
      b: {type: objective, objective: first, on_success: barrier}
      barrier: {type: join, next: finish}
      finish: {type: end}
      recover: {type: end}
`
	for _, fixture := range []struct {
		name, body, failStep string
		steps                []string
	}{
		{"shared", shared, "", []string{"execute", "a", "shared", "barrier", "b", "barrier", "finish"}},
		{"nested", nested, "", []string{"execute", "inner", "other", "outer_join", "a", "inner_join", "b", "inner_join", "outer_join", "finish"}},
		{"failure", failure, "a", []string{"execute", "a", "recover"}},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			prefix, _, _ := strings.Cut(workflowTestSource, "      execute: {type: objective")
			owner, store, plan := plannerRuntimeSource(t, prefix+fixture.body)
			component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store, failStep: fixture.failStep}
			state := submitWorkflowFixture(t, owner, component, plan)
			if state != "succeeded" || !slices.Equal(component.steps, fixture.steps) {
				t.Fatalf("workflow state %q with steps %v", state, component.steps)
			}
		})
	}
}

func TestRuntimeWorkflowDeadlineStopsSuccessor(t *testing.T) {
	source := strings.Replace(workflowTestSource, "    start: execute", "    timeout: {seconds: 1}\n    start: execute", 1)
	owner, store, plan := plannerRuntimeSource(t, source)
	var elapsed atomic.Int64
	owner.clock = func() time.Time { return testStartupClock().Add(time.Duration(elapsed.Load())) }
	component := &workflowTestOrchestrator{
		Orchestrator: owner.target.components.Orchestrator,
		store:        store,
		afterStep:    func() { elapsed.Add(int64(time.Second)) },
	}
	state := submitWorkflowFixture(t, owner, component, plan)
	results, _ := store.snapshot.Snapshot.OrchestrationResults.Value()
	result := results["orchestration.workflow.flow"]
	status, _ := result.WorkflowStatus.Value()
	if state != "failed" || status != "timed_out" || !slices.Equal(component.steps, []string{"execute"}) {
		t.Fatalf("operation state %q, workflow state %q, steps %v", state, status, component.steps)
	}
}

func TestRuntimeWorkflowDispatchKeepsEachEffectivePolicy(t *testing.T) {
	owner, store, plan := workflowPolicyFixture(t, `execution_policy:
  default: {policy_id: parent, response: terminate, budget_ms: 20000}
  scopes:
    - scope: /workflows/flow/steps/execute
      policy: {policy_id: step, response: terminate, budget_ms: 10000}
`)
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store}
	if state := submitWorkflowFixture(t, owner, component, plan); state != "succeeded" {
		t.Fatalf("policy workflow ended in %q", state)
	}
	want := map[string]string{"execute": "step", "finish": "parent"}
	for _, record := range store.records {
		workflow := workflowCheckpointRecord(record)
		if workflow == nil || workflow.Dispatch == nil {
			continue
		}
		checkWorkflowPolicy(t, *workflow.Dispatch, want)
	}
	if len(want) != 0 {
		t.Fatalf("missing policy dispatches: %v", want)
	}
}

func TestRuntimeWorkflowExecutionAllowanceDoesNotRestart(t *testing.T) {
	owner, store, plan := workflowPolicyFixture(t, `execution_policy:
  default: {policy_id: whole-workflow, response: terminate, budget_ms: 1000}
`)
	var elapsed atomic.Int64
	owner.clock = func() time.Time { return testStartupClock().Add(time.Duration(elapsed.Load())) }
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store,
		afterStep: func() { elapsed.Add(int64(time.Second)) }}
	state := submitWorkflowFixture(t, owner, component, plan)
	if state != "failed" || !slices.Equal(component.steps, []string{"execute"}) {
		t.Fatalf("expired workflow allowance yielded %q with steps %v", state, component.steps)
	}
}

func TestRuntimeWorkflowExecutionAllowanceSurvivesReopen(t *testing.T) {
	owner, store, plan := workflowPolicyFixture(t, `execution_policy:
  default: {policy_id: whole-workflow, response: terminate, budget_ms: 1000}
`)
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store}
	owner.target.components.Orchestrator = component
	owner.store = &lostWorkflowOwnerStore{startupStore: store, cut: "before-effect"}
	actor := startupIdentity("operator")
	const key = "resume-workflow-with-expired-budget"
	command := workflowFixtureCommand(t, owner, plan)
	if _, err := owner.Submit(t.Context(), actor, Request{Command: command, IdempotencyKey: key}); err == nil {
		t.Fatal("workflow did not pause before the dispatch")
	}
	pendingID := retainedUnstartedWorkflowDispatch(store)
	root := retainedWorkflowRootID(t, store)
	if closeErr := owner.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	reopened := reopenWorkflowFixture(t, owner, store)
	reopened.clock = func() time.Time { return testStartupClock().Add(time.Second) }
	command = workflowFixtureCommand(t, reopened, plan)
	receipt, err := reopened.Submit(t.Context(), actor, Request{Command: command, IdempotencyKey: key})
	if err != nil || store.records[pendingID] == nil {
		t.Fatalf("reopen failed to settle the retained dispatch: %v", err)
	}
	id, _ := receipt.OperationId.Value()
	operation, _ := store.records[root].Status().State.Value()
	pending, _ := store.records[pendingID].Status().State.Value()
	if id != root || operation != "failed" || pending != "cancelled" || len(component.steps) != 0 {
		t.Fatalf("reopen used original receipt %v, settled %q and %q, and dispatched %v", id == root, operation, pending, component.steps)
	}
}

func TestRuntimeWorkflowRechecksDeadlineAfterGrantAcknowledgement(t *testing.T) {
	owner, store, plan := workflowPolicyFixture(t, `execution_policy:
  default: {policy_id: whole-workflow, response: terminate, budget_ms: 1000}
`)
	var elapsed atomic.Int64
	owner.clock = func() time.Time { return testStartupClock().Add(time.Duration(elapsed.Load())) }
	owner.store = &lostWorkflowOwnerStore{startupStore: store, onGrant: func() { elapsed.Store(int64(time.Second)) }}
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store}
	state := submitWorkflowFixture(t, owner, component, plan)
	if len(component.steps) != 0 || state != "indeterminate" {
		t.Fatalf("expired dispatch granted steps %v and settled %q", component.steps, state)
	}
}

func TestRuntimeWorkflowObjectiveSuccessUsesAdmittedTruth(t *testing.T) {
	source := strings.Replace(workflowTestSource, "type: objective, objective:", "type: objective, execution_mode: objective, objective:", 1)
	for _, fixture := range []struct {
		name, truth, outcome, state string
		success                     string
		steps                       []string
	}{
		{"all assertions", "truth:health", "true", "succeeded", "", []string{"execute", "finish"}},
		{"foreign result", "truth:foreign", "true", "indeterminate", "", []string{"execute"}},
		{"false result", "truth:health", "false", "indeterminate", "", []string{"execute"}},
		{"any assertion", "truth:health", "true", "succeeded", "mode: any_of", []string{"execute", "finish"}},
		{"threshold met", "truth:health", "true", "succeeded", "mode: at_least, threshold: 1", []string{"execute", "finish"}},
		{"threshold unmet", "truth:health", "true", "indeterminate", "mode: at_least, threshold: 2", []string{"execute"}},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			workflow := source
			if fixture.success != "" {
				workflow = strings.Replace(workflow, "objectives:", "  secondary: {proposition: health, role: postcondition}\nobjectives:", 1)
				workflow = strings.Replace(workflow, "assertions: [result]", "assertions: [result, secondary], "+fixture.success, 1)
			}
			owner, store, plan := plannerRuntimeConfigured(t, workflow, enableObjectiveWorkflowSteps(t))
			seedWorkflowObjectiveTruth(t, owner, store, plan, fixture.outcome)
			component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store,
				objectiveTruth: fixture.truth}
			state := submitWorkflowFixture(t, owner, component, plan)
			if state != fixture.state || !slices.Equal(component.steps, fixture.steps) {
				t.Fatalf("workflow %q dispatched %v", state, component.steps)
			}
		})
	}
}

func enableObjectiveWorkflowSteps(t *testing.T) func(*binding.BackendManifestV2, *Components, *planning.Options) {
	t.Helper()
	return func(manifest *binding.BackendManifestV2, _ *Components, _ *planning.Options) {
		caps, _ := manifest.Capabilities.Value()
		raw, _ := caps.Orchestrator.Value()
		document, err := transportObject(raw)
		if err != nil {
			t.Fatal(err)
		}
		features, _ := document["supported_workflow_features"].([]any)
		document["supported_workflow_features"] = append(features, "objective-steps")
		if err := setField(&caps.Orchestrator, document); err != nil {
			t.Fatal(err)
		}
		if err := setField(&manifest.Capabilities, caps); err != nil {
			t.Fatal(err)
		}
	}
}

func seedWorkflowObjectiveTruth(t *testing.T, owner *runtimeOwner, store *startupStore, plan planning.ExecutionPlan, outcome string) {
	t.Helper()
	applyWorkflowFixturePhases(t, owner, store, plan)
	const assertion = "evaluation.assertion.result"
	truth := runStartTruthFixture("evaluation.proposition.health", outcome, "declared_state")
	truth["assertion_address"], truth["result_id"] = assertion, "truth:health"
	truth["declared_artifact_digest"] = digest.SHA256([]byte("health fixture"))
	truth["evidence_refs"] = []string{"evidence:health"}
	if err := setField(&store.snapshot.Snapshot.PropositionTruthResults, map[string]any{assertion: truth}); err != nil {
		t.Fatal(err)
	}
	store.snapshot.Revision++
}

func applyWorkflowFixturePhases(t *testing.T, owner *runtimeOwner, store *startupStore, plan planning.ExecutionPlan) {
	t.Helper()
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, phase := range []PlanPhase{Provisioning, Evaluation} {
		command, commandErr := PlanCommand(registered, phase, false)
		if commandErr != nil {
			t.Fatal(commandErr)
		}
		receipt, submitErr := owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command})
		id, _ := receipt.OperationId.Value()
		if submitErr != nil || store.records[id] == nil {
			t.Fatalf("could not seed %s: %v", phase, submitErr)
		}
		if status, _ := store.records[id].Status().State.Value(); status != "succeeded" {
			t.Fatalf("%s ended in %q", phase, status)
		}
	}
}

//nolint:ireturn // The fixture supplies the planner-owned sealed plan.
func workflowPolicyFixture(t *testing.T, policy string) (*runtimeOwner, *startupStore, planning.ExecutionPlan) {
	t.Helper()
	return plannerRuntimeConfigured(t, workflowTestSource+policy, func(manifest *binding.BackendManifestV2, _ *Components, _ *planning.Options) {
		if err := setField(&manifest.ExecutionPolicy, map[string]any{"responses": []string{"terminate"}}); err != nil {
			t.Fatal(err)
		}
	})
}

func checkWorkflowPolicy(t *testing.T, dispatch binding.WorkflowStepDispatchV1, want map[string]string) {
	t.Helper()
	step, _ := dispatch.StepName.Value()
	raw, _ := dispatch.ExecutionPolicy.Value()
	var value struct {
		Policy struct {
			ID string `json:"policy_id"`
		} `json:"policy"`
	}
	scopes, _ := dispatch.ExecutionPolicyScopes.Value()
	if expected := want[step]; expected == "" || json.Unmarshal(raw, &value) != nil || value.Policy.ID != expected || len(scopes) != 0 {
		t.Fatalf("step %q received policy %q and %d sibling policies", step, value.Policy.ID, len(scopes))
	}
	delete(want, step)
}

func TestRuntimeWorkflowCallsKeepSeparateInvocations(t *testing.T) {
	const repeated = `      execute: {type: call, workflow: child, on_success: again}
      again: {type: call, workflow: child, on_success: finish}
      finish: {type: end}
`
	for _, fixture := range []struct {
		name, source string
		steps        []string
	}{
		{"repeated", repeated, []string{"execute", "check", "child_end", "again", "check", "child_end", "finish"}},
		{"parallel", parallelWorkflowCalls, parallelWorkflowCallSteps()},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			prefix, _, _ := strings.Cut(workflowTestSource, "      execute: {type: objective")
			checkWorkflowCalls(t, prefix+fixture.source+workflowChild, fixture.steps)
		})
	}
}

const parallelWorkflowCalls = `      execute: {type: parallel, branches: [a, b], join: barrier}
      a: {type: call, workflow: child, on_success: barrier}
      b: {type: call, workflow: child, on_success: barrier}
      barrier: {type: join, next: finish}
      finish: {type: end}
`

const workflowChild = `  child:
    start: check
    steps:
      check: {type: objective, objective: first, on_success: child_end}
      child_end: {type: end}
`

func parallelWorkflowCallSteps() []string {
	return []string{"execute", "a", "b", "check", "child_end", "barrier", "check", "child_end", "barrier", "finish"}
}

func checkWorkflowCalls(t *testing.T, source string, steps []string) {
	t.Helper()
	owner, store, plan := plannerRuntimeSource(t, source)
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store}
	state := submitWorkflowFixture(t, owner, component, plan)
	if state != "succeeded" || !slices.Equal(component.steps, steps) {
		t.Fatalf("operation state %q with steps %v", state, component.steps)
	}
	checkDistinctChildInvocations(t, component, store)
}

func checkDistinctChildInvocations(t *testing.T, component *workflowTestOrchestrator, store *startupStore) {
	t.Helper()
	runs := map[string]bool{}
	for i, name := range component.steps {
		if name == "check" {
			runs[component.invocations[i]] = true
		}
	}
	if len(runs) != 2 || runs[""] {
		t.Fatalf("the child checks did not belong to two separate invocations: %v", runs)
	}
	histories, _ := store.snapshot.Snapshot.OrchestrationHistory.Value()
	seen := map[string]bool{}
	for _, row := range histories["orchestration.workflow.child"] {
		id, _ := row.InvocationId.Value()
		var invocation string
		if err := json.Unmarshal(id, &invocation); err != nil {
			t.Fatal(err)
		}
		seen[invocation] = true
	}
	if !maps.Equal(seen, runs) {
		t.Fatalf("child history refers to %v, want %v", seen, runs)
	}
}

func TestRuntimeWorkflowCalleeStopUsesTheCallerFailureEdge(t *testing.T) {
	prefix, _, _ := strings.Cut(workflowTestSource, "      execute: {type: objective")
	source := prefix + `      execute: {type: call, workflow: child, on_success: finish, on_failure: refused}
      finish: {type: end}
      refused: {type: end}
  child:
    start: child_action
    timeout: {seconds: 1}
    steps:
      child_action: {type: objective, objective: first, on_success: child_end}
      child_end: {type: end}
`
	for _, stop := range []string{"timeout", "cancellation"} {
		t.Run(stop, func(t *testing.T) { checkStoppedCallee(t, source, stop) })
	}
}

func checkStoppedCallee(t *testing.T, source, stop string) {
	t.Helper()
	owner, store, plan := plannerRuntimeSource(t, source)
	var elapsed atomic.Int64
	owner.clock = func() time.Time { return testStartupClock().Add(time.Duration(elapsed.Load())) }
	var cancelErr error
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store}
	component.afterStep = func() {
		if component.steps[len(component.steps)-1] != "child_action" {
			return
		}
		if stop == "timeout" {
			elapsed.Store(int64(time.Second))
			return
		}
		cancel, err := WorkflowCancellationCommand("orchestration.workflow.child", binding.WorkflowCancellationRequestV1{})
		if err == nil {
			_, err = owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: cancel, IdempotencyKey: "stop-child"})
		}
		cancelErr = err
	}
	state := submitWorkflowFixture(t, owner, component, plan)
	if cancelErr != nil || state != stateSucceeded || !slices.Equal(component.steps, []string{"execute", "child_action", "refused"}) {
		t.Fatalf("%s settled as %q with steps %v and stop error %v", stop, state, component.steps, cancelErr)
	}
}

func TestRuntimeWorkflowUnhandledNestedFailureReachesOuterCaller(t *testing.T) {
	prefix, _, _ := strings.Cut(workflowTestSource, "      execute: {type: objective")
	source := prefix + `      execute: {type: call, workflow: middle, on_success: finish, on_failure: refused}
      finish: {type: end}
      refused: {type: end}
  middle:
    start: inner
    steps:
      inner: {type: call, workflow: child, on_success: middle_end}
      middle_end: {type: end}
  child:
    start: child_action
    steps:
      child_action: {type: objective, objective: first, on_success: child_end}
      child_end: {type: end}
`
	owner, store, plan := plannerRuntimeSource(t, source)
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store, failStep: "child_action"}
	state := submitWorkflowFixture(t, owner, component, plan)
	if state != stateSucceeded || !slices.Equal(component.steps, []string{"execute", "inner", "child_action", "refused"}) {
		t.Fatalf("nested failure settled as %q with steps %v", state, component.steps)
	}
}

func TestRuntimeWorkflowOverlappingCalleesKeepTheirOwnTimeoutOrigin(t *testing.T) {
	prefix, _, _ := strings.Cut(workflowTestSource, "      execute: {type: objective")
	source := prefix + `      execute: {type: parallel, branches: [a, b], join: barrier}
      a: {type: call, workflow: child, on_success: barrier}
      b: {type: call, workflow: child, on_success: barrier}
      barrier: {type: join, next: finish}
      finish: {type: end}
  child:
    start: child_action
    timeout: {seconds: 1}
    steps:
      child_action: {type: objective, objective: first, on_success: child_end}
      child_end: {type: end}
`
	owner, store, plan := plannerRuntimeSource(t, source)
	var elapsed atomic.Int64
	owner.clock = func() time.Time { return testStartupClock().Add(time.Duration(elapsed.Load())) }
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store}
	component.afterStep = func() {
		if component.steps[len(component.steps)-1] == "b" {
			elapsed.Store(int64(time.Second))
		}
	}
	state := submitWorkflowFixture(t, owner, component, plan)
	results, _ := store.snapshot.Snapshot.OrchestrationResults.Value()
	child, _ := results["orchestration.workflow.child"].WorkflowStatus.Value()
	if state != stateFailed || child != stateSucceeded || !slices.Equal(component.steps, []string{"execute", "a", "b", "child_action", "child_end"}) {
		t.Fatalf("overlapping calls settled %q and %q after steps %v", state, child, component.steps)
	}
}

func TestRuntimeWorkflowCompensatesInReverseCompletionOrder(t *testing.T) {
	t.Run("continuous", func(t *testing.T) { checkWorkflowCompensation(t, false) })
	t.Run("restart during compensation", func(t *testing.T) { checkWorkflowCompensation(t, true) })
}

func checkWorkflowCompensation(t *testing.T, restart bool) {
	t.Helper()
	prefix, _, _ := strings.Cut(workflowTestSource, "    steps:")
	source := prefix + `    compensation: {mode: automatic, on: [failed]}
    steps:
      execute: {type: objective, objective: first, on_success: second, compensate_with: cleanup}
      second: {type: objective, objective: first, on_success: refuse, compensate_with: cleanup}
      refuse: {type: objective, objective: first, on_success: finish}
      finish: {type: end}
  cleanup:
    start: undo
    steps:
      undo: {type: objective, objective: first, on_success: undone}
      undone: {type: end}
`
	owner, store, plan := plannerRuntimeSource(t, source)
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store, failStep: "refuse"}
	var state string
	if restart {
		state = resumeCompensationFixture(t, owner, store, component, plan)
	} else {
		state = submitWorkflowFixture(t, owner, component, plan)
	}
	want := []string{"execute", "second", "refuse", "undo", "undone", "undo", "undone"}
	if state != "failed" || !slices.Equal(component.steps, want) {
		t.Fatalf("operation state %q with steps %v", state, component.steps)
	}
	results, _ := store.snapshot.Snapshot.OrchestrationResults.Value()
	status, _ := results["orchestration.workflow.flow"].CompensationStatus.Value()
	if status != "succeeded" {
		t.Fatalf("cleanup did not establish successful compensation: %q", status)
	}
	starts := compensationStartSteps(t, store)
	if !slices.Equal(starts, []string{"second", "execute"}) {
		t.Fatalf("compensation order = %v", starts)
	}
}

func resumeCompensationFixture(t *testing.T, owner *runtimeOwner, store *startupStore, component *workflowTestOrchestrator, plan planning.ExecutionPlan) string {
	t.Helper()
	owner.target.components.Orchestrator = component
	owner.store = &lostWorkflowOwnerStore{startupStore: store, cut: "after-response", step: "undo"}
	actor := startupIdentity("operator")
	request := Request{Command: workflowFixtureCommand(t, owner, plan), IdempotencyKey: "resume-compensation"}
	if _, err := owner.Submit(t.Context(), actor, request); err == nil ||
		!slices.Equal(component.steps, []string{"execute", "second", "refuse", "undo"}) {
		t.Fatalf("interrupted compensation dispatched %v: %v", component.steps, err)
	}
	root := retainedWorkflowRootID(t, store)
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := reopenWorkflowFixture(t, owner, store)
	request.Command = workflowFixtureCommand(t, reopened, plan)
	receipt, err := reopened.Submit(t.Context(), actor, request)
	id, _ := receipt.OperationId.Value()
	if err != nil || id != root {
		t.Fatalf("reopened compensation did not reuse its original receipt: %v", err)
	}
	state, _ := store.records[root].Status().State.Value()
	return string(state)
}

func TestRuntimeWorkflowUnhandledNestedFailureSettlesCompensation(t *testing.T) {
	prefix, _, _ := strings.Cut(workflowTestSource, "    steps:")
	source := prefix + `    compensation: {mode: automatic, on: [failed]}
    steps:
      execute: {type: objective, objective: first, on_success: refuse, compensate_with: rollback}
      refuse: {type: objective, objective: first, on_success: finish}
      finish: {type: end}
  rollback:
    start: cleanup_call
    steps:
      cleanup_call: {type: call, workflow: cleanup, on_success: rollback_end}
      rollback_end: {type: end}
  cleanup:
    start: cleanup_action
    steps:
      cleanup_action: {type: objective, objective: first, on_success: cleanup_end}
      cleanup_end: {type: end}
`
	owner, store, plan := plannerRuntimeSource(t, source)
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store, failStep: "refuse"}
	component.afterStep = func() {
		if component.steps[len(component.steps)-1] == "refuse" {
			component.failStep = "cleanup_action"
		}
	}
	state := submitWorkflowFixture(t, owner, component, plan)
	results, _ := store.snapshot.Snapshot.OrchestrationResults.Value()
	compensation, _ := results["orchestration.workflow.flow"].CompensationStatus.Value()
	if state != stateFailed || compensation != stateFailed || !slices.Equal(component.steps, []string{"execute", "refuse", "cleanup_call", "cleanup_action"}) {
		t.Fatalf("nested rollback settled %q and %q after steps %v", state, compensation, component.steps)
	}
}

func compensationStartSteps(t *testing.T, store *startupStore) []string {
	t.Helper()
	histories, _ := store.snapshot.Snapshot.OrchestrationHistory.Value()
	var steps []string
	for _, row := range histories["orchestration.workflow.flow"] {
		kind, _ := row.EventType.Value()
		if kind != "compensation_workflow_started" {
			continue
		}
		raw, _ := row.StepName.Value()
		var step string
		if err := json.Unmarshal(raw, &step); err != nil {
			t.Fatal(err)
		}
		steps = append(steps, step)
	}
	return steps
}

type cancelledWorkflowCut struct {
	*startupStore

	owner     *runtimeOwner
	cancelled bool
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (store *cancelledWorkflowCut) ClaimRecord(ctx context.Context, candidate provider.OperationRecord, options provider.ClaimOptions) (provider.OperationRecord, error) {
	claim, err := store.startupStore.ClaimRecord(ctx, candidate, options)
	data := provider.OperationData(claim)
	if err != nil || store.cancelled || data.Workflow == nil || data.Workflow.Dispatch == nil {
		return claim, err
	}
	address, _ := data.Workflow.Dispatch.WorkflowAddress.Value()
	invocation, _ := data.Workflow.Dispatch.InvocationId.Value()
	settled, err := store.owner.workflowCancellationResult(store.snapshot.Snapshot, workflowCancellationCommand{address: address, invocation: invocation})
	if err != nil {
		return nil, err
	}
	if settled.applied == nil {
		return nil, workflowUnavailable()
	}
	store.snapshot = provider.SnapshotState{Snapshot: settled.applied.Snapshot, Revision: store.snapshot.Revision + 1}
	store.cancelled = true
	return claim, nil
}

func TestRuntimeWorkflowFencesCancellationAfterDispatchClaim(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, workflowTestSource)
	owner.store = &cancelledWorkflowCut{startupStore: store, owner: owner}
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store}
	state := submitWorkflowFixture(t, owner, component, plan)
	if state != "cancelled" || len(component.steps) != 0 {
		t.Fatalf("cancelled dispatch entered the backend: operation %q, steps %v", state, component.steps)
	}
	found := false
	for _, record := range store.records {
		row := provider.OperationData(record)
		if row.Workflow != nil && row.Workflow.Dispatch != nil {
			status, _ := row.Status.State.Value()
			found = status == "cancelled" && row.Workflow.Response == nil
		}
	}
	if !found {
		t.Fatal("the unused dispatch did not retain a cancellation")
	}
}

func TestRuntimeWorkflowRecordsCancellationBeforeNativeCallReturns(t *testing.T) {
	prefix, _, _ := strings.Cut(workflowTestSource, "    steps:")
	source := prefix + `    compensation: {mode: automatic, on: [cancelled]}
    steps:
      execute: {type: objective, objective: first, on_success: hold, compensate_with: cleanup}
      hold: {type: objective, objective: first, on_success: finish}
      finish: {type: end}
  cleanup:
    start: undo
    steps:
      undo: {type: objective, objective: first, on_success: undone}
      undone: {type: end}
`
	owner, store, plan := plannerRuntimeSource(t, source)
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store,
		afterStep: func() {
			if calls.Add(1) == 2 {
				close(entered)
				<-release
			}
		}}
	owner.target.components.Orchestrator = component
	actor := startupIdentity("operator")
	command := workflowFixtureCommand(t, owner, plan)
	done := make(chan error, 1)
	go func() {
		_, err := owner.Submit(t.Context(), actor, Request{Command: command})
		done <- err
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("workflow did not reach its second step: %v", err)
	case <-t.Context().Done():
		t.Fatal("workflow did not dispatch")
	}
	cancelReceipt, cancelErr := cancelInFlightWorkflow(t, owner, actor)
	if !slices.Equal(component.steps, []string{"execute", "hold"}) {
		t.Errorf("steps before cessation: %v", component.steps)
	}
	stopped, _ := store.snapshot.Snapshot.OrchestrationResults.Value()
	pending, _ := stopped["orchestration.workflow.flow"].CompensationStatus.Value()
	close(release)
	runErr := <-done
	accepted, _ := cancelReceipt.Accepted.Value()
	root := retainedWorkflowRootID(t, store)
	state, _ := store.records[root].Status().State.Value()
	results, _ := store.snapshot.Snapshot.OrchestrationResults.Value()
	compensation, _ := results["orchestration.workflow.flow"].CompensationStatus.Value()
	if cancelErr != nil || !accepted || runErr != nil || state != "cancelled" || pending != statePending || compensation != "succeeded" ||
		!slices.Equal(component.steps, []string{"execute", "hold", "undo", "undone"}) {
		t.Fatalf("cancellation %v, workflow error %v, state %q, compensation %q then %q, steps %v",
			cancelErr, runErr, state, pending, compensation, component.steps)
	}
}

func cancelInFlightWorkflow(t *testing.T, owner *runtimeOwner, actor Identity) (binding.OperationReceiptV1, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	command, err := WorkflowCancellationCommand("orchestration.workflow.flow", binding.WorkflowCancellationRequestV1{})
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return owner.Submit(ctx, actor, Request{Command: command, IdempotencyKey: "cancel-native-step"})
}

func TestRuntimeWorkflowAdoptsTwoCommittedStopsDuringOneCall(t *testing.T) {
	source := workflowTestSource + `  other:
    start: other_step
    steps:
      other_step: {type: objective, objective: first, on_success: finish}
      finish: {type: end}
`
	owner, store, plan := plannerRuntimeSource(t, source)
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store,
		afterStep: func() {
			if calls.Add(1) == 1 {
				close(entered)
				<-release
			}
		}}
	owner.target.components.Orchestrator = component
	actor := startupIdentity("operator")
	command := workflowFixtureCommand(t, owner, plan)
	done := make(chan error, 1)
	go func() {
		_, err := owner.Submit(t.Context(), actor, Request{Command: command})
		done <- err
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("workflow did not reach its first step: %v", err)
	case <-t.Context().Done():
		t.Fatal("workflow did not dispatch")
	}
	for _, address := range []string{"orchestration.workflow.flow", "orchestration.workflow.other"} {
		cancelCommand, err := WorkflowCancellationCommand(address, binding.WorkflowCancellationRequestV1{})
		if err == nil {
			_, err = owner.Submit(t.Context(), actor, Request{Command: cancelCommand, IdempotencyKey: "stop:" + address})
		}
		if err != nil {
			t.Errorf("cancellation for %s: %v", address, err)
		}
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	root := retainedWorkflowRootID(t, store)
	state, _ := store.records[root].Status().State.Value()
	if state != stateCancelled || calls.Load() != 1 {
		t.Fatalf("two committed stops settled as %q after %d calls", state, calls.Load())
	}
}

type lostWorkflowOwnerStore struct {
	*startupStore

	lost    bool
	cut     string
	step    string
	onGrant func()
}

func (store *lostWorkflowOwnerStore) LoadSnapshotState(ctx context.Context) (provider.SnapshotState, error) {
	if store.lost {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	return store.startupStore.LoadSnapshotState(ctx)
}

func (store *lostWorkflowOwnerStore) CommitTerminalOperation(ctx context.Context, input provider.TerminalCommit) (provider.SnapshotState, error) {
	if store.lost {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	data := provider.OperationData(input.Record)
	if store.cut == "install-commit" && data.Workflow != nil && data.Workflow.Kind == "checkpoint" && data.Workflow.Sequence == 1 {
		store.lost = true
		return provider.SnapshotState{}, provider.ErrConflict
	}
	out, err := store.startupStore.CommitTerminalOperation(ctx, input)
	if err == nil && store.cut == "after-response" && data.Workflow != nil && data.Workflow.Response != nil {
		step, _ := data.Workflow.Dispatch.StepName.Value()
		store.lost = store.step == "" || store.step == step
	}
	return out, err
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (store *lostWorkflowOwnerStore) ClaimRecord(ctx context.Context, candidate provider.OperationRecord, options provider.ClaimOptions) (provider.OperationRecord, error) {
	claim, err := store.startupStore.ClaimRecord(ctx, candidate, options)
	row := workflowCheckpointRecord(claim)
	if store.cut == "before-effect" && row != nil && row.Dispatch != nil {
		store.lost = true
		return nil, provider.ErrConflict
	}
	return claim, err
}

func (store *lostWorkflowOwnerStore) CommitInvocationTransition(ctx context.Context, current, next provider.OperationRecord, event provider.AuditEvent) (provider.SnapshotState, error) {
	state, err := store.startupStore.CommitInvocationTransition(ctx, current, next, event)
	if err == nil && event.Action == workflowDispatchAudit {
		if store.cut == "grant-acknowledgement" {
			store.lost = true
			return provider.SnapshotState{}, provider.ErrConflict
		}
		if store.onGrant != nil {
			store.onGrant()
		}
	}
	return state, err
}

func TestRuntimeWorkflowResumesFromRetainedCheckpoint(t *testing.T) {
	for _, fixture := range []struct {
		cut   string
		steps []string
	}{
		{"install-commit", nil}, {"before-effect", nil}, {"after-response", []string{"execute"}},
	} {
		t.Run(fixture.cut, func(t *testing.T) {
			checkWorkflowResume(t, fixture.cut, fixture.steps)
		})
	}
}

func TestRuntimeWorkflowResumesParallelChildInvocations(t *testing.T) {
	prefix, _, _ := strings.Cut(workflowTestSource, "      execute: {type: objective")
	owner, store, plan := plannerRuntimeSource(t, prefix+parallelWorkflowCalls+workflowChild)
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store}
	owner.target.components.Orchestrator = component
	owner.store = &lostWorkflowOwnerStore{startupStore: store, cut: "after-response", step: "check"}
	identity := startupIdentity("operator")
	const key = "resume-parallel-workflow"
	command := workflowFixtureCommand(t, owner, plan)
	want := parallelWorkflowCallSteps()
	if _, err := owner.Submit(t.Context(), identity, Request{Command: command, IdempotencyKey: key}); err == nil ||
		!slices.Equal(component.steps, want[:4]) {
		t.Fatalf("interrupted workflow yielded %v and steps %v", err, component.steps)
	}
	root := retainedWorkflowRootID(t, store)
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := reopenWorkflowFixture(t, owner, store)
	command = workflowFixtureCommand(t, reopened, plan)
	receipt, err := reopened.Submit(t.Context(), identity, Request{Command: command, IdempotencyKey: key})
	id, _ := receipt.OperationId.Value()
	state, _ := store.records[root].Status().State.Value()
	if err != nil || id != root || state != stateSucceeded || !slices.Equal(component.steps, want) {
		t.Fatalf("parallel resume yielded original receipt %v, state %q, steps %v, error %v", id == root, state, component.steps, err)
	}
	checkDistinctChildInvocations(t, component, store)
}

func checkWorkflowResume(t *testing.T, cut string, steps []string) {
	t.Helper()
	owner, store, plan := plannerRuntimeSource(t, workflowTestSource)
	component := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store}
	owner.target.components.Orchestrator = component
	owner.store = &lostWorkflowOwnerStore{startupStore: store, cut: cut}
	identity := startupIdentity("operator")
	command := workflowFixtureCommand(t, owner, plan)
	const key = "resume-workflow"
	if _, err := owner.Submit(t.Context(), identity, Request{Command: command, IdempotencyKey: key}); err == nil ||
		!slices.Equal(component.steps, steps) {
		t.Fatalf("interrupted workflow yielded %v and steps %v", err, component.steps)
	}
	root := retainedWorkflowRootID(t, store)
	parked := retainedUnstartedWorkflowDispatch(store)
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := reopenWorkflowFixture(t, owner, store)
	command = workflowFixtureCommand(t, reopened, plan)
	receipt, err := reopened.Submit(t.Context(), identity, Request{Command: command, IdempotencyKey: key})
	id, _ := receipt.OperationId.Value()
	state, _ := store.records[root].Status().State.Value()
	if err != nil || id != root || state != "succeeded" || !slices.Equal(component.steps, []string{"execute", "finish"}) {
		t.Fatalf("resume yielded original receipt %v, state %q, steps %v, error %v", id == root, state, component.steps, err)
	}
	if cut == "before-effect" {
		resumed := workflowCheckpointRecord(store.records[parked])
		if resumed == nil || resumed.Response == nil {
			t.Fatal("resumed workflow did not complete the original dispatch claim")
		}
	}
}

func retainedUnstartedWorkflowDispatch(store *startupStore) string {
	for id, record := range store.records {
		workflow := workflowCheckpointRecord(record)
		if workflow != nil && workflow.Dispatch != nil && workflow.DispatchStarted != nil && !*workflow.DispatchStarted {
			return id
		}
	}
	return ""
}

func TestRuntimeWorkflowDoesNotRepeatUncertainEffect(t *testing.T) {
	for _, cut := range []string{"grant-acknowledgement", "lost-response"} {
		t.Run(cut, func(t *testing.T) { checkWorkflowUncertainty(t, cut) })
	}
}

func checkWorkflowUncertainty(t *testing.T, cut string) {
	t.Helper()
	owner, store, plan := plannerRuntimeSource(t, workflowTestSource)
	lostResponse := cut == "lost-response"
	component := &workflowTestOrchestrator{
		Orchestrator: owner.target.components.Orchestrator, store: store, lostResponse: lostResponse, requireGrant: true,
	}
	owner.store = &lostWorkflowOwnerStore{startupStore: store, cut: cut}
	owner.target.components.Orchestrator = component
	identity := startupIdentity("operator")
	const key = "resume-uncertain-workflow"
	command := workflowFixtureCommand(t, owner, plan)
	_, err := owner.Submit(t.Context(), identity, Request{Command: command, IdempotencyKey: key})
	if (err == nil) != lostResponse {
		t.Fatalf("unexpected result at %s: %v", cut, err)
	}
	root := retainedWorkflowRootID(t, store)
	first := store.records[root].Receipt()
	wantSteps := []string(nil)
	if lostResponse {
		wantSteps = []string{"execute"}
	}
	if closeErr := owner.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	reopened := reopenWorkflowFixture(t, owner, store)
	command = workflowFixtureCommand(t, reopened, plan)
	replay, err := reopened.Submit(t.Context(), identity, Request{Command: command, IdempotencyKey: key})
	state, _ := store.records[root].Status().State.Value()
	if err != nil || !sameCarrier(first, replay) || state != "indeterminate" || !slices.Equal(component.steps, wantSteps) {
		t.Fatalf("uncertain workflow replay yielded %q, steps %v, %v", state, component.steps, err)
	}
}

func reopenWorkflowFixture(t *testing.T, owner *runtimeOwner, store *startupStore) *runtimeOwner {
	t.Helper()
	reopened, err := newRuntimeOwner(t.Context(), owner.target, Options{
		Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(); err != nil {
			t.Error(err)
		}
	})
	return reopened
}

func retainedWorkflowRootID(t *testing.T, store *startupStore) string {
	t.Helper()
	for id, record := range store.records {
		state := provider.OperationData(record).Workflow
		if state != nil && state.Kind == workflowRootKind {
			return id
		}
	}
	t.Fatal("workflow has no retained root")
	return ""
}

func TestRuntimeWorkflowCancellationStopsBeforeNextStep(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, workflowTestSource)
	backend := &workflowTestOrchestrator{Orchestrator: owner.target.components.Orchestrator, store: store}
	owner.target.components.Orchestrator = backend
	const invocationID = "workflow-test-invocation"
	entry, invocation := installRunningTestWorkflow(t, owner, store, plan, invocationID)
	before := store.snapshot
	checkWorkflowEntryLifecycle(t, before.Snapshot, entry)
	var input binding.WorkflowCancellationRequestV1
	if updateErr := setField(&input.RunId, "different-invocation"); updateErr != nil {
		t.Fatal(updateErr)
	}
	identity := startupIdentity("operator")
	command, err := WorkflowCancellationCommand(entry.Address, input)
	if err != nil {
		t.Fatal(err)
	}
	request := Request{Command: command, IdempotencyKey: "cancel-workflow"}
	if _, submitErr := owner.Submit(t.Context(), identity, request); submitErr == nil || !sameWire(store.snapshot, before) {
		t.Fatal("cancellation of a different invocation changed the snapshot")
	}
	if updateErr := setField(&input.RunId, invocationID); updateErr != nil {
		t.Fatal(updateErr)
	}
	request.Command, err = WorkflowCancellationCommand(entry.Address, input)
	if err != nil {
		t.Fatal(err)
	}
	stale := request
	stale.BaseSnapshot = new(plan.Context().Snapshot)
	if _, submitErr := owner.Submit(t.Context(), identity, stale); !errors.Is(submitErr, provider.ErrStaleBaseSnapshot) ||
		len(store.records) != 0 || !sameWire(store.snapshot, before) {
		t.Fatalf("cancellation with an old predecessor changed the run: %v", submitErr)
	}
	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	stored := store.snapshot
	driver := workflowDriver{owner: owner, state: before}
	if stepErr := driver.stepAtBoundary(t.Context(), "workflow-root", entry, &workflowLocation{branch: invocation.ID, step: entry.Start}, &invocation, testStartupClock()); stepErr != nil {
		t.Fatal(stepErr)
	}
	id, _ := receipt.OperationId.Value()
	state, _ := store.records[id].Status().State.Value()
	history, _ := stored.Snapshot.OrchestrationHistory.Value()
	if state != "succeeded" || invocation.Status != "cancelled" || len(history[entry.Address]) != 2 || len(backend.steps) != 0 || stored.Revision != before.Revision+1 {
		t.Fatalf("operation %q, workflow %q, dispatched %v, revision %d", state, invocation.Status, backend.steps, stored.Revision)
	}
	replay, err := owner.Submit(t.Context(), identity, request)
	if err != nil || !sameCarrier(replay, receipt) || !sameWire(store.snapshot, stored) {
		t.Fatalf("cancellation retry changed the committed result: %v", err)
	}
	checkWorkflowCancellationAfterTerminal(t, owner, store, identity, request, stored)
}

type retryLookupBarrierStore struct {
	*startupStore

	looked chan struct{}
}

//nolint:ireturn // The store interface uses a provider-owned record.
func (s retryLookupBarrierStore) FindByIdempotency(ctx context.Context, key string, scope *provider.OperationAdmissionContext) (provider.OperationRecord, error) {
	record, err := s.startupStore.FindByIdempotency(ctx, key, scope)
	s.looked <- struct{}{}
	return record, err
}

func TestRuntimeConcurrentWorkflowCancellationReplaysAfterRevisionAdvances(t *testing.T) {
	owner, store, plan := plannerRuntimeSource(t, workflowTestSource)
	const invocation = "workflow-cancellation-replay"
	entry, _ := installRunningTestWorkflow(t, owner, store, plan, invocation)
	var input binding.WorkflowCancellationRequestV1
	if err := setField(&input.RunId, invocation); err != nil {
		t.Fatal(err)
	}
	command, err := WorkflowCancellationCommand(entry.Address, input)
	if err != nil {
		t.Fatal(err)
	}
	before := store.snapshot
	request := Request{Command: command, IdempotencyKey: "concurrent-cancellation", BaseSnapshot: &before.Snapshot}
	if err := owner.enterWorkflowBoundary(t.Context()); err != nil {
		t.Fatal(err)
	}
	first, second := submitAfterBothRetryLookups(t, owner, store, owner.leaveWorkflowBoundary, func(ctx context.Context) (binding.OperationReceiptV1, error) {
		return owner.Submit(ctx, startupIdentity("operator"), request)
	})
	if !sameWire(first, second) || store.snapshot.Revision != before.Revision+1 || len(store.records) != 1 || len(store.events) != 1 {
		t.Fatal("concurrent cancellation did not retain one receipt, audit, and snapshot")
	}
}

func submitAfterBothRetryLookups(t *testing.T, owner *runtimeOwner, store *startupStore, openBoundary func(),
	submit func(context.Context) (binding.OperationReceiptV1, error)) (binding.OperationReceiptV1, binding.OperationReceiptV1) {
	t.Helper()
	release := sync.OnceFunc(openBoundary)
	defer release()
	looked := make(chan struct{}, 2)
	owner.store = retryLookupBarrierStore{startupStore: store, looked: looked}
	type result struct {
		receipt binding.OperationReceiptV1
		err     error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			receipt, err := submit(t.Context())
			results <- result{receipt, err}
		}()
	}
	for range 2 {
		select {
		case <-looked:
		case <-time.After(5 * time.Second):
			t.Fatal("both callers did not check the retry key before admission")
		}
	}
	release()
	first, second := <-results, <-results
	if first.err != nil || second.err != nil {
		t.Fatalf("exact retry was blocked after the first commit: %v, %v", first.err, second.err)
	}
	return first.receipt, second.receipt
}

func checkWorkflowEntryLifecycle(t *testing.T, baseline binding.RuntimeSnapshotV1, entry workflowEntry) {
	t.Helper()
	entry.Action = actionUnchanged
	next, changed, err := installWorkflowEntries(baseline, []workflowEntry{entry})
	if err != nil || len(changed) != 0 || !sameWire(next, baseline) {
		t.Fatalf("unchanged workflow rewrote its retained state: %v", err)
	}
	entry.Action = actionDelete
	next, changed, err = installWorkflowEntries(baseline, []workflowEntry{entry})
	if err != nil || !slices.Equal(changed, []string{entry.Address}) {
		t.Fatalf("workflow deletion retained changes %v: %v", changed, err)
	}
	entries, _ := next.Entries.Value()
	results, _ := next.OrchestrationResults.Value()
	histories, _ := next.OrchestrationHistory.Value()
	prior, _ := baseline.OrchestrationHistory.Value()
	if _, remains := results[entry.Address]; remains || entries[entry.Address] != nil ||
		len(histories[entry.Address]) != 0 || len(prior[entry.Address]) != 1 {
		t.Fatal("workflow deletion did not isolate its inventory, result and history changes")
	}
}

func checkWorkflowCancellationAfterTerminal(t *testing.T, owner *runtimeOwner, store *startupStore, actor Identity,
	request Request, terminal provider.SnapshotState) {
	t.Helper()
	request.IdempotencyKey = "cancel-already-terminal"
	receipt, err := owner.Submit(t.Context(), actor, request)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	state, _ := store.records[id].Status().State.Value()
	if state != stateSucceeded || !sameWire(store.snapshot, terminal) {
		t.Fatalf("cancelling an already terminal workflow changed its result: %q", state)
	}
}

func installRunningTestWorkflow(t *testing.T, owner *runtimeOwner, store *startupStore, plan planning.ExecutionPlan, invocationID string) (workflowEntry, workflowInvocation) {
	t.Helper()
	program, err := owner.workflowProgram(plan.Orchestration())
	if err != nil || program == nil || len(program.entries) != 1 {
		t.Fatalf("compiled workflow unavailable: %v", err)
	}
	entry := program.entries[0]
	installed, _, err := installWorkflowEntries(store.snapshot.Snapshot, program.entries)
	if err != nil {
		t.Fatal(err)
	}
	stamp := referenceTimestamp(testStartupClock())
	invocation := workflowInvocation{Status: "running", ID: invocationID, Started: stamp, Updated: stamp,
		SchemaVersion: "workflow-step-state/v1", Compensation: "not_required", Steps: map[string]workflowStepState{"execute": {Lifecycle: "pending"}}}
	working, err := renderWorkflow(installed, entry.Address, invocation, []any{workflowEvent(invocation, "workflow_started", "runtime", nil, nil)})
	if err != nil {
		t.Fatal(err)
	}
	store.snapshot.Snapshot = working
	return entry, invocation
}
