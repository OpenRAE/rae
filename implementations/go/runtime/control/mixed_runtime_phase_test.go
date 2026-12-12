package control

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type mixedEvaluatorFunc func(context.Context, string, binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error)

func (f mixedEvaluatorFunc) EvaluateMixedTransition(ctx context.Context, transition string, snapshot binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error) {
	return f(ctx, transition, snapshot)
}

type mixedStagedCase struct {
	ActivationID string               `json:"activation_id"`
	OperationID  string               `json:"operation_id"`
	After        json.RawMessage      `json:"after"`
	State        string               `json:"state"`
	Diagnostics  []portableDiagnostic `json:"codes"`
}

type mixedStagedReference struct {
	ActivationID string                     `json:"activation_id"`
	Before       binding.RuntimeSnapshotV1  `json:"before"`
	Advance      map[string]mixedStagedCase `json:"advance"`
}

const mixedStagedTransition = "transition.sim-to-emu"

func mixedStagedOwner(t *testing.T, evaluator MixedTransitionEvaluator) (*runtimeOwner, mixedStagedReference) {
	t.Helper()
	owner, store := emptyOwner(t)
	input, _ := mixedRuntimeFixtureAt(t, owner, "mixed-staged.json")
	var ref mixedStagedReference
	raw, err := os.ReadFile("testdata/mixed-staged.json")
	if err != nil || json.Unmarshal(raw, &ref) != nil {
		t.Fatal("staged reference")
	}
	profile, err := transportObject(json.RawMessage(input.Profile.JSON()))
	if err != nil {
		t.Fatal(err)
	}
	input.Transitions = map[string]MixedTransitionEvaluator{}
	for _, value := range requireType[map[string]any](t, profile["transitions"]) {
		transition := requireType[map[string]any](t, value)
		input.Transitions[requireType[string](t, transition["evaluator_ref"])] = evaluator
	}
	installed, err := NewMixedRuntimeBinding(input)
	if err != nil {
		t.Fatal(err)
	}
	owner.mixedRuntime = requireType[*mixedRuntimeInstallation](t, installed)
	store.snapshot.Snapshot = ref.Before
	return owner, ref
}

func permitMixedTransition(_ context.Context, _ string, _ binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error) {
	return MixedTransitionEvaluation{Permitted: true, Attempts: 1, OrderRef: "order:transition:1", EvidenceRefs: []string{"evidence:phase-realization"}, ProvenanceRefs: []string{"provenance:transition-evaluator"}}, nil
}

func applyMixed(t *testing.T, owner *runtimeOwner, request MixedRuntimeRequest) string {
	t.Helper()
	receipt, err := owner.ApplyMixedRuntime(t.Context(), startupIdentity("operator"), request)
	if err != nil {
		t.Fatalf("%s: %v", request.Action, err)
	}
	id, _ := receipt.OperationId.Value()
	return id
}

// The Go history must equal the Python history after operation ID substitution.
func requireMixedHistory(t *testing.T, owner *runtimeOwner, expected mixedStagedCase, activation, advance string) {
	t.Helper()
	body := strings.ReplaceAll(string(expected.After), expected.ActivationID, activation)
	body = strings.ReplaceAll(body, expected.OperationID, advance)
	want, err := transportObject(json.RawMessage(body))
	if err != nil {
		t.Fatal(err)
	}
	state, err := owner.loadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got, err := transportObject(state.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"mixed_composition_states", "mixed_composition_history"} {
		if !sameWire(got[field], want[field]) {
			t.Fatalf("%s differs from Python\n got: %s\nwant: %s", field, requireJSON(t, got[field]), requireJSON(t, want[field]))
		}
	}
	status, err := owner.Operation(t.Context(), startupIdentity("operator"), advance)
	if err != nil {
		t.Fatal(err)
	}
	if value, _ := status.State.Value(); string(value) != expected.State {
		t.Fatalf("state=%s want %s", value, expected.State)
	}
	diagnostics, _ := status.Diagnostics.Value()
	actual, wanted := requireJSON(t, diagnostics), requireJSON(t, expected.Diagnostics)
	var left, right any
	if json.Unmarshal(actual, &left) != nil || json.Unmarshal(wanted, &right) != nil || !sameWire(left, right) {
		t.Fatalf("diagnostics=%s\nwant %s", actual, wanted)
	}
}

func TestMixedAdvanceWithoutInstalledHandoffMatchesReference(t *testing.T) {
	owner, ref := mixedStagedOwner(t, mixedEvaluatorFunc(permitMixedTransition))
	activation := applyMixed(t, owner, MixedRuntimeRequest{Action: "activate", IdempotencyKey: "initial-phase"})
	advance := applyMixed(t, owner, MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "advance"})
	expected := ref.Advance["unbound"]
	expected.ActivationID = ref.ActivationID
	requireMixedHistory(t, owner, expected, activation, advance)
}

func TestMixedEvaluatorFailureMatchesReferenceAndHidesPayload(t *testing.T) {
	const secret = "private evaluator internals"
	cases := map[string]mixedEvaluatorFunc{
		"failed": func(context.Context, string, binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error) {
			return MixedTransitionEvaluation{}, errors.New(secret)
		},
		"invalid": func(context.Context, string, binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error) {
			return MixedTransitionEvaluation{Permitted: true, Attempts: 1, OrderRef: "order:transition:1"}, nil
		},
	}
	for name, evaluator := range cases {
		t.Run(name, func(t *testing.T) {
			owner, ref := mixedStagedOwner(t, evaluator)
			activation := applyMixed(t, owner, MixedRuntimeRequest{Action: "activate", IdempotencyKey: "initial-phase"})
			advance := applyMixed(t, owner, MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "advance"})
			requireMixedHistory(t, owner, ref.Advance[name], activation, advance)
			status, _ := owner.Operation(t.Context(), startupIdentity("operator"), advance)
			if raw, _ := json.Marshal(status); strings.Contains(string(raw), secret) {
				t.Fatal("operation status exposes the evaluator failure")
			}
		})
	}
}

func TestMixedEvaluatorBoundsMatchReference(t *testing.T) {
	cases := map[string]mixedEvaluatorFunc{
		"attempts-over-bound": func(context.Context, string, binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error) {
			return MixedTransitionEvaluation{Permitted: true, Attempts: 2, OrderRef: "order:transition:1", EvidenceRefs: []string{"evidence:phase-realization"}}, nil
		},
		"no-attempt": func(context.Context, string, binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error) {
			return MixedTransitionEvaluation{Permitted: true, OrderRef: "order:transition:1", EvidenceRefs: []string{"evidence:phase-realization"}}, nil
		},
		"empty-order": func(context.Context, string, binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error) {
			return MixedTransitionEvaluation{Permitted: true, Attempts: 1, EvidenceRefs: []string{"evidence:phase-realization"}}, nil
		},
		"blocked": func(ctx context.Context, _ string, _ binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error) {
			<-ctx.Done()
			return permitMixedTransition(ctx, "", binding.RuntimeSnapshotV1{})
		},
	}
	for name, evaluator := range cases {
		t.Run(name, func(t *testing.T) {
			owner, ref := mixedStagedOwner(t, evaluator)
			owner.supervision.Admission = 50 * time.Millisecond
			activation := applyMixed(t, owner, MixedRuntimeRequest{Action: "activate", IdempotencyKey: "initial-phase"})
			advance := applyMixed(t, owner, MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "advance"})
			// Python records each bounded refusal as the same invalid evaluation.
			requireMixedHistory(t, owner, ref.Advance["invalid"], activation, advance)
		})
	}
}

func TestMixedEvaluatorCannotMutateAuthoritativeSnapshot(t *testing.T) {
	evaluator := mixedEvaluatorFunc(func(ctx context.Context, id string, snapshot binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error) {
		states, _ := snapshot.MixedCompositionStates.Value()
		for key := range states {
			delete(states, key)
		}
		var zero binding.RuntimeSnapshotV1
		snapshot.MixedCompositionStates, snapshot.MixedCompositionHistory = zero.MixedCompositionStates, zero.MixedCompositionHistory
		return permitMixedTransition(ctx, id, snapshot)
	})
	owner, ref := mixedStagedOwner(t, evaluator)
	activation := applyMixed(t, owner, MixedRuntimeRequest{Action: "activate", IdempotencyKey: "initial-phase"})
	advance := applyMixed(t, owner, MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "advance"})
	expected := ref.Advance["unbound"]
	expected.ActivationID = ref.ActivationID
	requireMixedHistory(t, owner, expected, activation, advance)
}

func TestMixedReplayReturnsOriginalReceiptWithoutEvaluation(t *testing.T) {
	calls := 0
	owner, _ := mixedStagedOwner(t, mixedEvaluatorFunc(func(ctx context.Context, id string, snapshot binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error) {
		calls++
		return permitMixedTransition(ctx, id, snapshot)
	}))
	activation := applyMixed(t, owner, MixedRuntimeRequest{Action: "activate", IdempotencyKey: "initial-phase"})
	if replay := applyMixed(t, owner, MixedRuntimeRequest{Action: "activate", IdempotencyKey: "initial-phase"}); replay != activation {
		t.Fatal("activation replay changed the receipt")
	}
	if _, err := owner.ApplyMixedRuntime(t.Context(), startupIdentity("operator"), MixedRuntimeRequest{Action: "activate", IdempotencyKey: "second-activation"}); !errors.Is(err, provider.ErrAdmissionStopped) {
		t.Fatalf("second activation: %v", err)
	}
	first := applyMixed(t, owner, MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "advance-once"})
	if replay := applyMixed(t, owner, MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "advance-once"}); replay != first || calls != 1 {
		t.Fatalf("advance replay: same=%v calls=%d", replay == first, calls)
	}
	if _, err := owner.ApplyMixedRuntime(t.Context(), startupIdentity("operator"), MixedRuntimeRequest{Action: "activate", TransitionID: mixedStagedTransition, IdempotencyKey: "initial-phase"}); err == nil {
		t.Fatal("changed intent replayed the original receipt")
	}
}

func TestMixedServiceRefusesMalformedAndUnadmittedRequests(t *testing.T) {
	calls := 0
	owner, _ := mixedStagedOwner(t, mixedEvaluatorFunc(func(ctx context.Context, id string, snapshot binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error) {
		calls++
		return permitMixedTransition(ctx, id, snapshot)
	}))
	service, err := MixedRuntimeServiceFor(owner)
	if err != nil {
		t.Fatal(err)
	}
	actor := startupIdentity("operator")
	for _, request := range []MixedRuntimeRequest{
		{Action: "reset", IdempotencyKey: "a"},
		{Action: "activate", TransitionID: mixedStagedTransition, IdempotencyKey: "b"},
		{Action: "advance", IdempotencyKey: "c"},
	} {
		_, err = service.ApplyMixedRuntime(t.Context(), actor, request)
		if category, _ := fault.CategoryOf(err); category != fault.InvalidInput {
			t.Fatalf("%+v: %v", request, err)
		}
	}
	// A phase cannot advance before activation.
	if _, err = service.ApplyMixedRuntime(t.Context(), actor, MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "early"}); err == nil {
		t.Fatal("inactive composition advanced")
	}
	applyMixed(t, owner, MixedRuntimeRequest{Action: "activate", IdempotencyKey: "initial-phase"})
	if _, err = service.ApplyMixedRuntime(t.Context(), actor, MixedRuntimeRequest{Action: "advance", TransitionID: "transition.unknown", IdempotencyKey: "unknown"}); err == nil {
		t.Fatal("unadmitted transition advanced")
	}
	if _, err = service.ApplyMixedRuntime(t.Context(), startupIdentity(""), MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "anonymous"}); err == nil {
		t.Fatal("invalid identity advanced")
	}
	if calls != 0 {
		t.Fatalf("refused requests called the evaluator %d times", calls)
	}
	bare, _ := emptyOwner(t)
	if _, err = MixedRuntimeServiceFor(bare); err == nil {
		t.Fatal("service exposed without an installation")
	}
}

func TestMixedConcurrentAdvanceCommitsOneClaim(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	owner, _ := mixedStagedOwner(t, mixedEvaluatorFunc(func(ctx context.Context, id string, snapshot binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error) {
		close(started)
		<-release
		return permitMixedTransition(ctx, id, snapshot)
	}))
	applyMixed(t, owner, MixedRuntimeRequest{Action: "activate", IdempotencyKey: "initial-phase"})
	done := make(chan error, 1)
	go func() {
		_, err := owner.ApplyMixedRuntime(context.WithoutCancel(t.Context()), startupIdentity("operator"), MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "advance-a"})
		done <- err
	}()
	<-started
	_, err := owner.ApplyMixedRuntime(t.Context(), startupIdentity("operator"), MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "advance-b"})
	close(release)
	if err == nil {
		t.Fatal("concurrent advance was claimed")
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	state, err := owner.loadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	histories, _ := state.Snapshot.MixedCompositionHistory.Value()
	for _, history := range histories {
		if len(history) != 2 {
			t.Fatalf("history has %d events", len(history))
		}
	}
}

func TestMixedStateRefusesMembershipOutsideAdmittedPhase(t *testing.T) {
	calls := 0
	owner, _ := mixedStagedOwner(t, mixedEvaluatorFunc(func(ctx context.Context, id string, snapshot binding.RuntimeSnapshotV1) (MixedTransitionEvaluation, error) {
		calls++
		return permitMixedTransition(ctx, id, snapshot)
	}))
	applyMixed(t, owner, MixedRuntimeRequest{Action: "activate", IdempotencyKey: "initial-phase"})
	store := requireType[*startupStore](t, owner.store)
	document, err := transportObject(store.snapshot.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range requireType[map[string]any](t, document["mixed_composition_states"]) {
		requireType[map[string]any](t, state)["active_component_ids"] = []any{"sim", "emu"}
	}
	if err = encodeTo(document, &store.snapshot.Snapshot); err != nil {
		t.Fatal(err)
	}
	if _, err = owner.ApplyMixedRuntime(t.Context(), startupIdentity("operator"), MixedRuntimeRequest{Action: "advance", TransitionID: mixedStagedTransition, IdempotencyKey: "advance"}); err == nil || calls != 0 {
		t.Fatalf("tampered membership advanced: calls=%d err=%v", calls, err)
	}
}
