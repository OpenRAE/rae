package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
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

type unavailableReadbackStore struct {
	*startupStore

	err error
}

func (store unavailableReadbackStore) LoadSnapshotState(context.Context) (provider.SnapshotState, error) {
	return provider.SnapshotState{}, store.err
}

func (store unavailableReadbackStore) LoadRecords(context.Context) (map[string]provider.OperationRecord, error) {
	return nil, store.err
}

func (store unavailableReadbackStore) ReadAudit(context.Context) ([]provider.AuditEvent, error) {
	return nil, store.err
}

func TestRuntimeReadbackReportsLedgerUnavailability(t *testing.T) {
	owner, store := emptyOwner(t)
	unavailable := fault.New(fault.Operational, "fixture-ledger-unavailable", nil)
	owner.store = unavailableReadbackStore{store, unavailable}
	defer func() { owner.store = store }()
	actor := startupIdentity("operator")
	const id = "unavailable-operation"
	for _, row := range []struct {
		name string
		call func(context.Context) error
	}{
		{"snapshot", func(ctx context.Context) error { _, err := owner.Snapshot(ctx, actor); return err }},
		{"audit", func(ctx context.Context) error { _, err := owner.Audit(ctx, actor); return err }},
		{"operation", func(ctx context.Context) error { _, err := owner.Operation(ctx, actor, id); return err }},
		{"observation", func(ctx context.Context) error { _, err := owner.Observation(ctx, actor, id); return err }},
		{"inject occurrence", func(ctx context.Context) error { _, err := owner.InjectOccurrence(ctx, actor, id); return err }},
		{"inject result", func(ctx context.Context) error { _, err := owner.InjectResult(ctx, actor, id); return err }},
		{"inject outcome", func(ctx context.Context) error { _, err := owner.InjectOutcome(ctx, actor, id); return err }},
		{"inject correlation", func(ctx context.Context) error { _, err := owner.InjectCorrelation(ctx, actor, id); return err }},
		{"inject capture", func(ctx context.Context) error { _, err := owner.InjectCapture(ctx, actor, id); return err }},
		{"inject delivery", func(ctx context.Context) error { _, err := owner.InjectDelivery(ctx, actor, id); return err }},
		{"inject artifact", func(ctx context.Context) error {
			_, _, err := owner.InjectArtifact(ctx, actor, id, "artifact:retained")
			return err
		}},
		{"supervision response", func(ctx context.Context) error {
			_, err := owner.ControlResponse(ctx, actor, id, "control:retained")
			return err
		}},
		{"participant cancellation", func(ctx context.Context) error {
			_, err := owner.ParticipantCancellationStatus(ctx, actor, id)
			return err
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			if err := row.call(t.Context()); !errors.Is(err, unavailable) {
				t.Fatalf("readback returned %v while its ledger was unavailable", err)
			}
		})
	}
	if len(store.records) != 0 || len(store.events) != 0 {
		t.Fatal("a read changed the unavailable ledger")
	}
}
