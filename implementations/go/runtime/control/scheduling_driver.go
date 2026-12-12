package control

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"math/big"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// clockDriverPoll is the wait when no participant cadence is pending.
const clockDriverPoll = 50 * time.Millisecond

// runtimeAuthority marks a clock that the runtime advances.
const runtimeAuthority = "runtime"

var (
	errClockDriverStopped = fault.New(fault.Conflict, "runtime-clock-driver-stopped", nil)
	errClockDriverFailed  = fault.New(fault.Operational, "runtime-clock-driver-failed", nil)
)

// clockRate is the exact wall time of one tick of a wall-paced clock.
type clockRate struct {
	clock   string
	perTick *big.Rat
}

// wait returns the wall time of ticks, rounded up to whole nanoseconds.
func (rate clockRate) wait(ticks int64) time.Duration {
	exact := new(big.Rat).Mul(rate.perTick, new(big.Rat).SetInt64(ticks))
	exact.Mul(exact, new(big.Rat).SetInt64(int64(time.Second)))
	whole, rest := new(big.Int).QuoRem(exact.Num(), exact.Denom(), new(big.Int))
	if rest.Sign() > 0 {
		whole.Add(whole, big.NewInt(1))
	}
	if !whole.IsInt64() {
		return math.MaxInt64
	}
	return time.Duration(whole.Int64())
}

// clockStep is one driver decision. Zero ticks runs due work.
type clockStep struct {
	clock string
	ticks int64
	delay time.Duration
}

func (step clockStep) before(other clockStep) bool {
	if step.delay != other.delay {
		return step.delay < other.delay
	}
	if step.clock != other.clock {
		return step.clock < other.clock
	}
	return step.ticks < other.ticks
}

// deadlineKey names one pending interval. A changed segment, tick or
// participant cadence starts a new interval.
type deadlineKey struct {
	clock               string
	segment, tick, next int64
}

type clockDriver struct {
	owner     *runtimeOwner
	identity  Identity
	pacer     Pacer
	rates     []clockRate
	deadlines map[deadlineKey]time.Time
	// idle is the revision at which a due pass changed nothing.
	idle int64
}

// DriveClocks paces each runtime-authority real-time or dilated clock of the
// installed policies. Without such a clock it returns at once.
func (p *runtimeOwner) DriveClocks(ctx context.Context, identity Identity, pacer Pacer) error {
	return valueFreeError(p.driveClocks(ctx, identity, pacer))
}

func (p *runtimeOwner) driveClocks(ctx context.Context, identity Identity, pacer Pacer) error {
	if !componentPresent(pacer) {
		return invalidCommand()
	}
	if err := p.authorize(ctx, identity, participantActionKind); err != nil {
		return err
	}
	if p.scheduling == nil || !componentPresent(p.target.components.Participant) {
		return schedulingUnavailable()
	}
	rates, err := p.scheduling.clockRates()
	if err != nil || len(rates) == 0 {
		return err
	}
	if err = p.authorize(ctx, identity, "time."+string(AdvanceTime)); err != nil {
		return err
	}
	if !componentPresent(p.target.components.Time) {
		return timeUnavailable()
	}
	driver := &clockDriver{owner: p, identity: identity, pacer: pacer, rates: rates, deadlines: map[deadlineKey]time.Time{}, idle: -1}
	return driver.run(ctx)
}

// clockRates returns tick period divided by pacing for each wall-paced clock.
func (installation *schedulingInstallation) clockRates() ([]clockRate, error) {
	model := installation.model.View().TimeModel
	bound := map[string]bool{}
	for _, policy := range installation.policies {
		bound[policy.Clock] = true
	}
	rates := []clockRate{}
	for _, progression := range model.ProgressionPolicies {
		if !bound[progression.ClockAddress] || progression.AdvancementMode != "real_time" && progression.AdvancementMode != "dilated" {
			continue
		}
		rate, runtimeAuthority, err := progressionRate(model.Clocks, model.Domains, progression)
		if err != nil {
			return nil, err
		}
		if runtimeAuthority {
			rates = append(rates, rate)
		}
	}
	return rates, nil
}

func progressionRate(clocks []processor.Clock, domains []processor.TimeDomain, progression processor.TimePolicy) (clockRate, bool, error) {
	for _, clock := range clocks {
		if clock.Address != progression.ClockAddress {
			continue
		}
		if clock.AuthorityKind != runtimeAuthority {
			return clockRate{}, false, nil
		}
		for _, domain := range domains {
			if domain.Address != clock.TimeDomainAddress {
				continue
			}
			tick, tickOK := positiveRatio(domain.TickNumerator, domain.TickDenominator)
			pacing, pacingOK := positiveRatio(progression.PacingNumerator, progression.PacingDenominator)
			if !tickOK || !pacingOK {
				return clockRate{}, false, schedulingUnavailable()
			}
			return clockRate{clock: clock.Address, perTick: new(big.Rat).Quo(tick, pacing)}, true, nil
		}
	}
	return clockRate{}, false, schedulingUnavailable()
}

func positiveRatio(numerator, denominator json.Number) (*big.Rat, bool) {
	n, nOK := new(big.Int).SetString(numerator.String(), 10)
	d, dOK := new(big.Int).SetString(denominator.String(), 10)
	if !nOK || !dOK || n.Sign() <= 0 || d.Sign() <= 0 {
		return nil, false
	}
	return new(big.Rat).SetFrac(n, d), true
}

func (d *clockDriver) run(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		wait, err := d.step(ctx)
		if err != nil {
			return err
		}
		if wait <= 0 {
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-d.pacer.After(wait):
		}
	}
}

// step runs the next transition that is due and returns the wait before the
// next decision. A started transition completes after ctx ends.
func (d *clockDriver) step(ctx context.Context) (time.Duration, error) {
	observed, err := d.owner.loadSnapshot(ctx)
	if err != nil {
		return 0, d.fail(ctx, err)
	}
	next, found, err := d.next(observed.Snapshot)
	switch {
	case err != nil:
		return 0, d.fail(ctx, err)
	case !found || next.ticks == 0 && observed.Revision == d.idle:
		return clockDriverPoll, nil
	case next.delay > 0:
		return next.delay, nil
	}
	succeeded, err := d.apply(context.WithoutCancel(ctx), next, observed)
	switch {
	case err != nil && d.transient(ctx, err):
		return clockDriverPoll, nil
	case err != nil:
		return 0, d.fail(ctx, err)
	case !succeeded:
		return 0, errClockDriverStopped
	}
	return 0, nil
}

// apply advances time against the observed snapshot or runs one due pass.
// The scheduler checks the committed coordinate again in both cases.
func (d *clockDriver) apply(ctx context.Context, next clockStep, observed provider.SnapshotState) (bool, error) {
	if next.ticks > 0 {
		out, err := d.owner.applyTime(ctx, d.identity, TimeRequest{Action: AdvanceTime, Clock: next.clock, Tick: next.ticks}, &observed.Snapshot)
		return out.Success, err
	}
	receipt, err := d.owner.ApplyScheduling(ctx, d.identity, SchedulingRequest{Action: schedulingRunDue})
	if err != nil {
		return false, err
	}
	id, _ := receipt.OperationId.Value()
	status, err := d.owner.Operation(ctx, d.identity, id)
	if err != nil {
		return false, err
	}
	after, err := d.owner.loadSnapshot(ctx)
	if err != nil {
		return false, err
	}
	if after.Revision == observed.Revision {
		d.idle = observed.Revision
	}
	state, _ := status.State.Value()
	return state == stateSucceeded, nil
}

// transient reports a claim refused by a concurrent writer while admission stays open.
func (d *clockDriver) transient(ctx context.Context, err error) bool {
	if errors.Is(err, provider.ErrStaleBaseSnapshot) {
		return true
	}
	if !errors.Is(err, provider.ErrAdmissionStopped) {
		return false
	}
	root := d.owner.directory.root
	stopped, readErr := storeCall(ctx, root, root.store.EffectAdmissionStopped)
	return readErr == nil && !stopped
}

func (d *clockDriver) fail(ctx context.Context, _ error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.Join(errClockDriverFailed, d.owner.commitClockDriverFailure(ctx, d.identity, d.pacer))
}

// next selects a pending release, a due cadence, or the nearest deadline.
func (d *clockDriver) next(snapshot binding.RuntimeSnapshotV1) (clockStep, bool, error) {
	clocks, present, err := driverClocks(snapshot)
	if err != nil || !present {
		return clockStep{}, false, err
	}
	if pending, err := d.releasePending(snapshot); err != nil || pending {
		return clockStep{clock: d.rates[0].clock}, pending, err
	}
	now := d.pacer.Now()
	active := map[deadlineKey]bool{}
	var best clockStep
	found := false
	for _, rate := range d.rates {
		candidate, key, pending, err := d.rateStep(snapshot, clocks, rate, now)
		if err != nil || pending && candidate.delay == 0 {
			return candidate, pending, err
		}
		if !pending {
			continue
		}
		active[key] = true
		if !found || candidate.before(best) {
			best, found = candidate, true
		}
	}
	maps.DeleteFunc(d.deadlines, func(key deadlineKey, _ time.Time) bool { return !active[key] })
	return best, found, nil
}

// releasePending reports a waiting participant that a pass can now start or refuse.
func (d *clockDriver) releasePending(snapshot binding.RuntimeSnapshotV1) (bool, error) {
	for _, policy := range d.owner.scheduling.policies {
		if pending, err := d.owner.schedulingReleasePending(snapshot, policy); err != nil || pending {
			return pending, err
		}
	}
	return false, nil
}

// rateStep returns the transition of one running clock. The first decision
// on an interval fixes its deadline.
func (d *clockDriver) rateStep(snapshot binding.RuntimeSnapshotV1, clocks map[string]driverClock, rate clockRate, now time.Time) (clockStep, deadlineKey, bool, error) {
	clock, exists := clocks[rate.clock]
	next, pending, err := participantTick(snapshot, rate.clock)
	if err != nil || !exists || clock.State != stateRunning || !pending {
		return clockStep{}, deadlineKey{}, false, err
	}
	current := clock.Coordinate.Tick
	if next <= current {
		return clockStep{clock: rate.clock}, deadlineKey{}, true, nil
	}
	key := deadlineKey{rate.clock, clock.Coordinate.Segment, current, next}
	deadline, known := d.deadlines[key]
	if !known {
		deadline = now.Add(rate.wait(next - current))
		d.deadlines[key] = deadline
	}
	return clockStep{clock: rate.clock, ticks: next - current, delay: max(0, deadline.Sub(now))}, key, true, nil
}

type driverClock struct {
	State      string `json:"state"`
	Coordinate struct {
		Segment int64 `json:"segment"`
		Tick    int64 `json:"tick"`
	} `json:"coordinate"`
}

func driverClocks(snapshot binding.RuntimeSnapshotV1) (map[string]driverClock, bool, error) {
	raw, present := snapshot.TimeModelState.Value()
	if !present || len(raw) == 0 {
		return nil, false, nil
	}
	var state struct {
		Clocks map[string]driverClock `json:"clocks"`
	}
	if json.Unmarshal(raw, &state) != nil {
		return nil, false, schedulingUnavailable()
	}
	return state.Clocks, state.Clocks != nil, nil
}

// participantTick returns the earliest cadence of a running participant on
// the clock that has no action in flight.
func participantTick(snapshot binding.RuntimeSnapshotV1, clock string) (int64, bool, error) {
	states, _ := snapshot.ParticipantAutonomousExecutionStates.Value()
	var earliest int64
	found := false
	for _, state := range states {
		bound, _ := state.ClockAddress.Value()
		lifecycle, _ := state.LifecycleState.Value()
		if bound != clock || lifecycle != stateRunning {
			continue
		}
		next, idle, err := idleCadence(state.InFlight, state.NextTick)
		if err != nil {
			return 0, false, err
		}
		if idle && (!found || next < earliest) {
			earliest, found = next, true
		}
	}
	return earliest, found, nil
}

// idleCadence returns the next tick when no action is in flight. An absent
// in_flight count is zero.
func idleCadence(inFlight, next binding.Field[json.Number]) (int64, bool, error) {
	if _, recorded := inFlight.Value(); recorded {
		count, err := resourceFieldNumber(inFlight)
		if err != nil || count != 0 {
			return 0, false, err
		}
	}
	tick, err := resourceFieldNumber(next)
	return tick, err == nil, err
}
