package control

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
)

var _ ControlPlane = (*runtimeOwner)(nil)

// New validates the target and acquires ownership of the configured runtime ledger.
//
//nolint:ireturn // The approved runtime API exposes this interface.
func New(target Target, options Options) (ControlPlane, error) {
	owner, err := newRuntimeOwner(context.Background(), target, options)
	if err != nil {
		return nil, err
	}
	return owner, nil
}

type scopedRun struct{ owner *runtimeOwner }

func (run scopedRun) ScopeRef() string { return run.owner.scope }

//nolint:ireturn // The approved runtime API exposes this interface.
func (run scopedRun) Control() ControlPlane { return run.owner }
func (scopedRun) runContext() {
	// Seal run contexts to the runtime owner.
}

func (run scopedRun) AdvancePlan(ctx context.Context, identity Identity, plan planning.ExecutionPlan, executionID string) (RunProgress, error) {
	return valueFree(run.doAdvancePlan(ctx, identity, plan, executionID))
}

func (run scopedRun) doAdvancePlan(ctx context.Context, identity Identity, plan planning.ExecutionPlan, executionID string) (RunProgress, error) {
	return run.owner.advancePlan(ctx, identity, plan, executionID)
}

//nolint:ireturn // The approved runtime API exposes this interface.
func (p *runtimeOwner) OpenRun(ctx context.Context, identity Identity, options Options) (RunContext, error) {
	return valueFree(p.openRun(ctx, identity, options))
}

//nolint:ireturn // The approved runtime API exposes this interface.
func (p *runtimeOwner) openRun(ctx context.Context, identity Identity, options Options) (RunContext, error) {
	owner, err := p.openScopedRun(ctx, identity, options)
	if err != nil {
		return nil, err
	}
	return scopedRun{owner}, nil
}

//nolint:ireturn // The approved runtime API exposes this interface.
func (p *runtimeOwner) Run(ctx context.Context, identity Identity, scope string) (RunContext, error) {
	return valueFree(p.doRun(ctx, identity, scope))
}

//nolint:ireturn // The approved runtime API exposes this interface.
func (p *runtimeOwner) doRun(ctx context.Context, identity Identity, scope string) (RunContext, error) {
	if err := p.authorize(ctx, identity, "read_run"); err != nil {
		return nil, err
	}
	if p.scope == scope {
		return scopedRun{p}, nil
	}
	if p != p.directory.root || !validReference(scope) {
		return nil, fault.New(fault.NotFound, "runtime-run-not-found", nil)
	}
	p.directory.gate.Lock()
	defer p.directory.gate.Unlock()
	child := p.directory.mounts[scope]
	if child == nil {
		return nil, fault.New(fault.NotFound, "runtime-run-not-found", nil)
	}
	if err := child.readyForRequest(ctx); err != nil {
		return nil, err
	}
	return scopedRun{child}, nil
}
