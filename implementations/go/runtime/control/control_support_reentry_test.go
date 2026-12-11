package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

func TestRuntimeControlSupportCallbackCannotReenterAdmission(t *testing.T) {
	owner := governedProductionTestOwner(t)
	identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
	resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{retainMonitorResult: true})
	close(resolver.release)
	const participant = "participant.behavior.callback"
	command, err := ParticipantCommand(ParticipantCommandInput{
		Initialize: &runtimecontract.EpisodeInitializeRequest{ParticipantAddress: participant},
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	resolver.checkSupport = func(ctx context.Context) (bool, error) {
		calls++
		receipt, submitErr := owner.Submit(ctx, identity, Request{Command: command, IdempotencyKey: "support-reentry"})
		refusal, ok := errors.AsType[*fault.Error](submitErr)
		if !ok || refusal.Code() != "runtime-extension-reentry" || receipt.OperationId.Present() {
			return false, errors.New("support callback reached reentrant admission")
		}
		if _, bounded := ctx.Deadline(); !bounded {
			return false, errors.New("support callback received no admission deadline")
		}
		return true, nil
	}
	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernedCut(t, component, receipt, "", stateSucceeded, 1, 3)
	snapshot, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	episodes, _ := snapshot.Snapshot.ParticipantEpisodeResults.Value()
	history, _ := snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	_, reentered := episodes[participant]
	if calls == 0 || reentered || len(history[governedTestParticipant]) != 1 {
		t.Fatal("support callback did not leave one parent evaluation and no reentrant episode")
	}
	result, err := transportObject(history[governedTestParticipant][0])
	if err != nil || controlChild(result, "composition")[keyDisposition] != controlEligible {
		t.Fatalf("the bounded support callback changed parent eligibility: %v", err)
	}
}
