package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type refusingParticipantEvaluationStore struct {
	provider.AtomicStore

	proposed provider.Transition
	attempts int
}

func (s *refusingParticipantEvaluationStore) CommitParticipantTransition(_ context.Context, transition provider.Transition) (provider.SnapshotState, error) {
	s.proposed = transition
	s.attempts++
	return provider.SnapshotState{}, errors.New("synthetic participant evaluation commit refusal")
}

func TestRuntimeControlCommitRefusalDiscardsProviderState(t *testing.T) {
	owner := governedProductionTestOwner(t)
	identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
	resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{retainMonitorResult: true, proposeFactState: true})
	close(resolver.release)
	store := &refusingParticipantEvaluationStore{AtomicStore: owner.store}
	owner.store = store
	ctx := t.Context()
	before, err := store.LoadSnapshotState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	audit, err := store.ReadAudit(ctx)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := owner.Submit(ctx, identity, request)
	category, _ := fault.CategoryOf(err)
	if category != fault.EvidenceIntegrity || receipt.OperationId.Present() || store.attempts != 1 || component.calls != 0 {
		t.Fatalf("the failed write did not fence the proposed state and parent effect: %v", err)
	}
	checkRefusedProviderStateWasProposed(t, store.proposed)
	after, err := store.LoadSnapshotState(ctx)
	if err != nil || !sameWire(after, before) {
		t.Fatalf("failed evaluation changed the authoritative snapshot: %v", err)
	}
	events, err := store.ReadAudit(ctx)
	if err != nil || !sameWire(events, audit) {
		t.Fatalf("failed evaluation published audit evidence: %v", err)
	}
}

func checkRefusedProviderStateWasProposed(t *testing.T, transition provider.Transition) {
	t.Helper()
	history, _ := transition.Snapshot.ParticipantControlEvaluationHistory.Value()
	evaluations := history[governedTestParticipant]
	if len(evaluations) != 1 {
		t.Fatalf("write contained %d evaluations, want 1", len(evaluations))
	}
	evaluation, err := transportObject(evaluations[0])
	if err != nil {
		t.Fatal(err)
	}
	proposals := controlList(evaluation["state_proposals"])
	if len(proposals) != 1 || controlChild(evaluation, "composition")[keyDisposition] != controlEligible {
		t.Fatal("write did not contain an eligible evaluation and a state proposal")
	}
	proposal, _ := proposals[0].(map[string]any)
	if controlChild(proposal, "after")["ref"] != "state-tentative" {
		t.Fatal("write did not carry the provider's proposed state")
	}
}

func TestRuntimeControlStateProposalRequiresIndependentAuthorization(t *testing.T) {
	tests := []struct {
		name, state    string
		withhold       bool
		calls, records int
		revision       int64
	}{
		{name: "authorized", state: stateSucceeded, calls: 1, records: 1, revision: 3},
		{name: "authorization withheld", state: stateFailed, withhold: true, revision: 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			owner := governedProductionTestOwner(t)
			identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
			resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{retainMonitorResult: true, proposeFactState: true})
			resolver.withholdProposalAuthority = test.withhold
			close(resolver.release)
			receipt, err := owner.Submit(t.Context(), identity, request)
			if err != nil {
				t.Fatal(err)
			}
			checkGovernedCut(t, component, receipt, "", test.state, test.calls, test.revision)
			snapshot, err := owner.store.LoadSnapshotState(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			history, _ := snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
			if len(resolver.witness.snapshot.AuthorizedStateProposals) != 1 || len(history[governedTestParticipant]) != test.records {
				t.Fatalf("proposal at this authorization cut retained %d evaluation records, want %d", len(history[governedTestParticipant]), test.records)
			}
		})
	}
}
