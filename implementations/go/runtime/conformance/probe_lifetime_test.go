package conformance

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type lifetimeProbeStore struct {
	provider.AtomicStore

	closes      int
	auditReads  int
	refuseClose bool
}

func (s *lifetimeProbeStore) Close() error {
	s.closes++
	if s.refuseClose {
		return fault.New(fault.Operational, "fixture-close-unverified", nil)
	}
	return s.AtomicStore.Close()
}

type lifetimeControlHarness struct {
	reusableMixedHarness

	configuration *MixedControlConfiguration
}

func (h *lifetimeControlHarness) Control(context.Context, MixedRequest) (*MixedControlConfiguration, error) {
	return h.configuration, nil
}
func TestMixedCallbackPanicClosesItsRuntimeAndRetainsFailedClosure(t *testing.T) {
	for _, refuse := range []bool{false, true} {
		t.Run(map[bool]string{false: "closed", true: "unverified"}[refuse], func(t *testing.T) {
			source := &reusableMixedHarness{liveMixedHarness{test: t}}
			configuration, err := source.Control(t.Context(), MixedRequest{})
			if err != nil {
				t.Fatal(err)
			}
			captured := &lifetimeProbeStore{AtomicStore: configuration.Runtime.Store, refuseClose: refuse}
			configuration.Runtime.Store = captured
			configuration.Intent = func(string, int64, *int64, int64, string) (admission.Fragment, error) {
				panic("PRIVATE-LIFETIME-DETAIL")
			}
			harness := &lifetimeControlHarness{configuration: configuration}
			runner, err := New("12.0.0")
			if err != nil {
				t.Fatal(err)
			}
			report, err := runner.CheckMixed(t.Context(), harness, []string{mixedControlRepeatedCycles})
			if err != nil {
				t.Fatal(err)
			}
			assertProbeClosed(t, report.Cases[0], captured.closes, refuse)
		})
	}
}

func TestPolicyPostRunPanicStillClosesAndRecordsCleanup(t *testing.T) {
	for _, refuse := range []bool{false, true} {
		t.Run(map[bool]string{false: "closed", true: "unverified"}[refuse], func(t *testing.T) {
			target, probe := participantLiveFixture(t, "permit")
			captured := &lifetimeProbeStore{AtomicStore: probe.Runtime.Store, refuseClose: refuse}
			panicked := false
			probe.Runtime.CrossingPolicy = &lifetimePolicyResolver{CrossingResolver: probe.Runtime.CrossingPolicy, ready: func() bool { return captured.auditReads >= 2 }, panicked: &panicked}
			probe.Runtime.Store = captured
			runner, err := New("12.0.0")
			if err != nil {
				t.Fatal(err)
			}
			result, err := runner.policyCase(t.Context(), target, profileFullControlPlane, "probe-set:lifetime", probe)
			if err != nil {
				t.Fatal(err)
			}
			if !panicked {
				t.Fatal("post-run callback did not execute")
			}
			assertProbeClosed(t, result, captured.closes, refuse)
		})
	}
}

type panicClosingRuntime struct {
	control.ControlPlane

	calls      int
	panicClose bool
}

func (p *panicClosingRuntime) Close() error {
	p.calls++
	if p.panicClose {
		panic("PRIVATE-CLOSURE-DETAIL")
	}
	return nil
}
func TestPanicDuringClosureDoesNotSkipOtherOwnersOrDeleteArchive(t *testing.T) {
	archive, _ := archiveFixture(t)
	failed, healthy := &panicClosingRuntime{panicClose: true}, &panicClosingRuntime{}
	owner := probeRuntimeOwner{archive: archive, runtimes: []control.ControlPlane{failed, healthy}}
	if err := owner.close(t.Context()); err == nil {
		t.Fatal("panic during closure was hidden")
	}
	if failed.calls != 1 || healthy.calls != 1 {
		t.Fatal("closure panic skipped another runtime")
	}
	if _, err := os.Stat(archive.directory); err != nil {
		t.Fatal("archive deleted before confirmed closure")
	}
	failed.panicClose = false
	if err := owner.close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(archive.directory); !os.IsNotExist(err) {
		t.Fatal("archive retained after confirmed closure")
	}
}
func TestModularCleanupRunsAfterCallerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	measured := newModularMeasurement()
	calls := 0
	measured.cleanup(ctx, func(cleanupContext context.Context) ([]string, error) { calls++; return nil, cleanupContext.Err() })
	if calls != 1 || !measured.cleanupVerified {
		t.Fatal("cancellation skipped required cleanup")
	}
}

func assertProbeClosed(t *testing.T, result portable.Case, closes int, refuse bool) {
	t.Helper()
	if closes != 1 || result.Passed {
		t.Fatalf("closure attempts:%d passed:%t", closes, result.Passed)
	}
	if result.CleanupVerified == nil || *result.CleanupVerified == refuse {
		t.Fatal("closure result lost")
	}
	if refuse && !slices.Contains(result.ResidualState, cleanupUnverified) {
		t.Fatal("closure residual lost")
	}
}

func (s *lifetimeProbeStore) ReadAudit(ctx context.Context) ([]provider.AuditEvent, error) {
	s.auditReads++
	return s.AtomicStore.ReadAudit(ctx)
}

type lifetimePolicyResolver struct {
	control.CrossingResolver

	ready    func() bool
	panicked *bool
}

func (r *lifetimePolicyResolver) ValidationContext(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string) (control.CrossingValidation, error) {
	if r.ready() {
		*r.panicked = true
		panic("PRIVATE-LIFETIME-DETAIL")
	}
	return r.CrossingResolver.ValidationContext(ctx, snapshot, participant)
}
