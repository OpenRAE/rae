package conformance

import (
	"context"
	"slices"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

func (m *modularMeasurement) cleanup(ctx context.Context, call func(context.Context) ([]string, error)) {
	if call == nil {
		return
	}
	cleanupContext := context.WithoutCancel(ctx)
	residual, err := isolated(cleanupContext, func() ([]string, error) { return call(cleanupContext) })
	if err != nil || len(residual) > 256 {
		m.residual = append(m.residual, cleanupUnverified)
		m.cleanupVerified = false
		return
	}
	for _, ref := range residual {
		hash, hashErr := commitment(ref)
		if hashErr != nil {
			m.residual = append(m.residual, cleanupUnverified)
			m.cleanupVerified = false
			return
		}
		m.residual = append(m.residual, hash)
	}
	m.cleanupVerified = len(m.residual) == 0
}

type modularSession struct {
	path     string
	target   Target
	options  control.Options
	measured *modularMeasurement
	owner    *probeOwner
	closed   bool
}

func (s *modularSession) open(ctx context.Context) error {
	owner, err := openModular(ctx, s.path, s.target, s.options, s.measured.counts)
	if err != nil {
		return err
	}
	s.owner, s.closed = owner, false
	return nil
}
func (s *modularSession) close(ctx context.Context) error {
	if s.owner == nil {
		return nil
	}
	err := closeProbe(ctx, s.owner.plane)
	s.closed = err == nil
	if s.closed {
		s.owner = nil
	}
	return err
}
func (s *modularSession) run(ctx context.Context, probe ModularCase) error {
	if err := s.owner.initialize(ctx, probe.Identity, probe.Participant, probe.Episode); err != nil {
		return err
	}
	s.measured.counts.clear()
	for _, input := range probe.Steps {
		if err := canceled(ctx); err != nil {
			return err
		}
		step, err := s.prepare(ctx, input)
		if err != nil {
			return err
		}
		if step.Reopen {
			err = s.reopen(ctx, probe.Identity)
		} else {
			err = driveModular(ctx, s.owner, probe, step, s.measured)
		}
		if err != nil {
			return err
		}
	}
	if err := s.measured.capture(ctx, s.owner, probe.Identity); err != nil {
		return err
	}
	return s.observe(ctx, probe.Observe)
}
func (s *modularSession) prepare(ctx context.Context, step ModularStep) (ModularStep, error) {
	if step.Prepare == nil {
		return step, nil
	}
	supplied, err := isolated(ctx, func() (ModularStep, error) {
		return step.Prepare(ctx, s.owner.plane, slices.Clone(s.measured.receipts))
	})
	if err != nil {
		return ModularStep{}, err
	}
	if supplied.Prepare != nil || modularStepCount(supplied) != 1 {
		return ModularStep{}, invalid()
	}
	return supplied, nil
}
func (s *modularSession) reopen(ctx context.Context, identity control.Identity) error {
	if err := s.measured.capture(ctx, s.owner, identity); err != nil {
		return err
	}
	before, err := s.measured.ledgerDigest()
	if err != nil {
		return err
	}
	if err = s.close(ctx); err != nil {
		return err
	}
	if err = s.open(ctx); err != nil {
		return err
	}
	if err = s.measured.capture(ctx, s.owner, identity); err != nil {
		return err
	}
	after, err := s.measured.ledgerDigest()
	if err != nil {
		return err
	}
	s.measured.duplicateStable = s.measured.duplicateStable && before == after
	s.measured.reopened = true
	s.measured.epoch++
	s.measured.replayedAfterReopen = false
	return nil
}
func (s *modularSession) observe(ctx context.Context, call func(context.Context, control.ControlPlane) ([]portable.ModularOwnerObservation, error)) error {
	if call == nil {
		return nil
	}
	observations, err := isolated(ctx, func() ([]portable.ModularOwnerObservation, error) { return call(ctx, s.owner.plane) })
	if err != nil {
		return err
	}
	if len(observations) > 256 {
		return invalid()
	}
	s.measured.observations = observations
	return nil
}
