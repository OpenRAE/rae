package conformance

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type boundaryModularHarness []ModularCase

func (h boundaryModularHarness) Cases(context.Context, Target) ([]ModularCase, error) { return h, nil }

func boundaryModularCase(t *testing.T) (Target, ModularCase) {
	t.Helper()
	target, input := participantLiveFixture(t, "permit")
	input.Runtime.Store = nil
	return target, ModularCase{Name: "measured-replay", Obligation: "duplicate", Runtime: input.Runtime,
		Identity: input.Identity, Participant: input.Participant, Episode: input.Episode,
		Steps:         []ModularStep{{Action: &input.Action}, {Action: &input.Action}, {Reopen: true}, {Action: &input.Action}},
		ExpectedCalls: map[string]int{"participant_runtime.admit_action": 1},
		Cleanup:       func(context.Context) ([]string, error) { return nil, nil }}
}

func TestModularBoundaryReplayCannotReplaceControlEvidence(t *testing.T) {
	target, probe := boundaryModularCase(t)
	observed, cleaned := 0, 0
	probe.Observe = func(ctx context.Context, plane control.ControlPlane) ([]portable.ModularOwnerObservation, error) {
		observed++
		_, err := plane.Snapshot(ctx, probe.Identity)
		return nil, err
	}
	probe.Cleanup = func(context.Context) ([]string, error) { cleaned++; return nil, nil }
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	report, err := runner.CheckModular(t.Context(), target, boundaryModularHarness{probe}, ModularSelection{Obligations: []string{"duplicate"}, StoreRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed || len(report.Cases) != 1 || report.Cases[0].Outcome == portable.OutcomeUnsupported {
		t.Fatal("ordinary action replay proved a modular control obligation")
	}
	result := report.Cases[0]
	evidence := result.ModularControl
	if evidence.ExactReplays != 2 || !evidence.ReplayedAfterReopen || !evidence.Reopened || evidence.ActualCalls["participant_runtime.admit_action"] != 1 || observed != 1 || cleaned != 1 || result.CleanupVerified == nil || !*result.CleanupVerified {
		t.Fatalf("durable replay or independent closure was lost: %+v, observed %d, cleaned %d", evidence, observed, cleaned)
	}
	if len(evidence.ArtifactDigests) < 3 || len(result.EvidenceRefs) < 3 || len(result.Accounted) != 1 {
		t.Fatal("measured evidence did not reach the report")
	}
}

func TestModularBoundaryInvalidCommandsCannotProveRefusalCause(t *testing.T) {
	target, probe := boundaryModularCase(t)
	owner, err := openProbe(t.Context(), target, probe.Runtime, newCounts())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := closeProbe(t.Context(), owner.plane); closeErr != nil {
			t.Error(closeErr)
		}
	})
	var plan planning.ExecutionPlan
	for _, step := range []ModularStep{
		{}, {Action: &ActionInput{}, Dispatch: "other"},
		{Selection: &control.ParticipantSelectionRequest{}}, {Control: &ControlInput{}},
		{Projection: &ProjectionInput{}}, {Inject: &binding.InjectTriggerRequestV1{}},
		{Provisioning: &plan}, {Resolve: &control.ResolutionRequest{}}, {Dispatch: "unknown"},
	} {
		step.ExpectRefusal = true
		measured := newModularMeasurement()
		callErr := driveModular(t.Context(), owner, probe, step, measured)
		if callErr == nil && measured.refusals != 1 {
			t.Fatal("invalid command produced neither a refusal nor an error")
		}
		if modularChecks(probe, measured) || len(measured.counts.snapshot()) != 0 {
			t.Fatal("an unrelated command refusal proved the selected obligation")
		}
	}
}

func TestModularBoundaryCallbacksCannotInventStepsOrCleanup(t *testing.T) {
	for _, variant := range []string{"prepare-error", "prepare-recursive", "prepare-many", "observe-error", "observe-overflow", "cleanup-residual"} {
		t.Run(variant, func(t *testing.T) {
			target, probe := boundaryModularCase(t)
			probe.Steps = []ModularStep{{Reopen: true}}
			callbackErr := configureBoundaryCallback(&probe, variant)
			runner, err := New("12.0.0")
			if err != nil {
				t.Fatal(err)
			}
			measured, err := runner.executeModular(t.Context(), target, probe, t.TempDir())
			checkBoundaryCallbackResult(t, variant, measured, err, *callbackErr)
		})
	}
}

func TestModularBoundaryReplayRejectsChangedCallsAndEffects(t *testing.T) {
	m := newModularMeasurement()
	step := ModularStep{Dispatch: "participant:probe"}
	if _, err := modularReplayOutput(step, "not owner effects"); err == nil {
		t.Fatal("untyped effect output was accepted")
	}
	if _, err := modularReplayOutput(step, []control.EffectRealization{{EffectID: "effect", Disposition: "applied"}}); err == nil {
		t.Fatal("an effect without its admitted binding was accepted")
	}
	if err := m.recordStepOutput(step, []control.EffectRealization{}, "replay", "cut", "cut", nil); err != nil {
		t.Fatal(err)
	}
	m.counts.add("unexpected-effect")
	if err := m.recordStepOutput(step, []control.EffectRealization{}, "replay", "cut", "cut", nil); err != nil {
		t.Fatal(err)
	}
	if m.duplicateStable || m.exactReplays != 1 {
		t.Fatal("a redispatched effect was reported as stable replay")
	}
	m = newModularMeasurement()
	for _, disposition := range []string{"applied", "refused"} {
		if err := m.recordStepOutput(ModularStep{}, []control.EffectRealization{{EffectID: "effect", Disposition: disposition}}, "", "", "", nil); err != nil {
			t.Fatal(err)
		}
	}
	if m.duplicateStable || m.outcomes["effect"] != "refused" {
		t.Fatal("contradicting owner outcomes were hidden")
	}
}

func TestModularBoundaryArtifactsBindRetainedEffectsAndSupport(t *testing.T) {
	for _, vector := range readModularJudgments(t) {
		if len(vector.Evaluations) == 0 {
			continue
		}
		measured := vector.measurement()
		measured.snapshotDigest = "snapshot:retained"
		measured.invocationDigest = "invocation:retained"
		artifacts := modularArtifacts(ModularCase{}, measured)
		checkBoundaryArtifacts(t, artifacts)
		before := artifacts["evaluations"]
		measured.evaluations = append(slices.Clone(measured.evaluations), map[string]any{"evaluation_id": "additional-cut"})
		if modularArtifacts(ModularCase{}, measured)["evaluations"] == before {
			t.Fatal("additional retained evaluation reused the old commitment")
		}
		for _, support := range modularSupport(vector.Evaluations) {
			if !strings.HasPrefix(stringValue(support, "obligation_digest"), "sha256:") || !strings.HasPrefix(stringValue(support, "constraints_digest"), "sha256:") {
				t.Fatal("support disclosed uncommitted obligation or constraint values")
			}
		}
	}
}

func TestModularBoundaryClaimRequiresOwnerRecordAndMatchingCause(t *testing.T) {
	target, probe := boundaryModularCase(t)
	probe.Steps = []ModularStep{probe.Steps[0]}
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	measured, err := runner.executeModular(t.Context(), target, probe, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for id, record := range measured.records {
		if recordState(record) != stateSucceeded {
			t.Fatal("fixture did not retain successful operations")
		}
		if !modularParentSucceeded(measured, id) {
			t.Fatal("retained success was not recognized")
		}
		_ = participantPayload(record)
	}
	if modularParentSucceeded(measured, "absent") {
		t.Fatal("missing owner record supplied success")
	}
	for _, obligation := range []string{"effect:handoff", "final-sink", modularAuthoredRecovery} {
		measured.outcomes = map[string]string{"effect": "applied"}
		candidate := probe
		candidate.Obligation = obligation
		candidate.ExpectedEffects = measured.outcomes
		if modularChecks(candidate, measured) {
			t.Fatal("an absent effect owner or final-sink refusal was accepted")
		}
	}
}

func TestModularBoundaryIndependentRefusalCannotHideAnEffect(t *testing.T) {
	for _, vector := range readModularJudgments(t) {
		if !vector.Negative || !vector.Accepted {
			continue
		}
		m := vector.measurement()
		m.refusals = 1
		candidate := ModularCase{Obligation: vector.Obligation, Participant: vector.Participant, Steps: []ModularStep{{Dispatch: "measured"}}, ExpectedCalls: vector.Counts, ExpectedEffects: vector.Outcomes}
		for _, e := range parentEvaluations(m) {
			candidate.ExpectedCompositions = append(candidate.ExpectedCompositions, composition(e))
		}
		if mapHasValue(m.outcomes, "applied") || len(m.counts.snapshot()) > 0 {
			continue
		}
		if !modularChecks(candidate, m) {
			t.Fatalf("independent refusal cause %s was lost", vector.Name)
		}
		if !slices.Contains(m.refusalCauses, vector.Obligation) {
			t.Fatal("selected refusal cause was not retained")
		}
		m.counts.add("unexpected-effect")
		if modularChecks(candidate, m) {
			t.Fatal("refusal passed after an unexpected native effect")
		}
	}
}

func configureBoundaryCallback(probe *ModularCase, variant string) *error {
	var callbackErr error
	switch variant {
	case "prepare-error", "prepare-recursive", "prepare-many":
		probe.Steps = []ModularStep{{Prepare: func(context.Context, control.ControlPlane, []binding.OperationReceiptV1) (ModularStep, error) {
			return boundaryPreparedStep(variant, &callbackErr)
		}}}
	case "observe-error":
		probe.Observe = func(context.Context, control.ControlPlane) ([]portable.ModularOwnerObservation, error) {
			callbackErr = errors.New("synthetic observation failure")
			return nil, callbackErr
		}
	case "observe-overflow":
		probe.Observe = func(context.Context, control.ControlPlane) ([]portable.ModularOwnerObservation, error) {
			return make([]portable.ModularOwnerObservation, 257), nil
		}
	case "cleanup-residual":
		probe.Cleanup = func(context.Context) ([]string, error) { return []string{"synthetic residual"}, nil }
	}
	return &callbackErr
}
func boundaryPreparedStep(variant string, callbackErr *error) (ModularStep, error) {
	switch variant {
	case "prepare-error":
		*callbackErr = errors.New("synthetic callback failure")
		return ModularStep{}, *callbackErr
	case "prepare-recursive":
		return ModularStep{Prepare: func(context.Context, control.ControlPlane, []binding.OperationReceiptV1) (ModularStep, error) {
			return ModularStep{}, nil
		}}, nil
	default:
		return ModularStep{Reopen: true, Dispatch: "other"}, nil
	}
}

func checkBoundaryArtifacts(tb testing.TB, artifacts map[string]string) {
	tb.Helper()
	for _, key := range []string{"snapshot", "ledger", "invocations", "effects", "evaluations", "cut", "policy", "run", "trigger"} {
		if artifacts[key] == "" {
			tb.Fatalf("artifact %s was omitted", key)
		}
	}
}

func checkBoundaryCallbackResult(t *testing.T, variant string, measured *modularMeasurement, err, callbackErr error) {
	t.Helper()
	if variant == "cleanup-residual" {
		if err != nil || measured.cleanupVerified || len(measured.residual) != 1 || measured.residual[0] == "synthetic residual" {
			t.Fatal("cleanup trusted a residual or exposed its value")
		}
	} else if err == nil || len(measured.observations) != 0 {
		t.Fatal("invalid callback was accepted")
	}
	if callbackErr != nil && (errors.Is(err, callbackErr) || strings.Contains(err.Error(), callbackErr.Error())) {
		t.Fatal("foreign callback details escaped the safe error boundary")
	}
}
