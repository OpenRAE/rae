package control

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const runMountVersion = "runtime-run-decision/v1"

type runDirectory struct {
	gate     sync.Mutex
	root     *runtimeOwner
	mounts   map[string]*runtimeOwner
	opened   map[string]string
	retired  map[string]string
	reserved *runtimeOwner
}

type runMountRecord struct {
	Version     string `json:"schema_version"`
	RunScope    string `json:"run_scope"`
	StoreDigest string `json:"store_digest"`
	Status      string `json:"status"`
}

func newRunDirectory(owner *runtimeOwner) *runDirectory {
	return &runDirectory{root: owner, mounts: make(map[string]*runtimeOwner), opened: make(map[string]string), retired: make(map[string]string)}
}

func (directory *runDirectory) permits(owner *runtimeOwner) bool {
	if owner.retired.Load() || directory.reserved != nil && directory.reserved != owner {
		return false
	}
	for scope := range directory.opened {
		if directory.retired[scope] == "" && directory.mounts[scope] == nil {
			return false
		}
	}
	return true
}

func (directory *runDirectory) effectAdmissionStopped(ctx context.Context, owner *runtimeOwner) (bool, error) {
	root := directory.root
	if root == owner {
		// The claim transaction checks the local store's durable stop.
		return false, nil
	}
	return storeCall(ctx, root, root.store.EffectAdmissionStopped)
}

func (directory *runDirectory) restore(ctx context.Context, owner *runtimeOwner) error {
	if owner == directory.root {
		if err := directory.restoreMounts(ctx); err != nil {
			return err
		}
	}
	reserved, err := owner.retainsRunEffects(ctx)
	if err != nil {
		return err
	}
	if reserved {
		if owner.retired.Load() {
			return provider.ErrConflict
		}
		if directory.reserved != nil && directory.reserved != owner {
			return provider.ErrConflict
		}
		directory.reserved = owner
	}
	return nil
}

func (directory *runDirectory) restoreMounts(ctx context.Context) error {
	p := directory.root
	rows, err := storeCall(ctx, p, p.store.LoadRuntimeDecisions)
	if err != nil {
		return err
	}
	stores := make(map[string]bool)
	for _, row := range rows {
		if row == nil {
			return provider.ErrConflict
		}
		if row.SchemaVersion() != runMountVersion {
			continue
		}
		var mount runMountRecord
		if json.Unmarshal(row.JSON(), &mount) != nil || mount.RunScope == p.scope {
			return provider.ErrConflict
		}
		if !directory.restoreMount(mount, stores) {
			return provider.ErrConflict
		}
	}
	for scope, digest := range directory.retired {
		if directory.opened[scope] != digest {
			return provider.ErrConflict
		}
	}
	return nil
}

func (directory *runDirectory) restoreMount(mount runMountRecord, stores map[string]bool) bool {
	if mount.Status == mountOpened {
		if directory.opened[mount.RunScope] != "" || stores[mount.StoreDigest] {
			return false
		}
		directory.opened[mount.RunScope] = mount.StoreDigest
		stores[mount.StoreDigest] = true
		return true
	}
	if directory.retired[mount.RunScope] != "" {
		return false
	}
	directory.retired[mount.RunScope] = mount.StoreDigest
	return true
}

func (p *runtimeOwner) retainsRunEffects(ctx context.Context) (bool, error) {
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return false, err
	}
	entries, _ := baseline.Snapshot.Entries.Value()
	if len(entries) > 0 {
		return true, nil
	}
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return false, err
	}
	return unresolvedRunRecords(records)
}

func unresolvedRunRecords(records map[string]provider.OperationRecord) (bool, error) {
	for id := range records {
		record := retainedOperationAt(records, id)
		if record == nil {
			return false, provider.ErrConflict
		}
		state, _ := record.Status().State.Value()
		switch state {
		case stateAccepted, stateRunning:
			return true, nil
		case stateIndeterminate:
			if !retainedResolution(record, records) {
				return true, nil
			}
		}
	}
	return false, nil
}

// retainedResolution reports whether a retained child discharges an
// indeterminate parent. Only verified absence discharges a reserved
// invocation. A mixed cut without a reservation stays unresolved.
func retainedResolution(parent provider.OperationRecord, records map[string]provider.OperationRecord) bool {
	data := provider.OperationData(parent)
	if data.Invocation != nil && data.Invocation.Reserved {
		return absenceResolved(parent, records)
	}
	if resolutionParentBlocked(data) {
		return false
	}
	commitment, err := resolutionRequestCommitment(AcceptCurrentSnapshot)
	if err != nil {
		return false
	}
	return hasMatchingResolution(parent, commitment, records)
}

func (p *runtimeOwner) openScopedRun(ctx context.Context, identity Identity, options Options) (*runtimeOwner, error) {
	if err := p.authorize(ctx, identity, "open_run"); err != nil {
		return nil, err
	}
	return p.mountScopedRun(ctx, options)
}

func (p *runtimeOwner) mountScopedRun(ctx context.Context, options Options) (*runtimeOwner, error) {
	directory := p.directory
	options, err := p.scopedRunOptions(options)
	if err != nil {
		return nil, err
	}
	directory.gate.Lock()
	defer directory.gate.Unlock()
	storeID, err := storeCall(ctx, p, func(context.Context) (provider.LedgerIdentity, error) { return options.Store.Identity(), nil })
	if err != nil {
		return nil, err
	}
	digest, err := provider.RuntimeStoreDigest(storeID)
	if err != nil {
		return nil, err
	}
	rootDigest, err := p.runtimeStoreID(ctx)
	if err != nil {
		return nil, err
	}
	if mountErr := directory.validateMount(options.RunScope, digest, rootDigest); mountErr != nil {
		return nil, mountErr
	}
	child, ownsAdapter, err := runtimeComposition(p.target, options, directory)
	if err != nil {
		return nil, err
	}
	retired := directory.retired[options.RunScope] != ""
	child.retired.Store(retired)
	if mountErr := p.recordOpenedRun(ctx, options.RunScope, digest); mountErr != nil {
		if ownsAdapter {
			mountErr = errors.Join(mountErr, child.adapter.Close())
		}
		return nil, mountErr
	}
	if openErr := child.open(ctx, ownsAdapter); openErr != nil {
		return nil, openErr
	}
	directory.mounts[options.RunScope] = child
	return child, nil
}

func (p *runtimeOwner) recordOpenedRun(ctx context.Context, scope, digest string) error {
	if p.directory.retired[scope] != "" {
		return nil
	}
	return p.claimRunMount(ctx, p.directory, runMountRecord{runMountVersion, scope, digest, mountOpened})
}

func (p *runtimeOwner) scopedRunOptions(options Options) (Options, error) {
	if p != p.directory.root || options.RunScope == "" || options.RunScope == p.scope {
		return Options{}, invalidCommand()
	}
	if !componentPresent(options.Authority) {
		options.Authority = p.authority
	}
	if options.Clock == nil {
		options.Clock = p.clock
	}
	if options.Supervision == (Supervision{}) {
		options.Supervision = p.supervision
	}
	if options.Profile == "" {
		options.Profile = p.operatingProfile
	}
	if p.operatingProfile == profile.P1 && options.Profile != profile.P1 {
		return Options{}, invalidCommand()
	}
	_, admitted, err := admitRuntimeOptions(p.target, options)
	return admitted, err
}

func (directory *runDirectory) validateMount(runScope, digest, rootDigest string) error {
	if digest == rootDigest || directory.mounts[runScope] != nil {
		return provider.ErrConflict
	}
	if retired := directory.retired[runScope]; retired != "" && retired != digest {
		return provider.ErrConflict
	}
	for scope, existing := range directory.opened {
		if scope != runScope && existing == digest {
			return provider.ErrConflict
		}
	}
	return nil
}

func (p *runtimeOwner) claimRunMount(ctx context.Context, directory *runDirectory, mount runMountRecord) error {
	decision, err := runtimeDecisionFrom(mount)
	if err != nil {
		return err
	}
	if err := p.claimRuntimeDecision(ctx, decision); err != nil {
		return err
	}
	if mount.Status == mountOpened {
		directory.opened[mount.RunScope] = mount.StoreDigest
	} else {
		directory.retired[mount.RunScope] = mount.StoreDigest
	}
	return nil
}

func (p *runtimeOwner) RetireRun(ctx context.Context, identity Identity, scope string) error {
	return valueFreeError(p.retireRun(ctx, identity, scope))
}

func (p *runtimeOwner) retireRun(ctx context.Context, identity Identity, scope string) error {
	if err := p.authorize(ctx, identity, "retire_run"); err != nil {
		return err
	}
	if !p.experimentGate.TryLock() {
		return provider.ErrConflict
	}
	defer p.experimentGate.Unlock()
	return p.retireScopedRun(ctx, scope)
}

func (p *runtimeOwner) retireScopedRun(ctx context.Context, scope string) error {
	directory := p.directory
	if p != directory.root {
		return invalidCommand()
	}
	directory.gate.Lock()
	defer directory.gate.Unlock()
	if directory.retired[scope] != "" {
		return nil
	}
	child := directory.mounts[scope]
	if child == nil {
		return fault.New(fault.NotFound, "runtime-run-not-found", nil)
	}
	child.mutation.Lock()
	defer child.mutation.Unlock()
	retained, err := child.retainsRunEffects(ctx)
	if err != nil {
		return err
	}
	if retained || child.inFlight || child.supervising != 0 || child.hasPendingDelivery() {
		return provider.ErrConflict
	}
	if err := p.checkRetiringTrial(ctx, child); err != nil {
		return err
	}
	if err := p.claimRunMount(ctx, directory, runMountRecord{runMountVersion, scope, directory.opened[scope], "retired"}); err != nil {
		return err
	}
	child.retired.Store(true)
	if directory.reserved == child {
		directory.reserved = nil
	}
	return nil
}
