package control

import (
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	runtimestore "github.com/OpenRAE/rae/implementations/go/runtime/store"
)

func TestRuntimeGovernedFinalSinkAcrossStoresAndReopen(t *testing.T) {
	template := controlIngressFlowTemplate(t)
	for _, store := range []string{"memory", "SQLite"} {
		t.Run(store, func(t *testing.T) {
			for _, disposition := range []string{policyPermit, policyDeny} {
				t.Run(disposition, func(t *testing.T) {
					directory := ""
					if store == "SQLite" {
						directory = t.TempDir()
					}
					checkGovernedFinalSinkStore(t, directory, template, disposition)
				})
			}
		})
	}
}

func checkGovernedFinalSinkStore(t *testing.T, directory, template, disposition string) {
	t.Helper()
	owner := governedFinalSinkStoreOwner(t, directory)
	identity, request, policy, backend := prepareGovernedTestAction(t, owner, "", nil)
	resolver := &controlIngressFlowResolver{owner: owner, template: template}
	if disposition == policyDeny {
		resolver.test = controlIngressFlowCase{capability: policyDeny, want: policyDeny}
	}
	owner.flow, owner.requireFlow = resolver, true
	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	checkApplicableFinalSink(t, owner, resolver, "action-argument")
	if disposition == policyDeny {
		checkGovernedCut(t, backend, receipt, policyDeny, stateFailed, 0, 2)
		operation, _ := receipt.OperationId.Value()
		assertFinalSinkOperationRefusal(t, owner, identity, disposition, operation, receipt)
		return
	}
	checkGovernedCut(t, backend, receipt, "", stateSucceeded, 1, 3)
	if directory != "" {
		checkGovernedPermitReopen(t, owner, policy, identity, request, receipt, directory)
	}
}

func governedFinalSinkStoreOwner(t *testing.T, directory string, configure ...func(*Options)) *runtimeOwner {
	t.Helper()
	if directory != "" {
		store, err := runtimestore.NewSQLite(directory)
		if err != nil {
			t.Fatal(err)
		}
		lease, err := store.Acquire(t.Context(), "target:stub")
		if err != nil {
			t.Fatal(errors.Join(err, store.Close()))
		}
		configure = append(configure, func(options *Options) {
			options.Profile, options.Store, options.Lease = profile.P1, store, lease
		})
	}
	return governedProductionTestOwner(t, configure...)
}

func checkGovernedPermitReopen(t *testing.T, owner *runtimeOwner, policy *governedTestPolicy, identity Identity,
	request Request, receipt binding.OperationReceiptV1, directory string) {
	t.Helper()
	before, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = owner.Close(); err != nil {
		t.Fatal(err)
	}
	nextPolicy := &governedTestPolicy{policy: policy.policy, subject: policy.subject, authority: policy.authority}
	nextSink := &controlIngressFlowResolver{template: controlIngressFlowTemplate(t)}
	reopened := governedFinalSinkStoreOwner(t, directory, func(options *Options) {
		options.CrossingPolicy, options.FlowSink = nextPolicy, nextSink
	})
	nextSink.owner = reopened
	backend := bindGovernedTestTarget(t, reopened)
	replay, err := reopened.Submit(t.Context(), identity, request)
	if err != nil || !sameWire(replay, receipt) || nextPolicy.calls != 0 || nextSink.calls != 0 || backend.calls != 0 {
		t.Fatalf("reopened action changed its receipt or performed another policy decision or dispatch: %v", err)
	}
	after, err := reopened.store.LoadSnapshotState(t.Context())
	if err != nil || !sameWire(after, before) {
		t.Fatalf("the reopened action changed participant history or revision: %v", err)
	}
}

func TestRuntimeGovernedFinalSinkPermitStopsBeforeEffectWhenAuthorizationWriteFails(t *testing.T) {
	owner := governedProductionTestOwner(t)
	identity, request, policy, backend := prepareGovernedTestAction(t, owner, "", nil)
	sink := &controlIngressFlowResolver{owner: owner, template: controlIngressFlowTemplate(t)}
	owner.flow, owner.requireFlow = sink, true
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
	if category != fault.EvidenceIntegrity || receipt.OperationId.Present() || policy.calls != 1 || store.attempts != 1 || backend.calls != 0 {
		t.Fatalf("authorization write failure did not fence the backend: %v", err)
	}
	checkApplicableFinalSink(t, owner, sink, "action-argument")
	checkProposedActionAuthorization(t, store.proposed)
	after, err := store.LoadSnapshotState(ctx)
	if err != nil || !sameWire(after, before) {
		t.Fatalf("failed authorization changed participant history: %v", err)
	}
	events, err := store.ReadAudit(ctx)
	if err != nil || !sameWire(events, audit) {
		t.Fatalf("failed authorization retained a crossing audit event: %v", err)
	}
}

func TestRuntimeGovernedFinalSinkReplayConflictsAfterLaterPermittedAction(t *testing.T) {
	owner := governedProductionTestOwner(t)
	identity, original, policy, backend := prepareGovernedTestAction(t, owner, "", nil)
	owner.crossing = &disjointCrossingPolicy{governedTestPolicy: policy}
	sink := &controlIngressFlowResolver{owner: owner, template: controlIngressFlowTemplate(t)}
	owner.flow, owner.requireFlow = sink, true
	ctx := t.Context()
	first, err := owner.Submit(ctx, identity, original)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernedCut(t, backend, first, "", stateSucceeded, 1, 3)
	later := laterPermittedGovernedRequest(t, original)
	backend.wantCrossingEvents = 4
	second, err := owner.Submit(ctx, identity, later)
	if err != nil {
		t.Fatal(err)
	}
	secondID, _ := second.OperationId.Value()
	status, err := owner.Operation(ctx, identity, secondID)
	state, _ := status.State.Value()
	before, storeErr := owner.store.LoadSnapshotState(ctx)
	if err != nil || storeErr != nil || state != stateSucceeded || before.Revision != 5 || backend.calls != 2 || sink.calls != 2 {
		t.Fatalf("the intervening permitted action failed to advance the live cut: %v", errors.Join(err, storeErr))
	}
	retry, err := owner.Submit(ctx, identity, original)
	if !errors.Is(err, provider.ErrIdempotencyConflict) || retry.OperationId.Present() || sink.calls != 2 || policy.calls != 2 || backend.calls != 2 {
		t.Fatalf("the old request replayed or dispatched again after the new permitted action: %v", err)
	}
	after, err := owner.store.LoadSnapshotState(ctx)
	if err != nil || !sameWire(after, before) {
		t.Fatalf("the conflicting retry changed the persisted cut: %v", err)
	}
}

func laterPermittedGovernedRequest(t *testing.T, original Request) Request {
	t.Helper()
	governed, ok := original.Command.(governedParticipantActionCommand)
	if !ok {
		t.Fatal("expected the governed action fixture")
	}
	input, err := runtimecontract.ParticipantActionInputFor(governed.action)
	if err != nil {
		t.Fatal(err)
	}
	input.ActionInstanceID = "action-later"
	action, err := runtimecontract.BindParticipantAction(input)
	if err != nil {
		t.Fatal(err)
	}
	command, err := GovernedParticipantActionCommand(action, governed.evidence)
	if err != nil {
		t.Fatal(err)
	}
	return Request{Command: command, IdempotencyKey: "later-permitted-action"}
}

func checkProposedActionAuthorization(t *testing.T, proposed provider.Transition) {
	t.Helper()
	histories, _ := proposed.Snapshot.ParticipantCrossingHistory.Value()
	if !proposed.Audit.Allowed || proposed.Audit.Action != "authorize_participant_action" ||
		proposed.Audit.Details["flow_final_disposition"] != policyPermit || len(histories[governedTestParticipant]) != 2 {
		t.Fatal("the failed write did not carry a permitting action authorization")
	}
}
