package control

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

type runtimeShutdown struct {
	drained bool
	step    int
	pending <-chan bool
}

func (p *runtimeOwner) Close() error {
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
	if err := p.closeResources(ctx); err != nil {
		return err
	}
	p.closed.Store(true)
	if p.directory.root == p {
		p.target.owner.CompareAndSwap(p, nil)
	}
	return nil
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
			return fault.New(fault.Operational, "runtime-close-budget-exhausted", nil)
		}
		done := make(chan bool, 1)
		shutdown.pending = done
		go closeRuntimeResource(callback, done)
	}
	select {
	case closed := <-shutdown.pending:
		shutdown.pending = nil
		if !closed {
			return fault.New(fault.Operational, code, nil)
		}
		return nil
	case <-ctx.Done():
		return fault.New(fault.Operational, "runtime-close-budget-exhausted", nil)
	}
}

func closeRuntimeResource(callback func() error, done chan<- bool) {
	closed := false
	defer func() {
		if recover() != nil {
			closed = false
		}
		done <- closed
	}()
	closed = callback() == nil
}
