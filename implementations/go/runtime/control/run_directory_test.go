package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor/trial"
	"github.com/OpenRAE/rae/implementations/go/runtime/experiment"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRuntimeRunMountRejectsContradictoryRetainedIdentities(t *testing.T) {
	root, store := emptyOwner(t)
	const scope, other = "run:restored", "run:other"
	first := digest.SHA256([]byte("first scoped store"))
	second := digest.SHA256([]byte("second scoped store"))
	decision := func(scope, identity, status string) provider.RuntimeDecision {
		t.Helper()
		row, err := runtimeDecisionFrom(runMountRecord{runMountVersion, scope, identity, status})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	opened := decision(scope, first, mountOpened)
	retired := decision(scope, first, "retired")
	for _, row := range []struct {
		name string
		rows []provider.RuntimeDecision
	}{
		{"missing ledger row", []provider.RuntimeDecision{nil}},
		{"duplicate open", []provider.RuntimeDecision{opened, opened}},
		{"different store for one run", []provider.RuntimeDecision{opened, decision(scope, second, mountOpened)}},
		{"same store for two runs", []provider.RuntimeDecision{opened, decision(other, first, mountOpened)}},
		{"duplicate retirement", []provider.RuntimeDecision{opened, retired, retired}},
		{"retirement for another store", []provider.RuntimeDecision{opened, decision(scope, second, "retired")}},
		{"retirement without a mount", []provider.RuntimeDecision{retired}},
		{"mount shadows root run", []provider.RuntimeDecision{decision(root.scope, first, mountOpened)}},
	} {
		t.Run(row.name, func(t *testing.T) {
			store.decisions = row.rows
			directory := newRunDirectory(root)
			if err := directory.restoreMounts(t.Context()); !errors.Is(err, provider.ErrConflict) {
				t.Fatalf("contradictory run mount was restored: %v", err)
			}
		})
	}
	store.decisions = []provider.RuntimeDecision{retired, opened}
	directory := newRunDirectory(root)
	if err := directory.restoreMounts(t.Context()); err != nil || directory.retired[scope] != first || !directory.permits(root) {
		t.Fatalf("matching decisions did not restore retirement: %v", err)
	}
}

func TestRuntimeRunRetirementRequiresAnAvailableQuiescentLedger(t *testing.T) {
	root, rootStore := emptyOwner(t)
	childStore := pendingStore(t, stateRunning)
	clear(childStore.records)
	childStore.run = "run:quiescent"
	actor := startupIdentity("operator")
	child, err := root.openScopedRun(t.Context(), actor, Options{RunScope: childStore.run, Store: childStore, Lease: &ownerLease{}})
	if err != nil {
		t.Fatal(err)
	}
	before := len(rootStore.decisions)
	unavailable := errors.New("fixture child ledger unavailable")
	child.store = unavailableSnapshotStore{childStore, unavailable}
	if retireErr := root.RetireRun(t.Context(), actor, childStore.run); !errors.Is(retireErr, unavailable) {
		t.Fatalf("retirement bypassed a missing child snapshot: %v", retireErr)
	}
	child.store = childStore
	childStore.records[interruptedID] = pendingStore(t, stateRunning).records[interruptedID]
	checkRetirementRefusesActiveOrInconsistentRecord(t, root, childStore, actor)
	if child.retired.Load() || len(rootStore.decisions) != before {
		t.Fatal("an unsafe retirement changed the mount journal")
	}
	clear(childStore.records)
	if retireErr := root.RetireRun(t.Context(), actor, childStore.run); retireErr != nil || !child.retired.Load() {
		t.Fatalf("quiescent run did not retire after storage recovered: %v", retireErr)
	}
}

func checkRetirementRefusesActiveOrInconsistentRecord(t *testing.T, root *runtimeOwner, childStore *startupStore, actor Identity) {
	t.Helper()
	if err := root.RetireRun(t.Context(), actor, childStore.run); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("retirement accepted a running operation: %v", err)
	}
	childStore.records["incorrect-index"] = childStore.records[interruptedID]
	delete(childStore.records, interruptedID)
	if err := root.RetireRun(t.Context(), actor, childStore.run); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("retirement accepted an inconsistent record index: %v", err)
	}
}

func TestRuntimeRunMountRestoresAndReservesTarget(t *testing.T) {
	root, rootStore := emptyOwner(t)
	childStore := pendingStore(t, "running")
	clear(childStore.records)
	childStore.run = "run:child"
	actor := startupIdentity("operator")
	open := Options{RunScope: childStore.run, Store: childStore, Lease: &ownerLease{}}
	if run, err := root.OpenRun(t.Context(), actor, open); err != nil || run == nil || run.ScopeRef() != childStore.run {
		t.Fatalf("public run mount did not return its scope: %v", err)
	}
	if err := root.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := newRuntimeOwner(t.Context(), root.target, Options{
		Profile: profile.P1, Store: rootStore, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := reopened.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	calls := 0
	effect := effectRequest{kind: "provisioning", commitment: requestCommitment{valueFree: digest.SHA256([]byte("run effect"))},
		apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			calls++
			return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
		}}
	if _, _, submitErr := reopened.submitEffect(t.Context(), actor, effect); !errors.Is(submitErr, provider.ErrAdmissionStopped) || calls != 0 {
		t.Fatalf("unrestored run did not block dispatch: %v", submitErr)
	}
	assertRuntimeHealth(t, Readiness(t.Context(), reopened), `{"status":"unready","reasons":["recovery-required"]}`)
	child := restoreRunFixture(t, reopened, actor, open)
	if _, _, err := child.submitEffect(t.Context(), actor, effect); err != nil || calls != 1 {
		t.Fatalf("restored run could not dispatch: %v", err)
	}
	if _, _, err := reopened.submitEffect(t.Context(), actor, effect); !errors.Is(err, provider.ErrAdmissionStopped) || calls != 1 {
		t.Fatalf("another run escaped the target reservation: %v", err)
	}
	assertRuntimeHealth(t, Readiness(t.Context(), child), `{"status":"ready","reasons":[]}`)
	assertRuntimeHealth(t, Readiness(t.Context(), reopened), `{"status":"unready","reasons":["recovery-required"]}`)
	if err := reopened.RetireRun(t.Context(), actor, open.RunScope); err != nil {
		t.Fatal(err)
	}
	assertRuntimeHealth(t, Readiness(t.Context(), reopened), `{"status":"ready","reasons":[]}`)
	if _, _, err := reopened.submitEffect(t.Context(), actor, effect); err != nil || calls != 2 {
		t.Fatalf("retirement did not release the target: %v", err)
	}
}

func restoreRunFixture(t *testing.T, reopened *runtimeOwner, actor Identity, open Options) *runtimeOwner {
	t.Helper()
	if run, readErr := reopened.Run(t.Context(), actor, open.RunScope); readErr == nil || run != nil {
		t.Fatal("unrestored run was visible before its ledger was opened")
	}
	open.Lease = &ownerLease{}
	child, err := reopened.openScopedRun(t.Context(), actor, open)
	if err != nil {
		t.Fatal(err)
	}
	if run, readErr := reopened.Run(t.Context(), actor, open.RunScope); readErr != nil || run == nil || run.Control() != child {
		t.Fatalf("reopened runtime did not expose its mounted child: %v", readErr)
	}
	if run, readErr := child.Run(t.Context(), actor, reopened.scope); readErr == nil || run != nil {
		t.Fatal("child run looked up another run")
	}
	return child
}

func TestRuntimeRunMountRefusesInvalidOptionsBeforeReservingTarget(t *testing.T) {
	root, rootStore := emptyOwner(t)
	childStore := pendingStore(t, stateRunning)
	clear(childStore.records)
	childStore.run = "run:child"
	actor := startupIdentity("operator")
	request := Options{RunScope: childStore.run, Store: childStore}
	if _, err := root.openScopedRun(t.Context(), actor, request); err == nil {
		t.Fatal("durable child opened without a lease")
	}
	request.Lease = &ownerLease{}
	badCrossing := request
	badCrossing.CrossingPolicy = &crossingFixture{}
	if _, err := root.openScopedRun(t.Context(), actor, badCrossing); err == nil {
		t.Fatal("child opened with a crossing resolver and no required final sink resolver")
	}
	alias := request
	alias.Store = rootStore
	if _, err := root.openScopedRun(t.Context(), actor, alias); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("child selected the root ledger: %v", err)
	}
	if len(root.directory.opened) != 0 || !root.directory.permits(root) || childStore.admitCalls != 0 {
		t.Fatalf("refused mount reserved target or accessed store: mounts %v, store admissions %d", root.directory.opened, childStore.admitCalls)
	}
	for _, row := range rootStore.decisions {
		if row.SchemaVersion() == runMountVersion {
			t.Fatal("refused mount left a durable mount decision")
		}
	}
	child, err := root.openScopedRun(t.Context(), actor, request)
	if err != nil || child == nil || child.scope != childStore.run {
		t.Fatalf("corrected child mount was refused: %v", err)
	}
	if err := child.RetireRun(t.Context(), actor, request.RunScope); err == nil {
		t.Fatal("child retired its own run")
	}
}

func TestRuntimeRunCannotDispatchAfterItsParentLosesOwnership(t *testing.T) {
	root, rootStore := emptyOwner(t)
	parentLease, ok := root.lease.(*ownerLease)
	if !ok {
		t.Fatal("parent did not retain its test lease")
	}
	childStore := pendingStore(t, stateRunning)
	clear(childStore.records)
	childStore.run = "run:lease-bound"
	actor := startupIdentity("operator")
	child, err := root.openScopedRun(t.Context(), actor, Options{RunScope: childStore.run, Store: childStore, Lease: &ownerLease{}})
	if err != nil {
		t.Fatal(err)
	}
	parentLease.lost = true
	defer func() { parentLease.lost = false }()
	attempted := false
	effect := effectRequest{kind: provisioningDomain, key: "after-parent-lease-loss",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("lease-bound effect"))},
		apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			attempted = true
			return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
		}}
	if _, _, err := child.submitEffect(t.Context(), actor, effect); err == nil || attempted {
		t.Fatalf("child dispatched after the parent lost ownership: %v", err)
	}
	if _, err := child.Snapshot(t.Context(), actor); err == nil {
		t.Fatal("child exposed a snapshot after the parent lost ownership")
	}
	if len(childStore.records) != 0 || childStore.snapshot.Revision != 12 || len(rootStore.records) != 0 {
		t.Fatal("displaced run retained a new operation")
	}
}

type reopenMountStore struct {
	*startupStore

	path        string
	unavailable bool
}

func (store *reopenMountStore) Identity() provider.LedgerIdentity {
	return provider.LedgerIdentity{Kind: "local-ledger", Coordinates: []any{store.path}}
}

func (store *reopenMountStore) AdmitRuntime(ctx context.Context, target, run string) error {
	if store.unavailable {
		return errors.New("retained ledger unavailable")
	}
	return store.startupStore.AdmitRuntime(ctx, target, run)
}

func TestRuntimeRunMountRecoversOnlyWithItsRetainedLedger(t *testing.T) {
	root, rootStore := emptyOwner(t)
	childStore := pendingStore(t, stateRunning)
	clear(childStore.records)
	childStore.run = "run:restored"
	actor := startupIdentity("operator")
	recoverable := &reopenMountStore{startupStore: childStore, path: "fixture:retained", unavailable: true}
	options := Options{RunScope: childStore.run, Store: recoverable, Lease: &ownerLease{}}
	if _, err := root.openScopedRun(t.Context(), actor, options); err == nil || root.directory.permits(root) ||
		root.directory.opened[options.RunScope] == "" {
		t.Fatalf("interrupted ledger admission lost its reservation: %v", err)
	}
	decisions := len(rootStore.decisions)
	foreign := options
	foreign.Store = &reopenMountStore{startupStore: childStore, path: "fixture:other"}
	if _, err := root.openScopedRun(t.Context(), actor, foreign); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("interrupted mount was replaced by a different ledger: %v", err)
	}
	recoverable.unavailable = false
	child, err := root.openScopedRun(t.Context(), actor, options)
	if err != nil || child == nil || !root.directory.permits(root) || len(rootStore.decisions) != decisions {
		t.Fatalf("ledger recovery created a different mount: %v", err)
	}
}

type unavailableMountJournal struct {
	*startupStore

	err error
}

func (store unavailableMountJournal) ClaimRuntimeDecision(ctx context.Context, decision provider.RuntimeDecision) (bool, error) {
	if decision.SchemaVersion() == runMountVersion {
		return false, store.err
	}
	return store.startupStore.ClaimRuntimeDecision(ctx, decision)
}

func TestRuntimeRunMountAndRetirementRequireDurableDecisions(t *testing.T) {
	root, rootStore := emptyOwner(t)
	childStore := pendingStore(t, stateRunning)
	clear(childStore.records)
	childStore.run = "run:mount-commit"
	actor := startupIdentity("operator")
	options := Options{RunScope: childStore.run, Store: childStore, Lease: &ownerLease{}}
	unavailable := errors.New("fixture mount journal unavailable")
	baseline := len(rootStore.decisions)
	root.store = unavailableMountJournal{rootStore, unavailable}
	if child, err := root.openScopedRun(t.Context(), actor, options); child != nil || !errors.Is(err, unavailable) {
		t.Fatalf("mount without a durable decision yielded %v", err)
	}
	if childStore.admitCalls != 0 || len(rootStore.decisions) != baseline || len(root.directory.opened) != 0 || !root.directory.permits(root) {
		t.Fatal("the failed mount accessed the child ledger or reserved the target")
	}
	root.store = rootStore
	child, err := root.openScopedRun(t.Context(), actor, options)
	if err != nil {
		t.Fatal(err)
	}
	root.store = unavailableMountJournal{rootStore, unavailable}
	if err := root.RetireRun(t.Context(), actor, options.RunScope); !errors.Is(err, unavailable) {
		t.Fatalf("retirement without a durable decision yielded %v", err)
	}
	if child.retired.Load() || len(root.directory.retired) != 0 || len(rootStore.decisions) != baseline+1 {
		t.Fatal("the failed retirement changed the mounted run")
	}
	root.store = rootStore
	for range 2 {
		if err := root.RetireRun(t.Context(), actor, options.RunScope); err != nil {
			t.Fatal(err)
		}
	}
	if !child.retired.Load() || len(rootStore.decisions) != baseline+2 {
		t.Fatal("retirement did not settle exactly once after the journal recovered")
	}
}

func TestRuntimeRunRetirementRequiresResolutionOfUncertainEffects(t *testing.T) {
	root, rootStore := emptyOwner(t)
	childStore := pendingStore(t, stateRunning)
	clear(childStore.records)
	childStore.run = "run:uncertain"
	actor := startupIdentity("operator")
	child, err := root.openScopedRun(t.Context(), actor, Options{RunScope: childStore.run, Store: childStore, Lease: &ownerLease{}})
	if err != nil {
		t.Fatal(err)
	}
	effect := effectRequest{kind: provisioningDomain, key: "uncertain-effect",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("fixture effect"))},
		apply: func(context.Context, binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			return runtimecontract.ApplyResult{}, errors.New("fixture response was lost")
		}}
	receipt, _, err := child.submitEffect(t.Context(), actor, effect)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	state, _ := childStore.records[id].Status().State.Value()
	if state != stateIndeterminate {
		t.Fatalf("the lost response settled as %q", state)
	}
	if err := root.RetireRun(t.Context(), actor, childStore.run); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("retirement accepted a run with an unresolved effect: %v", err)
	}
	checkRetirementRejectsUnboundResolution(t, root, child, childStore, actor, childStore.records[id])
	if _, _, err := root.submitEffect(t.Context(), actor, effect); !errors.Is(err, provider.ErrAdmissionStopped) || len(rootStore.records) != 0 {
		t.Fatalf("parent reserved the target before the child resolved its effect: %v", err)
	}
	root, child = reopenEngineWithUncertainRun(t, root, rootStore, childStore, actor)
	if _, err := child.ResolveIndeterminateOperation(t.Context(), actor, ResolutionRequest{OperationID: id,
		IdempotencyKey: "resolve-uncertain-effect", Disposition: AcceptCurrentSnapshot}); err != nil {
		t.Fatal(err)
	}
	if err := root.RetireRun(t.Context(), actor, childStore.run); err != nil || !root.directory.permits(root) {
		t.Fatalf("retirement did not release a resolved run: %v", err)
	}
}

func reopenEngineWithUncertainRun(t *testing.T, root *runtimeOwner, rootStore, childStore *startupStore, actor Identity) (*runtimeOwner, *runtimeOwner) {
	t.Helper()
	if err := root.Close(); err != nil || root.target.owner.Load() != root {
		t.Fatalf("engine close lost the uncertain child reservation: %v", err)
	}
	reopened, err := newRuntimeOwner(t.Context(), root.target, Options{
		Profile: profile.P1, Store: rootStore, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(); err != nil {
			t.Error(err)
		}
	})
	options := Options{Store: childStore, RunScope: childStore.run}
	child := restoreRunFixture(t, reopened, actor, options)
	if !reopened.directory.permits(child) || reopened.directory.permits(reopened) {
		t.Fatal("engine reopen did not restore the child's exclusive target reservation")
	}
	return reopened, child
}

func checkRetirementRejectsUnboundResolution(t *testing.T, root, child *runtimeOwner, store *startupStore, actor Identity,
	parent provider.OperationRecord) {
	t.Helper()
	parentID, _ := parent.Receipt().OperationId.Value()
	commitment, err := resolutionRequestCommitment(AcceptCurrentSnapshot)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		name, key, commitment, alias string
	}{
		{"different resolution request", "wrong-resolution", digest.SHA256([]byte("different disposition")), ""},
		{"unkeyed resolution", "", commitment, ""},
		{"resolution reuses the parent key", parent.ClaimIdentity().IdempotencyKey, commitment, ""},
		{"resolution stored under another ID", "aliased-resolution", commitment, "wrong-receipt-index"},
	} {
		t.Run(row.name, func(t *testing.T) {
			claim, err := child.bindClaim(actor, indeterminateResolutionKind, row.key, requestCommitment{valueFree: row.commitment})
			if err != nil {
				t.Fatal(err)
			}
			claim.domain, claim.scope.ParentOperationID = provisioningDomain, new(parentID)
			record, err := child.newClaim(claim, stateSucceeded)
			if err != nil {
				t.Fatal(err)
			}
			id, _ := record.Receipt().OperationId.Value()
			if row.alias != "" {
				id = row.alias
			}
			store.records[id] = record
			defer delete(store.records, id)
			if err := root.RetireRun(t.Context(), actor, store.run); !errors.Is(err, provider.ErrConflict) {
				t.Fatalf("unbound resolution allowed retirement: %v", err)
			}
		})
	}
}

func TestRuntimeRunRetirementRequiresReusableTrialEvidence(t *testing.T) {
	root, rootStore := emptyOwner(t)
	childStore := pendingStore(t, stateRunning)
	clear(childStore.records)
	childStore.run = "run:run-a"
	actor := startupIdentity("operator")
	if _, err := root.OpenRun(t.Context(), actor, Options{RunScope: childStore.run, Store: childStore, Lease: &ownerLease{}}); err != nil {
		t.Fatal(err)
	}
	start, err := runtimeDecisionFrom(map[string]any{
		"schema_version": "runtime-trial-attempt/v1", "experiment_id": "trial-retirement",
		"plan_entry_id": "entry-a", "run_id": "run-a", "attempt": 1, "execution_attempt_id": "attempt-1",
		"started_at": "2026-01-02T00:00:00Z", "deadline": "2026-01-02T00:01:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	rootStore.decisions = append(rootStore.decisions, start)
	if err := root.RetireRun(t.Context(), actor, childStore.run); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("run with an open trial was retired: %v", err)
	}
	checkRetirementAfterTrialEvidence(t, root, rootStore, actor, childStore.run)
}

func checkRetirementAfterTrialEvidence(t *testing.T, root *runtimeOwner, store *startupStore, actor Identity, scope string) {
	t.Helper()
	var receipt binding.BatchExecutionReceiptV1
	readMaterializationFixture(t, "../../../../contracts/fixtures/control-plane/batch-execution-receipt-v1/valid/serial.json", &receipt)
	for _, row := range []struct {
		run      string
		reusable bool
		want     error
	}{{"run-a", false, provider.ErrConflict}, {"foreign-run", true, provider.ErrConflict}, {"run-a", true, nil}} {
		if err := setField(&receipt.RunId, row.run); err != nil {
			t.Fatal(err)
		}
		terminal, err := runtimeDecisionFrom(map[string]any{
			"schema_version": "runtime-trial-terminal/v1", "execution_attempt_id": "attempt-1",
			"receipt": receipt, "capture_status": stateSucceeded, "reusable": row.reusable,
		})
		if err != nil {
			t.Fatal(err)
		}
		previous := len(store.decisions)
		store.decisions = append(store.decisions, terminal)
		if row.want == nil {
			checkRetirementWaitsForVerifiedRetry(t, root, store, actor, scope)
		}
		if err := root.RetireRun(t.Context(), actor, scope); !errors.Is(err, row.want) {
			t.Fatalf("retirement with evidence for %q and reusable=%t yielded %v", row.run, row.reusable, err)
		}
		if row.want != nil {
			store.decisions = store.decisions[:previous]
		}
	}
}

func checkRetirementWaitsForVerifiedRetry(t *testing.T, root *runtimeOwner, store *startupStore, actor Identity, scope string) {
	t.Helper()
	request := trialRequestFixture(t)
	const run = "run-a"
	const attempt = "attempt-1"
	input := experiment.Trial{RunID: run, Plan: request.Plan, PlanEntryID: request.PlanEntryID, ExecutionAttemptID: attempt,
		Realization: trial.Realization{SnapshotDigest: request.InstantiatedSDLDigest, ProvisioningPlan: request.ProvisioningPlan,
			OrchestrationPlan: request.OrchestrationPlan, EvaluationPlan: request.EvaluationPlan}}
	host := &trialHost{owner: root, identity: actor, actor: experimentIdentity(actor), services: &trialServiceFixture{}}
	phase, err := host.PrepareRetry(t.Context(), input)
	if err != nil || phase.State != stateSucceeded {
		t.Fatalf("fixture did not retain the retry phase: %+v, %v", phase, err)
	}
	if retireErr := root.RetireRun(t.Context(), actor, scope); !errors.Is(retireErr, provider.ErrConflict) {
		t.Fatalf("retirement released a retry before coordinator verification: %v", retireErr)
	}
	var evidence binding.ExperimentEvidenceRecordV1
	readMaterializationFixture(t, "../../../../contracts/fixtures/experiment-core/experiment-evidence-record-v1/valid/reference.json", &evidence)
	ref, _ := evidence.RunRef.Value()
	if updateErr := setField(&ref.RefId, run); updateErr != nil {
		t.Fatal(updateErr)
	}
	if updateErr := setField(&evidence.RunRef, ref); updateErr != nil {
		t.Fatal(updateErr)
	}
	observation, err := runtimeDecisionFrom(map[string]any{
		"schema_version": "runtime-trial-observation/v1", "execution_attempt_id": attempt,
		"observation": map[string]any{"kind": retryPhase, "ready": true, "evidence": []binding.ExperimentEvidenceRecordV1{evidence},
			"verified_compensations": []string{}, "obligation_results": map[string]any{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	store.decisions = append(store.decisions, observation)
	checkVerifiedRetryRequiresLocalReceipt(t, root, actor, scope, attempt)
}

func checkVerifiedRetryRequiresLocalReceipt(t *testing.T, root *runtimeOwner, actor Identity, scope, attempt string) {
	t.Helper()
	store, ok := root.directory.mounts[scope].store.(*startupStore)
	if !ok {
		t.Fatal("trial fixture did not retain its local store")
	}
	key, err := trialPhaseKey(attempt, retryPhase)
	if err != nil {
		t.Fatal(err)
	}
	for id, record := range store.records {
		if record.ClaimIdentity().IdempotencyKey != key {
			continue
		}
		delete(store.records, id)
		defer func() { store.records[id] = record }()
		if err := root.RetireRun(t.Context(), actor, scope); !errors.Is(err, provider.ErrConflict) {
			t.Fatalf("journal retry readiness compensated for a missing local receipt: %v", err)
		}
		return
	}
	t.Fatal("fixture did not retain a local retry receipt")
}

func TestRuntimeRetiredRunReopensForHistoricalReadback(t *testing.T) {
	root, rootStore := emptyOwner(t)
	childStore := pendingStore(t, stateRunning)
	clear(childStore.records)
	childStore.run = "run:archived"
	actor := startupIdentity("operator")
	ledger := &reopenMountStore{startupStore: childStore, path: "fixture:archived"}
	options := Options{RunScope: childStore.run, Store: ledger, Lease: &ownerLease{}}
	child, err := root.openScopedRun(t.Context(), actor, options)
	if err != nil {
		t.Fatal(err)
	}
	effect := effectRequest{kind: provisioningDomain, key: "archived-effect",
		commitment: requestCommitment{valueFree: digest.SHA256([]byte("archived effect"))},
		apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
		}}
	receipt, _, err := child.submitEffect(t.Context(), actor, effect)
	if err != nil {
		t.Fatal(err)
	}
	if err := root.RetireRun(t.Context(), actor, childStore.run); err != nil {
		t.Fatal(err)
	}
	if err := root.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := reopenWorkflowFixture(t, root, rootStore)
	checkRetiredRunRejectsUnsettledLedger(t, reopened, childStore, actor, options)
	checkRetiredRunReadback(t, reopened, actor, options, receipt, effect)
}

func checkRetiredRunRejectsUnsettledLedger(t *testing.T, root *runtimeOwner, store *startupStore, actor Identity, options Options) {
	t.Helper()
	claim, err := root.bindClaim(actor, provisioningDomain, "unexpected-open-effect",
		requestCommitment{valueFree: digest.SHA256([]byte("unexpected effect in retired ledger"))})
	if err != nil {
		t.Fatal(err)
	}
	claim.scope.RunScope = store.run
	unsettled, err := root.newClaim(claim, stateRunning)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := unsettled.Receipt().OperationId.Value()
	store.records[id] = unsettled
	defer delete(store.records, id)
	before := len(store.events)
	options.Lease = &ownerLease{}
	if _, err := root.OpenRun(t.Context(), actor, options); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("retired run recovered a contradictory unsettled operation: %v", err)
	}
	if len(store.events) != before || !provider.RecordsEqual(unsettled, store.records[id]) || !root.directory.permits(root) {
		t.Fatal("refused archived ledger was mutated or reserved the target")
	}
}

func checkRetiredRunReadback(t *testing.T, root *runtimeOwner, actor Identity, options Options,
	receipt binding.OperationReceiptV1, effect effectRequest) {
	t.Helper()
	foreign := options
	foreign.Store = &reopenMountStore{startupStore: pendingStore(t, stateRunning), path: "fixture:other"}
	foreign.Lease = &ownerLease{}
	if _, err := root.OpenRun(t.Context(), actor, foreign); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("a different ledger replaced the retired run: %v", err)
	}
	options.Lease = &ownerLease{}
	reopened, err := root.OpenRun(t.Context(), actor, options)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	status, err := reopened.Control().Operation(t.Context(), actor, id)
	state, _ := status.State.Value()
	if err != nil || state != stateSucceeded || !root.directory.permits(root) {
		t.Fatalf("retired run readback yielded %q or reserved the target: %v", state, err)
	}
	child := root.directory.mounts[options.RunScope]
	effect.key = "new-effect-after-retirement"
	if _, _, err := child.submitEffect(t.Context(), actor, effect); !errors.Is(err, provider.ErrAdmissionStopped) {
		t.Fatalf("retired run acquired new effect authority: %v", err)
	}
}
