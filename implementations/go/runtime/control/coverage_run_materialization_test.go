package control

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type recordingOrchestrationMaterializer struct {
	backend.Orchestrator

	operation string
}

func (runtime *recordingOrchestrationMaterializer) Start(_ context.Context, plan binding.OrchestrationPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	operation, _ := plan.OperationId.Value()
	runtime.operation = string(operation)
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
}

type recordingEvaluationMaterializer struct {
	backend.Evaluator

	operation string
}

func (runtime *recordingEvaluationMaterializer) Start(_ context.Context, plan binding.EvaluationPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	operation, _ := plan.OperationId.Value()
	runtime.operation = string(operation)
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
}

func TestRuntimeMaterializationPlanBindsLaterPhasesToRetainedClaim(t *testing.T) {
	owner, _, plan := plannerRuntimeSource(t, workflowTestSource)
	setUp := &recordingOrchestrationMaterializer{}
	evaluate := &recordingEvaluationMaterializer{}
	owner.target.components.Orchestrator = setUp
	owner.target.components.Evaluator = evaluate
	for _, row := range []struct {
		phase     PlanPhase
		operation *string
	}{
		{Orchestration, &setUp.operation},
		{Evaluation, &evaluate.operation},
	} {
		t.Run(string(row.phase), func(t *testing.T) {
			claim, err := owner.bindClaim(startupIdentity("operator"), string(row.phase), "materialization-later-phase",
				requestCommitment{valueFree: digest.SHA256([]byte("fixture phase"))})
			if err != nil {
				t.Fatal(err)
			}
			record, err := owner.newClaim(claim, stateRunning)
			if err != nil {
				t.Fatal(err)
			}
			effect := effectRequest{plan: phaseDocument(plan, row.phase)}
			if bindErr := owner.bindEffectOperation(&effect, record); bindErr != nil {
				t.Fatal(bindErr)
			}
			snapshot := plan.Context().Snapshot
			outcome, err := effect.apply(t.Context(), snapshot)
			id, _ := record.Receipt().OperationId.Value()
			if err != nil || !outcome.Success || *row.operation != `"`+id+`"` || !sameWire(outcome.Snapshot, snapshot) {
				t.Fatalf("later phase did not carry its retained receipt identity: %q, %v", *row.operation, err)
			}
		})
	}
}

type failingPrecedingMaterializationArchive struct {
	materializationArchiveFixture

	failure error
}

func (archive *failingPrecedingMaterializationArchive) ReadMaterialization(context.Context, binding.MaterializationArchiveRecordV1) ([]byte, error) {
	return nil, archive.failure
}

func TestRuntimeAugmentationPredecessorReadbackSkipsOtherRunsAndChecksItsArchive(t *testing.T) {
	var fixtures []materializationFixture
	readMaterializationFixture(t, "../../contract/admission/testdata/materialization-execution.json", &fixtures)
	fixture := fixtures[0]
	record := materializationReportRecord(t, fixture)
	other := record
	if err := setField(&other.RunId, "another-run"); err != nil {
		t.Fatal(err)
	}
	snapshot := fixture.Predecessor
	if err := setField(&snapshot.MaterializationAttestations, []binding.MaterializationArchiveRecordV1{record, other}); err != nil {
		t.Fatal(err)
	}
	source, _ := fixture.Plan.MaterializationSource.Value()
	expected, err := transportObject(source)
	if err != nil {
		t.Fatal(err)
	}
	owner, _ := emptyOwner(t)
	failure := errors.New("retained materialization not available")
	owner.materialization.archive = &failingPrecedingMaterializationArchive{failure: failure}
	_, err = owner.precedingAugmentationContent(t.Context(), expected, snapshot, admission.MaterializationCompilation{})
	if !errors.Is(err, failure) {
		t.Fatalf("missing archive was treated as the original scenario: %v", err)
	}
	owner.materialization.archive = &materializationArchiveFixture{record: record, stored: []byte("not the exact materialized bytes")}
	owner.materialization.compiler = materializationCompilerFixture{fixture.Original, fixture.Current}
	if compiled, err := owner.precedingAugmentationContent(t.Context(), expected, snapshot, admission.MaterializationCompilation{}); err == nil ||
		compiled.FullDocument != nil {
		t.Fatal("foreign archive content was used as the prior phase")
	}
}

type rewritingRunAugmentationCompiler struct{ augmentationCompilerFixture }

func (compiler rewritingRunAugmentationCompiler) CompileAugmentationContent(ctx context.Context, source sdl.ProspectiveContent) (admission.MaterializationCompilation, error) {
	out, err := compiler.augmentationCompilerFixture.CompileAugmentationContent(ctx, source)
	out.Document = []byte(`{"name":"unbound-source"}`)
	return out, err
}

func TestRuntimeAugmentationCompilerMustProjectTheSuppliedContent(t *testing.T) {
	owner, _ := emptyOwner(t)
	validSource := json.RawMessage(`{"name":"example","nodes":{}}`)
	if _, err := owner.projectProspectiveContent(t.Context(), validSource); err == nil {
		t.Fatal("prospective source admitted without an installed compiler")
	}
	owner.materialization.compiler = rewritingRunAugmentationCompiler{}
	for _, raw := range []json.RawMessage{json.RawMessage(`["not a scenario"]`), validSource} {
		if compiled, err := owner.projectProspectiveContent(t.Context(), raw); err == nil || compiled.Document != nil {
			t.Fatalf("unexpected prospective materialization was admitted from %s", raw)
		}
	}
}
