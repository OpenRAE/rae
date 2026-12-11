package control

import (
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

func TestRuntimeOptionalProviderFailuresPreserveParentDispatch(t *testing.T) {
	for _, test := range []struct {
		name, reason  string
		callbackError bool
		output        func(*liveAdviceFixture, []admission.Fragment) ([]admission.Fragment, error)
	}{
		{"callback error", stateFailed, true, func(_ *liveAdviceFixture, _ []admission.Fragment) ([]admission.Fragment, error) {
			return nil, errors.New("synthetic optional provider failure")
		}},
		{"foreign result profile", stateFailed, false, func(f *liveAdviceFixture, _ []admission.Fragment) ([]admission.Fragment, error) {
			return []admission.Fragment{f.projection}, nil
		}},
		{"missing result", controlMissing, false, func(_ *liveAdviceFixture, _ []admission.Fragment) ([]admission.Fragment, error) {
			return nil, nil
		}},
		{"stale result", stateFailed, false, func(f *liveAdviceFixture, results []admission.Fragment) ([]admission.Fragment, error) {
			stale, _ := results[0].Document().(map[string]any)
			if stale[keyContextDigest] == controlWitnessDigest {
				return nil, errors.New("test did not change the result's context digest")
			}
			stale[keyContextDigest] = controlWitnessDigest
			result, err := admission.AdmitFragment(f.validator, admission.ParticipantControlStageResult, stale, snapshotLimits())
			return []admission.Fragment{result}, err
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			owner := governedProductionTestOwner(t)
			identity, request, policy, backend := prepareGovernedTestAction(t, owner, "", nil)
			owner.crossing = &disjointCrossingPolicy{governedTestPolicy: policy}
			resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{})
			var supplied atomic.Bool
			resolver.monitorResult = func(results []admission.Fragment) ([]admission.Fragment, error) {
				rows, err := test.output(resolver, results)
				supplied.Store(test.callbackError == (err != nil))
				return rows, err
			}
			close(resolver.release)
			receipt, err := owner.Submit(t.Context(), identity, request)
			if err != nil {
				t.Fatal(err)
			}
			if !supplied.Load() {
				t.Fatal("the optional provider did not return the configured output")
			}
			checkGovernedCut(t, backend, receipt, "", stateSucceeded, 1, 3)
			evaluation := committedGovernedEvaluation(t, owner, controlEligible)
			checkOptionalAdviceFailure(t, evaluation, test.reason, resolver.calls, []string{"fact", "assessment", "rule", "monitor"})
		})
	}
}

func TestRuntimeOptionalProjectionFailurePreservesParentDispatch(t *testing.T) {
	owner := governedProductionTestOwner(t)
	identity, request, policy, backend := prepareGovernedTestAction(t, owner, "", nil)
	owner.crossing = &disjointCrossingPolicy{governedTestPolicy: policy}
	resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{retainMonitorResult: true})
	resolver.beforeProjection = func(request admission.Fragment, id string, predecessors []admission.Fragment) error {
		if id != "monitor" {
			return nil
		}
		if err := resolver.recordExpectedAbsentStage(request, id, predecessors, stateFailed); err != nil {
			return err
		}
		return invalidCommand()
	}
	close(resolver.release)
	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernedCut(t, backend, receipt, "", stateSucceeded, 1, 3)
	evaluation := committedGovernedEvaluation(t, owner, controlEligible)
	checkOptionalAdviceFailure(t, evaluation, controlMissing, resolver.calls, []string{"fact", "assessment", "rule"})
}

func checkOptionalAdviceFailure(t *testing.T, evaluation map[string]any, reason string, calls, wantCalls []string) {
	t.Helper()
	monitor := controlIndexedRows(evaluation["results"], keySlotID)["monitor"]
	loss := controlIndexedRows(evaluation["lost_advice"], keySlotID)["monitor"]
	if !slices.Equal(calls, wantCalls) || monitor[keyStatus] != stateFailed ||
		monitor[keyPayload] != nil || monitor["next_provider_state"] != nil || loss[keyReason] != reason {
		t.Fatalf("incorrect optional failure record or provider calls: calls %v, want %v", calls, wantCalls)
	}
}

func TestRuntimeControlLosesOptionalAdviceWithoutDisplacingMandatoryResults(t *testing.T) {
	owner, _ := emptyOwner(t)
	for _, test := range []struct {
		name, reason string
		mutate       func(*controlStageCut, *controlStageFixture)
	}{
		{"duplicate provider result ID", "malformed", func(_ *controlStageCut, resolver *controlStageFixture) {
			resolver.results["monitor"][keyResultID] = resolver.results["fact"][keyResultID]
		}},
		{"unsatisfied optional result", stateFailed, func(_ *controlStageCut, _ *controlStageFixture) {}},
		{"competing optional writer", "conflict", setupCompetingOptionalWriter},
		{"unavailable optional projection", controlMissing, func(_ *controlStageCut, resolver *controlStageFixture) {
			resolver.withholdProjection = "monitor"
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			stage, resolver, cut := controlStageReference(t, owner, "optional-failure")
			test.mutate(&stage, resolver)
			rows, err := owner.evaluateControlStages(t.Context(), &stage)
			if err != nil {
				t.Fatal(err)
			}
			built, err := buildControlV2(stage, cut, rows, policyPermit)
			if err != nil || built.disposition != controlEligible {
				t.Fatalf("optional stage interfered with required results: %v", err)
			}
			loss := stage.outputs["monitor"].loss
			if loss[keyReason] != test.reason || stage.outputs["monitor"].result["next_provider_state"] != nil ||
				!slices.Contains(resolver.calls, "rule") || stage.outputs["monitor"].result[keyResultID] == stage.outputs["fact"].result[keyResultID] {
				t.Fatalf("optional refusal %v did not preserve the provider cut", loss)
			}
			checkStageEvaluationCommit(t, owner, built, stage, resolver, cut)
		})
	}
}

func setupCompetingOptionalWriter(stage *controlStageCut, resolver *controlStageFixture) {
	const monitor = "monitor"
	result := resolver.results[monitor]
	result[keyStatus], result[keyPayload] = controlResolved, resolver.results["assessment"][keyPayload]
	result["next_provider_state"] = witnessReference("provider-state", "state-tentative", controlWitnessDigest)
	fact, optional := stage.installed.Stages["fact"], stage.installed.Stages[monitor]
	fact.CommitOn, optional.CommitOn = new(evaluationDomain), new(evaluationDomain)
	stage.installed.Stages["fact"], stage.installed.Stages[monitor] = fact, optional
}

func TestRuntimeOptionalControlResultCollisionPreservesCommittedParent(t *testing.T) {
	for _, test := range []struct {
		name                 string
		monitorDeclaredFirst bool
	}{
		{"monitor declared last", false},
		{"monitor declared first", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			owner := governedProductionTestOwner(t)
			identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
			installLiveAdviceFixture(t, owner, liveAdviceOptions{monitorCollides: true, monitorDeclaredFirst: test.monitorDeclaredFirst})
			receipt, err := owner.Submit(t.Context(), identity, request)
			if err != nil {
				t.Fatal(err)
			}
			checkGovernedCut(t, component, receipt, "", stateSucceeded, 1, 3)
			checkCommittedOptionalCollision(t, owner)
		})
	}
}

func checkCommittedOptionalCollision(t *testing.T, owner *runtimeOwner) {
	t.Helper()
	snapshot, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	history, _ := snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	rows := history[governedTestParticipant]
	if len(rows) != 1 {
		t.Fatalf("committed %d evaluation rows, want 1", len(rows))
	}
	row, err := transportObject(rows[0])
	if err != nil {
		t.Fatal(err)
	}
	results := controlIndexedRows(row["results"], keySlotID)
	monitor := results["monitor"]
	loss := controlIndexedRows(row["lost_advice"], keySlotID)["monitor"]
	if controlChild(row, "composition")[keyDisposition] != controlEligible ||
		loss[keyReason] != "malformed" || monitor[keyPayload] != nil || monitor["next_provider_state"] != nil ||
		results["fact"][keyStatus] != controlResolved || len(controlList(row["state_proposals"])) != 0 ||
		len(controlIndexedRows(row["results"], keyResultID)) != len(results) {
		t.Fatal("optional result collision changed the parent outcome, result identities, or provider state")
	}
}
