package control

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type runtimeShutdown struct {
	drained, inspected bool
	uncertain          bool
	ledger             string
	step               int
	pending            <-chan bool
	pendingCut         <-chan shutdownCut
}

func (p *runtimeOwner) Close() error {
	return valueFreeError(p.doClose())
}

func (p *runtimeOwner) doClose() error {
	if p.directory.root == p {
		p.directory.gate.Lock()
		defer p.directory.gate.Unlock()
		for _, run := range p.directory.mounts {
			if !run.closed.Load() {
				if err := run.closeRunOwner(); err != nil {
					return err
				}
			}
		}
	}
	return p.closeRunOwner()
}

func (p *runtimeOwner) closeRunOwner() error {
	p.mutation.Lock()
	defer p.mutation.Unlock()
	if p.closed.Load() {
		return nil
	}
	if p.inFlight || p.supervising != 0 || p.hasPendingDelivery() {
		return fault.New(fault.Conflict, "runtime-close-effect-in-flight", nil)
	}
	p.draining.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), p.supervision.Drain)
	defer cancel()
	if !p.shutdown.drained {
		drained, err := p.adapter.Drain(ctx, p.supervision.Drain)
		if err != nil || !drained {
			return fault.New(fault.Operational, "runtime-drain-incomplete", nil)
		}
		p.shutdown.drained = true
	}
	if err := p.retainShutdownReservation(ctx); err != nil {
		return err
	}
	if err := p.closeResources(ctx); err != nil {
		return err
	}
	p.closed.Store(true)
	if p.directory.root == p && !p.shutdown.uncertain {
		p.target.owner.CompareAndSwap(p, nil)
	}
	return nil
}

type shutdownCut struct {
	uncertain bool
	ledger    string
}

func (p *runtimeOwner) retainShutdownReservation(ctx context.Context) error {
	if p.shutdown.inspected {
		return nil
	}
	if p.shutdown.pendingCut == nil {
		if ctx.Err() != nil {
			return shutdownBudgetExhausted()
		}
		uncertain := p.poisoned.Load() || p.unverifiedMountedRun()
		p.shutdown.pendingCut = startShutdownWork(func() shutdownCut {
			return p.readShutdownCut(ctx, uncertain)
		}, shutdownCut{uncertain: true})
	}
	select {
	case cut := <-p.shutdown.pendingCut:
		p.shutdown.pendingCut = nil
		p.shutdown.inspected = true
		p.shutdown.uncertain, p.shutdown.ledger = cut.uncertain, cut.ledger
		return nil
	case <-ctx.Done():
		return shutdownBudgetExhausted()
	}
}

func (p *runtimeOwner) readShutdownCut(ctx context.Context, uncertain bool) shutdownCut {
	records, readErr := p.store.LoadRecords(ctx)
	reserved, verifyErr := unresolvedRunRecords(records)
	cut := shutdownCut{uncertain: uncertain || readErr != nil || verifyErr != nil || reserved}
	if cut.uncertain && p.directory.root == p {
		// A store with an unverifiable identity cannot reopen this target.
		cut.ledger, _ = provider.RuntimeStoreDigest(p.store.Identity())
	}
	return cut
}

func (p *runtimeOwner) unverifiedMountedRun() bool {
	if p.directory.root != p {
		return false
	}
	for scope := range p.directory.opened {
		child := p.directory.mounts[scope]
		if p.directory.retired[scope] == "" && (child == nil || !child.closed.Load() || child.shutdown.uncertain) {
			return true
		}
	}
	return false
}

func (p *runtimeOwner) closeResources(ctx context.Context) error {
	var dispatcher, lease func() error
	if componentPresent(p.distributed) {
		dispatcher = p.distributed.Close
	}
	if componentPresent(p.lease) {
		lease = p.lease.Close
	}
	steps := [...]struct {
		close func() error
		code  string
	}{
		{dispatcher, "runtime-dispatcher-close"},
		{p.store.Close, "runtime-store-close"},
		{p.adapter.Close, "runtime-adapter-close"},
		{lease, "runtime-lease-close"},
	}
	for p.shutdown.step < len(steps) {
		step := steps[p.shutdown.step]
		if step.close != nil {
			if err := p.shutdown.closeResource(ctx, step.close, step.code); err != nil {
				return err
			}
		}
		p.shutdown.step++
	}
	return nil
}

func (shutdown *runtimeShutdown) closeResource(ctx context.Context, callback func() error, code string) error {
	// Close methods lack a context. Retain the single physical call across
	// timeouts so a retry cannot re-close it or release the lease early.
	if shutdown.pending == nil {
		if ctx.Err() != nil {
			return shutdownBudgetExhausted()
		}
		shutdown.pending = startShutdownWork(func() bool { return callback() == nil }, false)
	}
	select {
	case closed := <-shutdown.pending:
		shutdown.pending = nil
		if !closed {
			return fault.New(fault.Operational, code, nil)
		}
		return nil
	case <-ctx.Done():
		return shutdownBudgetExhausted()
	}
}

func shutdownBudgetExhausted() error {
	return fault.New(fault.Operational, "runtime-close-budget-exhausted", nil)
}

func startShutdownWork[T any](callback func() T, fallback T) <-chan T {
	done := make(chan T, 1)
	go func() {
		result := fallback
		defer func() {
			if recover() != nil {
				result = fallback
			}
			done <- result
		}()
		result = callback()
	}()
	return done
}
