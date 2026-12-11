package control

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type admissionBoundaryAuthority struct {
	calls int
}

func (a *admissionBoundaryAuthority) Authorize(_ context.Context, _ Identity, action, _ string) error {
	a.calls++
	if action != "snapshot" {
		return errors.New("internal policy detail")
	}
	return nil
}

type admissionBoundaryIdentity struct {
	startupIdentity

	scopes    []string
	audiences []ParticipantAudienceBinding
}

func (identity admissionBoundaryIdentity) AuthorizationScopes() []string { return identity.scopes }
func (identity admissionBoundaryIdentity) ParticipantAudienceSubjects() []ParticipantAudienceBinding {
	return identity.audiences
}

func TestRuntimeAdmissionCanonicalizesScopedIdentitiesBeforeAuthorization(t *testing.T) {
	owner, _ := emptyOwner(t)
	authority := &admissionBoundaryAuthority{}
	owner.authority = authority
	identity := admissionBoundaryIdentity{startupIdentity: "operator", scopes: []string{"role:operator", "examples:basic"},
		audiences: []ParticipantAudienceBinding{{"participant.example", "audience:reader"}, {"participant.example", "audience:reader"}}}
	scopes := identityScopes(identity)
	want := []string{"examples:basic", "participant-audience:participant.example:audience:reader", "role:operator"}
	if !slices.Equal(scopes, want) || identity.scopes[0] != "role:operator" {
		t.Fatalf("scope canonicalization modified its source or lost an audience: %v", scopes)
	}
	if _, err := owner.Snapshot(t.Context(), identity); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Audit(t.Context(), identity); err == nil || err.Error() != "authorization: runtime-action-forbidden" {
		t.Fatalf("authority rejection leaked an internal detail: %v", err)
	}
	checkInvalidRuntimeIdentity(t, owner, identity)
	if authority.calls != 2 {
		t.Fatalf("invalid requests reached the authority, called %d times", authority.calls)
	}
}

func TestRuntimeAdmissionTimesOutWhenTheOwnerLeaseCannotBeConfirmed(t *testing.T) {
	owner, store := emptyOwner(t)
	lease := blockedHealthLease{OwnerLease: owner.lease, entered: make(chan struct{}), release: make(chan struct{}), completed: make(chan struct{})}
	ledger := &closedOwnerLedger{AtomicStore: store}
	authority := &admissionBoundaryAuthority{}
	owner.lease, owner.store, owner.authority = lease, ledger, authority
	owner.supervision.Commit = 250 * time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	var returned bool
	go func() {
		_, err := owner.Snapshot(ctx, startupIdentity("operator"))
		done <- err
	}()
	defer func() {
		cancel()
		close(lease.release)
		if !returned {
			if err := <-done; err == nil {
				t.Error("admission succeeded after cancellation")
			}
		}
		select {
		case <-lease.entered:
			<-lease.completed
		default:
		}
		owner.lease = lease.OwnerLease
	}()
	select {
	case <-lease.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("runtime did not check its owner lease")
	}
	select {
	case err := <-done:
		returned = true
		if err == nil || err.Error() != "conflict: "+ownerLeaseLost || ledger.reads != 0 || authority.calls != 0 {
			t.Fatalf("unconfirmed lease reached runtime admission: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("lease confirmation blocked caller admission past the store budget")
	}
}

func checkInvalidRuntimeIdentity(t *testing.T, owner *runtimeOwner, identity admissionBoundaryIdentity) {
	t.Helper()
	tests := []struct {
		name    string
		reentry bool
		edit    func(*admissionBoundaryIdentity)
	}{
		{"duplicate scope", false, func(i *admissionBoundaryIdentity) { i.scopes = []string{"role:operator", "role:operator"} }},
		{"empty scope", false, func(i *admissionBoundaryIdentity) { i.scopes = nil }},
		{"unaddressable audience binding", false, func(i *admissionBoundaryIdentity) {
			i.audiences = []ParticipantAudienceBinding{{"not an address", "audience:reader"}}
		}},
		{"extension reentry", true, func(*admissionBoundaryIdentity) {}},
	}
	for _, row := range tests {
		t.Run(row.name, func(t *testing.T) {
			next := identity
			row.edit(&next)
			ctx := t.Context()
			if row.reentry {
				ctx = context.WithValue(ctx, extensionContextKey{}, true)
			}
			_, err := owner.Snapshot(ctx, next)
			if category, _ := fault.CategoryOf(err); category != fault.Authorization {
				t.Fatalf("invalid identity was admitted: %v", err)
			}
		})
	}
}

func TestRuntimeChecksAuthorityBeforeInspectingRestrictedRequests(t *testing.T) {
	owner, store := emptyOwner(t)
	authority := &admissionBoundaryAuthority{}
	owner.authority = authority
	identity := startupIdentity("operator")
	revision, decisions, events := store.snapshot.Revision, len(store.decisions), len(store.events)
	for _, row := range []struct {
		name string
		call func(context.Context) error
	}{
		{"read run", func(ctx context.Context) error {
			_, err := owner.Run(ctx, identity, "run:unknown")
			return err
		}},
		{"open run", func(ctx context.Context) error {
			_, err := owner.OpenRun(ctx, identity, Options{})
			return err
		}},
		{"retire run", func(ctx context.Context) error { return owner.RetireRun(ctx, identity, "run:unknown") }},
		{"admit experiment", func(ctx context.Context) error {
			_, err := owner.AdmitExperiment(ctx, identity, ExperimentRequest{})
			return err
		}},
		{"advance experiment", func(ctx context.Context) error {
			_, err := owner.AdvanceExperiment(ctx, identity, "unknown-experiment")
			return err
		}},
		{"experiment results", func(ctx context.Context) error {
			_, err := owner.ExperimentResults(ctx, identity, "unknown-experiment")
			return err
		}},
		{"cancel experiment", func(ctx context.Context) error {
			return owner.CancelExperiment(ctx, identity, "unknown-experiment")
		}},
		{"bind sequence", func(ctx context.Context) error {
			_, err := owner.BindSequence(ctx, identity, SequenceOptions{})
			return err
		}},
		{"advance sequence", func(ctx context.Context) error {
			_, err := owner.AdvanceSequence(ctx, identity, execution.RuntimeSequenceReference{})
			return err
		}},
		{"submit inject", func(ctx context.Context) error {
			_, err := owner.SubmitInject(ctx, identity, binding.InjectTriggerRequestV1{})
			return err
		}},
		{"deliver inject", func(ctx context.Context) error {
			_, err := owner.DeliverParticipantInject(ctx, identity, binding.ParticipantInjectApplicationV1{})
			return err
		}},
		{"deliver participant view", func(ctx context.Context) error {
			_, err := owner.DeliverParticipantDirectedView(ctx, identity, "", binding.ParticipantStatusViewV1{}, nil, "")
			return err
		}},
		{"record participant control", func(ctx context.Context) error {
			_, err := owner.RecordParticipantControl(ctx, identity, "", nil, nil, "")
			return err
		}},
		{"dispatch participant control effects", func(ctx context.Context) error {
			_, err := owner.DispatchParticipantControlEffects(ctx, identity, "")
			return err
		}},
		{"dispatch participant cancellation", func(ctx context.Context) error {
			_, err := owner.DispatchParticipantCancellation(ctx, identity, "")
			return err
		}},
		{"supervise operation", func(ctx context.Context) error {
			_, err := owner.SuperviseOperation(ctx, identity, SupervisionRequest{OperationID: "operation-1", ControlID: "observe-1", Action: Observe})
			return err
		}},
		{"resolve indeterminate operation", func(ctx context.Context) error {
			_, err := owner.ResolveIndeterminateOperation(ctx, identity, ResolutionRequest{
				OperationID: "operation-1", IdempotencyKey: "resolve-1", Disposition: AcceptCurrentSnapshot,
			})
			return err
		}},
		{"stop admission", func(ctx context.Context) error { return owner.StopAdmission(ctx, identity) }},
		{"read time", func(ctx context.Context) error {
			_, err := owner.ReadTime(ctx, identity)
			return err
		}},
		{"apply time", func(ctx context.Context) error {
			_, err := owner.ApplyTime(ctx, identity, TimeRequest{Action: PauseTime, Clock: "time.clock.logical"})
			return err
		}},
		{"request worker authority", func(ctx context.Context) error {
			_, err := owner.WorkerAuthority(ctx, identity)
			return err
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			calls := authority.calls
			err := row.call(t.Context())
			if err == nil || err.Error() != "authorization: runtime-action-forbidden" || authority.calls != calls+1 {
				t.Fatalf("the authority did not decide the request: %v", err)
			}
		})
	}
	if store.snapshot.Revision != revision || len(store.records) != 0 ||
		len(store.decisions) != decisions || len(store.events) != events+1 {
		t.Fatal("refusing the requests changed the ledger")
	}
	denial := store.events[events]
	if denial.Action != dispatchControlEffects || denial.Allowed || denial.Identity != identity.ActorRef() ||
		denial.Target != owner.targetRef() || denial.Reason != "caller-forbidden" || denial.OperationID != "" || len(denial.Details) != 0 {
		t.Fatalf("restricted requests retained an unexpected audit event: %+v", denial)
	}
}

func TestRuntimeOwnerRefusesUnusableCompositionBeforeOpeningStore(t *testing.T) {
	for _, row := range []struct {
		name   string
		change func(*Options)
	}{
		{"missing authorizer", func(o *Options) { o.Authority = nil }},
		{"missing store", func(o *Options) { o.Store = nil }},
		{"initial state must come from the store", func(o *Options) { o.InitialSnapshot = &binding.RuntimeSnapshotV1{} }},
		{"served profile requires a host", func(o *Options) { o.Profile = profile.P2 }},
		{"coordinated profile is unavailable", func(o *Options) { o.Profile = profile.P3 }},
		{"unknown profile", func(o *Options) { o.Profile = "unrecognized" }},
		{"durable profile requires a lease", func(o *Options) { o.Lease = nil }},
		{"durable profile requires a durable store", func(o *Options) {
			store, _ := o.Store.(*startupStore)
			o.Store = ephemeralStartupStore{store}
		}},
		{"invalid run scope", func(o *Options) { o.RunScope = "run:with spaces" }},
		{"empty explicit run identifier", func(o *Options) { o.RunScope = "run:" }},
		{"nonpositive effect capacity", func(o *Options) { o.Supervision.EffectCapacity = -1 }},
		{"excess store capacity", func(o *Options) { o.Supervision.StoreCapacity = 65 }},
		{"fractional millisecond admission budget", func(o *Options) { o.Supervision.Admission = 1500 * time.Microsecond }},
		{"excess commit budget", func(o *Options) { o.Supervision.Commit = (1 << 31) * time.Millisecond }},
		{"dispatcher requires a provider", func(o *Options) { o.Distributed = &workerDispatcher{} }},
	} {
		t.Run(row.name, func(t *testing.T) {
			store := pendingStore(t, stateRunning)
			options := Options{Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{},
				Supervision: DefaultSupervision()}
			row.change(&options)
			owner, err := newRuntimeOwner(t.Context(), &runtimeTarget{name: "stub"}, options)
			if owner != nil || err == nil || store.admitCalls != 0 {
				t.Fatalf("invalid runtime composition admitted: %v, %d store calls", err, store.admitCalls)
			}
		})
	}
}

func TestRuntimeRefusesOperationIDsThatDisagreeWithTheLedgerIndex(t *testing.T) {
	owner, store := emptyOwner(t)
	pending := pendingStore(t, stateRunning).records[interruptedID]
	record, _, err := owner.terminalRecord(pending, settlement{state: stateIndeterminate})
	if err != nil {
		t.Fatal(err)
	}
	const alias = "another-operation-id"
	store.records[alias] = record
	actor := startupIdentity("operator")
	for _, row := range []struct {
		name string
		call func(context.Context) error
	}{
		{"read", func(ctx context.Context) error { _, err := owner.Operation(ctx, actor, alias); return err }},
		{"supervise", func(ctx context.Context) error {
			_, err := owner.SuperviseOperation(ctx, actor, SupervisionRequest{OperationID: alias, ControlID: "cancel-aliased", Action: Cancel})
			return err
		}},
		{"resolve", func(ctx context.Context) error {
			_, err := owner.ResolveIndeterminateOperation(ctx, actor, ResolutionRequest{OperationID: alias,
				IdempotencyKey: "resolve-aliased", Disposition: AcceptCurrentSnapshot})
			return err
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			if category, _ := fault.CategoryOf(row.call(t.Context())); category != fault.NotFound {
				t.Fatalf("an aliased operation reached %s: %v", row.name, category)
			}
		})
	}
	if !provider.RecordsEqual(store.records[alias], record) || len(store.records) != 1 || len(store.events) != 0 {
		t.Fatal("an aliased operation changed the ledger")
	}
}

func TestRuntimeSnapshotAndAuditDetachStoreValues(t *testing.T) {
	owner, store := emptyOwner(t)
	actor := startupIdentity("operator")
	if err := setField(&store.snapshot.Snapshot.Metadata, map[string]string{"label": "retained label"}); err != nil {
		t.Fatal(err)
	}
	store.events = []provider.AuditEvent{{Action: "fixture", Details: map[string]any{"location": []any{"retained path"}}}}
	snapshot, err := owner.Snapshot(t.Context(), actor)
	if err != nil {
		t.Fatal(err)
	}
	events, err := owner.Audit(t.Context(), actor)
	if err != nil || len(events) != 1 {
		t.Fatalf("audit read returned %d events: %v", len(events), err)
	}
	metadata, _ := snapshot.Snapshot.Metadata.Value()
	metadata["label"] = json.RawMessage(`"caller change"`)
	location, _ := events[0].Details["location"].([]any)
	location[0] = "caller path"
	retained, _ := store.snapshot.Snapshot.Metadata.Value()
	if string(retained["label"]) != `"retained label"` || !sameWire(store.events[0].Details["location"], []any{"retained path"}) {
		t.Fatal("readback gave its caller access to stored values")
	}
}

type failedRuntimeReads struct {
	*startupStore

	cause error
}

func (s failedRuntimeReads) LoadSnapshotState(context.Context) (provider.SnapshotState, error) {
	return s.snapshot, s.cause
}

func (s failedRuntimeReads) LoadRecords(context.Context) (map[string]provider.OperationRecord, error) {
	return s.records, s.cause
}

func (s failedRuntimeReads) ReadAudit(context.Context) ([]provider.AuditEvent, error) {
	return s.events, s.cause
}

func TestRuntimeDiscardsStoreValuesReturnedWithReadErrors(t *testing.T) {
	owner, store := emptyOwner(t)
	command := participantInitializationForTest(t, owner)
	actor := startupIdentity("operator")
	before := store.snapshot
	retained := pendingStore(t, stateRunning).records[interruptedID]
	store.records[interruptedID] = retained
	store.events = []provider.AuditEvent{{Action: "fixture audit"}}
	cause := errors.New("synthetic ledger read failure")
	owner.store = failedRuntimeReads{startupStore: store, cause: cause}
	defer func() { owner.store = store }()
	for _, entry := range protectedStoreReadCases(owner, actor, command) {
		t.Run(entry.name, func(t *testing.T) {
			value, err := entry.call(t.Context())
			if !errors.Is(err, cause) || value != nil && !reflect.ValueOf(value).IsZero() {
				t.Fatalf("failed store read published data or hid the failure: %v", err)
			}
		})
	}
	if !sameWire(store.snapshot, before) || len(store.events) != 1 || len(store.records) != 1 ||
		!provider.RecordsEqual(retained, store.records[interruptedID]) {
		t.Fatal("failed store read changed a snapshot, receipt, or audit")
	}
}

type protectedStoreReadCase struct {
	name string
	call func(context.Context) (any, error)
}

func protectedStoreReadCases(owner *runtimeOwner, actor Identity, command Command) []protectedStoreReadCase {
	return []protectedStoreReadCase{
		{"snapshot", func(ctx context.Context) (any, error) { return owner.Snapshot(ctx, actor) }},
		{"audit", func(ctx context.Context) (any, error) { return owner.Audit(ctx, actor) }},
		{"operation", func(ctx context.Context) (any, error) { return owner.Operation(ctx, actor, interruptedID) }},
		{"observation", func(ctx context.Context) (any, error) { return owner.Observation(ctx, actor, interruptedID) }},
		{"inject occurrence", func(ctx context.Context) (any, error) { return owner.InjectOccurrence(ctx, actor, interruptedID) }},
		{"inject capture", func(ctx context.Context) (any, error) { return owner.InjectCapture(ctx, actor, interruptedID) }},
		{"inject delivery", func(ctx context.Context) (any, error) { return owner.InjectDelivery(ctx, actor, interruptedID) }},
		{"participant cancellation", func(ctx context.Context) (any, error) {
			return owner.ParticipantCancellationStatus(ctx, actor, interruptedID)
		}},
		{"operation control", func(ctx context.Context) (any, error) {
			return owner.ControlResponse(ctx, actor, interruptedID, "control:fixture")
		}},
		{"participant transition", func(ctx context.Context) (any, error) { return owner.Submit(ctx, actor, Request{Command: command}) }},
		{"resolution", func(ctx context.Context) (any, error) {
			return owner.ResolveIndeterminateOperation(ctx, actor, ResolutionRequest{OperationID: interruptedID,
				IdempotencyKey: "resolve-fixture", Disposition: AcceptCurrentSnapshot})
		}},
	}
}
