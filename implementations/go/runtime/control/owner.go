package control

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/result"
)

const runtimeSnapshotInvalidCode = "runtime-snapshot-invalid"

const (
	defaultRunScope    = "run:default"
	maxOperationScopes = 64
	ownerLeaseLost     = "runtime-owner-lease-lost"
)

type runtimeOwner struct {
	mixedRuntime       *mixedRuntimeInstallation
	episodes           *participantEpisodeInstallation
	stochastic         map[string]admission.Fragment
	scheduling         *schedulingInstallation
	directory          *runDirectory
	operatingProfile   profile.ID
	target             *runtimeTarget
	store              provider.AtomicStore
	lease              provider.OwnerLease
	adapter            execution.Adapter
	authority          Authority
	validator          *admission.Validator
	clock              clock.Clock
	scope              string
	supervision        Supervision
	distributed        execution.Dispatcher
	evidence           result.EvidenceResolver
	materialization    materializationOwner
	guarantees         []string
	deployment         string
	generation         int64
	commandKey         [32]byte
	mixed              *mixedControlInstallation
	controlContext     admission.ControlOccurrenceContext
	participantModel   processor.RuntimeModel
	participantControl *participantControlInstallation
	crossing           CrossingResolver
	flow               FlowSinkResolver
	requireFlow        bool
	delivery           *injectDeliveryInstallation
	inject             InjectExecutionResolver
	injectPlans        sync.Map
	phasePlans         sync.Map
	sequences          sync.Map
	runProgram         sync.Mutex
	workflowBoundary   chan struct{}
	workflowActive     map[string]bool
	experimentGate     sync.Mutex
	experiments        sync.Map
	assignedTrials     sync.Map
	deliveries         sync.Map
	controlCuts        sync.Map
	controlDrains      sync.Mutex
	controlSubmissions sync.RWMutex
	controlRecords     controlOperationView
	workerID           string
	mutation           sync.Mutex
	inFlight           bool
	supervising        int
	retryProof         map[string]string
	shutdown           runtimeShutdown
	draining           atomic.Bool
	poisoned           atomic.Bool
	closed             atomic.Bool
	retired            atomic.Bool
}

type extensionContextKey struct{}

// DefaultSupervision gives the reference apparatus budgets and capacities.
func DefaultSupervision() Supervision {
	return Supervision{
		Admission: 2 * time.Second, Execution: 30 * time.Second, Observation: 2 * time.Second,
		Commit: 2 * time.Second, Drain: 2 * time.Second,
		EffectCapacity: 1, ControlCapacity: 2, StoreCapacity: 4,
	}
}

func validSupervision(s Supervision) bool {
	for _, duration := range []time.Duration{s.Admission, s.Execution, s.Observation, s.Commit, s.Drain} {
		if duration < time.Millisecond || duration > (1<<31-1)*time.Millisecond || duration%time.Millisecond != 0 {
			return false
		}
	}
	for _, capacity := range []int{s.EffectCapacity, s.ControlCapacity, s.StoreCapacity} {
		if capacity < 1 || capacity > 64 {
			return false
		}
	}
	return true
}

func newRuntimeOwner(ctx context.Context, target Target, options Options) (*runtimeOwner, error) {
	t, options, err := admitRuntimeOptions(target, options)
	if err != nil {
		return nil, err
	}
	owner, ownsAdapter, err := runtimeComposition(t, options, nil)
	if err != nil {
		return nil, err
	}
	if err = owner.open(ctx, ownsAdapter); err != nil {
		return nil, err
	}
	return owner, nil
}

func admitRuntimeOptions(target Target, options Options) (*runtimeTarget, Options, error) {
	t, ok := target.(*runtimeTarget)
	if !ok || t == nil || !componentPresent(options.Authority) ||
		!componentPresent(options.Store) || options.InitialSnapshot != nil {
		return nil, Options{}, fault.New(fault.InvalidInput, "runtime-composition-invalid", nil)
	}
	if options.Profile == "" {
		options.Profile = profile.P0
	}
	if err := checkProfile(options); err != nil {
		return nil, Options{}, err
	}
	if options.RunScope == "" {
		options.RunScope = defaultRunScope
	}
	scope := options.RunScope
	if !validReference(scope) || !strings.HasPrefix(scope, "run:") || scope == "run:" || strings.ContainsAny(scope, "\x00\r\n\t ") {
		return nil, Options{}, fault.New(fault.InvalidInput, "runtime-run-scope-invalid", nil)
	}
	if options.Supervision == (Supervision{}) {
		options.Supervision = DefaultSupervision()
	}
	if !validSupervision(options.Supervision) {
		return nil, Options{}, fault.New(fault.InvalidInput, "runtime-supervision-invalid", nil)
	}
	if componentPresent(options.Distributed) && !componentPresent(t.components.Operations) {
		return nil, Options{}, fault.New(fault.InvalidInput, "runtime-dispatcher-without-provider", nil)
	}
	// Portable mixed execution requires local pinned services. No remote
	// mixed worker authority is installed.
	if installed, mixed := options.MixedRuntime.(*mixedRuntimeInstallation); componentPresent(options.Distributed) && mixed && installed != nil && len(installed.backends) > 0 {
		return nil, Options{}, fault.New(fault.InvalidInput, "runtime-mixed-worker-authority-unavailable", nil)
	}
	return t, options, nil
}

// withParticipantModel requires one compiled model across the participant
// bindings. A scheduling binding supplies the outcome model when the caller
// gives none, so the episode binding checks that model.
func withParticipantModel(options Options) (Options, error) {
	if _, same := sharedParticipantModel(options); !same {
		return Options{}, invalidCommand()
	}
	if installed, ok := options.Scheduling.(*schedulingInstallation); ok && installed != nil && options.Participants.OutcomeModel == nil {
		options.Participants.OutcomeModel = installed.model
	}
	return options, nil
}

func runtimeComposition(t *runtimeTarget, options Options, directory *runDirectory) (*runtimeOwner, bool, error) {
	options, err := withParticipantModel(options)
	if err != nil {
		return nil, false, err
	}
	mixed, delivery, err := admitParticipantBindings(options)
	if err != nil {
		return nil, false, err
	}
	validator, err := contractOwner()
	if err != nil {
		return nil, false, err
	}
	requireFlow, err := admitCrossingConfiguration(validator, t.manifest, options)
	if err != nil {
		return nil, false, err
	}
	participantControl, err := admitControlInstallation(validator, t.manifest, options)
	if err != nil {
		return nil, false, err
	}
	scheduling, err := admitSchedulingBinding(t, options)
	if err != nil {
		return nil, false, err
	}
	mixedRuntime, episodes, err := admitOptionalBindings(t, options)
	if err != nil {
		return nil, false, err
	}
	var stochastic map[string]admission.Fragment
	if scheduling != nil {
		stochastic, err = admitSchedulingControls(options.StochasticControls)
		if err != nil {
			return nil, false, err
		}
	}
	adapter := options.Execution
	ownsAdapter := !componentPresent(adapter)
	supervision := options.Supervision
	if ownsAdapter {
		adapter, err = execution.NewLocal(supervision.EffectCapacity, supervision.ControlCapacity, supervision.StoreCapacity)
		if err != nil {
			return nil, false, err
		}
	}
	owner := &runtimeOwner{
		mixedRuntime:     mixedRuntime,
		episodes:         episodes,
		stochastic:       stochastic,
		scheduling:       scheduling,
		directory:        directory,
		operatingProfile: options.Profile,
		target:           t, store: options.Store, lease: options.Lease, adapter: adapter, authority: options.Authority,
		validator: validator, clock: options.Clock, supervision: supervision, scope: options.RunScope, distributed: options.Distributed,
		retryProof: make(map[string]string), evidence: options.Evidence,
		materialization: configuredMaterialization(options),
		guarantees:      slices.Clone(options.RequiredOperationGuarantees), deployment: operationID(),
		mixed: mixed, delivery: delivery,
		controlContext: options.Participants.Control, participantModel: options.Participants.OutcomeModel, participantControl: participantControl,
		inject:   options.InjectExecution,
		crossing: options.CrossingPolicy, flow: options.FlowSink,
		requireFlow:      requireFlow,
		workflowBoundary: make(chan struct{}, 1),
	}
	if directory == nil {
		owner.directory = newRunDirectory(owner)
	}
	return owner, ownsAdapter, nil
}

// admitOptionalBindings returns the optional sealed mixed runtime and
// participant episode installations.
func admitOptionalBindings(t *runtimeTarget, options Options) (*mixedRuntimeInstallation, *participantEpisodeInstallation, error) {
	episodes, err := admitParticipantEpisodeBinding(t, options)
	if err != nil || options.MixedRuntime == nil {
		return nil, episodes, err
	}
	mixedRuntime, owned := options.MixedRuntime.(*mixedRuntimeInstallation)
	if !owned || mixedRuntime == nil {
		return nil, nil, invalidTarget()
	}
	return mixedRuntime, episodes, nil
}

func admitControlInstallation(validator *admission.Validator, manifest binding.BackendManifestV2, options Options) (*participantControlInstallation, error) {
	if options.ParticipantControl == nil {
		return nil, nil //nolint:nilnil // Participant control is an optional runtime service.
	}
	installation, owned := options.ParticipantControl.(*participantControlInstallation)
	if !owned || installation == nil || !componentPresent(options.CrossingPolicy) {
		return nil, invalidCommand()
	}
	gaps, err := admission.ParticipantFeatureSupportGaps(validator, manifest, []string{"participant_modular_control"}, supportDisclosedWeak)
	if err != nil || len(gaps) != 0 {
		return nil, invalidCommand()
	}
	return installation, nil
}

func (p *runtimeOwner) open(ctx context.Context, ownsAdapter bool) (err error) {
	acquiredTarget := false
	var prior *runtimeOwner
	defer func() {
		if err != nil {
			err = errors.Join(err, p.cleanupFailedOpen(ctx, prior, acquiredTarget, ownsAdapter))
		}
	}()
	if _, err = p.runGuaranteeDecision(); err != nil {
		return err
	}
	_, _ = rand.Read(p.commandKey[:])
	if p.directory.root == p {
		prior = p.target.owner.Load()
		if prior != nil && !p.canReopenTarget(ctx, prior) {
			return fault.New(fault.Conflict, "runtime-target-already-owned", nil)
		}
		acquiredTarget = p.target.owner.CompareAndSwap(prior, p)
		if !acquiredTarget {
			return fault.New(fault.Conflict, "runtime-target-already-owned", nil)
		}
	}
	if err = p.start(ctx); err != nil {
		return err
	}
	return p.directory.restore(ctx, p)
}

func (p *runtimeOwner) cleanupFailedOpen(ctx context.Context, prior *runtimeOwner, acquiredTarget, ownsAdapter bool) error {
	uncertain := acquiredTarget && (p.poisoned.Load() || p.adapter.PendingCalls() != 0)
	if uncertain {
		p.shutdown.uncertain = true
		p.shutdown.ledger = p.failedOpenLedger(ctx, prior)
	}
	var closeErr error
	if ownsAdapter {
		closeErr = p.adapter.Close()
	}
	if uncertain {
		p.closed.Store(true)
	} else if acquiredTarget && p.adapter.PendingCalls() == 0 {
		p.target.owner.CompareAndSwap(p, prior)
	}
	return closeErr
}

func (p *runtimeOwner) failedOpenLedger(ctx context.Context, prior *runtimeOwner) string {
	if prior != nil {
		return prior.shutdown.ledger
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), p.supervision.Commit)
	defer cancel()
	// An unfinished startup callback can still occupy the store lane.
	identity := startShutdownWork(func() string {
		digest, _ := provider.RuntimeStoreDigest(p.store.Identity())
		return digest
	}, "")
	select {
	case digest := <-identity:
		return digest
	case <-ctx.Done():
		return ""
	}
}

func (p *runtimeOwner) canReopenTarget(ctx context.Context, prior *runtimeOwner) bool {
	if !prior.closed.Load() || !prior.shutdown.uncertain || prior.shutdown.ledger == "" || prior.scope != p.scope ||
		prior.adapter.PendingCalls() != 0 {
		return false
	}
	digest, err := p.readLedgerDigest(ctx)
	return err == nil && digest == prior.shutdown.ledger
}

func (p *runtimeOwner) readLedgerDigest(ctx context.Context) (string, error) {
	return boundedCall(ctx, p, execution.Store, p.supervision.Commit, func(context.Context) (string, error) {
		return provider.RuntimeStoreDigest(p.store.Identity())
	})
}

func checkProfile(options Options) error {
	id := options.Profile
	if id == "" {
		id = profile.P0
	}
	declaration, err := profile.Select(id)
	if err != nil {
		return err
	}
	if id == profile.P2 {
		return fault.New(fault.InvalidInput, "runtime-served-profile-needs-host", nil)
	}
	capabilities := append(options.Store.Capabilities().Values(), profile.CoreCapabilities()...)
	if err := profile.RequireCapabilities(declaration, capabilities); err != nil {
		return err
	}
	if id == profile.P1 {
		if !componentPresent(options.Lease) || options.Lease.Closed() {
			return fault.New(fault.Conflict, "runtime-owner-lease-required", nil)
		}
		if bound, ok := options.Store.(provider.OwnerBinding); !ok || !bound.MatchesOwner(options.Lease) {
			return fault.New(fault.Conflict, "runtime-owner-lease-mismatch", nil)
		}
	}
	return nil
}

func (p *runtimeOwner) start(ctx context.Context) error {
	if _, err := storeCall(ctx, p, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, p.store.AdmitRuntime(ctx, p.targetRef(), p.scope)
	}); err != nil {
		return err
	}
	if p.retired.Load() {
		return p.checkRetiredRunRecords(ctx)
	}
	if err := p.recoverLedger(ctx); err != nil {
		return err
	}
	// The reference admits an execution generation for operation providers and mixed bridges.
	if componentPresent(p.target.components.Operations) || p.mixedRuntime != nil && len(p.mixedRuntime.backends) != 0 {
		generation, err := storeCall(ctx, p, p.store.AdmitExecutionGeneration)
		if err != nil || generation < 1 || generation > 1<<53-1 {
			return fault.New(fault.EvidenceIntegrity, "runtime-execution-generation-invalid", nil)
		}
		p.generation = generation
	}
	if componentPresent(p.distributed) {
		id, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(context.Context) (string, error) {
			return p.distributed.WorkerIdentity(), nil
		})
		if err != nil || !validReference(id) {
			return invalidCommand()
		}
		p.workerID = id
	}
	return nil
}

func (p *runtimeOwner) recoverLedger(ctx context.Context) error {
	snapshot, err := p.loadSnapshot(ctx)
	if err != nil {
		return err
	}
	if err = p.episodes.requireSnapshot(snapshot.Snapshot); err != nil {
		return err
	}
	crossings, _ := snapshot.Snapshot.ParticipantCrossingHistory.Value()
	if len(crossings) > 0 && !componentPresent(p.crossing) {
		return fault.New(fault.InvalidInput, "runtime-crossing-resolver-required", nil)
	}
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return err
	}
	pending, err := p.pendingRecovery(records)
	if err != nil {
		return err
	}
	if componentPresent(p.crossing) {
		if historyErr := p.validateRestoredCrossings(ctx, snapshot.Snapshot, records); historyErr != nil {
			return historyErr
		}
	}
	if historyErr := p.verifyControlHistories(ctx, snapshot.Snapshot, records); historyErr != nil {
		return historyErr
	}
	if bindErr := p.bindRunGuarantees(ctx); bindErr != nil {
		return bindErr
	}
	return p.recover(ctx, snapshot, records, pending)
}

func (p *runtimeOwner) checkRetiredRunRecords(ctx context.Context) error {
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return err
	}
	pending, err := p.pendingRecovery(records)
	if err != nil {
		return err
	}
	if len(pending) != 0 {
		return provider.ErrConflict
	}
	return nil
}

func (p *runtimeOwner) targetRef() string { return "target:" + p.target.name }

func (p *runtimeOwner) ready() error {
	if err := p.lifecycleReady(); err != nil {
		return err
	}
	return p.assertRuntimeLease()
}

func (p *runtimeOwner) lifecycleReady() error {
	if p.closed.Load() || p.poisoned.Load() || p.draining.Load() {
		return fault.New(fault.Operational, "runtime-owner-unavailable", nil)
	}
	root := p.directory.root
	if p.target.owner.Load() != root || root.closed.Load() || root.poisoned.Load() || root.draining.Load() {
		return fault.New(fault.Conflict, "runtime-target-owner-lost", nil)
	}
	return nil
}

func (p *runtimeOwner) readyForRequest(ctx context.Context) error {
	if err := p.lifecycleReady(); err != nil {
		return err
	}
	if err := p.boundedLeaseCheck(ctx); err != nil {
		return fault.New(fault.Conflict, ownerLeaseLost, nil)
	}
	return nil
}

func (p *runtimeOwner) hasRuntimeLease() bool {
	return componentPresent(p.lease) || componentPresent(p.directory.root.lease)
}

func (p *runtimeOwner) boundedLeaseCheck(ctx context.Context) error {
	if !p.hasRuntimeLease() {
		return nil
	}
	_, err := boundedCall(ctx, p, execution.Store, p.supervision.Commit, func(context.Context) (struct{}, error) {
		return struct{}{}, p.assertRuntimeLease()
	})
	return err
}

func (p *runtimeOwner) assertRuntimeLease() error {
	root := p.directory.root
	if componentPresent(p.lease) && (p.lease.Closed() || p.lease.AssertOwner() != nil) {
		return fault.New(fault.Conflict, ownerLeaseLost, nil)
	}
	if root != p && componentPresent(root.lease) && (root.lease.Closed() || root.lease.AssertOwner() != nil) {
		return fault.New(fault.Conflict, ownerLeaseLost, nil)
	}
	return nil
}

func (p *runtimeOwner) authorize(ctx context.Context, identity Identity, action string) error {
	if ctx == nil || ctx.Value(extensionContextKey{}) != nil {
		return fault.New(fault.Authorization, "runtime-extension-reentry", nil)
	}
	if err := p.readyForRequest(ctx); err != nil {
		return err
	}
	if !componentPresent(identity) || !validReference(identity.ActorRef()) || identity.TargetRef() != p.targetRef() ||
		len(identityScopes(identity)) == 0 {
		return fault.New(fault.Authorization, "runtime-identity-invalid", nil)
	}
	_, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, p.authority.Authorize(ctx, identity, action, p.targetRef())
	})
	if err != nil {
		return fault.New(fault.Authorization, "runtime-action-forbidden", nil)
	}
	return nil
}

func identityScopes(identity Identity) []string {
	scopes := []string{identity.ScopeRef()}
	if scoped, ok := identity.(interface{ AuthorizationScopes() []string }); ok {
		scopedValues := scoped.AuthorizationScopes()
		if len(scopedValues) > maxOperationScopes {
			return nil
		}
		scopes = slices.Clone(scopedValues)
	}
	if len(scopes) == 0 {
		return nil
	}
	for _, scope := range scopes {
		if !validReference(scope) {
			return nil
		}
	}
	slices.Sort(scopes)
	if len(slices.Compact(slices.Clone(scopes))) != len(scopes) {
		return nil
	}
	return appendAudienceScopes(identity, scopes)
}

func appendAudienceScopes(identity Identity, scopes []string) []string {
	bound, ok := identity.(interface {
		ParticipantAudienceSubjects() []ParticipantAudienceBinding
	})
	if !ok {
		return scopes
	}
	bindings := bound.ParticipantAudienceSubjects()
	if len(bindings) > maxOperationScopes {
		return nil
	}
	for _, binding := range bindings {
		if !address.Valid(binding.ParticipantAddress) || !validReference(binding.AudienceScopeRef) {
			return nil
		}
		scope := "participant-audience:" + binding.ParticipantAddress + ":" + binding.AudienceScopeRef
		if !validReference(scope) {
			return nil
		}
		if !slices.Contains(scopes, scope) {
			scopes = append(scopes, scope)
		}
	}
	if len(scopes) > maxOperationScopes {
		return nil
	}
	slices.Sort(scopes)
	return scopes
}

//nolint:ireturn // The type parameter preserves the concrete result type.
func boundedCall[T any](ctx context.Context, owner *runtimeOwner, lane execution.Lane, budget time.Duration, f func(context.Context) (T, error)) (T, error) {
	var zero T
	out, err := owner.adapter.Call(ctx, execution.Request{Lane: lane, Timeout: budget}, func(ctx context.Context) (any, error) {
		if lane == execution.Effect {
			if readyErr := owner.ready(); readyErr != nil {
				return nil, readyErr
			}
		}
		if lane != execution.Store {
			ctx = context.WithValue(ctx, extensionContextKey{}, true)
		}
		return f(ctx)
	})
	if err != nil {
		return zero, err
	}
	result, ok := out.(T)
	if !ok && out != nil {
		return zero, fault.New(fault.EvidenceIntegrity, "runtime-adapter-result-invalid", nil)
	}
	return result, nil
}

//nolint:ireturn // The type parameter preserves the concrete result type.
func storeCall[T any](ctx context.Context, owner *runtimeOwner, f func(context.Context) (T, error)) (T, error) {
	if err := owner.lifecycleReady(); err != nil {
		var zero T
		return zero, err
	}
	return boundedCall(ctx, owner, execution.Store, owner.supervision.Commit, func(ctx context.Context) (T, error) {
		if err := owner.ready(); err != nil {
			var zero T
			return zero, err
		}
		return f(ctx)
	})
}

func (p *runtimeOwner) loadSnapshot(ctx context.Context) (provider.SnapshotState, error) {
	state, err := storeCall(ctx, p, p.store.LoadSnapshotState)
	if err != nil {
		return provider.SnapshotState{}, err
	}
	if state.Revision < 0 {
		return provider.SnapshotState{}, fault.New(fault.EvidenceIntegrity, runtimeSnapshotInvalidCode, nil)
	}
	raw, err := p.checkedSnapshot(state.Snapshot)
	if err != nil {
		return provider.SnapshotState{}, err
	}
	var snapshot binding.RuntimeSnapshotV1
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return provider.SnapshotState{}, fault.New(fault.EvidenceIntegrity, runtimeSnapshotInvalidCode, nil)
	}
	state.Snapshot = snapshot
	return state, nil
}

func (p *runtimeOwner) checkedSnapshot(snapshot binding.RuntimeSnapshotV1) ([]byte, error) {
	if admission.CheckPreparedSnapshot(snapshot) == nil && p.snapshotCredentialsProtected(snapshot) {
		raw, err := json.Marshal(snapshot)
		if err == nil && p.validator.CheckPortable("runtime-snapshot-v1", raw, snapshotLimits()) == nil {
			return raw, nil
		}
	}
	return nil, fault.New(fault.EvidenceIntegrity, runtimeSnapshotInvalidCode, nil)
}

func snapshotLimits() ingress.Limits { return ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64} }

func (p *runtimeOwner) Snapshot(ctx context.Context, identity Identity) (provider.SnapshotState, error) {
	return valueFree(p.doSnapshot(ctx, identity))
}

func (p *runtimeOwner) doSnapshot(ctx context.Context, identity Identity) (provider.SnapshotState, error) {
	if err := p.authorize(ctx, identity, "snapshot"); err != nil {
		return provider.SnapshotState{}, err
	}
	return p.loadSnapshot(ctx)
}

func (p *runtimeOwner) Operation(ctx context.Context, identity Identity, id string) (binding.OperationStatusV1, error) {
	return valueFree(p.doOperation(ctx, identity, id))
}

func (p *runtimeOwner) doOperation(ctx context.Context, identity Identity, id string) (binding.OperationStatusV1, error) {
	record, err := p.operation(ctx, identity, id)
	if err != nil {
		return binding.OperationStatusV1{}, err
	}
	return record.Status(), nil
}

func (p *runtimeOwner) Observation(ctx context.Context, identity Identity, id string) (*provider.ObservationResult, error) {
	return valueFree(p.doObservation(ctx, identity, id))
}

func (p *runtimeOwner) doObservation(ctx context.Context, identity Identity, id string) (*provider.ObservationResult, error) {
	record, err := p.operation(ctx, identity, id)
	if err != nil {
		return nil, err
	}
	return provider.OperationData(record).Observation, nil
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) operation(ctx context.Context, identity Identity, id string) (provider.OperationRecord, error) {
	if err := p.authorize(ctx, identity, "operation"); err != nil {
		return nil, err
	}
	notFound := fault.New(fault.NotFound, "runtime-operation-not-found", nil)
	if !validReference(id) {
		return nil, notFound
	}
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return nil, err
	}
	record := retainedOperationAt(records, id)
	if record == nil {
		return nil, notFound
	}
	actor := record.AdmissionContext()
	if actor.ActorID != identity.ActorRef() || !slices.Equal(actor.AuthorizationScope, identityScopes(identity)) ||
		actor.TargetScope != p.targetRef() || actor.RunScope != p.scope {
		return nil, notFound
	}
	return record, nil
}

func (p *runtimeOwner) Audit(ctx context.Context, identity Identity) ([]provider.AuditEvent, error) {
	return valueFree(p.doAudit(ctx, identity))
}

func (p *runtimeOwner) doAudit(ctx context.Context, identity Identity) ([]provider.AuditEvent, error) {
	if err := p.authorize(ctx, identity, "audit"); err != nil {
		return nil, err
	}
	events, err := storeCall(ctx, p, p.store.ReadAudit)
	if err != nil {
		return nil, err
	}
	// The provider owns audit validation. Detach its published detail values.
	raw, err := json.Marshal(events)
	if err != nil {
		return nil, fault.New(fault.EvidenceIntegrity, "runtime-audit-invalid", nil)
	}
	var detached []provider.AuditEvent
	if err := json.Unmarshal(raw, &detached); err != nil {
		return nil, fault.New(fault.EvidenceIntegrity, "runtime-audit-invalid", nil)
	}
	return detached, nil
}
