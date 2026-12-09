package control

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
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
	resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{
		retainMonitorResult: true, stateProposals: map[string]string{"fact": "state-tentative"},
	})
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
	history, _ := store.proposed.Snapshot.ParticipantControlEvaluationHistory.Value()
	checkProposedProviderState(t, history[governedTestParticipant])
	after, err := store.LoadSnapshotState(ctx)
	if err != nil || !sameWire(after, before) {
		t.Fatalf("failed evaluation changed the authoritative snapshot: %v", err)
	}
	events, err := store.ReadAudit(ctx)
	if err != nil || !sameWire(events, audit) {
		t.Fatalf("failed evaluation published audit evidence: %v", err)
	}
}

func checkProposedProviderState(t *testing.T, evaluations []map[string]json.RawMessage) {
	t.Helper()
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
	if !sameWire(proposal["after"], witnessReference("provider-state", "state-tentative", controlWitnessDigest)) {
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
			identity, request, policy, component := prepareGovernedTestAction(t, owner, "", nil)
			owner.crossing = &disjointCrossingPolicy{governedTestPolicy: policy}
			resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{
				retainMonitorResult: true, stateProposals: map[string]string{"fact": "state-tentative"},
			})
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
			evaluations := history[governedTestParticipant]
			if len(resolver.witness.snapshot.AuthorizedStateProposals) != 1 || len(evaluations) != test.records {
				t.Fatalf("proposal at this authorization cut retained %d evaluation records, want %d", len(evaluations), test.records)
			}
			if !test.withhold {
				checkProposedProviderState(t, evaluations)
				checkStaleProviderStateRefusal(t, owner, identity, request, resolver, component, evaluations)
			}
		})
	}
}

func checkStaleProviderStateRefusal(t *testing.T, owner *runtimeOwner, identity Identity, request Request, resolver *liveAdviceFixture,
	component *governedTestBackend, before []map[string]json.RawMessage) {
	t.Helper()
	governed, ok := request.Command.(governedParticipantActionCommand)
	if !ok {
		t.Fatal("expected a governed action command")
	}
	action, err := runtimecontract.ParticipantActionInputFor(governed.action)
	if err != nil {
		t.Fatal(err)
	}
	action.ActionInstanceID = "fresh-action-stale-provider-state"
	nextAction, err := runtimecontract.BindParticipantAction(action)
	if err != nil {
		t.Fatal(err)
	}
	request.Command, err = GovernedParticipantActionCommand(nextAction, governed.evidence)
	if err != nil {
		t.Fatal(err)
	}
	// A new root and command isolate the provider state check from replay and attempt limits.
	request.IdempotencyKey = "fresh-key-stale-provider-state"
	controlChild(resolver.request, keyContext)["trigger_root"] = request.IdempotencyKey
	providerCalls := len(resolver.calls)
	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	status, err := owner.Operation(t.Context(), identity, id)
	state, _ := status.State.Value()
	if err != nil || state != stateFailed || component.calls != 1 || len(resolver.calls) != providerCalls {
		t.Fatalf("stale provider state reached a stage or backend: state %q, %v", state, err)
	}
	resolved, err := transportObject(json.RawMessage(resolver.witness.snapshot.AdmittedRequest))
	if err != nil {
		t.Fatal(err)
	}
	cut := controlChild(resolved, keyContext)
	pinned := controlIndexedRows(cut["provider_states"], keyInstanceID)["influence"]
	if cut["trigger_root"] != request.IdempotencyKey || controlChild(pinned, "state")["ref"] != "state-1" {
		t.Fatal("fresh admission did not reach provider-state validation with the old reference")
	}
	snapshot, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	history, _ := snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	if !sameWire(history[governedTestParticipant], before) {
		t.Fatal("stale provider state changed the retained evaluation")
	}
}
