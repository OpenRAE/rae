package control

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type readinessFixtureEvaluator struct {
	backend.Evaluator

	truth map[string]any
}

func (e readinessFixtureEvaluator) Start(ctx context.Context, plan binding.EvaluationPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	out, err := e.Evaluator.Start(ctx, plan, snapshot)
	if err == nil && out.Success {
		err = setField(&out.Snapshot.PropositionTruthResults, map[string]any{startAssertion: e.truth})
	}
	return out, err
}

func TestRuntimeEvaluationRejectsTruthForForeignEntries(t *testing.T) {
	for _, fixture := range []struct {
		proposition, state string
	}{
		{startProposition, "succeeded"},
		{"evaluation.proposition.unrelated", "indeterminate"},
	} {
		t.Run(fixture.state, func(t *testing.T) {
			owner, store, plan := plannerRuntimeSource(t, workflowTestSource)
			truth := runStartTruthFixture(fixture.proposition, "true", "declared_state")
			truth["declared_artifact_digest"] = digest.SHA256([]byte("declared fixture"))
			owner.target.components.Evaluator = readinessFixtureEvaluator{owner.target.components.Evaluator, truth}
			registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
			if err != nil {
				t.Fatal(err)
			}
			operation, err := PlanCommand(registered, Evaluation, false)
			if err != nil {
				t.Fatal(err)
			}
			before := store.snapshot.Revision
			receipt, err := owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: operation})
			id, _ := receipt.OperationId.Value()
			if err != nil || store.records[id] == nil {
				t.Fatalf("evaluation submission yielded %v", err)
			}
			status, _ := store.records[id].Status().State.Value()
			released := fixture.state == "succeeded"
			results, _ := store.snapshot.Snapshot.PropositionTruthResults.Value()
			if string(status) != fixture.state || (len(results) == 1) != released || (store.snapshot.Revision > before) != released {
				t.Fatalf("evaluation state %q at revision %d with %d truth results", status, store.snapshot.Revision, len(results))
			}
		})
	}
}

const (
	plainStartParticipant = "participant.behavior.plain"
	gatedStartParticipant = "participant.behavior.waiting"
	startAssertion        = "evaluation.assertion.result"
	startProposition      = "evaluation.proposition.health"
)

func TestRuntimeRunStartupWaitsForBoundParticipantTruth(t *testing.T) {
	prefix, _, _ := strings.Cut(workflowTestSource, "objectives:")
	source := strings.Replace(prefix, "role: postcondition", "role: precondition", 1) + "agents:\n  plain: {role: green}\n  waiting: {role: green, starting_assertions: [result]}\n"
	owner, store, plan := plannerRuntimeConfigured(t, source, func(manifest *binding.BackendManifestV2, components *Components, _ *planning.Options) {
		installRunParticipantFixture(t, manifest, components)
	})
	actor := startupIdentity("operator")
	run, err := owner.Run(t.Context(), actor, owner.scope)
	if err != nil {
		t.Fatal(err)
	}
	advance := func() RunProgress {
		t.Helper()
		out, advanceErr := run.AdvancePlan(t.Context(), actor, plan, "starting-assertions")
		if advanceErr != nil {
			t.Fatal(advanceErr)
		}
		return out
	}
	for phase := range 5 {
		if progress := advance(); progress.State != "progress" || progress.Phase != phase+1 {
			t.Fatalf("phase %d yielded %+v", phase, progress)
		}
	}
	checkDirectParticipantStartWaits(t, owner, store)
	if closeErr := owner.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	owner = reopenWorkflowFixture(t, owner, store)
	run, err = owner.Run(t.Context(), actor, owner.scope)
	if err != nil {
		t.Fatal(err)
	}
	checkRunStartWaiting(t, store, advance())
	putRunStartTruth(t, store, "evaluation.proposition.unrelated", "true")
	checkRunStartWaiting(t, store, advance())
	putRunStartTruth(t, store, startProposition, "false")
	checkRunStartWaiting(t, store, advance())
	collectRunStartTruth(t, owner, store, source, plan.Context().RealizationEnvelope, actor)
	if progress := advance(); progress.State != "progress" || progress.Phase != 6 {
		t.Fatalf("admitted truth did not release the participant: %+v", progress)
	}
	checkRunStarterHistories(t, store, 1)
	if progress := advance(); progress.State != "succeeded" {
		t.Fatalf("released run did not complete: %+v", progress)
	}
	checkRunStarterHistories(t, store, 1)
}

func collectRunStartTruth(t *testing.T, owner *runtimeOwner, store *startupStore, source string, envelope *binding.RealizationEnvelopeV1, actor Identity) {
	t.Helper()
	truth := runStartTruthFixture(startProposition, "true", "declared_state")
	truth["declared_artifact_digest"] = digest.SHA256([]byte("declared fixture"))
	owner.target.components.Evaluator = readinessFixtureEvaluator{owner.target.components.Evaluator, truth}
	scenario, err := sdl.Parse([]byte(source), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := planning.PlanWithManifest(compiled, owner.target.Manifest(),
		planning.Options{Snapshot: &store.snapshot.Snapshot, RefreshEvaluation: true, RealizationEnvelope: envelope})
	if err != nil || !fresh.Plan.Valid() {
		t.Fatalf("evaluation refresh planning failed: %v %+v", err, fresh.Diagnostics)
	}
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), fresh.Plan)
	if err != nil {
		t.Fatal(err)
	}
	evaluate, err := PlanCommand(registered, Evaluation, false)
	if err != nil {
		t.Fatal(err)
	}
	request := Request{Command: evaluate, IdempotencyKey: "publish-readiness"}
	for range 2 {
		receipt, submitErr := owner.Submit(t.Context(), actor, request)
		id, _ := receipt.OperationId.Value()
		if submitErr != nil || store.records[id] == nil {
			t.Fatalf("readiness evaluation yielded %v", submitErr)
		}
		if status, _ := store.records[id].Status().State.Value(); status != "succeeded" {
			t.Fatalf("readiness evaluation ended in %q", status)
		}
	}
}

func checkDirectParticipantStartWaits(t *testing.T, owner *runtimeOwner, store *startupStore) {
	t.Helper()
	command, err := ParticipantCommand(ParticipantCommandInput{
		Initialize: &runtimecontract.EpisodeInitializeRequest{ParticipantAddress: gatedStartParticipant},
	})
	if err != nil {
		t.Fatal(err)
	}
	putRunStartTruth(t, store, startProposition, "true")
	if _, err := owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command}); !errors.Is(err, errParticipantStartWaiting) {
		t.Fatalf("direct initialization before the start phase yielded %v", err)
	}
	putRunStartTruth(t, store, startProposition, "false")
}

func installRunParticipantFixture(t *testing.T, manifest *binding.BackendManifestV2, components *Components) {
	t.Helper()
	var err error
	*manifest, err = stub.Manifest(stub.Options{WithOrchestrator: true, WithEvaluator: true, WithParticipantRuntime: true, WithRealizationEnvelope: true})
	if err != nil {
		t.Fatal(err)
	}
	components.Participant, err = stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
}

func checkRunStartWaiting(t *testing.T, store *startupStore, progress RunProgress) {
	t.Helper()
	if progress.State != "pending" || progress.Phase != 5 {
		t.Fatalf("unverified truth completed the start phase: %+v", progress)
	}
	checkRunStarterHistories(t, store, 0)
}

func checkRunStarterHistories(t *testing.T, store *startupStore, gated int) {
	t.Helper()
	history, _ := store.snapshot.Snapshot.ParticipantEpisodeHistory.Value()
	initializations := func(address string) int {
		count := 0
		for _, row := range history[address] {
			kind, _ := row.EventType.Value()
			if kind == "episode_initialized" {
				count++
			}
		}
		return count
	}
	plainCount, gatedCount := initializations(plainStartParticipant), initializations(gatedStartParticipant)
	if plainCount != 1 || gatedCount != gated {
		t.Fatalf("episode starts: plain %d, gated %d", plainCount, gatedCount)
	}
}

func putRunStartTruth(t *testing.T, store *startupStore, proposition, outcome string) {
	t.Helper()
	document := runStartTruthFixture(proposition, outcome, "declared_state")
	document["declared_artifact_digest"] = digest.SHA256([]byte("declared fixture"))
	if err := setField(&store.snapshot.Snapshot.PropositionTruthResults, map[string]any{startAssertion: document}); err != nil {
		t.Fatal(err)
	}
	store.snapshot.Revision++
}

func runStartTruthFixture(proposition, outcome, basis string) map[string]any {
	return map[string]any{
		"schema_version": "proposition-truth-result/v1", "result_id": "truth:start",
		"proposition_address": proposition, "assertion_address": startAssertion,
		"assertion_polarity": "positive", "proposition_outcome": outcome, "assertion_outcome": outcome,
		"evaluation_basis": basis,
	}
}

func TestRuntimeReadinessTruthRequiresEvidence(t *testing.T) {
	owner, err := contractOwner()
	if err != nil {
		t.Fatal(err)
	}
	for _, basis := range []string{"declared_state", "observed_state"} {
		raw, err := json.Marshal(runStartTruthFixture(startProposition, truthTrue, basis))
		if err != nil {
			t.Fatal(err)
		}
		if owner.CheckPortable("proposition-truth-result-v1", raw, snapshotLimits()) == nil {
			t.Errorf("admitted %s truth without evidence", basis)
		}
	}
}
