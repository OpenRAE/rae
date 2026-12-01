package control

import (
	"context"
	"errors"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

const recoveryRequired = "recovery-required"

// Health contains the status and fixed reason codes for a runtime probe.
type Health struct {
	Status  string   `json:"status"`
	Reasons []string `json:"reasons"`
}

// Liveness reports that the probe can respond.
func Liveness() Health {
	return Health{Status: "live", Reasons: []string{}}
}

// Readiness projects the current owner, lease, and recovery state without writing to the ledger.
func Readiness(ctx context.Context, plane ControlPlane) Health {
	owner, ok := plane.(*runtimeOwner)
	if !ok || owner == nil || ctx == nil || ctx.Value(extensionContextKey{}) != nil {
		return healthForReasons("startup-incomplete")
	}
	owner.directory.gate.Lock()
	defer owner.directory.gate.Unlock()
	owner.mutation.Lock()
	defer owner.mutation.Unlock()
	if reasons := owner.lifecycleHealthReasons(); len(reasons) != 0 {
		return healthForReasons(reasons...)
	}
	probe, err := boundedCall(ctx, owner, execution.Store, owner.supervision.Commit, owner.readHealthLedger)
	if err != nil {
		var classified *fault.Error
		if errors.As(err, &classified) && classified.Code() == ownerLeaseLost {
			return healthForReasons("lease-unavailable")
		}
		return healthForReasons(recoveryRequired)
	}
	var reasons []string
	if probe.recoveryRequired || !owner.directory.permits(owner) {
		reasons = append(reasons, recoveryRequired)
	}
	if probe.stopped {
		reasons = append(reasons, "effect-admission-stopped")
	}
	return healthForReasons(reasons...)
}

func healthForReasons(reasons ...string) Health {
	if len(reasons) == 0 {
		return Health{Status: stateReady, Reasons: []string{}}
	}
	return Health{Status: "unready", Reasons: reasons}
}

func (p *runtimeOwner) lifecycleHealthReasons() []string {
	root := p.directory.root
	closed := p.closed.Load() || root.closed.Load() || p.retired.Load()
	var reasons []string
	if !closed && p.target.owner.Load() != root {
		reasons = append(reasons, "startup-incomplete")
	}
	if p.poisoned.Load() || root.poisoned.Load() {
		reasons = append(reasons, "durability-poisoned")
	}
	if closed {
		reasons = append(reasons, "closed")
		if componentPresent(p.lease) || componentPresent(root.lease) {
			reasons = append(reasons, "lease-unavailable")
		}
	} else if p.draining.Load() || root.draining.Load() {
		reasons = append(reasons, "draining")
	}
	return reasons
}

type healthLedger struct {
	recoveryRequired, stopped bool
}

func (p *runtimeOwner) readHealthLedger(ctx context.Context) (healthLedger, error) {
	if err := p.ready(); err != nil {
		return healthLedger{}, err
	}
	records, err := p.store.LoadRecords(ctx)
	if err != nil {
		return healthLedger{}, err
	}
	probe := healthLedger{}
	for id := range records {
		record := retainedOperationAt(records, id)
		if record == nil {
			return healthLedger{recoveryRequired: true}, nil
		}
		scope := record.AdmissionContext()
		state, _ := record.Status().State.Value()
		if scope.TargetScope != p.targetRef() || scope.RunScope != p.scope || state == stateIndeterminate && !retainedResolution(record, records) {
			probe.recoveryRequired = true
		}
	}
	probe.stopped, err = p.store.EffectAdmissionStopped(ctx)
	if root := p.directory.root; err == nil && !probe.stopped && root != p {
		probe.stopped, err = root.store.EffectAdmissionStopped(ctx)
	}
	return probe, err
}
