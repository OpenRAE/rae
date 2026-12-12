package control

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	toolAffordance = "participant.behavior-specification.participant-behavior.tool-affordance.portal-client"
	toolAction     = "participant.action-contract.probe-customer-portal-login"
	toolBoundary   = "participant.observation-boundary.participant-view"
	toolTarget     = "provision.node.customer-portal.service.http"
)

// toolNative hosts tool actions inside each outer invocation. The script
// runs through the attached port while the outer call waits.
type toolNative struct {
	*concurrentNative

	script    func(t testing.TB, port backend.InvocationToolActionPort)
	attach    func(port backend.InvocationToolActionPort) error
	outerErr  error
	attached  []backend.InvocationToolActionPort
	portsByID map[string]backend.InvocationToolActionPort
}

func (n *toolNative) AttachInvocationToolActions(_ context.Context, port backend.InvocationToolActionPort) error {
	n.mu.Lock()
	n.attached = append(n.attached, port)
	n.portsByID[port.Identity().InvocationActionInstanceID] = port
	n.mu.Unlock()
	if n.attach != nil {
		return n.attach(port)
	}
	return nil
}

func (n *toolNative) run(_ context.Context, request runtimecontract.ParticipantActionRequest) {
	input, _ := runtimecontract.ParticipantActionInputFor(request)
	n.mu.Lock()
	port := n.portsByID[input.ActionInstanceID]
	n.mu.Unlock()
	if port != nil && n.script != nil {
		n.script(n.t, port)
	}
}

func (n *toolNative) AdmitAutonomousAction(ctx context.Context, request runtimecontract.ParticipantActionRequest, before binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionApplyResult, error) {
	n.run(ctx, request)
	if n.outerErr != nil {
		return runtimecontract.ParticipantActionApplyResult{}, n.outerErr
	}
	result, err := n.concurrentNative.AdmitAutonomousAction(ctx, request, before)
	if n.mutate != nil {
		n.mutate(0, &result)
	}
	return result, err
}

// AdmitActionsConcurrently runs each peer's script in order. The test store
// has no lock, so the ports do not write to it at the same time.
func (n *toolNative) AdmitActionsConcurrently(ctx context.Context, requests []runtimecontract.ParticipantActionRequest, before binding.RuntimeSnapshotV1, concurrency int) ([]runtimecontract.ParticipantActionApplyResult, error) {
	for _, request := range requests {
		n.run(ctx, request)
	}
	return n.concurrentNative.AdmitActionsConcurrently(ctx, requests, before, concurrency)
}

type toolRig struct {
	owner  *runtimeOwner
	native *toolNative
	store  *startupStore
}

// newToolRig installs a tool-hosting model with the backend's tool-action claim.
func newToolRig(t *testing.T, source string, claim map[string]any) *toolRig {
	t.Helper()
	owner, store := emptyOwner(t)
	owner.scheduling = schedulingOwnerForSource(t, source).scheduling
	component, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = component
	raw, err := os.ReadFile("testdata/scheduling-initialization.json")
	if err != nil {
		t.Fatal(err)
	}
	var initial struct {
		Before binding.RuntimeSnapshotV1 `json:"before"`
	}
	if err = json.Unmarshal(raw, &initial); err != nil {
		t.Fatal(err)
	}
	started, err := owner.initializeScheduling(t.Context(), initial.Before)
	if err != nil || !started.Success {
		t.Fatalf("initialize=%v,%v", started.Diagnostics, err)
	}
	native := &toolNative{concurrentNative: &concurrentNative{t: t, owner: owner, reference: schedulingReferenceFixture(t, owner).reference}, portsByID: map[string]backend.InvocationToolActionPort{}}
	owner.target.components.Participant = native
	store.snapshot.Snapshot = started.Snapshot
	// The manifest offers the policy's compiled execution bindings.
	policy, err := transportObject(owner.scheduling.policies[0].raw)
	if err != nil {
		t.Fatal(err)
	}
	updateParticipantRuntime(t, owner, func(runtime map[string]any) {
		runtime["execution_bindings"] = policy["execution_bindings"]
		if claim != nil {
			runtime["invocation_tool_actions"] = claim
		}
	})
	return &toolRig{owner: owner, native: native, store: store}
}

func toolClaim(maxActions, maxConcurrent int) map[string]any {
	return map[string]any{"semantic_versions": []string{toolSemantics}, "max_tool_actions_per_invocation": maxActions, "max_concurrent_tool_actions_per_invocation": maxConcurrent}
}

func updateParticipantRuntime(t *testing.T, owner *runtimeOwner, change func(map[string]any)) {
	t.Helper()
	capabilities, _ := owner.target.manifest.Capabilities.Value()
	runtime := map[string]any{}
	if raw, _ := capabilities.ParticipantRuntime.Value(); len(raw) > 0 {
		if err := json.Unmarshal(raw, &runtime); err != nil {
			t.Fatal(err)
		}
	}
	change(runtime)
	if err := setField(&capabilities.ParticipantRuntime, runtime); err != nil {
		t.Fatal(err)
	}
	if err := setField(&owner.target.manifest.Capabilities, capabilities); err != nil {
		t.Fatal(err)
	}
}

func (r *toolRig) apply(t *testing.T, key string) (binding.OperationReceiptV1, error) {
	t.Helper()
	return r.applyIn(t.Context(), key)
}

func (r *toolRig) applyIn(ctx context.Context, key string) (binding.OperationReceiptV1, error) {
	return r.owner.ApplyScheduling(ctx, startupIdentity("operator"), SchedulingRequest{Action: "run-due", IdempotencyKey: key})
}

func (r *toolRig) diagnostics(tb testing.TB) []string {
	tb.Helper()
	codes := []string{}
	for _, record := range r.store.records {
		data := provider.OperationData(record)
		var result struct {
			Diagnostics []struct {
				Code string `json:"code"`
			} `json:"diagnostics"`
		}
		if err := encodeTo(data.Status, &result); err != nil {
			tb.Fatal(err)
		}
		for _, finding := range result.Diagnostics {
			codes = append(codes, finding.Code)
		}
	}
	return codes
}

// toolRecords returns the hosted tool-action records by state.
func (r *toolRig) toolRecords() map[string][]provider.OperationRecord {
	found := map[string][]provider.OperationRecord{}
	for _, record := range r.store.records {
		if strings.Contains(string(provider.OperationData(record).ParticipantResult), toolActionContract) {
			state, _ := record.Status().State.Value()
			found[string(state)] = append(found[string(state)], record)
		}
	}
	return found
}

func (r *toolRig) events(t *testing.T, participant string) []map[string]any {
	t.Helper()
	histories, _ := r.store.snapshot.Snapshot.ParticipantBehaviorHistory.Value()
	events := []map[string]any{}
	for _, event := range histories[participant] {
		document, err := transportObject(event)
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, document)
	}
	return events
}

func toolRequest(port backend.InvocationToolActionPort, call string) runtimecontract.ToolActionRequest {
	identity := port.Identity()
	return runtimecontract.ToolActionRequest{
		ToolCallID: call, InvocationActionInstanceID: identity.InvocationActionInstanceID, ParticipantAddress: identity.ParticipantAddress, EpisodeID: identity.EpisodeID,
		ParticipantImplementationRef: identity.ParticipantImplementationRef, ToolAffordanceAddress: toolAffordance, ActionContractAddress: toolAction,
		ObservationBoundaryAddress: toolBoundary, TargetAddresses: []string{toolTarget}, ExecutionScopeRef: identity.ExecutionScopeRef, ExecutionGeneration: identity.ExecutionGeneration,
	}
}

//nolint:ireturn // The admitted fragment type is sealed.
func toolOutcome(tb testing.TB, port backend.InvocationToolActionPort, action, status string) admission.Fragment {
	tb.Helper()
	identity := port.Identity()
	document := map[string]any{"status": status, "participant_address": identity.ParticipantAddress, "episode_id": identity.EpisodeID, "action_instance_id": action, "action_contract_address": toolAction, "observation_point": identity.ObservationPoint, "observations": []string{"portal answered the tool call"}}
	wire, err := transportObject(document)
	if err != nil {
		tb.Fatal(err)
	}
	outcome, err := admission.AdmitFragment(requireType[*toolPort](tb, port).owner.validator, admission.ParticipantActionResult, wire, snapshotLimits())
	if err != nil {
		tb.Fatal(err)
	}
	return outcome
}

func admitTool(tb testing.TB, port backend.InvocationToolActionPort, call string) string {
	tb.Helper()
	decision, err := port.Admit(context.Background(), toolRequest(port, call))
	if err != nil || !decision.Admitted {
		tb.Fatalf("admit=%+v err=%v refusal=%v", decision, err, refusalOf(decision.Refusal))
	}
	return *decision.ActionInstanceID
}

func refusalOf(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// callTool admits, dispatches, and completes the first tool call of the outer invocation.
func callTool(tb testing.TB, port backend.InvocationToolActionPort) string {
	tb.Helper()
	action := admitTool(tb, port, "call-1")
	if receipt, err := port.Dispatch(context.Background(), action); err != nil || !receipt.Accepted {
		tb.Fatalf("dispatch=%+v %v %s", receipt, err, refusalOf(receipt.Refusal))
	}
	if receipt, err := port.Complete(context.Background(), action, toolOutcome(tb, port, action, "succeeded")); err != nil || !receipt.Accepted {
		tb.Fatalf("complete=%+v %v %s", receipt, err, refusalOf(receipt.Refusal))
	}
	return action
}

func eventTypes(events []map[string]any) []string {
	types := []string{}
	for _, event := range events {
		types = append(types, textOf(event["event_type"]))
	}
	return types
}

func toolContext(event map[string]any) map[string]any {
	context, _ := event["invocation_tool_context"].(map[string]any)
	return context
}

// Python: test_tool_action_commits_its_own_triple_before_the_outer_triple.
func TestToolActionCommitsItsTripleBeforeTheOuterTriple(t *testing.T) {
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", toolClaim(4, 2))
	var issued []string
	rig.native.script = func(tb testing.TB, port backend.InvocationToolActionPort) {
		tb.Helper()
		issued = append(issued, callTool(tb, port))
	}
	if _, err := rig.apply(t, "tool-pass"); err != nil {
		t.Fatal(err)
	}
	events := rig.events(t, participantA)
	if len(issued) != 1 || len(events) != 6 {
		t.Fatalf("issued=%v events=%d", issued, len(events))
	}
	want := []string{"action_attempted", "state_transition_recorded", "observation_emitted"}
	if !slices.Equal(eventTypes(events), slices.Concat(want, want)) {
		t.Fatalf("types=%v", eventTypes(events))
	}
	requireToolTriple(t, events, issued[0])
	if result := requireType[map[string]any](t, events[2]["action_result"]); result["status"] != "succeeded" || events[2]["observation_status"] != "terminal" {
		t.Fatalf("observation=%v", events[2])
	}
	if !rig.native.attached[0].Closed() {
		t.Fatal("port stayed open after the pass")
	}
	succeeded := rig.toolRecords()[stateSucceeded]
	if len(succeeded) != 1 {
		t.Fatalf("tool records=%v", rig.toolRecords())
	}
	parent := *succeeded[0].AdmissionContext().ParentOperationID
	if kind := rig.store.records[parent].AdmissionContext().OperationKind; kind != compositionPhaseKind {
		t.Fatalf("parent kind=%s", kind)
	}
}

// requireToolTriple requires the first triple to carry the tool context of
// the issued action and the outer triple to carry none.
func requireToolTriple(t *testing.T, events []map[string]any, issued string) {
	t.Helper()
	outer := events[3]["action_instance_id"]
	for i, event := range events[3:] {
		if toolContext(event) != nil {
			t.Fatalf("outer event %d carries a tool context", i)
		}
	}
	for i, event := range events[:3] {
		context := toolContext(event)
		if event["action_instance_id"] != issued || context["invocation_action_instance_id"] != outer || context["tool_call_id"] != "call-1" ||
			context["settlement"] != toolCompleted || context["admission_ordinal"] != json.Number("0") || context["execution_scope_ref"] != concurrentPolicy ||
			context["semantics"] != toolSemantics || context["tool_affordance_address"] != toolAffordance {
			t.Fatalf("event %d=%v", i, event)
		}
	}
}

// Python: test_tool_admission_progresses_from_another_thread_while_outer_waits.
func TestToolAdmissionProgressesFromAnotherGoroutine(t *testing.T) {
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", toolClaim(4, 2))
	finished := false
	rig.native.script = func(tb testing.TB, port backend.InvocationToolActionPort) {
		tb.Helper()
		var wait sync.WaitGroup
		wait.Go(func() { callTool(tb, port); finished = true })
		wait.Wait()
	}
	if _, err := rig.apply(t, "tool-goroutine"); err != nil {
		t.Fatal(err)
	}
	if !finished || len(rig.events(t, participantA)) != 6 {
		t.Fatalf("finished=%v events=%d", finished, len(rig.events(t, participantA)))
	}
}

// Python: test_undispatched_tool_is_withheld_and_dispatched_tool_without_outcome_is_indeterminate.
func TestUndispatchedToolIsWithheldAndUnfinishedToolIsIndeterminate(t *testing.T) {
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", toolClaim(4, 2))
	rig.native.script = func(tb testing.TB, port backend.InvocationToolActionPort) {
		tb.Helper()
		admitTool(tb, port, "never-dispatched")
		started := admitTool(tb, port, "never-completed")
		if receipt, _ := port.Dispatch(context.Background(), started); !receipt.Accepted {
			tb.Fatal("dispatch refused")
		}
	}
	if _, err := rig.apply(t, "tool-closure"); err != nil {
		t.Fatal(err)
	}
	events := rig.events(t, participantA)
	if len(events) != 9 {
		t.Fatalf("events=%d", len(events))
	}
	withheld, unknown := events[2], events[5]
	if requireType[map[string]any](t, withheld["action_result"])["status"] != "withheld" || toolContext(withheld)["settlement"] != toolWithheld {
		t.Fatalf("withheld=%v", withheld)
	}
	if requireType[map[string]any](t, unknown["action_result"])["status"] != "unknown" || unknown["observation_status"] != "orphaned_action" || toolContext(unknown)["settlement"] != toolIndeterminate {
		t.Fatalf("unknown=%v", unknown)
	}
	if toolContext(events[6]) != nil || peerState(t, rig.store.snapshot.Snapshot, participantA).Lifecycle != stateFailed {
		t.Fatal("outer history or scheduler state is wrong")
	}
	if !slices.Contains(rig.diagnostics(t), "runtime.participant-invocation-tool-action-indeterminate") {
		t.Fatalf("diagnostics=%v", rig.diagnostics(t))
	}
	records := rig.toolRecords()
	if len(records[stateCancelled]) != 1 || len(records[stateIndeterminate]) != 1 {
		t.Fatalf("records=%v", records)
	}
}

// Python: test_reported_unknown_effects_are_retained_and_never_replayed.
func TestReportedUnknownEffectsAreRetained(t *testing.T) {
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", toolClaim(4, 2))
	rig.native.script = reportUnknownTwice
	if _, err := rig.apply(t, "tool-unknown"); err != nil {
		t.Fatal(err)
	}
	result := requireType[map[string]any](t, rig.events(t, participantA)[2]["action_result"])
	if result["status"] != "unknown" || result["failure_class"] != "timeout" || len(rig.native.serial) != 1 {
		t.Fatalf("result=%v serial=%v", result, rig.native.serial)
	}
	if state := peerState(t, rig.store.snapshot.Snapshot, participantA); state.Lifecycle != stateFailed {
		t.Fatalf("state=%+v", state)
	}
}

// reportUnknownTwice reports the same unknown effect twice and requires every
// changed settlement and a new admission to be refused.
func reportUnknownTwice(tb testing.TB, port backend.InvocationToolActionPort) {
	tb.Helper()
	action := admitTool(tb, port, "call-1")
	_, _ = port.Dispatch(context.Background(), action)
	for range 2 {
		receipt, _ := port.ReportUnknown(context.Background(), action, "timeout")
		if !receipt.Accepted || refusalOf(receipt.Settlement) != toolIndeterminate {
			tb.Fatalf("unknown=%+v", receipt)
		}
	}
	if receipt, _ := port.ReportUnknown(context.Background(), action, "interrupted"); refusalOf(receipt.Refusal) != refuseOutcomeConflict {
		tb.Fatalf("changed class=%+v", receipt)
	}
	if receipt, _ := port.Complete(context.Background(), action, toolOutcome(tb, port, action, "succeeded")); refusalOf(receipt.Refusal) != refuseOutcomeConflict {
		tb.Fatalf("complete=%+v", receipt)
	}
	if decision, _ := port.Admit(context.Background(), toolRequest(port, "call-2")); refusalOf(decision.Refusal) != refuseUnresolved {
		tb.Fatalf("admit after unknown=%+v", decision)
	}
}

// Python: test_outer_protocol_failure_keeps_tool_history_and_consumes_the_attempt.
func TestOuterProtocolFailureKeepsToolHistory(t *testing.T) {
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", toolClaim(4, 2))
	rig.native.script = func(tb testing.TB, port backend.InvocationToolActionPort) {
		tb.Helper()
		callTool(tb, port)
	}
	rig.native.mutate = func(_ int, result *runtimecontract.ParticipantActionApplyResult) { result.ActionResult = nil }
	if _, err := rig.apply(t, "tool-protocol"); err != nil {
		t.Fatal(err)
	}
	events := rig.events(t, participantA)
	if len(events) != 3 || toolContext(events[2])["settlement"] != toolCompleted {
		t.Fatalf("events=%v", events)
	}
	if !slices.Contains(rig.diagnostics(t), "runtime.participant-autonomous-action-protocol-invalid") {
		t.Fatalf("diagnostics=%v", rig.diagnostics(t))
	}
	if state := peerState(t, rig.store.snapshot.Snapshot, participantA); state.Lifecycle != stateFailed {
		t.Fatalf("state=%+v", state)
	}
}

// Python: test_raised_outer_invocation_keeps_tool_history_and_cannot_be_replayed.
func TestRaisedOuterInvocationKeepsToolHistory(t *testing.T) {
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", toolClaim(4, 2))
	rig.native.script = func(tb testing.TB, port backend.InvocationToolActionPort) {
		tb.Helper()
		callTool(tb, port)
	}
	rig.native.outerErr = errors.New("outer failed")
	if _, err := rig.apply(t, "tool-raised"); err != nil {
		t.Fatal(err)
	}
	events := rig.events(t, participantA)
	if len(events) != 3 || !slices.Contains(rig.diagnostics(t), "runtime.participant-invocation-indeterminate") {
		t.Fatalf("events=%d diagnostics=%v", len(events), rig.diagnostics(t))
	}
	if !slices.Contains(scheduledChildren(t, rig.store), stateIndeterminate) {
		t.Fatalf("children=%v", scheduledChildren(t, rig.store))
	}
	if _, err := rig.apply(t, "tool-raised-again"); err == nil {
		t.Fatal("a new pass was admitted over unknown outer effects")
	}
	if len(rig.native.serial) != 0 {
		t.Fatal("the raised outer action was dispatched again")
	}
}

// Python: test_backend_without_claim_receives_no_port_and_runs_ordinary_actions.
func TestBackendWithoutClaimReceivesNoPort(t *testing.T) {
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", nil)
	if _, err := rig.apply(t, "no-claim"); err != nil {
		t.Fatal(err)
	}
	if len(rig.native.attached) != 0 || len(rig.native.serial) != 1 || len(rig.events(t, participantA)) != 3 {
		t.Fatalf("attached=%d serial=%v", len(rig.native.attached), rig.native.serial)
	}
}

// Python: test_failed_attachment_dispatches_nothing (serial).
func TestFailedAttachmentDispatchesNothing(t *testing.T) {
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", toolClaim(4, 2))
	before := rig.store.snapshot.Snapshot
	rig.native.attach = func(backend.InvocationToolActionPort) error { return errors.New("attach failed") }
	if _, err := rig.apply(t, "attach-failed"); err != nil {
		t.Fatal(err)
	}
	if len(rig.native.serial) != 0 || !rig.native.attached[0].Closed() || len(scheduledChildren(t, rig.store)) != 0 {
		t.Fatalf("serial=%v children=%v", rig.native.serial, scheduledChildren(t, rig.store))
	}
	if !slices.Contains(rig.diagnostics(t), "runtime.participant-invocation-tool-attach-failed") {
		t.Fatalf("diagnostics=%v", rig.diagnostics(t))
	}
	states, _ := rig.store.snapshot.Snapshot.ParticipantExecutionServices.Value()
	prior, _ := before.ParticipantExecutionServices.Value()
	if !sameWire(states, prior) {
		t.Fatal("the failed attachment kept a reservation")
	}
}

// Python: test_port_is_inactive_while_the_backend_attaches_it and
// test_completion_after_outer_settlement_is_refused_as_stale.
func TestPortIsOpenOnlyDuringTheOuterCall(t *testing.T) {
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", toolClaim(4, 2))
	rig.native.attach = func(port backend.InvocationToolActionPort) error {
		if decision, _ := port.Admit(context.Background(), toolRequest(port, "early")); refusalOf(decision.Refusal) != refuseInactive {
			t.Errorf("attach admit=%+v", decision)
		}
		return nil
	}
	if _, err := rig.apply(t, "inactive"); err != nil {
		t.Fatal(err)
	}
	port := rig.native.attached[0]
	if decision, _ := port.Admit(context.Background(), toolRequest(port, "late")); refusalOf(decision.Refusal) != refuseClosed {
		t.Fatalf("late admit=%+v", decision)
	}
	if receipt, _ := port.Complete(context.Background(), "unknown", nil); refusalOf(receipt.Refusal) != refuseClosed {
		t.Fatalf("late complete=%+v", receipt)
	}
}

// Python: test_replay_conflict_limits_and_state_refusals.
func TestToolReplayConflictLimitsAndStateRefusals(t *testing.T) {
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", toolClaim(2, 1))
	rig.native.script = exerciseToolRefusals
	if _, err := rig.apply(t, "tool-refusals"); err != nil {
		t.Fatal(err)
	}
	if records := rig.toolRecords(); len(records[stateSucceeded]) != 1 || len(records[stateCancelled]) != 1 {
		t.Fatalf("records=%v", records)
	}
}

// exerciseToolRefusals drives replay, conflict, limit and state refusals on
// two tool actions, then settles one and cancels the other.
func exerciseToolRefusals(tb testing.TB, port backend.InvocationToolActionPort) {
	tb.Helper()
	ctx := context.Background()
	first := admitTool(tb, port, "call-1")
	if again := admitTool(tb, port, "call-1"); again != first {
		tb.Error("replay changed the action identity")
	}
	changed := toolRequest(port, "call-1")
	changed.TargetAddresses = []string{toolTarget, "provision.node.wazuh-manager"}
	expectDecision(tb, port, changed, refuseRequestConflict)
	expectReceipt(tb, "complete before dispatch", first, refuseStateConflict)(port.Complete(ctx, first, toolOutcome(tb, port, first, "succeeded")))
	expectReceipt(tb, "unknown before dispatch", first, refuseStateConflict)(port.ReportUnknown(ctx, first, "timeout"))
	expectReceipt(tb, "unknown action", "missing", refuseActionUnknown)(port.Dispatch(ctx, "missing"))
	second := admitTool(tb, port, "call-2")
	expectDecision(tb, port, toolRequest(port, "call-3"), refuseAdmissionLimit)
	if receipt, _ := port.Dispatch(ctx, first); !receipt.Accepted {
		tb.Error("first dispatch refused")
	}
	expectReceipt(tb, "second dispatch", second, refuseConcurrencyLimit)(port.Dispatch(ctx, second))
	expectReceipt(tb, "redispatch", first, refuseStateConflict)(port.Dispatch(ctx, first))
	expectReceipt(tb, "bad class", first, refuseOutcomeInvalid)(port.ReportUnknown(ctx, first, "boom"))
	expectReceipt(tb, "foreign outcome", first, refuseOutcomeInvalid)(port.Complete(ctx, first, toolOutcome(tb, port, second, "succeeded")))
	expectReceipt(tb, "running outcome", first, refuseOutcomeInvalid)(port.Complete(ctx, first, toolOutcome(tb, port, first, "unknown")))
	outcome := toolOutcome(tb, port, first, "succeeded")
	if receipt, _ := port.Complete(ctx, first, outcome); !receipt.Accepted {
		tb.Error("completion refused")
	}
	if receipt, _ := port.Complete(ctx, first, outcome); !receipt.Accepted || refusalOf(receipt.Settlement) != toolCompleted {
		tb.Error("identical completion replay refused")
	}
	expectReceipt(tb, "changed completion", first, refuseOutcomeConflict)(port.Complete(ctx, first, toolOutcome(tb, port, first, "failed")))
	expectReceipt(tb, "cancel settled", first, refuseStateConflict)(port.Cancel(ctx, first))
	if receipt, _ := port.Cancel(ctx, second); !receipt.Accepted || refusalOf(receipt.Settlement) != toolWithheld {
		tb.Errorf("cancel=%+v", receipt)
	}
	if receipt, _ := port.Cancel(ctx, second); !receipt.Accepted {
		tb.Error("cancel replay refused")
	}
}

func expectDecision(tb testing.TB, port backend.InvocationToolActionPort, request runtimecontract.ToolActionRequest, refusal string) {
	tb.Helper()
	decision, err := port.Admit(context.Background(), request)
	if err != nil || decision.Admitted || refusalOf(decision.Refusal) != refusal || decision.ActionInstanceID != nil {
		tb.Errorf("%s: decision=%+v refusal=%s err=%v", request.ToolCallID, decision, refusalOf(decision.Refusal), err)
	}
}

func expectReceipt(tb testing.TB, name, action, refusal string) func(runtimecontract.ToolActionReceipt, error) {
	tb.Helper()
	return func(receipt runtimecontract.ToolActionReceipt, err error) {
		tb.Helper()
		if err != nil || receipt.Accepted || receipt.ActionInstanceID != action || refusalOf(receipt.Refusal) != refusal {
			tb.Errorf("%s: receipt=%+v refusal=%s err=%v", name, receipt, refusalOf(receipt.Refusal), err)
		}
	}
}

// Python: test_tool_action_requires_one_exact_manifest_execution_offer,
// test_unsupported_compositions_refuse_before_effects and the binding refusals.
func TestToolBindingRefusalsCauseNoEffect(t *testing.T) {
	cases := map[string]struct {
		change  func(*runtimecontract.ToolActionRequest)
		setup   func(*testing.T, *toolRig)
		stop    bool
		refusal string
	}{
		"mismatch":        {change: func(r *runtimecontract.ToolActionRequest) { r.EpisodeID = "other" }, refusal: refuseMismatch},
		"binding unknown": {change: func(r *runtimecontract.ToolActionRequest) { r.ToolAffordanceAddress = "other" }, refusal: refuseBindingUnknown},
		"boundary unbound": {change: func(r *runtimecontract.ToolActionRequest) {
			r.ObservationBoundaryAddress = "participant.observation-boundary.other"
		}, refusal: refuseBoundaryUnbound},
		"target unbound": {change: func(r *runtimecontract.ToolActionRequest) { r.TargetAddresses = []string{"provision.node.other"} }, refusal: refuseTargetUnbound},
		"offer missing": {setup: func(t *testing.T, rig *toolRig) {
			t.Helper()
			updateParticipantRuntime(t, rig.owner, func(runtime map[string]any) {
				for _, offer := range requireType[[]any](t, runtime["execution_bindings"]) {
					requireType[map[string]any](t, offer)["participant_implementation_ref"] = "other-implementation"
				}
			})
		}, refusal: refuseOfferMissing},
		"offer ambiguous": {setup: func(t *testing.T, rig *toolRig) {
			t.Helper()
			updateParticipantRuntime(t, rig.owner, func(runtime map[string]any) {
				offers := requireType[[]any](t, runtime["execution_bindings"])
				runtime["execution_bindings"] = append(offers, offers...)
			})
		}, refusal: refuseOfferAmbiguous},
		"crossing installed": {setup: func(_ *testing.T, rig *toolRig) { rig.owner.crossing = denyCrossing{} }, refusal: refuseCrossingMediation},
		"admission stopped":  {stop: true, refusal: refuseAdmissionClosed},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rig := newToolRig(t, "scheduling-tools.sdl.yaml", toolClaim(4, 2))
			if tc.setup != nil {
				tc.setup(t, rig)
			}
			rig.native.script = func(tb testing.TB, port backend.InvocationToolActionPort) {
				tb.Helper()
				request := toolRequest(port, "call-1")
				rig.store.stopped = tc.stop
				if tc.change != nil {
					tc.change(&request)
				}
				expectDecision(tb, port, request, tc.refusal)
			}
			_, _ = rig.apply(t, "refusal")
			if len(rig.native.serial) != 1 || len(rig.toolRecords()) != 0 {
				t.Fatalf("serial=%v records=%v", rig.native.serial, rig.toolRecords())
			}
		})
	}
}

// denyCrossing is an installed crossing policy that is never called.
type denyCrossing struct{ CrossingResolver }

// Python: test_unsupported_compositions_refuse_before_effects for the
// resource-governed and shared-time profiles, at the port boundary.
func TestToolPortRefusesUnsupportedCompositions(t *testing.T) {
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", toolClaim(4, 2))
	var captured *toolPort
	rig.native.script = func(_ testing.TB, port backend.InvocationToolActionPort) { captured = requireType[*toolPort](t, port) }
	if _, err := rig.apply(t, "capture"); err != nil {
		t.Fatal(err)
	}
	request := toolRequest(captured, "call-1")
	governed := portCopy(captured)
	governed.policy.Profile = "participant-autonomous-execution/v3"
	if _, refusal := governed.admissionRefusal(request); refusal != refuseResourceGoverned {
		t.Fatalf("v3 refusal=%s", refusal)
	}
	shared := portCopy(captured)
	shared.policy.Tools = slices.Clone(captured.policy.Tools)
	shared.policy.Tools[0].SharedTime = true
	if _, refusal := shared.admissionRefusal(request); refusal != refuseTemporalBinding {
		t.Fatalf("shared-time refusal=%s", refusal)
	}
	doubled := portCopy(captured)
	doubled.policy.Tools = slices.Concat(captured.policy.Tools, captured.policy.Tools)
	if _, refusal := doubled.admissionRefusal(request); refusal != refuseBindingAmbiguous {
		t.Fatalf("ambiguous refusal=%s", refusal)
	}
}

// Python: test_unknown_effects_fence_later_grants_but_let_accepted_work_settle
// and test_conflicting_hosted_actions_are_not_granted_together.
func TestToolRegistryFencesAndConflicts(t *testing.T) {
	shared := &executionBinding{Action: toolAction, SharedState: []string{"nodes.customer-portal.services.http"}}
	registry := newToolRegistry()
	registry.registerOuter("outer-a", shared)
	if registry.reserve("outer-b", "tool-b", shared) {
		t.Fatal("a grant conflicting with another invocation's outer action was admitted")
	}
	if !registry.reserve("outer-a", "tool-a", shared) {
		t.Fatal("a grant inside its own invocation was refused")
	}
	registry.unregisterOuter("outer-a")
	if registry.reserve("outer-c", "tool-c", shared) {
		t.Fatal("a grant conflicting with an active grant was admitted")
	}
	registry.release("tool-a")
	if !registry.reserve("outer-c", "tool-c", shared) || registry.isUnresolved() {
		t.Fatal("a released grant still fences")
	}
	registry.markUnresolved()
	if !registry.isUnresolved() {
		t.Fatal("unknown effects do not fence")
	}
}

// Python: test_unknown_effects_stop_later_outer_dispatch_in_the_same_pass.
func TestUnknownToolEffectsStopLaterOuterDispatch(t *testing.T) {
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", toolClaim(4, 2))
	run := &schedulingRun{snapshot: rig.store.snapshot.Snapshot, tools: &toolConfiguration{registry: newToolRegistry()}}
	run.sessions = []*toolPort{{configuration: run.tools}}
	run.tools.registry.markUnresolved()
	_, opened, err := rig.owner.openToolSession(t.Context(), scheduledDispatch{due: dueContext{participant: participantA}}, "episode", run)
	if err != nil || opened || !run.failed || run.diagnostics[0].Code != "runtime.participant-invocation-tool-effects-fenced" {
		t.Fatalf("opened=%v err=%v diagnostics=%v", opened, err, run.diagnostics)
	}
}

// Python: test_settlement_after_generation_change_commits_no_tool_history.
func TestStaleToolSettlementCommitsNoHistory(t *testing.T) {
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", toolClaim(4, 2))
	var captured *toolPort
	rig.native.script = func(tb testing.TB, port backend.InvocationToolActionPort) {
		tb.Helper()
		callTool(tb, port)
		captured = requireType[*toolPort](tb, port)
	}
	if _, err := rig.apply(t, "stale"); err != nil {
		t.Fatal(err)
	}
	stale := portCopy(captured)
	stale.episode = "other-episode"
	run := &schedulingRun{snapshot: rig.store.snapshot.Snapshot}
	before := len(rig.events(t, participantA))
	if err := commitToolSession(run, stale, captured.records); err != nil {
		t.Fatal(err)
	}
	histories, _ := run.snapshot.ParticipantBehaviorHistory.Value()
	if !run.failed || run.diagnostics[0].Code != "runtime.participant-invocation-tool-settlement-stale" || len(histories[participantA]) != before {
		t.Fatalf("diagnostics=%v", run.diagnostics)
	}
}

// failingToolStore refuses hosted tool-action writes.
type failingToolStore struct {
	*startupStore

	claims, settlements bool
}

func isToolRecord(record provider.OperationRecord) bool {
	return strings.Contains(string(provider.OperationData(record).ParticipantResult), toolActionContract)
}

//nolint:ireturn // The fake implements the provider store interface.
func (s *failingToolStore) ClaimRecord(ctx context.Context, candidate provider.OperationRecord, options provider.ClaimOptions) (provider.OperationRecord, error) {
	if s.claims && isToolRecord(candidate) {
		return nil, errors.New("store unavailable")
	}
	return s.startupStore.ClaimRecord(ctx, candidate, options)
}

func (s *failingToolStore) CommitTerminalOperation(ctx context.Context, input provider.TerminalCommit) (provider.SnapshotState, error) {
	if s.settlements && isToolRecord(input.Record) {
		return provider.SnapshotState{}, errors.New("store unavailable")
	}
	return s.startupStore.CommitTerminalOperation(ctx, input)
}

// Python: test_store_write_failure_refuses_decisions_and_grants_and_fails_closure
// and test_unknown_effects_fence_grants_even_when_the_settlement_write_fails.
func TestToolStoreWriteFailures(t *testing.T) {
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", toolClaim(4, 2))
	failing := &failingToolStore{startupStore: rig.store, claims: true}
	rig.owner.store = failing
	rig.native.script = func(tb testing.TB, port backend.InvocationToolActionPort) {
		tb.Helper()
		expectDecision(tb, port, toolRequest(port, "call-1"), refuseLedger)
		failing.claims = false
		action := admitTool(tb, port, "call-2")
		_, _ = port.Dispatch(context.Background(), action)
		failing.settlements = true
		expectReceipt(tb, "complete", action, refuseLedger)(port.Complete(context.Background(), action, toolOutcome(tb, port, action, "succeeded")))
		expectReceipt(tb, "unknown", action, refuseLedger)(port.ReportUnknown(context.Background(), action, "timeout"))
		expectDecision(tb, port, toolRequest(port, "call-3"), refuseUnresolved)
	}
	if _, err := rig.apply(t, "store-failure"); err != nil {
		t.Fatal(err)
	}
	codes := rig.diagnostics(t)
	if !slices.Contains(codes, "runtime.participant-invocation-tool-ledger-failed") || !slices.Contains(codes, "runtime.participant-invocation-tool-action-indeterminate") {
		t.Fatalf("diagnostics=%v", codes)
	}
	if records := rig.toolRecords(); len(records[stateRunning]) != 1 {
		t.Fatalf("records=%v", records)
	}
}

// Python: test_raised_concurrent_batch_keeps_every_peer_tool_history and
// the concurrent variant of test_failed_attachment_dispatches_nothing.
func TestConcurrentBatchHostsToolActions(t *testing.T) {
	rig := newToolRig(t, "scheduling-concurrent-tools.sdl.yaml", toolClaim(4, 2))
	rig.native.script = callOneTool
	if _, err := rig.apply(t, "batch-tools"); err != nil {
		t.Fatal(err)
	}
	for _, participant := range []string{participantA, participantB} {
		events := rig.events(t, participant)
		if len(events) != 6 || toolContext(events[0]) == nil || toolContext(events[3]) != nil {
			t.Fatalf("%s events=%d", participant, len(events))
		}
	}
	if len(rig.native.batches) != 1 || len(rig.toolRecords()[stateSucceeded]) != 2 {
		t.Fatalf("batches=%v records=%v", rig.native.batches, rig.toolRecords())
	}
}

func TestConcurrentBatchFailureKeepsNoToolTriple(t *testing.T) {
	raised := newToolRig(t, "scheduling-concurrent-tools.sdl.yaml", toolClaim(4, 2))
	raised.native.script = callOneTool
	raised.native.callErr = errors.New("batch failed")
	if _, err := raised.apply(t, "batch-raised"); err != nil {
		t.Fatal(err)
	}
	for _, participant := range []string{participantA, participantB} {
		if events := raised.events(t, participant); len(events) != 3 {
			t.Fatalf("%s kept %d events", participant, len(events))
		}
	}
}

func TestConcurrentBatchAttachFailureDispatchesNothing(t *testing.T) {
	refused := newToolRig(t, "scheduling-concurrent-tools.sdl.yaml", toolClaim(4, 2))
	before := refused.store.snapshot.Snapshot
	refused.native.attach = func(port backend.InvocationToolActionPort) error {
		if port.Identity().ParticipantAddress == participantB {
			return errors.New("attach failed")
		}
		return nil
	}
	if _, err := refused.apply(t, "batch-attach"); err != nil {
		t.Fatal(err)
	}
	if len(refused.native.batches) != 0 || len(scheduledChildren(t, refused.store)) != 0 || !refused.native.attached[0].Closed() {
		t.Fatalf("batches=%v", refused.native.batches)
	}
	services, _ := refused.store.snapshot.Snapshot.ParticipantExecutionServices.Value()
	prior, _ := before.ParticipantExecutionServices.Value()
	if !sameWire(services, prior) || !slices.Contains(refused.diagnostics(t), "runtime.participant-invocation-tool-attach-failed") {
		t.Fatalf("diagnostics=%v", refused.diagnostics(t))
	}
}

func callOneTool(tb testing.TB, port backend.InvocationToolActionPort) {
	tb.Helper()
	callTool(tb, port)
}

// Python: the event triple of participant_tool_action_events, generated by
// testdata/participant-tool-events.json.
func TestToolEventsMatchReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/participant-tool-events.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		ActionInstanceID string         `json:"action_instance_id"`
		Claim            map[string]any `json:"claim"`
		Commitment       string         `json:"commitment"`
		Cases            []struct {
			Settlement   string           `json:"settlement"`
			ActionResult map[string]any   `json:"action_result"`
			Events       []map[string]any `json:"events"`
		} `json:"cases"`
	}
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	request := runtimecontract.ToolActionRequest{
		ToolCallID: "call-1", InvocationActionInstanceID: "outer-1", ParticipantAddress: "participant.behavior.participant-agent", EpisodeID: "episode-1",
		ParticipantImplementationRef: "impl-ref", ToolAffordanceAddress: "aff", ActionContractAddress: "participant.action-contract.probe",
		ObservationBoundaryAddress: "participant.observation-boundary.view", TargetAddresses: []string{"t1", "t2"}, ExecutionScopeRef: "scope", ExecutionGeneration: 3,
	}
	if id := toolActionID("outer-1", "episode-1", 3, "call-1"); id != reference.ActionInstanceID {
		t.Fatalf("id=%s", id)
	}
	if commitment, _ := commitmentOf(toolClaimPayload(request)); commitment != reference.Commitment || !sameWire(toolClaimPayload(request), reference.Claim) {
		t.Fatalf("commitment=%s", commitment)
	}
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", nil)
	document, err := transportObject(rig.native.reference.Input.Selection)
	if err != nil {
		t.Fatal(err)
	}
	selection, err := admission.AdmitFragment(rig.owner.validator, admission.ParticipantImplementationSelection, document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	identity := asObject(asObject(selection.Document())["implementation_identity"])
	actor := "participant-implementation:" + requireType[string](t, identity["name"]) + "@" + requireType[string](t, identity["version"])
	port := &toolPort{outer: runtimecontract.ParticipantActionInput{ActionInstanceID: "outer-1", ActionContractAddress: "participant.action-contract.outer", ImplementationSelection: selection}}
	for _, tc := range reference.Cases {
		result, err := admission.AdmitFragment(rig.owner.validator, admission.ParticipantActionResult, tc.ActionResult, snapshotLimits())
		if err != nil {
			t.Fatal(err)
		}
		tc.Events[0]["actor_provenance"] = actor
		entry := &toolEntry{request: request, id: reference.ActionInstanceID, ordinal: 1, settlement: tc.Settlement, result: result, admittedAt: "2026-01-01T00:00:00Z", settledAt: "2026-01-01T00:00:01Z"}
		if events := toolEvents(port, entry); !sameWire(events, tc.Events) {
			t.Fatalf("%s events differ:\n%s", tc.Settlement, requireJSON(t, events))
		}
	}
}

// portCopy copies the immutable members of a port for a refusal check.
func portCopy(port *toolPort) *toolPort {
	return &toolPort{owner: port.owner, outer: port.outer, episode: port.episode, policy: port.policy, configuration: port.configuration, ledger: port.ledger, stateKey: port.stateKey, priorHistory: port.priorHistory, toolContexts: port.toolContexts, records: port.records}
}

// Python: test_registration_refuses_claim_without_attach_method.
func TestToolClaimRequiresAnAttachingRuntime(t *testing.T) {
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", toolClaim(4, 2))
	if err := requireToolHosting(rig.owner.target.manifest, rig.native); err != nil {
		t.Fatalf("hosting runtime refused: %v", err)
	}
	if err := requireToolHosting(rig.owner.target.manifest, rig.native.concurrentNative); err == nil {
		t.Fatal("a runtime without an attach method was admitted with a tool claim")
	}
	unclaimed := newToolRig(t, "scheduling-tools.sdl.yaml", nil)
	if err := requireToolHosting(unclaimed.owner.target.manifest, unclaimed.native.concurrentNative); err != nil {
		t.Fatalf("unclaimed runtime refused: %v", err)
	}
}

// Python: test_cancelled_outer_invocation_settles_tool_history_before_the_cancellation_sink.
func TestCancelledOuterInvocationSettlesToolHistory(t *testing.T) {
	rig := newToolRig(t, "scheduling-tools.sdl.yaml", toolClaim(4, 2))
	ctx, cancel := context.WithCancel(t.Context())
	rig.native.outerErr = context.Canceled
	rig.native.script = func(tb testing.TB, port backend.InvocationToolActionPort) {
		tb.Helper()
		callTool(tb, port)
		cancel()
	}
	if _, err := rig.applyIn(ctx, "tool-cancelled"); !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v, want cancellation", err)
	}
	if !rig.native.attached[0].Closed() {
		t.Fatal("port stayed open after the cancellation")
	}
	events := rig.events(t, participantA)
	if len(events) != 3 || toolContext(events[2])["settlement"] != toolCompleted {
		t.Fatalf("events=%d", len(events))
	}
	if !slices.Contains(rig.diagnostics(t), "runtime.participant-invocation-indeterminate") {
		t.Fatalf("diagnostics=%v", rig.diagnostics(t))
	}
	if !slices.Contains(scheduledChildren(t, rig.store), stateIndeterminate) {
		t.Fatalf("children=%v", scheduledChildren(t, rig.store))
	}
}
