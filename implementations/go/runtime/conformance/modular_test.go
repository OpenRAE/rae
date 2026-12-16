package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestModularMissingCoverageCannotPass(t *testing.T) {
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	report, err := r.CheckModular(t.Context(), Target{}, nil, ModularSelection{Obligations: []string{"duplicate"}})
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed || len(report.Cases) != 1 || report.Cases[0].Outcome != portable.OutcomeUnsupported {
		t.Fatal(report)
	}
	if _, err = r.checker.EncodeReport(report); err != nil {
		t.Fatal(err)
	}
}
func TestModularSubsetFailureIsValueFree(t *testing.T) {
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	report, err := r.CheckModular(t.Context(), Target{}, nil, ModularSelection{Obligations: []string{"private-sentinel"}})
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed || len(report.Diagnostics) == 0 {
		t.Fatal(report)
	}
	for _, d := range report.Diagnostics {
		if strings.Contains(d.Message, "private-sentinel") {
			t.Fatal("selection value leaked")
		}
	}
}
func TestModularUnrelatedRefusalCannotProveObligation(t *testing.T) {
	probe := ModularCase{Obligation: modularStrictDenial, Name: "strict"}
	m := newModularMeasurement()
	m.refusals = 1
	m.parentStates = []string{stateFailed}
	if modularNegativeCause(probe, m) {
		t.Fatal("unrelated refusal counted as strict denial")
	}
}
func TestModularReplayRetainsReceiptAndLedger(t *testing.T) {
	m := newModularMeasurement()
	m.recordReplay("key", "receipt", "before", "after")
	m.recordReplay("key", "receipt", "after", "after")
	if !m.duplicateStable || m.exactReplays != 1 {
		t.Fatal("exact replay was not recognized")
	}
	m.recordReplay("key", "receipt", "after", "changed")
	if m.duplicateStable {
		t.Fatal("changed ledger was called an exact replay")
	}
}
func TestModularCleanupFailureKeepsPrimary(t *testing.T) {
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	probe := ModularCase{Name: "strict", Obligation: modularStrictDenial, Steps: []ModularStep{{Reopen: true}}, Cleanup: func(context.Context) ([]string, error) { calls++; return nil, errors.New("private-cleanup-sentinel") }}
	measured, err := r.executeModular(t.Context(), Target{}, probe, t.TempDir())
	if err == nil || calls != 1 || measured.cleanupVerified || len(measured.residual) != 1 || measured.residual[0] != cleanupUnverified {
		t.Fatalf("cleanup = %+v, %v, calls %d", measured, err, calls)
	}
}

func TestModularReopensTheActualLedger(t *testing.T) {
	target, options := targetFixture(t, stub.DefaultOptions())
	participant, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	target.Components.Participant = participant
	options.Runtime.Store = nil
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	probe := ModularCase{Name: episodeRestart, Obligation: episodeRestart, Participant: "participant.behavior.agent", Episode: "episode:probe", Runtime: options.Runtime, Identity: options.Identity, Steps: []ModularStep{{Reopen: true}}}
	measured, err := r.executeModular(t.Context(), target, probe, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !measured.reopened || !measured.duplicateStable || len(measured.records) != 1 || measured.snapshotDigest == "" {
		t.Fatalf("durable reopen did not retain the episode: %+v", measured)
	}
}

func TestModularAuthoredRecoveryUsesThePlanner(t *testing.T) {
	target := policyTarget(t)
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	report, err := r.CheckModular(t.Context(), target, nil, ModularSelection{Obligations: []string{modularAuthoredRecovery}})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Passed || len(report.Cases) != 1 || report.Cases[0].Basis != portable.FixtureOnly || report.Cases[0].ModularControl.ArtifactDigests["policy"] == "" {
		t.Fatalf("authored recovery = %+v", report)
	}
}

func TestModularArtifactsCommitTheAdmittedSelection(t *testing.T) {
	raw, err := os.ReadFile("../../../../contracts/fixtures/participant-runtime/participant-control-selection-v2/valid/owner-flow.json")
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := liveAdmission()
	if err != nil {
		t.Fatal(err)
	}
	selected, err := schemas.Validate("participant-control-selection-v2", raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}, nil)
	if err != nil {
		t.Fatal(err)
	}
	artifacts := modularArtifacts(ModularCase{Installation: &control.ControlInstallation{Selection: selected}}, newModularMeasurement())
	// Independent Python ParticipantControlSelectionV2Model.model_dump and canonical_json_digest.
	if artifacts["selection"] != "sha256:648c06938e095d849b69256b93deb0dee151f9f47981d370a93fc536d5cd4432" {
		t.Fatalf("selection commitment is %s", artifacts["selection"])
	}
}

func TestModularReplayKeyUsesTheActionOwnerWireForm(t *testing.T) {
	raw, err := os.ReadFile("../../contract/runtime/testdata/participant-action-wire.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatal(err)
	}
	action, err := runtimecontract.UnmarshalParticipantAction(fixtures["contexted"])
	if err != nil {
		t.Fatal(err)
	}
	step := ModularStep{Action: &ActionInput{Request: action, Key: "same-key"}}
	before, err := modularReplayKey(operator("target:stub"), step)
	if err != nil {
		t.Fatal(err)
	}
	input, err := runtimecontract.ParticipantActionInputFor(action)
	if err != nil {
		t.Fatal(err)
	}
	input.ActionInstanceID += "-different"
	changed, err := runtimecontract.BindParticipantAction(input)
	if err != nil {
		t.Fatal(err)
	}
	step.Action.Request = changed
	after, err := modularReplayKey(operator("target:stub"), step)
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("different admitted action bodies shared a replay identity")
	}
}
func TestModularControlReplayDoesNotGrantActionReplayEvidence(t *testing.T) {
	key, err := modularReplayKey(operator("target:stub"), ModularStep{Control: &ControlInput{Key: "control-key"}})
	if err != nil || key != "" {
		t.Fatal("an unselected operation family supplied action replay evidence")
	}
}

func TestModularReplayDoesNotReuseAnEarlierReopenEpoch(t *testing.T) {
	measured := newModularMeasurement()
	measured.recordReplay("key", "receipt", "before", "retained")
	measured.epoch = 1
	measured.recordReplay("key", "receipt", "retained", "retained")
	if !measured.replayedAfterReopen {
		t.Fatal("durable replay was not observed")
	}
	measured.replayedAfterReopen = false
	measured.recordReplay("key", "receipt", "retained", "retained")
	if measured.replayedAfterReopen {
		t.Fatal("a replay in the current epoch was attributed to an earlier reopen")
	}
}
func TestModularZeroCallExpectationsAreMeasuredAsAbsence(t *testing.T) {
	measured := newModularMeasurement()
	measured.evaluations = []map[string]any{{}}
	measured.exactReplays = 1
	probe := ModularCase{Obligation: "duplicate", ExpectedCalls: map[string]int{"participant_runtime.admit_action": 0}, Steps: []ModularStep{{Dispatch: "operation:observed"}}}
	if !modularChecks(probe, measured) {
		t.Fatal("an absent call failed its explicit zero-call expectation")
	}
	measured.counts.add("participant_runtime.admit_action")
	if modularChecks(probe, measured) {
		t.Fatal("a forbidden call satisfied a zero-call expectation")
	}
}

type seedCloseStore struct {
	provider.AtomicStore

	fail   bool
	closes int
}

func (s *seedCloseStore) Close() error {
	s.closes++
	if s.fail {
		return invalid()
	}
	return nil
}

type seedCloseLease struct {
	provider.OwnerLease

	fail   bool
	closes int
}

func (s *seedCloseLease) Close() error {
	s.closes++
	if s.fail {
		return invalid()
	}
	return nil
}
func TestModularSeedRetainsOwnershipUntilStoreAndLeaseClose(t *testing.T) {
	for _, row := range []struct{ store, lease bool }{{true, false}, {false, true}, {true, true}, {false, false}} {
		ledger := &seedCloseStore{fail: row.store}
		lease := &seedCloseLease{fail: row.lease}
		closed, err := closeModularSeed(ledger, lease)
		if closed == (row.store || row.lease) || (err != nil) != (row.store || row.lease) || ledger.closes != 1 || lease.closes != 1 {
			t.Fatalf("closure was misreported: closed:%v err:%v store:%d lease:%d", closed, err, ledger.closes, lease.closes)
		}
	}
}

func TestModularCleanupKeepsUnresolvedRuntimeOwnership(t *testing.T) {
	measured := newModularMeasurement()
	measured.residual = []string{"runtime-close-unverified"}
	measured.cleanup(t.Context(), func(context.Context) ([]string, error) { return nil, invalid() })
	if !slices.Contains(measured.residual, "runtime-close-unverified") || !slices.Contains(measured.residual, cleanupUnverified) || measured.cleanupVerified {
		t.Fatal("cleanup erased unresolved runtime ownership")
	}
}
