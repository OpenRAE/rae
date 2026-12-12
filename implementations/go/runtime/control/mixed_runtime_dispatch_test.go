package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	runtimestore "github.com/OpenRAE/rae/implementations/go/runtime/store"
)

// The fixtures come from the Python reference profiles of
// test_issue_1016_mixed_runtime_coordination.py, bound to the Go governed
// action fixture addresses.
const (
	mixedDispatchFixture     = "mixed-dispatch.json"
	mixedUnsupportedFixture  = "mixed-dispatch-unsupported.json"
	mixedDispatchComponentID = "sim"
)

type mixedCountingRuntime struct {
	*governedTestBackend

	initializes int
}

func (r *mixedCountingRuntime) Initialize(ctx context.Context, request runtimecontract.EpisodeInitializeRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	r.initializes++
	return r.governedTestBackend.Initialize(ctx, request, snapshot)
}

// failingParticipantStore fails the participant commit whose snapshot holds a
// mixed event of the given kind.
type failingParticipantStore struct {
	provider.AtomicStore

	kind string
}

func (s *failingParticipantStore) CommitParticipantTransition(ctx context.Context, transition provider.Transition) (provider.SnapshotState, error) {
	if slices.Contains(mixedEventKinds(transition.Snapshot), s.kind) {
		return provider.SnapshotState{}, errors.New("composition commit failure")
	}
	return s.AtomicStore.CommitParticipantTransition(ctx, transition)
}

type mixedDispatchCase struct {
	owner       *runtimeOwner
	runtime     *mixedCountingRuntime
	identity    governedTestIdentity
	action      Request
	runID       string
	evaluations *atomic.Int64
}

// newMixedDispatchCase installs and activates the mixed runtime. The base
// target has no participant runtime. With an action, it binds the crossing
// policy and the governed action, and initializes the episode.
func newMixedDispatchCase(t *testing.T, fixture string, store provider.AtomicStore, action bool) mixedDispatchCase {
	t.Helper()
	if store == nil {
		store = runtimestore.NewMemory()
	}
	out := mixedDispatchCase{evaluations: new(atomic.Int64)}
	out.owner = governedProductionTestOwner(t, func(options *Options) { options.Store = store })
	install := func(owner *runtimeOwner, component *governedTestBackend) {
		owner.target.components.Participant = nil
		input, _ := mixedRuntimeFixtureAt(t, owner, fixture)
		input.Transitions = map[string]MixedTransitionEvaluator{}
		profile, err := transportObject(json.RawMessage(input.Profile.JSON()))
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range requireType[map[string]any](t, profile["transitions"]) {
			ref := requireType[string](t, requireType[map[string]any](t, value)["evaluator_ref"])
			input.Transitions[ref] = mixedEvaluatorFunc(func(ctx context.Context, id string, snapshot binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error) {
				out.evaluations.Add(1)
				return permitMixedTransition(ctx, id, snapshot)
			})
		}
		installed, err := NewMixedRuntimeBinding(input)
		if err != nil {
			t.Fatal(err)
		}
		owner.mixedRuntime = requireType[*mixedRuntimeInstallation](t, installed)
		out.runID = owner.mixedRuntime.runID
		out.runtime = &mixedCountingRuntime{governedTestBackend: component}
		owner.mixedRuntime.components[mixedDispatchComponentID].components.Participant = out.runtime
		applyMixed(t, owner, MixedRuntimeRequest{Action: "activate", IdempotencyKey: "initial-phase"})
	}
	out.identity = governedTestIdentity{policyTestIdentity{startupIdentity("operator"), governedTestParticipant, "controller:red"}}
	if action {
		out.identity, out.action, _, _ = prepareGovernedTestAction(t, out.owner, "", install)
		return out
	}
	install(out.owner, bindGovernedTestTarget(t, out.owner))
	return out
}

func (c mixedDispatchCase) initialize(t *testing.T, identity Identity, key string) (binding.OperationReceiptV1, error) {
	t.Helper()
	episode, err := ParticipantCommand(ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{
		ParticipantAddress: governedTestParticipant, EpisodeID: new("episode:governed"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	return c.owner.Submit(t.Context(), identity, Request{Command: episode, IdempotencyKey: key})
}

func mixedEventKinds(snapshot binding.RuntimeSnapshotV1) []string {
	var document struct {
		Histories map[string][]struct {
			EventKind string `json:"event_kind"`
		} `json:"mixed_composition_history"`
	}
	if encodeTo(snapshot, &document) != nil {
		return nil
	}
	var kinds []string
	for _, rows := range document.Histories {
		for _, row := range rows {
			kinds = append(kinds, row.EventKind)
		}
	}
	return kinds
}

func mixedEvents(t *testing.T, owner *runtimeOwner) []map[string]any {
	t.Helper()
	state, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	document, err := transportObject(state.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	histories, _ := document["mixed_composition_history"].(map[string]any)
	var out []map[string]any
	for _, rows := range histories {
		for _, row := range requireType[[]any](t, rows) {
			out = append(out, requireType[map[string]any](t, row))
		}
	}
	return out
}

func requireMixedKinds(t *testing.T, owner *runtimeOwner, want ...string) []map[string]any {
	t.Helper()
	events := mixedEvents(t, owner)
	var kinds []string
	for _, event := range events {
		kinds = append(kinds, requireType[string](t, event["event_kind"]))
	}
	if !slices.Equal(kinds, want) {
		t.Fatalf("mixed history = %v, want %v", kinds, want)
	}
	return events
}

func mixedOperationState(t *testing.T, owner *runtimeOwner, receipt binding.OperationReceiptV1) string {
	t.Helper()
	id, _ := receipt.OperationId.Value()
	records, err := owner.store.LoadRecords(t.Context())
	if err != nil || records[id] == nil {
		t.Fatalf("operation %s: %v", id, err)
	}
	state, _ := records[id].Status().State.Value()
	return string(state)
}

func mixedLifecycleKinds() []string {
	return []string{"phase-activated", "lifecycle-decision", "lifecycle-attempt", "lifecycle-result"}
}

// test_action_dispatch_commits_exact_provider_cut_before_effect (lifecycle part).
func TestMixedLifecycleCommitsProviderCutBeforeEffect(t *testing.T) {
	c := newMixedDispatchCase(t, mixedDispatchFixture, nil, false)
	initialize, err := c.initialize(t, c.identity, "mixed-initialize")
	if err != nil {
		t.Fatal(err)
	}
	replay, err := c.initialize(t, c.identity, "mixed-initialize")
	if err != nil || !sameWire(replay.OperationId, initialize.OperationId) || c.runtime.initializes != 1 {
		t.Fatalf("lifecycle replay: %v after %d calls", err, c.runtime.initializes)
	}
	if state := mixedOperationState(t, c.owner, initialize); state != stateSucceeded {
		t.Fatalf("lifecycle = %s", state)
	}
	events := requireMixedKinds(t, c.owner, mixedLifecycleKinds()...)
	id, _ := initialize.OperationId.Value()
	if events[2]["event_id"] != "composition:"+id+":lifecycle-attempt" || events[2]["component_id"] != mixedDispatchComponentID ||
		events[3]["disposition"] != "succeeded" {
		t.Fatalf("lifecycle facts = %v", events[1:])
	}
}

// test_action_dispatch_commits_exact_provider_cut_before_effect (action part).
func TestMixedActionDispatchCommitsProviderCutBeforeEffect(t *testing.T) {
	c := newMixedDispatchCase(t, mixedDispatchFixture, nil, true)
	receipt, err := c.owner.Submit(t.Context(), c.identity, c.action)
	if err != nil {
		t.Fatal(err)
	}
	if state := mixedOperationState(t, c.owner, receipt); state != stateSucceeded || c.runtime.calls != 1 || c.runtime.initializes != 1 {
		t.Fatalf("action = %s after %d calls", state, c.runtime.calls)
	}
	events := requireMixedKinds(t, c.owner, append(slices.Clone(mixedLifecycleKinds()), "decision", "attempt", "result")...)
	decision := events[4]
	if decision["allocation_id"] != "allocation.action" || decision["component_id"] != mixedDispatchComponentID || decision["crossing_event_ref"] == nil {
		t.Fatalf("decision = %v", decision)
	}
	id, _ := receipt.OperationId.Value()
	if events[5]["event_id"] != "composition:"+id+":attempt" || events[6]["predecessor_event_id"] != events[5]["event_id"] {
		t.Fatal("the attempt and result facts are not bound to the operation")
	}
	retained, err := c.owner.Submit(t.Context(), c.identity, c.action)
	if err != nil || !sameWire(retained.OperationId, receipt.OperationId) || c.runtime.calls != 1 {
		t.Fatalf("action replay: %v after %d calls", err, c.runtime.calls)
	}
}

// test_backend_rejection_appends_failure_without_delivery.
func TestMixedBackendRejectionAppendsFailure(t *testing.T) {
	c := newMixedDispatchCase(t, mixedDispatchFixture, nil, true)
	c.runtime.fail = true
	receipt, err := c.owner.Submit(t.Context(), c.identity, c.action)
	if err != nil {
		t.Fatal(err)
	}
	if state := mixedOperationState(t, c.owner, receipt); state != stateFailed || c.runtime.calls != 1 {
		t.Fatalf("action = %s after %d calls", state, c.runtime.calls)
	}
	requireMixedKinds(t, c.owner, append(slices.Clone(mixedLifecycleKinds()), "decision", "attempt", "result", "failure")...)
}

// test_failed_decision_commit_invokes_no_component_and_publishes_no_cut.
func TestMixedFailedDecisionCommitInvokesNoComponent(t *testing.T) {
	store := &failingParticipantStore{AtomicStore: runtimestore.NewMemory(), kind: "attempt"}
	c := newMixedDispatchCase(t, mixedDispatchFixture, store, true)
	if _, err := c.owner.Submit(t.Context(), c.identity, c.action); err == nil {
		t.Fatal("the action ran without its durable provider cut")
	}
	if c.runtime.calls != 0 {
		t.Fatal("the component ran before its provider cut was durable")
	}
	requireMixedKinds(t, c.owner, mixedLifecycleKinds()...)
}

// test_failed_lifecycle_cut_commit_invokes_no_component.
func TestMixedFailedLifecycleCutInvokesNoComponent(t *testing.T) {
	store := &failingParticipantStore{AtomicStore: runtimestore.NewMemory(), kind: "lifecycle-attempt"}
	c := newMixedDispatchCase(t, mixedDispatchFixture, store, false)
	if _, err := c.initialize(t, c.identity, ""); err == nil {
		t.Fatal("the lifecycle ran without its durable provider cut")
	}
	if c.runtime.initializes != 0 {
		t.Fatal("the component ran before its lifecycle cut was durable")
	}
	requireMixedKinds(t, c.owner, "phase-activated")
}

// test_unsupported_admitted_capability_invokes_no_component_and_publishes_no_delivery.
func TestMixedUnsupportedCapabilityInvokesNoComponent(t *testing.T) {
	c := newMixedDispatchCase(t, mixedUnsupportedFixture, nil, true)
	receipt, err := c.owner.Submit(t.Context(), c.identity, c.action)
	if err != nil {
		t.Fatal(err)
	}
	if state := mixedOperationState(t, c.owner, receipt); state != stateFailed || c.runtime.calls != 0 {
		t.Fatalf("action = %s after %d calls", state, c.runtime.calls)
	}
	requireMixedKinds(t, c.owner, mixedLifecycleKinds()...)
	cut, err := c.owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	history, _ := cut.Snapshot.ParticipantCrossingHistory.Value()
	rows := history[governedTestParticipant]
	var decision map[string]any
	if raw, marshalErr := json.Marshal(rows[len(rows)-1]); marshalErr != nil || json.Unmarshal(raw, &decision) != nil {
		t.Fatal("crossing decision")
	}
	occurrence, _ := decision["occurrence"].(map[string]any)
	gates, _ := occurrence["gates"].(map[string]any)
	if occurrence["disposition"] != policyUnsupported || gates["backend_support"] != policyUnsupported {
		t.Fatalf("crossing decision = %v", occurrence)
	}
}

// The lifecycle refuses before any claim when the identity does not bind the
// allocated controller.
func TestMixedLifecycleRefusesForeignController(t *testing.T) {
	c := newMixedDispatchCase(t, mixedDispatchFixture, nil, false)
	foreign := c.identity
	foreign.controller = "controller:blue"
	if _, err := c.initialize(t, foreign, ""); err == nil {
		t.Fatal("a foreign controller started the participant")
	}
	if c.runtime.initializes != 0 {
		t.Fatal("the component ran for a foreign controller")
	}
	requireMixedKinds(t, c.owner, "phase-activated")
}

// A mixed runtime admits participant actions only through the crossing path.
func TestMixedRefusesUngovernedParticipantAction(t *testing.T) {
	c := newMixedDispatchCase(t, mixedDispatchFixture, nil, true)
	action, err := ParticipantCommand(ParticipantCommandInput{Action: governedActionFixture(t, c.owner.validator)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.owner.Submit(t.Context(), c.identity, Request{Command: action}); err == nil || c.runtime.calls != 0 {
		t.Fatalf("an ungoverned action reached the component: %v", err)
	}
}

// mixedContradictingRuntime returns an initialization result whose episode
// history the installed policy does not admit.
type mixedContradictingRuntime struct{ *mixedCountingRuntime }

func (r mixedContradictingRuntime) Initialize(ctx context.Context, request runtimecontract.EpisodeInitializeRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	result, err := r.mixedCountingRuntime.Initialize(ctx, request, snapshot)
	if err != nil || !result.Success {
		return result, err
	}
	document, err := transportObject(result.Snapshot)
	if err != nil {
		return result, err
	}
	histories, _ := document[episodeHistory].(map[string]any)
	rows, _ := histories[governedTestParticipant].([]any)
	if len(rows) == 0 {
		return result, errors.New("initialization recorded no episode history")
	}
	last, ok := rows[len(rows)-1].(map[string]any)
	if !ok {
		return result, errors.New("initialization recorded a malformed episode history")
	}
	last["terminal_reason"] = "completed"
	err = encodeTo(document, &result.Snapshot)
	return result, err
}

func mixedReceiptCodes(t *testing.T, owner *runtimeOwner, receipt binding.OperationReceiptV1) (string, []string) {
	t.Helper()
	id, _ := receipt.OperationId.Value()
	records, err := owner.store.LoadRecords(t.Context())
	if err != nil || records[id] == nil {
		t.Fatalf("operation %s: %v", id, err)
	}
	status := records[id].Status()
	state, _ := status.State.Value()
	diagnostics, _ := status.Diagnostics.Value()
	var codes []string
	for _, item := range diagnostics {
		code, _ := item.Code.Value()
		codes = append(codes, code)
	}
	return string(state), codes
}

// An authored episode policy refuses an unadmitted lifecycle request before
// any mixed dispatch fact or component call.
func TestMixedLifecycleEpisodePolicyRefusesBeforeDispatch(t *testing.T) {
	c := newMixedDispatchCase(t, mixedDispatchFixture, nil, false)
	if _, err := c.initialize(t, c.identity, "mixed-initialize"); err != nil {
		t.Fatal(err)
	}
	c.owner.episodes = &participantEpisodeInstallation{policies: []episodePolicy{{Participants: []string{governedTestParticipant}}}}
	before := mixedEvents(t, c.owner)
	records, err := c.owner.store.LoadRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	command, err := ParticipantCommand(ParticipantCommandInput{Terminate: &runtimecontract.EpisodeTerminateRequest{
		ParticipantAddress: governedTestParticipant, TerminalReason: "completed",
	}})
	if err != nil {
		t.Fatal(err)
	}
	// The reference refuses before the claim: no operation, fact or call.
	_, err = c.owner.Submit(t.Context(), c.identity, Request{Command: command, IdempotencyKey: "unadmitted-terminate"})
	if !errors.Is(err, provider.ErrConflict) || len(mixedEvents(t, c.owner)) != len(before) {
		t.Fatalf("refused terminate = %v; events %d -> %d", err, len(before), len(mixedEvents(t, c.owner)))
	}
	if after, loadErr := c.owner.store.LoadRecords(t.Context()); loadErr != nil || len(after) != len(records) {
		t.Fatalf("refused terminate claimed an operation: %d -> %d %v", len(records), len(after), loadErr)
	}
}

// A lifecycle result that contradicts the installed episode policy is
// unverified. The effect ran, so the operation is indeterminate.
func TestMixedLifecycleContradictingEpisodeResultIsIndeterminate(t *testing.T) {
	c := newMixedDispatchCase(t, mixedDispatchFixture, nil, false)
	c.owner.mixedRuntime.components[mixedDispatchComponentID].components.Participant = mixedContradictingRuntime{c.runtime}
	c.owner.episodes = &participantEpisodeInstallation{policies: []episodePolicy{{Participants: []string{governedTestParticipant}}}}
	receipt, err := c.initialize(t, c.identity, "contradicting-initialize")
	if err != nil {
		t.Fatal(err)
	}
	state, codes := mixedReceiptCodes(t, c.owner, receipt)
	if state != stateIndeterminate || !slices.Contains(codes, episodeResultUnproved) || c.runtime.initializes != 1 {
		t.Fatalf("contradicting result = %s %v after %d calls", state, codes, c.runtime.initializes)
	}
	kinds := mixedEventKinds(committedSnapshot(t, c.owner))
	if slices.Contains(kinds, "lifecycle-result") || kinds[len(kinds)-1] != "lifecycle-attempt" {
		t.Fatalf("an unverified result appended history: %v", kinds)
	}
}
