package control

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const driverPoll = 50 * time.Millisecond

// stepPacer hands each wait to the test. The test moves time and fires it.
type stepPacer struct {
	mu    sync.Mutex
	now   time.Time
	waits chan pacerWait
}

type pacerWait struct {
	delay time.Duration
	fire  chan time.Time
}

func newStepPacer() *stepPacer {
	return &stepPacer{now: time.Unix(1_000_000, 0), waits: make(chan pacerWait, 16)}
}

func (p *stepPacer) Now() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.now
}

func (p *stepPacer) After(d time.Duration) <-chan time.Time {
	fire := make(chan time.Time, 1)
	p.waits <- pacerWait{d, fire}
	return fire
}

// next returns the driver's next wait. The driver does not touch the store
// while it waits, so the test can read and change state.
func (p *stepPacer) next(t *testing.T, done <-chan error) pacerWait {
	t.Helper()
	select {
	case wait := <-p.waits:
		return wait
	case err := <-done:
		t.Fatalf("driver stopped: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("driver requested no wait")
	}
	return pacerWait{}
}

func (p *stepPacer) elapse(wait pacerWait, d time.Duration) {
	p.mu.Lock()
	p.now = p.now.Add(d)
	now := p.now
	p.mu.Unlock()
	wait.fire <- now
}

// pacedSchedulingModel moves the reference clock to wall-paced progression.
//
//nolint:ireturn // The compiled model is public only through its interface.
func pacedSchedulingModel(t *testing.T, mode string) processor.RuntimeModel {
	t.Helper()
	raw, err := os.ReadFile("testdata/scheduling-reference.sdl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	source := strings.Replace(string(raw), "advancement_mode: stepped\n", "advancement_mode: "+mode+"\n", 1)
	source = strings.Replace(source, "    step_ticks: 10\n", "", 1)
	if mode == "dilated" {
		source = strings.Replace(source, "advancement_mode: dilated\n", "advancement_mode: dilated\n    pacing_ratio:\n      numerator: 2\n      denominator: 1\n", 1)
	}
	scenario, err := sdl.Parse([]byte(source), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	return compiled.Model()
}

func installScheduling(t *testing.T, owner *runtimeOwner, model processor.RuntimeModel) {
	t.Helper()
	installed, err := NewSchedulingBinding(model)
	if err != nil {
		t.Fatal(err)
	}
	scheduling, ok := installed.(*schedulingInstallation)
	if !ok {
		t.Fatal("unexpected scheduling binding")
	}
	owner.scheduling = scheduling
}

type driverRig struct {
	owner   *runtimeOwner
	store   *startupStore
	native  *scheduledNativeFixture
	clock   *clockTransitionFixture
	pacer   *stepPacer
	cancel  context.CancelFunc
	done    chan error
	service SchedulingService
}

func newDriverRig(t *testing.T, mode string, start func(schedulingDueReference) binding.RuntimeSnapshotV1) *driverRig {
	t.Helper()
	owner, store := emptyOwner(t)
	installScheduling(t, owner, pacedSchedulingModel(t, mode))
	native := schedulingReferenceFixture(t, owner)
	owner.target.components.Participant = native
	clock := &clockTransitionFixture{lifecycle: stateRunning}
	owner.target.components.Time = clock
	store.snapshot.Snapshot = start(native.reference)
	owner.store = &schedulingCheckpointStore{startupStore: store}
	service, err := SchedulingServiceFor(owner)
	if err != nil {
		t.Fatal(err)
	}
	return &driverRig{owner: owner, store: store, native: native, clock: clock, pacer: newStepPacer(), service: service}
}

func (rig *driverRig) start(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	rig.cancel, rig.done = cancel, make(chan error, 1)
	go func() { rig.done <- rig.service.DriveClocks(ctx, startupIdentity("operator"), rig.pacer) }()
	t.Cleanup(cancel)
}

func (rig *driverRig) stop(t *testing.T) {
	t.Helper()
	rig.cancel()
	if err := <-rig.done; !errors.Is(err, context.Canceled) {
		t.Fatalf("driver stop = %v", err)
	}
}

func (rig *driverRig) tick(t *testing.T) int64 {
	t.Helper()
	_, tick, err := schedulingCoordinate(rig.store.snapshot.Snapshot, autonomousClock)
	if err != nil {
		t.Fatal(err)
	}
	return tick
}

// exhaustedAfterFirstAction keeps the state running at tick 10 but leaves no
// attempt, so a pass at that tick dispatches nothing.
func exhaustedAfterFirstAction(t *testing.T) func(schedulingDueReference) binding.RuntimeSnapshotV1 {
	t.Helper()
	return func(reference schedulingDueReference) binding.RuntimeSnapshotV1 {
		return editSnapshot(t, reference.After, func(document map[string]any) {
			passState(document)["attempted_actions"] = 2
		})
	}
}

func TestSchedulingDriverRunsDueWorkBeforeItPacesTheNextCadence(t *testing.T) {
	rig := newDriverRig(t, "real_time", func(reference schedulingDueReference) binding.RuntimeSnapshotV1 { return reference.Before })
	rig.start(t)
	wait := rig.pacer.next(t, rig.done)
	if rig.native.calls != 1 || wait.delay != 10*time.Second {
		t.Fatalf("calls=%d wait=%v", rig.native.calls, wait.delay)
	}
	if next := passState(passDocument(t, rig.store.snapshot.Snapshot))["next_tick"]; !sameNumber(next, 10) || rig.tick(t) != 0 {
		t.Fatalf("due pass next_tick=%v tick=%d", next, rig.tick(t))
	}
	rig.stop(t)
}

func TestSchedulingDriverAdvancesAtTheRetainedDeadline(t *testing.T) {
	t.Run("real_time", func(t *testing.T) { checkPacedAdvance(t, "real_time", 10*time.Second) })
	t.Run("dilated", func(t *testing.T) { checkPacedAdvance(t, "dilated", 5*time.Second) })
}

func checkPacedAdvance(t *testing.T, mode string, delay time.Duration) {
	t.Helper()
	rig := newDriverRig(t, mode, exhaustedAfterFirstAction(t))
	rig.clock.want, rig.clock.next = TimeRequest{Action: AdvanceTime, Clock: autonomousClock, Tick: 10}, timeCoordinate{Tick: 10}
	rig.start(t)
	wait := rig.pacer.next(t, rig.done)
	if wait.delay != delay {
		t.Fatalf("first wait=%v", wait.delay)
	}
	// An early wake keeps the original deadline.
	rig.pacer.elapse(wait, delay/4)
	wait = rig.pacer.next(t, rig.done)
	if wait.delay != delay-delay/4 || rig.tick(t) != 0 {
		t.Fatalf("early wake wait=%v tick=%d", wait.delay, rig.tick(t))
	}
	rig.pacer.elapse(wait, wait.delay)
	wait = rig.pacer.next(t, rig.done)
	if rig.tick(t) != 10 || rig.native.calls != 0 || wait.delay != driverPoll {
		t.Fatalf("advance tick=%d calls=%d wait=%v", rig.tick(t), rig.native.calls, wait.delay)
	}
	// A pass that changes nothing at the same state does not repeat.
	rig.pacer.elapse(wait, wait.delay)
	wait = rig.pacer.next(t, rig.done)
	if wait.delay != driverPoll || len(rig.store.records) != 3 {
		t.Fatalf("idle wait=%v records=%d", wait.delay, len(rig.store.records))
	}
	rig.stop(t)
}

func TestSchedulingDriverDiscardsATransitionStaleAfterManualAdvance(t *testing.T) {
	rig := newDriverRig(t, "real_time", exhaustedAfterFirstAction(t))
	rig.clock.want, rig.clock.next = TimeRequest{Action: AdvanceTime, Clock: autonomousClock, Tick: 10}, timeCoordinate{Tick: 10}
	rig.start(t)
	wait := rig.pacer.next(t, rig.done)
	if _, err := rig.owner.ApplyTime(t.Context(), startupIdentity("operator"), rig.clock.want); err != nil {
		t.Fatal(err)
	}
	rig.pacer.elapse(wait, wait.delay)
	wait = rig.pacer.next(t, rig.done)
	if rig.tick(t) != 10 || wait.delay != driverPoll {
		t.Fatalf("stale deadline advanced again: tick=%d wait=%v", rig.tick(t), wait.delay)
	}
	rig.stop(t)
}

func TestSchedulingDriverStartsAFreshIntervalAfterPauseAndResume(t *testing.T) {
	rig := newDriverRig(t, "real_time", exhaustedAfterFirstAction(t))
	rig.start(t)
	wait := rig.pacer.next(t, rig.done)
	actor := startupIdentity("operator")
	rig.clock.want, rig.clock.lifecycle = TimeRequest{Action: PauseTime, Clock: autonomousClock}, statePaused
	if out, err := rig.owner.ApplyTime(t.Context(), actor, rig.clock.want); err != nil || !out.Success {
		t.Fatalf("pause=%v,%v", out.Diagnostics, err)
	}
	rig.pacer.elapse(wait, wait.delay)
	wait = rig.pacer.next(t, rig.done)
	if rig.tick(t) != 0 || wait.delay != driverPoll {
		t.Fatalf("paused clock advanced: tick=%d wait=%v", rig.tick(t), wait.delay)
	}
	rig.clock.want, rig.clock.lifecycle = TimeRequest{Action: ResumeTime, Clock: autonomousClock}, stateRunning
	if out, err := rig.owner.ApplyTime(t.Context(), actor, rig.clock.want); err != nil || !out.Success {
		t.Fatalf("resume=%v,%v", out.Diagnostics, err)
	}
	rig.pacer.elapse(wait, wait.delay)
	wait = rig.pacer.next(t, rig.done)
	if wait.delay != 10*time.Second || rig.tick(t) != 0 {
		t.Fatalf("resume reused the old deadline: wait=%v", wait.delay)
	}
	rig.stop(t)
}

func TestSchedulingDriverStopsOnAFailedResultWithoutPacingLoss(t *testing.T) {
	rig := newDriverRig(t, "real_time", func(reference schedulingDueReference) binding.RuntimeSnapshotV1 { return reference.Before })
	rig.native.bindErr = errors.New("binding refused")
	rig.start(t)
	err := <-rig.done
	if err == nil || errors.Is(err, context.Canceled) || rig.native.calls != 0 || rig.store.stopped {
		t.Fatalf("failed pass: err=%v calls=%d stopped=%v", err, rig.native.calls, rig.store.stopped)
	}
	for _, record := range rig.store.records {
		for _, finding := range recordDiagnostics(t, record) {
			if finding.Code == "runtime.participant-clock-driver-failed" {
				t.Fatal("a failed result recorded pacing loss")
			}
		}
	}
}

// revokingAuthority admits the driver, then refuses its later time advance.
type revokingAuthority struct{}

func (revokingAuthority) Authorize(_ context.Context, _ Identity, action, _ string) error {
	if action == "time.advance" {
		return fault.New(fault.Authorization, "runtime-test-revoked", nil)
	}
	return nil
}

func TestSchedulingDriverCommitsOnePacingLossOperationAndStopsAdmission(t *testing.T) {
	rig := newDriverRig(t, "real_time", exhaustedAfterFirstAction(t))
	before := rig.store.snapshot
	rig.start(t)
	wait := rig.pacer.next(t, rig.done)
	rig.owner.authority = revokingAuthority{}
	rig.pacer.elapse(wait, wait.delay)
	err := <-rig.done
	if err == nil || !rig.store.stopped || rig.tick(t) != 0 {
		t.Fatalf("err=%v stopped=%v tick=%d", err, rig.store.stopped, rig.tick(t))
	}
	if len(rig.store.records) != 1 || rig.store.snapshot.Revision != before.Revision+1 {
		t.Fatalf("records=%d revision=%d", len(rig.store.records), rig.store.snapshot.Revision)
	}
	for _, record := range rig.store.records {
		state, _ := record.Status().State.Value()
		findings := recordDiagnostics(t, record)
		if state != stateFailed || len(findings) == 0 || findings[0].Code != "runtime.participant-clock-driver-failed" {
			t.Fatalf("state=%s diagnostics=%v", state, findings)
		}
	}
	service := passService(passDocument(t, rig.store.snapshot.Snapshot))
	evidence := "evidence:" + autonomousPolicy + ":pacing-loss:" + autonomousClock + ":generation-0"
	for name, want := range map[string]any{"desired_lifecycle": statePaused, "observed_lifecycle": statePaused, "health": "degraded", "readiness": "not_ready", "accepting_new_work": false, "last_transition_ref": "operation:" + autonomousPolicy + ":pacing-loss:generation-0"} {
		if service[name] != want {
			t.Fatalf("%s=%v, want %v", name, service[name], want)
		}
	}
	deviations, _ := service["pacing_deviation_refs"].([]any)
	refs, _ := service["evidence_refs"].([]any)
	if !slices.Equal(deviations, []any{evidence}) || !slices.Contains(refs, any(evidence)) {
		t.Fatalf("pacing evidence=%v %v", service["pacing_deviation_refs"], service["evidence_refs"])
	}
	expected := editSnapshot(t, before.Snapshot, func(document map[string]any) {
		document["participant_execution_services"] = passDocument(t, rig.store.snapshot.Snapshot)["participant_execution_services"]
	})
	if !sameWire(expected, rig.store.snapshot.Snapshot) {
		t.Fatal("pacing loss changed state outside the execution services")
	}
}

func recordDiagnostics(t *testing.T, record provider.OperationRecord) []portableDiagnostic {
	t.Helper()
	raw, _ := record.Status().Diagnostics.Value()
	var findings []portableDiagnostic
	if err := encodeTo(raw, &findings); err != nil {
		t.Fatal(err)
	}
	return findings
}

// refusingAuthority refuses one action.
type refusingAuthority struct{ action string }

func (authority refusingAuthority) Authorize(_ context.Context, _ Identity, action, _ string) error {
	if action == authority.action {
		return fault.New(fault.Authorization, "runtime-test-refused", nil)
	}
	return nil
}

func TestSchedulingDriverRefusesBeforeItReadsTime(t *testing.T) {
	for _, action := range []string{participantActionKind, "time.advance"} {
		t.Run(action, func(t *testing.T) {
			rig := newDriverRig(t, "real_time", exhaustedAfterFirstAction(t))
			rig.owner.authority = refusingAuthority{action}
			err := rig.service.DriveClocks(t.Context(), startupIdentity("operator"), rig.pacer)
			if category, _ := fault.CategoryOf(err); category != fault.Authorization || len(rig.pacer.waits) != 0 || len(rig.store.records) != 0 {
				t.Fatalf("err=%v waits=%d", err, len(rig.pacer.waits))
			}
		})
	}
	rig := newDriverRig(t, "real_time", exhaustedAfterFirstAction(t))
	if err := rig.service.DriveClocks(t.Context(), startupIdentity("operator"), nil); err == nil {
		t.Fatal("missing pacer accepted")
	}
}

func TestSchedulingDriverReturnsWithoutAWallPacedClock(t *testing.T) {
	owner, store := emptyOwner(t)
	installScheduling(t, owner, schedulingModel(t))
	fixture := schedulingReferenceFixture(t, owner)
	owner.target.components.Participant = fixture
	store.snapshot.Snapshot = fixture.reference.Before
	service, err := SchedulingServiceFor(owner)
	if err != nil {
		t.Fatal(err)
	}
	pacer := newStepPacer()
	if err = service.DriveClocks(t.Context(), startupIdentity("operator"), pacer); err != nil || len(pacer.waits) != 0 || fixture.calls != 0 {
		t.Fatalf("stepped clock driven: err=%v waits=%d calls=%d", err, len(pacer.waits), fixture.calls)
	}
}
