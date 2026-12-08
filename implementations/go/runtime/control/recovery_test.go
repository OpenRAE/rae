package control

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// The double implements the cuts exercised by startup and readback.
type startupStore struct {
	provider.AtomicStore

	snapshot    provider.SnapshotState
	records     map[string]provider.OperationRecord
	events      []provider.AuditEvent
	decisions   []provider.RuntimeDecision
	target, run string
	acknowledge bool
	stopped     bool
	admitCalls  int
}

func (s *startupStore) Capabilities() provider.Capabilities {
	capabilities, _ := profile.NewStoreCapabilities([]profile.Capability{
		profile.StoreDurable, profile.StoreAtomicClaims, profile.StoreAtomicTerminal,
		profile.StoreRevisionCAS, profile.StoreAudit, profile.StoreScopeBound, profile.StoreOwnerLease,
	})
	return capabilities
}

func (*startupStore) MatchesOwner(lease provider.OwnerLease) bool {
	_, ok := lease.(*ownerLease)
	return ok
}

func (s *startupStore) AdmitRuntime(_ context.Context, target, run string) error {
	s.admitCalls++
	if s.target != target || s.run != run {
		return provider.ErrConflict
	}
	return nil
}

func (s *startupStore) LoadSnapshotState(context.Context) (provider.SnapshotState, error) {
	return s.snapshot, nil
}

func (s *startupStore) LoadRecords(context.Context) (map[string]provider.OperationRecord, error) {
	return maps.Clone(s.records), nil
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (s *startupStore) FindByIdempotency(_ context.Context, key string, scope *provider.OperationAdmissionContext) (provider.OperationRecord, error) {
	identity, err := provider.IdempotencyClaimIdentity(*scope, key)
	if err != nil {
		return nil, err
	}
	for _, record := range s.records {
		if record.ClaimIdentity() == identity {
			return record, nil
		}
	}
	return nil, nil //nolint:nilnil // Store lookup represents a missing record with nil.
}

func (s *startupStore) EffectAdmissionStopped(context.Context) (bool, error) {
	return s.stopped, nil
}

func (s *startupStore) StopEffectAdmission(_ context.Context, event provider.AuditEvent) error {
	s.stopped = true
	s.events = append(s.events, event)
	return nil
}

func (s *startupStore) LoadRuntimeDecisions(context.Context) ([]provider.RuntimeDecision, error) {
	return slices.Clone(s.decisions), nil
}

func (s *startupStore) ClaimRuntimeDecision(_ context.Context, candidate provider.RuntimeDecision) (bool, error) {
	for _, retained := range s.decisions {
		if candidate.ID() == retained.ID() {
			return false, provider.ValidateIdenticalDecision(retained, candidate)
		}
	}
	s.decisions = append(s.decisions, candidate)
	return true, nil
}

func (s *startupStore) ReadAudit(context.Context) ([]provider.AuditEvent, error) {
	return slices.Clone(s.events), nil
}

func (s *startupStore) AppendAudit(_ context.Context, event provider.AuditEvent) error {
	s.events = append(s.events, event)
	return nil
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (s *startupStore) ClaimRecord(_ context.Context, candidate provider.OperationRecord, options provider.ClaimOptions) (provider.OperationRecord, error) {
	var records []provider.OperationRecord
	for _, record := range s.records {
		key := record.ClaimIdentity()
		if key.IdempotencyKey != "" && key == candidate.ClaimIdentity() {
			if err := provider.ValidateIdempotencyReplay(record, candidate, options.LegacyRequestFingerprint); err != nil {
				return nil, err
			}
			return record, nil
		}
		records = append(records, record)
	}
	state := provider.ClaimState{Snapshot: s.snapshot, Records: records, EffectAdmissionStopped: s.stopped}
	if err := provider.ValidateNewClaim(candidate, state, options); err != nil {
		return nil, err
	}
	id, _ := candidate.Receipt().OperationId.Value()
	s.records[id] = candidate
	return candidate, nil
}

func (s *startupStore) CommitTerminalOperation(_ context.Context, input provider.TerminalCommit) (provider.SnapshotState, error) {
	if input.ExpectedRevision != s.snapshot.Revision || input.Audit == nil {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	id, _ := input.Record.Receipt().OperationId.Value()
	if err := provider.ValidateInvocationTransition(s.records[id], input.Record, *input.Audit); err != nil {
		return provider.SnapshotState{}, err
	}
	s.records[id] = input.Record
	s.events = append(s.events, *input.Audit)
	if input.Mode == provider.SnapshotBearing {
		s.snapshot = provider.SnapshotState{Snapshot: input.Snapshot, Revision: s.snapshot.Revision + 1}
	}
	if !s.acknowledge {
		return provider.SnapshotState{}, errors.New("lost commit acknowledgement")
	}
	return s.snapshot, nil
}

func (s *startupStore) CommitInvocationTransition(_ context.Context, before, after provider.OperationRecord, event provider.AuditEvent) (provider.SnapshotState, error) {
	if !provider.RecordsEqual(s.records[event.OperationID], before) {
		return provider.SnapshotState{}, provider.ErrConflict
	}
	if err := provider.ValidateInvocationTransition(before, after, event); err != nil {
		return provider.SnapshotState{}, err
	}
	s.records[event.OperationID] = after
	s.events = append(s.events, event)
	if !s.acknowledge {
		return provider.SnapshotState{}, errors.New("lost invocation commit acknowledgement")
	}
	return s.snapshot, nil
}

func (*startupStore) Close() error { return nil }

type ownerLease struct{ lost bool }

func (l *ownerLease) AssertOwner() error {
	if l.lost {
		return provider.ErrConflict
	}
	return nil
}

func (l *ownerLease) Closed() bool { return l.lost }
func (l *ownerLease) Close() error { l.lost = true; return nil }

type startupIdentity string

func (i startupIdentity) ActorRef() string { return string(i) }
func (startupIdentity) ScopeRef() string   { return "role:operator" }
func (startupIdentity) TargetRef() string  { return "target:stub" }

type startupAuthority struct{}

func (startupAuthority) Authorize(context.Context, Identity, string, string) error { return nil }

type recoveryObserver func(context.Context, runtimecontract.RecoveryObservationRequest) (runtimecontract.RecoveryObservationResult, error)

func (observer recoveryObserver) ObserveEffect(ctx context.Context, request runtimecontract.RecoveryObservationRequest) (runtimecontract.RecoveryObservationResult, error) {
	return observer(ctx, request)
}

const interruptedID = "f4a89026-2e45-429a-9655-1e178c8c76b4"

func pendingStore(t *testing.T, state string) *startupStore {
	t.Helper()
	commitment := digest.SHA256([]byte("reference command"))
	context := provider.OperationAdmissionContext{
		ActorID: "operator", AuthorizationScope: []string{"role:operator"}, OperationKind: "provisioning",
		TargetScope: "target:stub", RunScope: "run:default", RequestCommitment: commitment,
	}
	record, err := makeClaim(operationClaim{scope: context, domain: "provisioning", key: "retry", fingerprint: commitment},
		interruptedID, "2026-01-01T00:00:00Z", state)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot binding.RuntimeSnapshotV1
	if err := json.Unmarshal([]byte(`{"schema_version":"runtime-snapshot/v1","entries":{}}`), &snapshot); err != nil {
		t.Fatal(err)
	}
	return &startupStore{snapshot: provider.SnapshotState{Snapshot: snapshot, Revision: 12},
		records: map[string]provider.OperationRecord{interruptedID: record}, target: "target:stub", run: "run:default", acknowledge: true}
}

func testStartupClock() time.Time { return time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC) }

func TestRuntimeTerminalDiagnosticsKeepTheStateAtThePortableLimit(t *testing.T) {
	advice := portableDiagnostic{"runtime.fixture-advice", runtimeDomain, "/runtime/fixture", "Backend advisory.", "warning"}
	findings := slices.Repeat([]portableDiagnostic{advice}, 1024)
	for _, state := range []string{stateSucceeded, stateFailed, stateCancelled, stateIndeterminate} {
		retained := terminalDiagnostics(settlement{state: state, diagnostics: findings})
		if len(retained) != 1024 {
			t.Fatalf("state %s retained %d diagnostics", state, len(retained))
		}
		if (retained[len(retained)-1].Address == "/state") != (state != stateSucceeded) {
			t.Fatalf("state %s published the wrong final diagnostic: %v", state, retained[len(retained)-1])
		}
	}
}

type ephemeralStartupStore struct{ *startupStore }

func (ephemeralStartupStore) Capabilities() provider.Capabilities {
	capabilities, _ := profile.NewStoreCapabilities([]profile.Capability{
		profile.StoreEphemeral, profile.StoreAtomicClaims, profile.StoreAtomicTerminal, profile.StoreRevisionCAS,
		profile.StoreAudit, profile.StoreScopeBound,
	})
	return capabilities
}

type startupStoreCapabilities struct {
	*startupStore

	facts profile.StoreCapabilities
}

func (s startupStoreCapabilities) Capabilities() provider.Capabilities { return s.facts }

func TestRuntimeDurableProfileRequiresEveryStoreCapabilityBeforeAdmission(t *testing.T) {
	base := pendingStore(t, stateRunning)
	facts := base.Capabilities().Values()
	for i, missing := range facts {
		t.Run(string(missing), func(t *testing.T) {
			remaining := slices.Delete(slices.Clone(facts), i, i+1)
			capabilities, err := profile.NewStoreCapabilities(remaining)
			if err != nil {
				t.Fatal(err)
			}
			target := &runtimeTarget{name: "stub"}
			store := startupStoreCapabilities{startupStore: base, facts: capabilities}
			owner, err := New(target, Options{Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}})
			if err == nil || !strings.Contains(err.Error(), string(missing)) || owner != nil || target.owner.Load() != nil || base.admitCalls != 0 {
				t.Fatalf("missing store capability reached P1 admission: %v", err)
			}
		})
	}
}

func TestRuntimeCoreRefusesServedAndCoordinatedProfilesBeforeStoreAdmission(t *testing.T) {
	store := pendingStore(t, stateRunning)
	target := &runtimeTarget{name: "stub"}
	options := Options{Profile: profile.P2, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}}
	owner, err := New(target, options)
	if err == nil || err.Error() != "invalid-input: runtime-served-profile-needs-host" || owner != nil {
		t.Fatalf("bare core selected the served profile: %v", err)
	}
	options.Profile = profile.P3
	owner, err = New(target, options)
	if !errors.Is(err, profile.ErrProfileUnavailable) || owner != nil || target.owner.Load() != nil || store.admitCalls != 0 {
		t.Fatalf("coordinated or served profile reached store admission: %v", err)
	}
}

func TestRuntimeEphemeralProfileCommitsAndReplaysWithoutLease(t *testing.T) {
	ledger := pendingStore(t, "running")
	clear(ledger.records)
	ledger.snapshot.Revision = 0
	target := &runtimeTarget{name: "stub"}
	options := Options{Store: ephemeralStartupStore{ledger}, Authority: startupAuthority{}, Clock: testStartupClock}
	owner, err := New(target, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	actor := startupIdentity("operator")
	snapshot, err := owner.Snapshot(t.Context(), actor)
	if err != nil || snapshot.Revision != 0 {
		t.Fatalf("ephemeral snapshot at revision %d: %v", snapshot.Revision, err)
	}
	runtime, ok := owner.(*runtimeOwner)
	if !ok {
		t.Fatal("New did not return a local runtime owner")
	}
	request := Request{Command: participantInitializationForTest(t, runtime), IdempotencyKey: "ephemeral-episode"}
	receipt, err := owner.Submit(t.Context(), actor, request)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := owner.Submit(t.Context(), actor, request)
	if err != nil || !sameCarrier(receipt, replayed) {
		t.Fatalf("ephemeral runtime did not retain the receipt: %v", err)
	}
	id, _ := receipt.OperationId.Value()
	status, err := owner.Operation(t.Context(), actor, id)
	state, _ := status.State.Value()
	if err != nil || state != stateSucceeded || ledger.snapshot.Revision != 1 || len(ledger.events) != 1 {
		t.Fatalf("ephemeral operation settled as %q at revision %d: %v", state, ledger.snapshot.Revision, err)
	}
	if _, err := owner.Operation(t.Context(), startupIdentity("other"), id); err == nil {
		t.Fatal("different actor read an ephemeral operation")
	}
}

func TestRuntimeStartupClassifiesInterruptedWork(t *testing.T) {
	for _, test := range []struct {
		state, classification, want string
		wantRevision                int64
	}{
		{"accepted", "", "cancelled", 12},
		{"running", "", "indeterminate", 12},
		{"running", "effect-absent", "failed", 12},
		{"running", "effect-applied", "succeeded", 13},
		{"running", "wrong-commitment", "indeterminate", 12},
		{"running", "wrong-operation", "indeterminate", 12},
		{"running", "missing-snapshot", "indeterminate", 12},
		{"running", "unknown-kind", "indeterminate", 12},
		{"running", "observer-error", "indeterminate", 12},
		{"running", "observer-panic", "indeterminate", 12},
	} {
		t.Run(test.state+"-"+test.classification, func(t *testing.T) {
			checkInterruptedWork(t, test.state, test.classification, test.want, test.wantRevision)
		})
	}
}

func TestRuntimeRecoveryObserverCannotEraseRetainedEpisodeHistory(t *testing.T) {
	store := pendingStore(t, stateRunning)
	var reference referenceResponses
	readOperationReference(t, "http-trace/participant-episodes/"+referenceTrace, &reference)
	if err := json.Unmarshal(reference.Responses[7].Body, &store.snapshot.Snapshot); err != nil {
		t.Fatal(err)
	}
	snapshot := store.snapshot.Snapshot
	if err := setField(&snapshot.ParticipantEpisodeHistory, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if err := setField(&snapshot.ParticipantEpisodeResults, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	proposal := admittedRecoveryHistoryErasure(t, store.records[interruptedID], snapshot)
	observed := 0
	target := &runtimeTarget{name: "stub", recoveryKinds: []string{provisioningDomain}}
	target.recovery = recoveryObserver(func(_ context.Context, request runtimecontract.RecoveryObservationRequest) (runtimecontract.RecoveryObservationResult, error) {
		observed++
		history, _ := request.BaselineSnapshot.ParticipantEpisodeHistory.Value()
		clear(history)
		return proposal, nil
	})
	before := store.snapshot
	owner, err := newRuntimeOwner(t.Context(), target, Options{Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	state, _ := store.records[interruptedID].Status().State.Value()
	if observed != 1 || state != stateIndeterminate || !sameWire(store.snapshot, before) || len(store.events) != 1 {
		t.Fatalf("recovery published an observer's history rewrite: state %q at revision %d", state, store.snapshot.Revision)
	}
}

func admittedRecoveryHistoryErasure(t *testing.T, record provider.OperationRecord, snapshot binding.RuntimeSnapshotV1) runtimecontract.RecoveryObservationResult {
	t.Helper()
	validator, err := contractOwner()
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(snapshot)
	if err != nil || validator.CheckPortable("runtime-snapshot-v1", data, snapshotLimits()) != nil {
		t.Fatalf("history rewrite must still satisfy the portable snapshot shape: %v", err)
	}
	proposal := runtimecontract.RecoveryObservationResult{Classification: "effect-applied", OperationID: interruptedID,
		RequestCommitment: record.AdmissionContext().RequestCommitment, Snapshot: &snapshot}
	if err := proposal.Validate(); err != nil {
		t.Fatal(err)
	}
	return proposal
}

func TestRuntimeStartupDoesNotObserveAnInterruptedMixedStageThroughItsProvider(t *testing.T) {
	for _, row := range []struct{ kind, domain string }{
		{compositionPhaseKind, provisioningDomain},
		{participantActionKind, participantDomain},
		{participantCrossingKind, participantDomain},
	} {
		t.Run(row.kind, func(t *testing.T) {
			t.Run("ordinary effect", func(t *testing.T) {
				checkMixedStageRecovery(t, row.kind, row.domain, false)
			})
			t.Run("mixed cut", func(t *testing.T) {
				checkMixedStageRecovery(t, row.kind, row.domain, true)
			})
		})
	}
}

func checkMixedStageRecovery(t *testing.T, kind, domain string, mixed bool) {
	t.Helper()
	store := pendingStore(t, stateRunning)
	original := store.records[interruptedID]
	scope := original.AdmissionContext()
	scope.OperationKind = kind
	claim, err := makeClaim(operationClaim{scope: scope, domain: domain, fingerprint: scope.RequestCommitment},
		interruptedID, referenceTimestamp(testStartupClock()), stateRunning)
	if err != nil {
		t.Fatal(err)
	}
	data := provider.OperationData(claim)
	if mixed {
		data.DecisionHistoryHeads = map[string]*string{"mixed_composition_history:participant.example": new("mixed.stage.started")}
	}
	store.records[interruptedID], err = provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	target := &runtimeTarget{name: "stub", recoveryKinds: []string{kind}}
	target.recovery = recoveryObserver(func(_ context.Context, request runtimecontract.RecoveryObservationRequest) (runtimecontract.RecoveryObservationResult, error) {
		calls++
		return runtimecontract.RecoveryObservationResult{Classification: "effect-applied", OperationID: request.OperationID,
			RequestCommitment: request.RequestCommitment, Snapshot: &request.BaselineSnapshot}, nil
	})
	owner, err := newRuntimeOwner(t.Context(), target, Options{Profile: profile.P1, Store: store, Lease: &ownerLease{},
		Authority: startupAuthority{}, Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := owner.Close(); err != nil {
			t.Error(err)
		}
	})
	wantState, wantRevision, wantCalls := stateSucceeded, int64(13), 1
	if mixed {
		wantState, wantRevision, wantCalls = stateIndeterminate, 12, 0
	}
	state, _ := store.records[interruptedID].Status().State.Value()
	if string(state) != wantState || store.snapshot.Revision != wantRevision || calls != wantCalls || len(store.events) != 1 {
		t.Fatalf("recovered to %q at revision %d with %d calls", state, store.snapshot.Revision, calls)
	}
}

func TestRuntimeStartupLeavesUnattributedAcceptanceIndeterminate(t *testing.T) {
	store := pendingStore(t, stateAccepted)
	data := provider.OperationData(store.records[interruptedID])
	bound, _ := data.Receipt.Context.Value()
	if err := setField(&bound.AuthorizationScope, []string{"legacy:unattributed"}); err != nil {
		t.Fatal(err)
	}
	if err := setField(&data.Receipt.Context, bound); err != nil {
		t.Fatal(err)
	}
	if err := setField(&data.Status.Context, bound); err != nil {
		t.Fatal(err)
	}
	record, err := provider.NewOperationRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	store.records[interruptedID] = record
	owner, err := newRuntimeOwner(t.Context(), &runtimeTarget{name: "stub"}, Options{
		Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	state, _ := store.records[interruptedID].Status().State.Value()
	if state != stateIndeterminate || store.snapshot.Revision != 12 || len(store.events) != 1 {
		t.Fatalf("unattributed interrupted operation settled as %q at revision %d", state, store.snapshot.Revision)
	}
	if _, readErr := owner.Operation(t.Context(), startupIdentity("operator"), interruptedID); readErr == nil {
		t.Fatal("an operator read a receipt whose original authority was unavailable")
	}
}

func TestRuntimeStartupRefusesARecordStoredUnderAnotherID(t *testing.T) {
	store := pendingStore(t, stateRunning)
	original := store.records[interruptedID]
	delete(store.records, interruptedID)
	store.records["unrelated-operation"] = original
	owner, err := newRuntimeOwner(t.Context(), startupRecoveryTarget("effect-applied"), Options{
		Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock,
	})
	category, _ := fault.CategoryOf(err)
	if owner != nil || category != fault.EvidenceIntegrity || len(store.events) != 0 || store.snapshot.Revision != 12 {
		t.Fatalf("foreign record key reached startup recovery: %v", err)
	}
}

type failingStartupTerminalStore struct {
	*startupStore

	refuseRecovery bool
}

func (store *failingStartupTerminalStore) CommitTerminalOperation(ctx context.Context, input provider.TerminalCommit) (provider.SnapshotState, error) {
	id, _ := input.Record.Receipt().OperationId.Value()
	if store.refuseRecovery && id == interruptedID {
		return provider.SnapshotState{}, errors.New("synthetic startup terminal write failure")
	}
	return store.startupStore.CommitTerminalOperation(ctx, input)
}

type delayedStartupAdmissionStore struct {
	*startupStore

	release <-chan struct{}
	started atomic.Bool
}

func (s *delayedStartupAdmissionStore) AdmitRuntime(ctx context.Context, target, run string) error {
	if s.started.CompareAndSwap(false, true) {
		<-s.release
	}
	return s.startupStore.AdmitRuntime(ctx, target, run)
}

func TestRuntimeLateStartupCallAllowsOnlyTheOriginalLedgerToReopen(t *testing.T) {
	adapter, err := execution.NewLocal(1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := adapter.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	release := make(chan struct{})
	finish := sync.OnceFunc(func() { close(release) })
	defer finish()
	store := &delayedStartupAdmissionStore{startupStore: pendingStore(t, stateRunning), release: release}
	clear(store.records)
	target := &runtimeTarget{name: "stub"}
	options := Options{Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}, Execution: adapter,
		Supervision: DefaultSupervision()}
	options.Supervision.Commit = 250 * time.Millisecond
	opened, err := newRuntimeOwner(t.Context(), target, options)
	reserved := target.owner.Load()
	if !errors.Is(err, context.DeadlineExceeded) || opened != nil || reserved == nil || !reserved.closed.Load() || adapter.PendingCalls() != 1 {
		t.Fatalf("timed-out startup left no recoverable reservation: %v", err)
	}
	options.Execution, options.Lease = nil, &ownerLease{}
	if owner, openErr := newRuntimeOwner(t.Context(), target, options); openErr == nil || owner != nil || target.owner.Load() != reserved {
		t.Fatalf("reopen replaced a live startup callback: %v", openErr)
	}
	finish()
	if drained, drainErr := adapter.Drain(t.Context(), 5*time.Second); drainErr != nil || !drained {
		t.Fatalf("late startup callback did not return: %v", drainErr)
	}
	checkLateStartupLedgerReopen(t, target, options, store)
}

func checkLateStartupLedgerReopen(t *testing.T, target *runtimeTarget, options Options, store *delayedStartupAdmissionStore) {
	t.Helper()
	other := &reopenMountStore{startupStore: pendingStore(t, stateRunning), path: "different-startup-ledger"}
	options.Store, options.Lease = other, &ownerLease{}
	if owner, err := newRuntimeOwner(t.Context(), target, options); err == nil || owner != nil || other.admitCalls != 0 {
		t.Fatalf("different ledger entered startup after a late callback: %v", err)
	}
	options.Store, options.Lease = store, &ownerLease{}
	owner, err := newRuntimeOwner(t.Context(), target, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := owner.Close(); err != nil {
			t.Error(err)
		}
	})
	if store.admitCalls != 2 || target.owner.Load() != owner || len(store.events) != 0 {
		t.Fatal("original ledger did not start once after the callback completed")
	}
}

func TestRuntimeFailedRecoveryKeepsItsTargetBoundToTheOriginalLedger(t *testing.T) {
	store := &failingStartupTerminalStore{startupStore: pendingStore(t, stateRunning), refuseRecovery: true}
	const earlier = "00000000-0000-4000-8000-000000000001"
	running := store.records[interruptedID]
	scope := running.AdmissionContext()
	accepted, err := makeClaim(operationClaim{scope: scope, domain: provisioningDomain, fingerprint: scope.RequestCommitment},
		earlier, "2026-01-01T00:00:00Z", stateAccepted)
	if err != nil {
		t.Fatal(err)
	}
	store.records[earlier] = accepted
	target := &runtimeTarget{name: "stub"}
	options := Options{Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock}
	failed, err := newRuntimeOwner(t.Context(), target, options)
	reserved := target.owner.Load()
	if category, _ := fault.CategoryOf(err); category != fault.EvidenceIntegrity || failed != nil || reserved == nil || !reserved.closed.Load() {
		t.Fatalf("failed recovery did not retain the target reservation: %v", err)
	}
	checkFailedStartupRecoveryRecords(t, store.startupStore, earlier, running)
	checkRecoveryReopenKeepsLedger(t, target, options, store)
}

func checkFailedStartupRecoveryRecords(t *testing.T, store *startupStore, earlier string, running provider.OperationRecord) {
	t.Helper()
	state, _ := store.records[earlier].Status().State.Value()
	if state != stateCancelled || !provider.RecordsEqual(store.records[interruptedID], running) ||
		store.snapshot.Revision != 12 || len(store.events) != 1 || store.events[0].OperationID != earlier {
		t.Fatalf("failed startup changed uncertain work or lost its earlier commit: %q, revision %d", state, store.snapshot.Revision)
	}
}

func checkRecoveryReopenKeepsLedger(t *testing.T, target *runtimeTarget, options Options, store *failingStartupTerminalStore) {
	t.Helper()
	other := &reopenMountStore{startupStore: pendingStore(t, stateRunning), path: "other-ledger"}
	options.Store, options.Lease = other, &ownerLease{}
	if next, err := newRuntimeOwner(t.Context(), target, options); err == nil || next != nil || other.admitCalls != 0 {
		t.Fatalf("a different ledger entered startup after an unverified commit: %v", err)
	}
	store.refuseRecovery = false
	options.Store, options.Lease = store, &ownerLease{}
	reopened, err := newRuntimeOwner(t.Context(), target, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(); err != nil {
			t.Error(err)
		}
	})
	if len(store.events) != 2 || store.events[1].OperationID != interruptedID {
		t.Fatal("recovery repeated a committed operation or missed the uncertain operation")
	}
	verifyReopenedReservation(t, reopened)
}

type delayedCommitStore struct {
	*startupStore

	retained, acknowledge chan struct{}
	readback              atomic.Bool
}

func (s *delayedCommitStore) CommitTerminalOperation(ctx context.Context, input provider.TerminalCommit) (provider.SnapshotState, error) {
	state, err := s.startupStore.CommitTerminalOperation(ctx, input)
	close(s.retained)
	<-s.acknowledge
	return state, err
}

func (s *delayedCommitStore) LoadSnapshotState(ctx context.Context) (provider.SnapshotState, error) {
	select {
	case <-s.retained:
		s.readback.Store(true)
	default:
	}
	return s.startupStore.LoadSnapshotState(ctx)
}

func TestRuntimeTerminalCommitReadbackSharesDeadline(t *testing.T) {
	owner, store := emptyOwner(t)
	wrapped := &delayedCommitStore{startupStore: store, retained: make(chan struct{}), acknowledge: make(chan struct{})}
	t.Cleanup(func() { close(wrapped.acknowledge) })
	owner.store = wrapped
	owner.supervision.Commit = 250 * time.Millisecond
	effect := effectRequest{
		kind: "provisioning", commitment: requestCommitment{valueFree: digest.SHA256([]byte("commit deadline"))},
		apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
		},
	}
	_, _, err := owner.submitEffect(t.Context(), startupIdentity("operator"), effect)
	select {
	case <-wrapped.retained:
	default:
		t.Fatal("terminal write did not reach the store")
	}
	if err == nil || !owner.poisoned.Load() || wrapped.readback.Load() || store.snapshot.Revision != 13 {
		t.Fatalf("expired commit cut: error = %v, stopped = %v, readback = %v, revision = %d",
			err, owner.poisoned.Load(), wrapped.readback.Load(), store.snapshot.Revision)
	}
}

func checkInterruptedWork(t *testing.T, initial, classification, wantState string, wantRevision int64) {
	t.Helper()
	store := pendingStore(t, initial)
	store.acknowledge = classification != "effect-applied"
	target := startupRecoveryTarget(classification)
	owner, err := newRuntimeOwner(t.Context(), target, Options{Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	status, err := owner.Operation(t.Context(), startupIdentity("operator"), interruptedID)
	state, _ := status.State.Value()
	updated, _ := status.UpdatedAt.Value()
	if err != nil || string(state) != wantState || updated != "2026-01-02T00:00:00Z" {
		t.Fatalf("recovered state = %v, %v, %v", state, updated, err)
	}
	statusJSON, err := json.Marshal(status)
	if err != nil || strings.Contains(string(statusJSON), "private observer failure") {
		t.Fatalf("recovery exposed a foreign failure: %v", err)
	}
	snapshot, err := owner.Snapshot(t.Context(), startupIdentity("operator"))
	if err != nil || snapshot.Revision != wantRevision || len(store.events) != 1 || store.events[0].Identity != "operator" {
		t.Fatalf("startup cut = revision %d, %v, %v", snapshot.Revision, store.events, err)
	}
	_, err = owner.Operation(t.Context(), startupIdentity("other"), interruptedID)
	if category, _ := fault.CategoryOf(err); category != fault.NotFound {
		t.Fatalf("foreign actor learned operation state: %v", err)
	}
}

func startupRecoveryTarget(classification string) *runtimeTarget {
	target := &runtimeTarget{name: "stub"}
	if classification == "" {
		return target
	}
	target.recoveryKinds = []string{"provisioning"}
	if classification == "unknown-kind" {
		target.recoveryKinds = []string{"evaluation"}
	}
	target.recovery = recoveryObserver(func(_ context.Context, request runtimecontract.RecoveryObservationRequest) (runtimecontract.RecoveryObservationResult, error) {
		proposal := runtimecontract.RecoveryObservationResult{Classification: classification, OperationID: request.OperationID, RequestCommitment: request.RequestCommitment}
		switch classification {
		case "effect-applied":
			proposal.Snapshot = &request.BaselineSnapshot
		case "wrong-commitment":
			proposal.Classification = "effect-absent"
			proposal.RequestCommitment = digest.SHA256([]byte("another operation"))
		case "wrong-operation":
			proposal.Classification, proposal.OperationID = "effect-absent", "foreign-operation"
		case "missing-snapshot":
			proposal.Classification = "effect-applied"
		case "unknown-kind":
			proposal.Classification = "effect-absent"
		case "observer-error":
			return runtimecontract.RecoveryObservationResult{}, errors.New("private observer failure")
		case "observer-panic":
			panic("private observer failure")
		}
		return proposal, nil
	})
	return target
}

func TestRuntimeResolutionPreservesParentAndReplaysOneChild(t *testing.T) {
	store := pendingStore(t, "running")
	owner, err := newRuntimeOwner(t.Context(), startupRecoveryTarget(""), Options{
		Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := owner.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	parent := store.records[interruptedID]
	actor := startupIdentity("operator")
	var calls int
	effect := effectRequest{kind: provisioningDomain, key: "new-effect", commitment: requestCommitment{valueFree: digest.SHA256([]byte("new effect"))},
		apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			calls++
			return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
		}}
	if _, _, submitErr := owner.submitEffect(t.Context(), actor, effect); submitErr == nil || calls != 0 || len(store.records) != 1 {
		t.Fatal("an unresolved operation did not prevent a new mutation")
	}
	request := ResolutionRequest{OperationID: interruptedID, IdempotencyKey: "resolve", Disposition: AcceptCurrentSnapshot}
	receipt, err := owner.ResolveIndeterminateOperation(t.Context(), actor, request)
	if err != nil || store.snapshot.Revision != 12 || !provider.RecordsEqual(parent, store.records[interruptedID]) {
		t.Fatalf("resolution changed the parent or its predecessor: %v", err)
	}
	id, _ := receipt.OperationId.Value()
	child := store.records[id]
	state, _ := child.Status().State.Value()
	link := child.AdmissionContext().ParentOperationID
	if state != stateSucceeded || link == nil || *link != interruptedID || len(store.events) != 2 {
		t.Fatal("resolution did not retain one successful linked operation and audit event")
	}
	replay, err := owner.ResolveIndeterminateOperation(t.Context(), actor, request)
	if err != nil || !sameCarrier(receipt, replay) || len(store.events) != 2 {
		t.Fatalf("exact resolution retry did not return the retained receipt: %v", err)
	}
	request.IdempotencyKey = "different-resolution"
	if _, resolveErr := owner.ResolveIndeterminateOperation(t.Context(), actor, request); resolveErr == nil || len(store.records) != 2 {
		t.Fatal("resolution created a second child for the same parent")
	}
	if _, _, err := owner.submitEffect(t.Context(), actor, effect); err != nil || calls != 1 {
		t.Fatalf("settled parent still blocked new work: %v", err)
	}
}

func TestRuntimeStartupQuarantinesInterruptedWorkflowDispatch(t *testing.T) {
	store := pendingStore(t, "running")
	installInterruptedWorkflow(t, store)
	owner, err := newRuntimeOwner(t.Context(), &runtimeTarget{name: "stub"}, Options{
		Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := owner.Close(); err != nil {
			t.Error(err)
		}
	})
	for id, row := range store.records {
		state, _ := row.Status().State.Value()
		if state != "indeterminate" {
			t.Fatalf("interrupted workflow record %s remained in %q", id, state)
		}
	}
	if store.snapshot.Revision != 12 || len(store.events) != 2 {
		t.Fatalf("workflow recovery modified the snapshot or lost its audit: revision %d, events %d", store.snapshot.Revision, len(store.events))
	}
}

func TestRuntimeWorkflowRecoveryRequiresContiguousCheckpointsAndExactIDs(t *testing.T) {
	store := pendingStore(t, stateRunning)
	installInterruptedWorkflow(t, store)
	root := store.records[interruptedID]
	identity := provider.OperationData(root).Workflow
	parent := root.AdmissionContext()
	parent.OperationKind, parent.ParentOperationID = compositionPhaseKind, new(interruptedID)
	checkpoint := func(id string, sequence, predecessor int64) provider.OperationRecord {
		t.Helper()
		claim := operationClaim{scope: parent, domain: orchestrationDomain, fingerprint: parent.RequestCommitment, key: id}
		record, err := makeClaim(claim, id, referenceTimestamp(testStartupClock()), stateSucceeded)
		if err != nil {
			t.Fatal(err)
		}
		data := provider.OperationData(record)
		data.Workflow = &provider.WorkflowState{Kind: checkpointKind, RootOperationID: identity.RootOperationID,
			ProgramDigest: identity.ProgramDigest, Sequence: sequence, PredecessorRevision: new(predecessor),
			Continuation: json.RawMessage(`{"schema_version":"runtime-workflow-continuation/v1"}`)}
		sealed, err := provider.NewOperationRecord(data)
		if err != nil {
			t.Fatal(err)
		}
		return sealed
	}
	const first, last = "checkpoint-first", "checkpoint-last"
	initial := checkpoint(first, 1, 11)
	latest := checkpoint(last, 2, 12)
	held := map[string]provider.OperationRecord{first: initial, last: latest, interruptedID: root}
	if recovery := workflowRecoveryCut(root, 13, held); recovery.sequence != 2 || recovery.checkpoint == nil {
		t.Fatal("contiguous checkpoint records did not recover")
	}
	held[first] = checkpoint(first, 0, 11)
	if recovery := workflowRecoveryCut(root, 13, held); recovery.sequence != 0 {
		t.Fatal("a zero sequence concealed a missing first checkpoint")
	}
	held[first] = initial
	delete(held, last)
	held["aliased-checkpoint"] = latest
	if recovery := workflowRecoveryCut(root, 13, held); recovery.sequence != 0 {
		t.Fatal("an aliased checkpoint authorized restart")
	}
}

func TestRuntimeWorkflowRecoveryRequiresUnconsumedContiguousPermission(t *testing.T) {
	store := pendingStore(t, stateRunning)
	installInterruptedWorkflow(t, store)
	root := store.records[interruptedID]
	var template provider.OperationRecordData
	for id, record := range store.records {
		if id != interruptedID {
			template = provider.OperationData(record)
		}
	}
	for _, row := range []struct {
		name       string
		state      string
		permission *bool
		revision   int64
		accepted   bool
	}{
		{"unconsumed at current revision", stateRunning, new(false), store.snapshot.Revision, true},
		{"unconsumed at previous revision", stateRunning, new(false), store.snapshot.Revision + 1, false},
		{"dispatch may have started", stateRunning, new(true), store.snapshot.Revision, false},
		{"missing permission", stateRunning, nil, store.snapshot.Revision, false},
		{"success without continuation", stateSucceeded, new(false), store.snapshot.Revision, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			candidate := template
			workflow := *candidate.Workflow
			workflow.Dispatch = nil
			workflow.DispatchStarted = row.permission
			candidate.Workflow = &workflow
			if err := setField(&candidate.Status.State, row.state); err != nil {
				t.Fatal(err)
			}
			checkpoint, err := provider.NewOperationRecord(candidate)
			if err != nil {
				t.Fatal(err)
			}
			id, _ := checkpoint.Receipt().OperationId.Value()
			cut := workflowRecoveryCut(root, row.revision, map[string]provider.OperationRecord{interruptedID: root, id: checkpoint})
			if accepted := cut.sequence == 1 && cut.pending != nil; accepted != row.accepted {
				t.Fatalf("restart authorized = %t, want %t", accepted, row.accepted)
			}
		})
	}
}

func installInterruptedWorkflow(t *testing.T, store *startupStore) {
	t.Helper()
	previous := store.records[interruptedID]
	scope := previous.AdmissionContext()
	scope.OperationKind = "orchestration"
	claim := operationClaim{scope: scope, domain: "orchestration", fingerprint: scope.RequestCommitment, key: "root"}
	record, err := makeClaim(claim, interruptedID, "2026-01-01T00:00:00Z", "running")
	if err != nil {
		t.Fatal(err)
	}
	checksum := digest.SHA256([]byte("interrupted workflow program"))
	root := provider.OperationData(record)
	root.Workflow = &provider.WorkflowState{RootOperationID: interruptedID, ProgramDigest: checksum, Kind: workflowRootKind}
	store.records[interruptedID], err = provider.NewOperationRecord(root)
	if err != nil {
		t.Fatal(err)
	}
	driver := &workflowDriver{state: store.snapshot, digest: checksum}
	definition := workflowEntry{Address: "orchestration.workflow.fixture"}
	step := workflowStep{Name: "readiness", Kind: "objective", Objective: "evaluation.objective.health"}
	observations := workflowObservations{addresses: []string{}, digests: map[string]string{}}
	location := workflowDispatchLocation{invocation: "workflow-run", branch: "workflow-run"}
	dispatch, err := driver.workflowDispatch(interruptedID, definition, step, location, 1, 1000, observations)
	if err != nil {
		t.Fatal(err)
	}
	claim.scope.OperationKind, claim.scope.ParentOperationID, claim.key = "composition-phase", new(interruptedID), "checkpoint"
	const cut = "a4282716-010a-4698-8626-72ad906fe88b"
	record, err = makeClaim(claim, cut, "2026-01-01T00:00:00Z", "running")
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := provider.OperationData(record)
	checkpoint.Workflow = &provider.WorkflowState{RootOperationID: interruptedID, ProgramDigest: checksum, Kind: "checkpoint",
		PredecessorRevision: new(store.snapshot.Revision), Sequence: 1, Dispatch: &dispatch}
	store.records[cut], err = provider.NewOperationRecord(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeScopeAndLeaseMustMatchBeforeRecovery(t *testing.T) {
	store := pendingStore(t, "running")
	target := &runtimeTarget{name: "stub"}
	options := Options{Profile: profile.P1, Store: store, Lease: &ownerLease{lost: true}, Authority: startupAuthority{}}
	if _, err := newRuntimeOwner(t.Context(), target, options); err == nil || store.admitCalls != 0 {
		t.Fatalf("lost lease admitted runtime: %v", err)
	}
	options.Lease, options.RunScope = &ownerLease{}, "run:other"
	if _, err := newRuntimeOwner(t.Context(), target, options); !errors.Is(err, provider.ErrConflict) || len(store.events) != 0 {
		t.Fatalf("wrong run reconciled operations: %v", err)
	}
	options.Profile = profile.P2
	if _, err := newRuntimeOwner(t.Context(), target, options); err == nil || store.admitCalls != 1 {
		t.Fatalf("served profile admitted directly: %v", err)
	}
}

func TestRuntimeTargetRejectsASecondOwner(t *testing.T) {
	owner, _ := emptyOwner(t)
	second := pendingStore(t, "running")
	if _, err := newRuntimeOwner(t.Context(), owner.target, Options{
		Profile: profile.P1, Store: second, Lease: &ownerLease{}, Authority: startupAuthority{},
	}); err == nil || second.admitCalls != 0 {
		t.Fatalf("second runtime admitted a store: %v", err)
	}
}

func TestRuntimeReopenBindsTheRequiredOperationGuarantees(t *testing.T) {
	store := pendingStore(t, "running")
	record := store.records[interruptedID]
	clear(store.records)
	target := &runtimeTarget{name: "stub"}
	options := Options{Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{},
		RequiredOperationGuarantees: []string{"cessation-evidence"}}
	initial, err := newRuntimeOwner(t.Context(), target, options)
	if err != nil {
		t.Fatal(err)
	}
	if closeErr := initial.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if len(store.decisions) != 1 {
		t.Fatal("the initial owner did not bind its guarantees")
	}
	store.records[interruptedID] = record
	options.Lease, options.RequiredOperationGuarantees = &ownerLease{}, nil
	if _, startupErr := newRuntimeOwner(t.Context(), target, options); !errors.Is(startupErr, provider.ErrConflict) || len(store.events) != 0 {
		t.Fatalf("weaker reopen reached recovery: %v", startupErr)
	}
	options.Lease, options.RequiredOperationGuarantees = &ownerLease{}, []string{"effect-observation"}
	if _, startupErr := newRuntimeOwner(t.Context(), target, options); !errors.Is(startupErr, provider.ErrConflict) || len(store.events) != 0 {
		t.Fatalf("reopen changed the required guarantees: %v", startupErr)
	}
	options.Lease, options.RequiredOperationGuarantees = &ownerLease{}, []string{"cessation-evidence"}
	reopened, err := newRuntimeOwner(t.Context(), target, options)
	if err != nil || reopened == nil || len(store.events) != 1 {
		t.Fatalf("matching reopen did not reconcile: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTargetAcceptsPortableProvisioner(t *testing.T) {
	manifest, err := stub.Manifest(stub.Options{WithOrchestrator: true, WithEvaluator: true})
	if err != nil {
		t.Fatal(err)
	}
	provisioner, err := stub.NewProvisioner()
	if err != nil {
		t.Fatal(err)
	}
	orchestrator, err := stub.NewOrchestrator()
	if err != nil {
		t.Fatal(err)
	}
	evaluator, err := stub.NewEvaluator()
	if err != nil {
		t.Fatal(err)
	}
	components := Components{Provisioner: provisioner, Orchestrator: orchestrator, Evaluator: evaluator}
	if _, err := NewTarget(manifest, components); err != nil {
		t.Fatal(err)
	}
	observer := recoveryObserver(func(context.Context, runtimecontract.RecoveryObservationRequest) (runtimecontract.RecoveryObservationResult, error) {
		return runtimecontract.RecoveryObservationResult{}, nil
	})
	if _, err := NewTargetWithOptions(manifest, components, TargetOptions{RecoveryObserver: observer}); err == nil {
		t.Fatal("an observer without declared support was admitted")
	}
	capabilities, _ := manifest.Capabilities.Value()
	if err := capabilities.RecoveryObservation.UnmarshalJSON([]byte(`{"name":"observer","supported_operation_kinds":["provisioning"]}`)); err != nil {
		t.Fatal(err)
	}
	if err := setField(&manifest.Capabilities, capabilities); err != nil {
		t.Fatal(err)
	}
	if _, err := NewTarget(manifest, components); err == nil {
		t.Fatal("target admitted a recovery declaration without an observer")
	}
	if _, err := NewTargetWithOptions(manifest, components, TargetOptions{RecoveryObserver: observer}); err != nil {
		t.Fatal(err)
	}
}
