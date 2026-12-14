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
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

const (
	concurrentPolicy = "participant.autonomous-execution.participant-behavior"
	participantA     = "participant.behavior.participant-agent"
	participantB     = "participant.behavior.participant-agent-b"
)

// concurrentNative is a controlled backend that admits a batch. It derives
// each native result from the Python reference by participant substitution.
type concurrentNative struct {
	backend.ControlledAutonomousParticipantRuntime

	t         testing.TB
	owner     *runtimeOwner
	reference schedulingDueReference
	mu        sync.Mutex
	batches   [][]string
	serial    []string
	seen      []binding.RuntimeSnapshotV1
	bindErr   error
	callErr   error
	drop      bool
	mutate    func(int, *runtimecontract.ParticipantActionApplyResult)
}

func (n *concurrentNative) substitute(tb testing.TB, raw []byte, participant string) map[string]any {
	tb.Helper()
	text := strings.ReplaceAll(string(raw), participantA, participant)
	document, err := transportObject(json.RawMessage(text))
	if err != nil {
		tb.Fatal(err)
	}
	return document
}

//nolint:ireturn // The fake implements the backend binding interface.
func (n *concurrentNative) BindAutonomousAction(_ context.Context, bound backend.AutonomousActionBinding, _ binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionRequest, error) {
	if n.bindErr != nil {
		return nil, n.bindErr
	}
	ref := n.reference.Input
	raw, err := json.Marshal(ref.Selection)
	if err != nil {
		return nil, err
	}
	document, err := transportObject(json.RawMessage(strings.ReplaceAll(string(raw), participantA, bound.ParticipantAddress)))
	if err != nil {
		return nil, err
	}
	selection, err := admission.AdmitFragment(n.owner.validator, admission.ParticipantImplementationSelection, document, snapshotLimits())
	if err != nil {
		return nil, err
	}
	return runtimecontract.BindParticipantAction(runtimecontract.ParticipantActionInput{ParticipantAddress: bound.ParticipantAddress, ActionContractAddress: bound.ActionContractAddress, ObservationBoundaryAddress: bound.ObservationBoundaryAddress, ActionInstanceID: bound.ActionInstanceID, ImplementationManifest: ref.Manifest, ImplementationSelection: selection, TemporalContexts: bound.TemporalContexts, StateTransitionKind: "participant_action_admitted"})
}

func (n *concurrentNative) result(tb testing.TB, request runtimecontract.ParticipantActionRequest, before binding.RuntimeSnapshotV1) runtimecontract.ParticipantActionApplyResult {
	tb.Helper()
	input, err := runtimecontract.ParticipantActionInputFor(request)
	if err != nil {
		tb.Fatal(err)
	}
	native, _ := n.reference.Native.ParticipantBehaviorHistory.Value()
	raw := requireJSON(tb, native[participantA])
	events := n.substitute(tb, []byte(`{"e":`+string(raw)+`}`), input.ParticipantAddress)["e"]
	snapshot, err := isolatedSnapshot(before)
	if err != nil {
		tb.Fatal(err)
	}
	document, _ := transportObject(snapshot)
	histories, _ := document["participant_behavior_history"].(map[string]any)
	if histories == nil {
		histories = map[string]any{}
	}
	histories[input.ParticipantAddress] = events
	document["participant_behavior_history"] = histories
	if err = encodeTo(document, &snapshot); err != nil {
		tb.Fatal(err)
	}
	outcome, err := admission.AdmitFragment(n.owner.validator, admission.ParticipantActionResult, n.substitute(tb, n.reference.Outcome, input.ParticipantAddress), snapshotLimits())
	if err != nil {
		tb.Fatal(err)
	}
	return runtimecontract.ParticipantActionApplyResult{Success: true, Snapshot: snapshot, ChangedAddresses: []string{input.ParticipantAddress}, ActionResult: outcome}
}

func (n *concurrentNative) AdmitActionsConcurrently(_ context.Context, requests []runtimecontract.ParticipantActionRequest, before binding.RuntimeSnapshotV1, concurrency int) ([]runtimecontract.ParticipantActionApplyResult, error) {
	t := n.t
	addresses := []string{}
	for _, request := range requests {
		input, _ := runtimecontract.ParticipantActionInputFor(request)
		addresses = append(addresses, input.ParticipantAddress)
	}
	n.mu.Lock()
	n.batches = append(n.batches, addresses)
	n.seen = append(n.seen, before)
	n.mu.Unlock()
	if concurrency != len(requests) {
		t.Errorf("concurrency=%d for %d requests", concurrency, len(requests))
	}
	if n.callErr != nil {
		return nil, n.callErr
	}
	results := make([]runtimecontract.ParticipantActionApplyResult, len(requests))
	var wait sync.WaitGroup
	for i, request := range requests {
		wait.Go(func() { results[i] = n.result(t, request, before) })
	}
	wait.Wait()
	for i := range results {
		if n.mutate != nil {
			n.mutate(i, &results[i])
		}
	}
	if n.drop {
		results = results[:len(results)-1]
	}
	return results, nil
}

func (n *concurrentNative) AdmitAutonomousAction(_ context.Context, request runtimecontract.ParticipantActionRequest, before binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionApplyResult, error) {
	input, _ := runtimecontract.ParticipantActionInputFor(request)
	n.mu.Lock()
	n.serial = append(n.serial, input.ParticipantAddress)
	n.mu.Unlock()
	return n.result(n.t, request, before), nil
}

// serialOnly hides the batch method of a controlled backend.
type serialOnly struct {
	backend.AutonomousParticipantRuntime

	native *concurrentNative
}

//nolint:ireturn // The fake implements the backend binding interface.
func (s serialOnly) BindAutonomousAction(ctx context.Context, bound backend.AutonomousActionBinding, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionRequest, error) {
	return s.native.BindAutonomousAction(ctx, bound, snapshot)
}

func (s serialOnly) AdmitAutonomousAction(ctx context.Context, request runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ParticipantActionApplyResult, error) {
	return s.native.AdmitAutonomousAction(ctx, request, snapshot)
}

// concurrentOwner installs the two-participant model and returns the
// initialized snapshot at the first due boundary.
func concurrentOwner(t *testing.T) (*runtimeOwner, *concurrentNative, binding.RuntimeSnapshotV1) {
	t.Helper()
	owner, native, before, _ := concurrentStoreOwner(t)
	return owner, native, before
}

func concurrentStoreOwner(t *testing.T) (*runtimeOwner, *concurrentNative, binding.RuntimeSnapshotV1, *startupStore) {
	t.Helper()
	owner, store := emptyOwner(t)
	model := schedulingOwnerForSource(t, "scheduling-concurrent.sdl.yaml")
	owner.scheduling = model.scheduling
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
	reference := schedulingReferenceFixture(t, owner).reference
	native := &concurrentNative{t: t, owner: owner, reference: reference}
	owner.target.components.Participant = native
	store.snapshot.Snapshot = started.Snapshot
	return owner, native, started.Snapshot, store
}

// scheduledChildren returns the states of the pass's dispatch claims.
func scheduledChildren(t *testing.T, store *startupStore) []string {
	t.Helper()
	states := []string{}
	for _, record := range store.records {
		scope := record.AdmissionContext()
		if scope.OperationKind == participantActionKind && scope.ParentOperationID != nil {
			state, _ := record.Status().State.Value()
			states = append(states, string(state))
		}
	}
	slices.Sort(states)
	return states
}

// Python: test_many_participants_use_one_iterative_due_scan_and_real_settlement
// through the durable ledger: each dispatch is its own child claim.
func TestSchedulingConcurrentDurableBatchClaimsEachDispatch(t *testing.T) {
	owner, native, before, store := concurrentStoreOwner(t)
	expected := runConcurrentPass(t, owner, before, &memoryLedger{owner: owner})
	native.batches = nil
	ctx := t.Context()
	if _, err := owner.ApplyScheduling(ctx, startupIdentity("operator"), SchedulingRequest{Action: "run-due", IdempotencyKey: "concurrent-batch"}); err != nil {
		t.Fatal(err)
	}
	if len(native.batches) != 1 || !slices.Equal(scheduledChildren(t, store), []string{stateSucceeded, stateSucceeded}) {
		t.Fatalf("batches=%v children=%v", native.batches, scheduledChildren(t, store))
	}
	if !sameWire(store.snapshot.Snapshot, expected.Snapshot) {
		t.Fatal("durable batch state differs from the pass result")
	}
}

// Python: test_indeterminate_batch_action_ids_cannot_be_redispatched through
// the durable ledger: unknown effects block the next claim.
func TestSchedulingConcurrentDurableUnknownBatchFencesClaims(t *testing.T) {
	owner, native, _, store := concurrentStoreOwner(t)
	native.callErr = errors.New("backend failed")
	ctx := t.Context()
	if _, err := owner.ApplyScheduling(ctx, startupIdentity("operator"), SchedulingRequest{Action: "run-due", IdempotencyKey: "unknown-batch"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(scheduledChildren(t, store), []string{stateIndeterminate, stateIndeterminate}) {
		t.Fatalf("children=%v", scheduledChildren(t, store))
	}
	for _, participant := range []string{participantA, participantB} {
		if peerState(t, store.snapshot.Snapshot, participant).Lifecycle != stateFailed {
			t.Fatalf("%s was not fenced", participant)
		}
	}
	if _, err := owner.ApplyScheduling(ctx, startupIdentity("operator"), SchedulingRequest{Action: "run-due", IdempotencyKey: "after-unknown"}); err == nil {
		t.Fatal("a new claim was admitted over unknown native effects")
	}
	if len(native.batches) != 1 || len(native.serial) != 0 {
		t.Fatal("unknown native work was dispatched again")
	}
}

func runConcurrentPass(t *testing.T, owner *runtimeOwner, snapshot binding.RuntimeSnapshotV1, ledger *memoryLedger) runtimecontract.ApplyResult {
	t.Helper()
	ctx := t.Context()
	result, err := owner.runSchedulingDue(ctx, snapshot, ledger)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

type peerCounters struct {
	Lifecycle string `json:"lifecycle_state"`
	Next      int64  `json:"next_tick"`
	Attempted int64  `json:"attempted_actions"`
	Succeeded int64  `json:"succeeded_actions"`
	Failed    int64  `json:"failed_actions"`
	InFlight  int64  `json:"in_flight"`
}

func peerState(t *testing.T, snapshot binding.RuntimeSnapshotV1, participant string) peerCounters {
	t.Helper()
	state, err := schedulingStateDocument(snapshot, concurrentPolicy+".state."+participant)
	if err != nil {
		t.Fatal(err)
	}
	var counters peerCounters
	if err = encodeTo(state, &counters); err != nil {
		t.Fatal(err)
	}
	return counters
}

func serviceCounters(t *testing.T, snapshot binding.RuntimeSnapshotV1) (int64, bool) {
	t.Helper()
	services, _ := snapshot.ParticipantExecutionServices.Value()
	service := services[concurrentPolicy]
	flight, err := resourceFieldNumber(service.InFlight)
	if err != nil {
		t.Fatal(err)
	}
	quiescent, _ := service.Quiescent.Value()
	return flight, quiescent
}

func requireConcurrentDiagnostic(t *testing.T, findings []diagnostic.Diagnostic, code, address string) {
	t.Helper()
	if !slices.ContainsFunc(findings, func(finding diagnostic.Diagnostic) bool {
		return finding.Code == code && finding.Address == address && finding.Domain == participantDomain
	}) {
		t.Fatalf("missing %s at %s in %v", code, address, findings)
	}
}

// Python: test_many_participants_use_one_iterative_due_scan_and_real_settlement.
func requireCommittedPeer(t *testing.T, snapshot binding.RuntimeSnapshotV1, participant string) {
	t.Helper()
	counters := peerState(t, snapshot, participant)
	if counters.Attempted != 1 || counters.Succeeded != 1 || counters.InFlight != 0 || counters.Lifecycle != stateRunning || counters.Next == 0 {
		t.Fatalf("%s state=%+v", participant, counters)
	}
	histories, _ := snapshot.ParticipantBehaviorHistory.Value()
	if len(histories[participant]) != 3 {
		t.Fatalf("%s history was not merged", participant)
	}
}

func TestSchedulingConcurrentBatchCommitsEveryPeer(t *testing.T) {
	owner, native, before := concurrentOwner(t)
	ledger := &memoryLedger{owner: owner}
	result := runConcurrentPass(t, owner, before, ledger)
	if !result.Success || len(native.batches) != 1 || len(native.serial) != 0 {
		t.Fatalf("success=%v batches=%v serial=%v diagnostics=%v", result.Success, native.batches, native.serial, result.Diagnostics)
	}
	if !slices.Equal(native.batches[0], []string{participantA, participantB}) || ledger.claims != 2 {
		t.Fatalf("batch=%v claims=%d", native.batches[0], ledger.claims)
	}
	if len(ledger.batches) != 1 || !slices.Equal(ledger.batches[0], []string{stateSucceeded, stateSucceeded}) {
		t.Fatalf("settled=%v", ledger.batches)
	}
	if flight, _ := serviceCounters(t, native.seen[0]); flight != 2 {
		t.Fatalf("dispatch snapshot in_flight=%d, want the batch reservation", flight)
	}
	for _, participant := range []string{participantA, participantB} {
		requireCommittedPeer(t, result.Snapshot, participant)
	}
	if flight, quiescent := serviceCounters(t, result.Snapshot); flight != 0 || !quiescent {
		t.Fatalf("service in_flight=%d quiescent=%v", flight, quiescent)
	}
	if _, err := owner.checkedSnapshot(result.Snapshot); err != nil {
		t.Fatal(err)
	}
}

// Python: test_batch_without_concurrent_method_reports_unsupported_backend.
func TestSchedulingConcurrentRequiresBatchMethod(t *testing.T) {
	owner, native, before := concurrentOwner(t)
	owner.target.components.Participant = serialOnly{native: native}
	ledger := &memoryLedger{owner: owner}
	result := runConcurrentPass(t, owner, before, ledger)
	if result.Success || len(native.serial) != 0 || ledger.claims != 0 || len(result.Diagnostics) != 1 {
		t.Fatalf("unsupported batch dispatched: %v serial=%v", result.Diagnostics, native.serial)
	}
	requireConcurrentDiagnostic(t, result.Diagnostics, concurrencyUnsupported, concurrentPolicy)
	if !sameWire(result.Snapshot, before) {
		t.Fatal("unsupported batch changed state")
	}
}

// Python: test_raising_backend_batch_is_reported_and_releases_reservations,
// test_miscounted_backend_batch_is_reported_and_releases_reservations and
// test_indeterminate_batch_action_ids_cannot_be_redispatched.
func TestSchedulingConcurrentUnpairedBatchIsIndeterminate(t *testing.T) {
	cases := map[string]struct {
		code  string
		setup func(*concurrentNative)
	}{
		"raised":   {concurrentBatchFailed, func(n *concurrentNative) { n.callErr = errors.New("backend failed") }},
		"miscount": {concurrentCountInvalid, func(n *concurrentNative) { n.drop = true }},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) { checkSchedulingConcurrentUnpairedBatchIsIndeterminate(t, test) })
	}
}

func checkSchedulingConcurrentUnpairedBatchIsIndeterminate(t *testing.T, test struct {
	code  string
	setup func(*concurrentNative)
}) {
	t.Helper()
	owner, native, before := concurrentOwner(t)
	test.setup(native)
	ledger := &memoryLedger{owner: owner}
	result := runConcurrentPass(t, owner, before, ledger)
	if result.Success || len(native.batches) != 1 {
		t.Fatalf("success=%v batches=%v", result.Success, native.batches)
	}
	requireConcurrentDiagnostic(t, result.Diagnostics, test.code, concurrentPolicy)
	if !slices.Equal(ledger.batches[0], []string{stateIndeterminate, stateIndeterminate}) {
		t.Fatalf("claims=%v", ledger.batches)
	}
	for _, participant := range []string{participantA, participantB} {
		counters := peerState(t, result.Snapshot, participant)
		if counters.Lifecycle != stateFailed || counters.Attempted != 1 || counters.InFlight != 0 {
			t.Fatalf("%s state=%+v", participant, counters)
		}
	}
	if flight, quiescent := serviceCounters(t, result.Snapshot); flight != 0 || !quiescent {
		t.Fatalf("service in_flight=%d quiescent=%v", flight, quiescent)
	}
	again := runConcurrentPass(t, owner, result.Snapshot, ledger)
	if len(native.batches) != 1 || len(native.serial) != 0 || !sameWire(again.Snapshot, result.Snapshot) {
		t.Fatal("indeterminate actions were dispatched again")
	}
}

// Python: test_cancelled_backend_batch_settles_every_submitted_action.
func TestSchedulingConcurrentCancelledBatchSettlesFirst(t *testing.T) {
	owner, native, before := concurrentOwner(t)
	ctx, cancel := context.WithCancel(t.Context())
	native.mutate = nil
	native.callErr = context.Canceled
	ledger := &memoryLedger{owner: owner}
	cancelled := &cancellingLedger{memoryLedger: ledger, cancel: cancel}
	_, err := owner.runSchedulingDue(ctx, before, cancelled)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v, want cancellation", err)
	}
	if len(ledger.batches) != 1 || !slices.Equal(ledger.batches[0], []string{stateIndeterminate, stateIndeterminate}) {
		t.Fatalf("cancelled batch was not settled: %v", ledger.batches)
	}
}

// cancellingLedger cancels the pass after the batch claim.
type cancellingLedger struct {
	*memoryLedger

	cancel context.CancelFunc
}

func (l *cancellingLedger) claimBatch(ctx context.Context, requests []runtimecontract.ParticipantActionRequest, reserved binding.RuntimeSnapshotV1) error {
	l.cancel()
	return l.memoryLedger.claimBatch(ctx, requests, reserved)
}

// Python: test_binding_failure_before_dispatch_restores_exact_snapshot.
func TestSchedulingConcurrentBindingFailureRestoresState(t *testing.T) {
	owner, native, before := concurrentOwner(t)
	native.bindErr = errors.New("binding failed")
	ledger := &memoryLedger{owner: owner}
	result := runConcurrentPass(t, owner, before, ledger)
	if result.Success || len(native.batches) != 0 || ledger.claims != 0 || !sameWire(result.Snapshot, before) {
		t.Fatalf("binding failure dispatched or changed state: %v", result.Diagnostics)
	}
	requireConcurrentDiagnostic(t, result.Diagnostics, concurrentBindingFailed, concurrentPolicy)
}

// Python: test_reservation_failure_before_dispatch_restores_exact_snapshot.
func TestSchedulingConcurrentReservationFailureRestoresState(t *testing.T) {
	owner, native, before := concurrentOwner(t)
	// A drifted execution generation makes the second slot unreservable.
	reserve := owner.scheduling.policies[0]
	ledger := &memoryLedger{owner: owner}
	peers := []concurrentPeer{}
	for _, participant := range []string{participantA, participantB} {
		due := dueContext{policy: reserve, participant: participant, key: reserve.Address + ".state." + participant}
		document, err := schedulingStateDocument(before, due.key)
		if err != nil {
			t.Fatal(err)
		}
		peers = append(peers, concurrentPeer{due: due, state: document})
	}
	run := &schedulingRun{snapshot: before}
	ctx := t.Context()
	for i := range peers {
		dispatch, err := owner.bindScheduledRequest(ctx, peers[i].due, peers[i].state, before)
		if err != nil {
			t.Fatal(err)
		}
		peers[i].dispatch = dispatch
	}
	stale := *peers[1].dispatch.input.ExecutionGeneration + 1
	peers[1].dispatch.input.ExecutionGeneration = &stale
	if err := owner.runConcurrentBatch(ctx, reserve, peers, run, ledger); err != nil {
		t.Fatal(err)
	}
	result := run.result()
	if result.Success || len(native.batches) != 0 || ledger.claims != 0 || !sameWire(result.Snapshot, before) {
		t.Fatalf("reservation failure dispatched or changed state: %v", result.Diagnostics)
	}
	requireConcurrentDiagnostic(t, result.Diagnostics, concurrentReservationFailed, concurrentPolicy)
}

// Python: test_stale_generation_settles_dispatched_actions_without_committing_results
// and test_missing_execution_service_fences_concurrent_completion.
func TestSchedulingConcurrentStaleCompletionCommitsNoResult(t *testing.T) {
	for name, drift := range map[string]func(*binding.RuntimeSnapshotV1){
		"generation": func(snapshot *binding.RuntimeSnapshotV1) {
			services := ensuredRows(&snapshot.ParticipantExecutionServices)
			service := services[concurrentPolicy]
			_ = setField(&service.Generation, 7)
			services[concurrentPolicy] = service
			_ = setField(&snapshot.ParticipantExecutionServices, services)
		},
		"missing": func(snapshot *binding.RuntimeSnapshotV1) {
			services := ensuredRows(&snapshot.ParticipantExecutionServices)
			delete(services, concurrentPolicy)
			_ = setField(&snapshot.ParticipantExecutionServices, services)
		},
	} {
		t.Run(name, func(t *testing.T) { checkSchedulingConcurrentStaleCompletionCommitsNoResult(t, drift) })
	}
}

func checkSchedulingConcurrentStaleCompletionCommitsNoResult(t *testing.T, drift func(*binding.RuntimeSnapshotV1)) {
	t.Helper()
	owner, native, before := concurrentOwner(t)
	ledger := &memoryLedger{owner: owner, stale: func(current binding.RuntimeSnapshotV1) binding.RuntimeSnapshotV1 {
		changed, _ := isolatedSnapshot(current)
		drift(&changed)
		return changed
	}}
	result := runConcurrentPass(t, owner, before, ledger)
	if result.Success || len(native.batches) != 1 {
		t.Fatalf("success=%v", result.Success)
	}
	histories, _ := result.Snapshot.ParticipantBehaviorHistory.Value()
	for _, participant := range []string{participantA, participantB} {
		requireConcurrentDiagnostic(t, result.Diagnostics, "runtime.participant-execution-stale-completion", participant)
		if len(histories[participant]) != 0 || peerState(t, result.Snapshot, participant).Lifecycle != stateFailed {
			t.Fatalf("stale result for %s was committed", participant)
		}
	}
	if !slices.Equal(ledger.batches[0], []string{stateFailed, stateFailed}) {
		t.Fatalf("claims=%v", ledger.batches)
	}
}

// Python: test_malformed_changed_address_fails_closed_at_result_boundary,
// test_protocol_invalid_snapshot_is_not_merged_before_validation and
// test_backend_cannot_change_scheduler_owned_snapshot_fields.
func TestSchedulingConcurrentInvalidResultIsNotMerged(t *testing.T) {
	cases := map[string]func(*runtimecontract.ParticipantActionApplyResult){
		"duplicate-address": func(result *runtimecontract.ParticipantActionApplyResult) {
			result.ChangedAddresses = append(result.ChangedAddresses, result.ChangedAddresses[0])
		},
		"malformed-address": func(result *runtimecontract.ParticipantActionApplyResult) {
			result.ChangedAddresses = []string{"Not An Address"}
		},
		"missing-outcome": func(result *runtimecontract.ParticipantActionApplyResult) { result.ActionResult = nil },
		"protected-field": func(result *runtimecontract.ParticipantActionApplyResult) {
			services := ensuredRows(&result.Snapshot.ParticipantExecutionServices)
			service := services[concurrentPolicy]
			_ = setField(&service.InFlight, 0)
			services[concurrentPolicy] = service
			_ = setField(&result.Snapshot.ParticipantExecutionServices, services)
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) { checkSchedulingConcurrentInvalidResultIsNotMerged(t, mutate) })
	}
}

func checkSchedulingConcurrentInvalidResultIsNotMerged(t *testing.T, mutate func(*runtimecontract.ParticipantActionApplyResult)) {
	t.Helper()
	owner, native, before := concurrentOwner(t)
	native.mutate = func(i int, result *runtimecontract.ParticipantActionApplyResult) {
		if i == 1 {
			mutate(result)
		}
	}
	ledger := &memoryLedger{owner: owner}
	result := runConcurrentPass(t, owner, before, ledger)
	if result.Success {
		t.Fatal("invalid result was accepted")
	}
	requireConcurrentDiagnostic(t, result.Diagnostics, "runtime.participant-autonomous-action-protocol-invalid", participantB)
	histories, _ := result.Snapshot.ParticipantBehaviorHistory.Value()
	if len(histories[participantA]) != 3 || len(histories[participantB]) != 0 || slices.Contains(result.ChangedAddresses, participantB) {
		t.Fatal("invalid peer result was merged or valid peer result was lost")
	}
	if !slices.Equal(ledger.batches[0], []string{stateSucceeded, stateFailed}) {
		t.Fatalf("claims=%v", ledger.batches)
	}
	if flight, _ := serviceCounters(t, result.Snapshot); flight != 0 {
		t.Fatalf("service in_flight=%d", flight)
	}
}

// Python: test_identical_concurrent_mapping_writes_require_declared_merge_semantics
// and test_rejected_conflicting_result_contributes_no_backend_changed_address.
func TestSchedulingConcurrentConflictingWritesFailTheLaterPeer(t *testing.T) {
	owner, native, before := concurrentOwner(t)
	native.mutate = func(_ int, result *runtimecontract.ParticipantActionApplyResult) {
		document, _ := transportObject(result.Snapshot)
		document["metadata"] = map[string]any{"last_native_action": "shared"}
		_ = encodeTo(document, &result.Snapshot)
	}
	ledger := &memoryLedger{owner: owner}
	result := runConcurrentPass(t, owner, before, ledger)
	if result.Success {
		t.Fatal("conflicting writes were merged")
	}
	requireConcurrentDiagnostic(t, result.Diagnostics, concurrentCommitConflict, concurrentPolicy+".state."+participantB)
	histories, _ := result.Snapshot.ParticipantBehaviorHistory.Value()
	if len(histories[participantA]) != 3 || len(histories[participantB]) != 0 || slices.Contains(result.ChangedAddresses, participantB) {
		t.Fatal("conflicting peer contributed native state")
	}
	if peerState(t, result.Snapshot, participantB).Lifecycle != stateFailed {
		t.Fatal("conflicting peer was not settled as failed")
	}
}

// Python: test_semantically_conflicting_due_actions_use_serial_execution.
func TestSchedulingConcurrentConflictingActionsRunSerially(t *testing.T) {
	owner, native, before := concurrentOwner(t)
	policy := &owner.scheduling.policies[0]
	if len(policy.Execution) != 1 {
		t.Fatalf("execution bindings=%d", len(policy.Execution))
	}
	policy.Execution[0].SharedState = []string{"shared-state.portal"}
	result := runConcurrentPass(t, owner, before, &memoryLedger{owner: owner})
	if !result.Success || len(native.batches) != 0 || !slices.Equal(native.serial, []string{participantA, participantB}) {
		t.Fatalf("success=%v batches=%v serial=%v diagnostics=%v", result.Success, native.batches, native.serial, result.Diagnostics)
	}
	policy.Execution[0].CommutativeSharedState = []string{"shared-state.portal"}
	owner2, native2, before2 := concurrentOwner(t)
	owner2.scheduling.policies[0].Execution = policy.Execution
	if result = runConcurrentPass(t, owner2, before2, &memoryLedger{owner: owner2}); !result.Success || len(native2.batches) != 1 {
		t.Fatalf("commutative actions did not overlap: %v", native2.batches)
	}
}

// Python: test_single_available_slot_processes_every_due_context_serially.
func TestSchedulingConcurrentSingleSlotRunsSerially(t *testing.T) {
	owner, native, before := concurrentOwner(t)
	owner.scheduling.policies[0].Capacity = "1"
	result := runConcurrentPass(t, owner, before, &memoryLedger{owner: owner})
	if !result.Success || len(native.batches) != 0 || len(native.serial) != 2 {
		t.Fatalf("batches=%v serial=%v", native.batches, native.serial)
	}
}

// Python: participant_interaction_conflicts.bindings_semantically_conflict.
func TestInteractionConflictRule(t *testing.T) {
	a, b := "participant.action-contract.a", "participant.action-contract.b"
	cases := []struct {
		name        string
		left, right *executionBinding
		conflict    bool
	}{
		{"missing footprint", nil, &executionBinding{Action: b}, false},
		{"independent", &executionBinding{Action: a}, &executionBinding{Action: b}, false},
		{"related", &executionBinding{Action: a, RelatedActions: []string{b}}, &executionBinding{Action: b}, true},
		{"related commutative", &executionBinding{Action: a, RelatedActions: []string{b}, CommutativeActions: []string{b}}, &executionBinding{Action: b, CommutativeActions: []string{a}}, false},
		{"related one-sided commutative", &executionBinding{Action: a, RelatedActions: []string{b}, CommutativeActions: []string{b}}, &executionBinding{Action: b}, true},
		{"related same rule", &executionBinding{Action: a, RelatedActions: []string{b}, RelatedActionRules: [][2]string{{b, "merge.sum"}}}, &executionBinding{Action: b, RelatedActionRules: [][2]string{{a, "merge.sum"}}}, false},
		{"related other rule", &executionBinding{Action: a, RelatedActions: []string{b}, RelatedActionRules: [][2]string{{b, "merge.sum"}}}, &executionBinding{Action: b, RelatedActionRules: [][2]string{{a, "merge.max"}}}, true},
		{"related one rule", &executionBinding{Action: a, RelatedActions: []string{b}, RelatedActionRules: [][2]string{{b, "merge.sum"}}}, &executionBinding{Action: b}, true},
		{"shared", &executionBinding{Action: a, SharedState: []string{"s"}}, &executionBinding{Action: b, SharedState: []string{"s"}}, true},
		{"shared disjoint", &executionBinding{Action: a, SharedState: []string{"s"}}, &executionBinding{Action: b, SharedState: []string{"t"}}, false},
		{"shared commutative", &executionBinding{Action: a, SharedState: []string{"s"}, CommutativeSharedState: []string{"s"}}, &executionBinding{Action: b, SharedState: []string{"s"}, CommutativeSharedState: []string{"s"}}, false},
		{"shared same rule", &executionBinding{Action: a, SharedState: []string{"s"}, SharedStateRules: [][2]string{{"s", "merge.sum"}}}, &executionBinding{Action: b, SharedState: []string{"s"}, SharedStateRules: [][2]string{{"s", "merge.sum"}}}, false},
		{"shared other rule", &executionBinding{Action: a, SharedState: []string{"s"}, SharedStateRules: [][2]string{{"s", "merge.sum"}}}, &executionBinding{Action: b, SharedState: []string{"s"}, SharedStateRules: [][2]string{{"s", "merge.max"}}}, true},
		{"last rule wins", &executionBinding{Action: a, SharedState: []string{"s"}, SharedStateRules: [][2]string{{"s", "merge.max"}, {"s", "merge.sum"}}}, &executionBinding{Action: b, SharedState: []string{"s"}, SharedStateRules: [][2]string{{"s", "merge.sum"}}}, false},
	}
	for _, test := range cases {
		if got := interactionsConflict(test.left, test.right); got != test.conflict {
			t.Errorf("%s: conflict=%v, want %v", test.name, got, test.conflict)
		}
		if got := interactionsConflict(test.right, test.left); got != test.conflict {
			t.Errorf("%s reversed: conflict=%v, want %v", test.name, got, test.conflict)
		}
	}
}

// Python: test_capacity_exhaustion_returns_explicit_failure_instead_of_silent_success
// and test_concurrent_service_helpers_handle_absent_service_and_reject_overcompletion.
func TestSchedulingConcurrentCapacityAndServiceSettlement(t *testing.T) {
	owner, _, before := concurrentOwner(t)
	policy := owner.scheduling.policies[0]
	if available, err := availableConcurrentCapacity(policy, before); err != nil || available != 2 {
		t.Fatalf("available=%d,%v", available, err)
	}
	services := ensuredRows(&before.ParticipantExecutionServices)
	service := services[concurrentPolicy]
	_ = setField(&service.Reserved, 2)
	services[concurrentPolicy] = service
	_ = setField(&before.ParticipantExecutionServices, services)
	if available, err := availableConcurrentCapacity(policy, before); err != nil || available != 0 {
		t.Fatalf("available=%d,%v", available, err)
	}
	peers := []concurrentPeer{{}, {}, {}}
	batch := &concurrentBatch{policy: policy, peers: peers, before: before}
	run := &schedulingRun{snapshot: before}
	if settleConcurrentService(batch, run) || !run.failed {
		t.Fatal("over-completion was accepted")
	}
	requireConcurrentDiagnostic(t, run.diagnostics, concurrentServiceFailed, concurrentPolicy)
	if !sameWire(run.snapshot.ParticipantExecutionServices, before.ParticipantExecutionServices) {
		t.Fatal("service state was not restored")
	}
}
