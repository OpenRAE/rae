package control

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/trial"
	"github.com/OpenRAE/rae/implementations/go/runtime/experiment"
)

type trialArchiveFixture struct {
	TrialArchiveOwner

	candidate binding.ExperimentRunV1
	written   binding.ExperimentRunV1
	request   TrialUnitRequest
	results   []TrialUnitResult
}

func (fixture *trialArchiveFixture) WriteRun(ctx context.Context, record binding.ExperimentRunV1) error {
	if ctx.Value(extensionContextKey{}) == nil {
		return errors.New("archive write lacked extension scope")
	}
	fixture.written = record
	return nil
}

func (fixture *trialArchiveFixture) ReadRun(ctx context.Context, id, version string) (binding.ExperimentRunV1, error) {
	if ctx.Value(extensionContextKey{}) == nil {
		return binding.ExperimentRunV1{}, errors.New("archive read lacked extension scope")
	}
	writtenID, _ := fixture.written.RunId.Value()
	writtenVersion, _ := fixture.written.RunVersion.Value()
	if id != writtenID || version != writtenVersion {
		return binding.ExperimentRunV1{}, errors.New("different archive version")
	}
	return fixture.written, nil
}

func (fixture *trialArchiveFixture) BuildRun(ctx context.Context, request TrialUnitRequest, _ trial.Realization,
	results []TrialUnitResult) (binding.ExperimentRunV1, error) {
	if ctx.Value(extensionContextKey{}) == nil {
		return binding.ExperimentRunV1{}, errors.New("unbound archive callback")
	}
	fixture.request, fixture.results = request, results
	return fixture.candidate, nil
}

func TestRuntimeTrialArchiveJoinsReceiptsAndEvidenceByAttempt(t *testing.T) {
	owner, store := emptyOwner(t)
	request := trialRequestFixture(t)
	archive := &trialArchiveFixture{}
	readMaterializationFixture(t, "../../../../contracts/fixtures/experiment-core/experiment-run-v1/valid/reference.json", &archive.candidate)
	source := trialArchiveSource(t, owner, store, request)
	got, err := (trialRunArchive{owner: archive}).BuildRun(t.Context(), source)
	if err != nil || !sameCarrier(got, archive.candidate) || archive.request.ExecutionAttemptID != "trial-attempt-2" || len(archive.results) != 2 {
		t.Fatalf("archive did not use the retained second attempt and both attempt cuts: %v", err)
	}
	for i, attempt := range []string{"trial-attempt-1", "trial-attempt-2"} {
		row := archive.results[i]
		if len(row.OperationReceipts) != 1 || !sameCarrier(row.OperationReceipts[0], source.OperationReceipts[i]) ||
			!sameCarrier(row.ExecutionSnapshot, source.ExecutionSnapshots[attempt]) || len(row.CleanupEvidence) != 1 || len(row.Evidence) != 1 {
			t.Fatalf("archive mixed the result sources for %s", attempt)
		}
	}
	checkTrialArchiveReadback(t, trialRunArchive{owner: archive}, got)
}

func checkTrialArchiveReadback(t *testing.T, archive trialRunArchive, record binding.ExperimentRunV1) {
	t.Helper()
	if err := archive.WriteRun(t.Context(), record); err != nil {
		t.Fatal(err)
	}
	id, _ := record.RunId.Value()
	version, _ := record.RunVersion.Value()
	read, err := archive.ReadRun(t.Context(), id, version)
	if err != nil || !sameCarrier(read, record) {
		t.Fatalf("archive did not read the retained run version: %v", err)
	}
	if _, err := archive.ReadRun(t.Context(), id, "unrelated-version"); err == nil {
		t.Fatal("archive returned a different version under an unverified reference")
	}
}

func trialArchiveSource(t *testing.T, owner *runtimeOwner, store *startupStore, request TrialUnitRequest) experiment.RecordSource {
	t.Helper()
	source := experiment.RecordSource{Plan: request.Plan, RunID: "run-a", Realization: trial.Realization{
		SnapshotDigest: request.InstantiatedSDLDigest, ProvisioningPlan: request.ProvisioningPlan,
		OrchestrationPlan: request.OrchestrationPlan, EvaluationPlan: request.EvaluationPlan},
		ExecutionSnapshots: map[string]binding.RuntimeSnapshotV1{}, OperationRefs: map[string][]string{}}
	var cleanup binding.TrialCleanupReceiptV1
	readMaterializationFixture(t, "../../../../contracts/fixtures/control-plane/trial-cleanup-receipt-v1/valid/cancellation.json", &cleanup)
	var evidence binding.ExperimentEvidenceRecordV1
	readMaterializationFixture(t, "../../../../contracts/fixtures/experiment-core/experiment-evidence-record-v1/valid/reference.json", &evidence)
	for slot, id := range []string{"trial-attempt-1", "trial-attempt-2"} {
		source.Attempts = append(source.Attempts, archivedTrialDecision(t, map[string]any{
			"schema_version": "runtime-trial-attempt/v1", "experiment_id": "trial-archive", "plan_entry_id": request.PlanEntryID,
			"run_id": source.RunID, "attempt": slot + 1, "execution_attempt_id": id, "started_at": "2026-01-02T00:00:00Z", "deadline": "2026-01-02T00:01:00Z",
		}))
		source.Observations = append(source.Observations, archivedTrialObservationDecision(t, id, map[string]any{
			"kind": "capture", "complete": true, "evidence": []binding.ExperimentEvidenceRecordV1{evidence},
		}), archivedTrialObservationDecision(t, id, map[string]any{
			"kind": cleanupPhase, "receipt": cleanup, "evidence": []binding.ExperimentEvidenceRecordV1{evidence},
		}))
		putTrialArchiveReceipt(t, owner, store, &source, id, slot == 1)
	}
	return source
}

func putTrialArchiveReceipt(t *testing.T, owner *runtimeOwner, store *startupStore, source *experiment.RecordSource, attempt string, withClock bool) {
	t.Helper()
	snapshot := store.snapshot.Snapshot
	if withClock {
		installReferenceTimeState(t, &snapshot)
	}
	source.ExecutionSnapshots[attempt] = snapshot
	claim, err := owner.bindClaim(startupIdentity("operator"), provisioningDomain, attempt,
		requestCommitment{valueFree: digest.SHA256([]byte("retained trial " + attempt))})
	if err != nil {
		t.Fatal(err)
	}
	record, err := owner.newClaim(claim, stateAccepted)
	if err != nil {
		t.Fatal(err)
	}
	receipt := record.Receipt()
	id, _ := receipt.OperationId.Value()
	source.OperationReceipts = append(source.OperationReceipts, receipt)
	source.OperationRefs[attempt] = []string{id}
}

//nolint:ireturn // Only the experiment journal owner seals decisions.
func archivedTrialObservationDecision(t *testing.T, attempt string, facts map[string]any) experiment.Decision {
	t.Helper()
	return archivedTrialDecision(t, map[string]any{"schema_version": "runtime-trial-observation/v1", "execution_attempt_id": attempt, "observation": facts})
}

//nolint:ireturn // Only the experiment journal owner seals decisions.
func archivedTrialDecision(t *testing.T, decision map[string]any) experiment.Decision {
	t.Helper()
	raw, err := json.Marshal(decision)
	if err != nil {
		t.Fatal(err)
	}
	result, err := experiment.DecodeDecision(raw)
	if err != nil {
		t.Fatal(err)
	}
	return result
}
