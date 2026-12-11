package control

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

type untrustedControlStageResults struct {
	fixture *controlStageFixture
	mode    string
}

func (p untrustedControlStageResults) ResolveStage(ctx context.Context, invocation admission.Fragment) ([]admission.Fragment, error) {
	switch p.mode {
	case controlMissing:
		return nil, nil
	case "wrong profile":
		return []admission.Fragment{p.fixture.projection}, nil
	default:
		results, err := p.fixture.ResolveStage(ctx, invocation)
		if p.mode == "duplicate" && len(results) == 1 {
			results = append(results, results[0])
		}
		if err == nil && p.mode == "different context" && len(results) == 1 {
			row, _ := results[0].Document().(map[string]any)
			row[keyContextDigest] = controlWitnessDigest
			foreign, admitErr := admission.AdmitFragment(p.fixture.validator, admission.ParticipantControlStageResult, row, snapshotLimits())
			return []admission.Fragment{foreign}, admitErr
		}
		return results, err
	}
}

func TestRuntimeControlStageOnlyAcceptsItsSingleBoundResult(t *testing.T) {
	owner, _ := emptyOwner(t)
	for _, test := range []struct {
		mode, want string
	}{
		{controlMissing, controlMissing},
		{"wrong profile", stateFailed},
		{"duplicate", stateFailed},
		{"different context", stateFailed},
	} {
		t.Run(test.mode, func(t *testing.T) {
			stage, resolver, cut := controlReferenceStages(t, owner)
			stage.installed.ProvidersV2["influence"] = untrustedControlStageResults{resolver, test.mode}
			results, err := owner.evaluateControlStages(t.Context(), &stage)
			if err != nil {
				t.Fatal(err)
			}
			if stage.outputs["fact"].result[keyStatus] != test.want || stage.outputs["rule"].result[keyStatus] != controlMissing {
				t.Fatal("foreign result authorized a dependent stage")
			}
			built, err := buildControlV2(stage, cut, results, policyPermit)
			if err != nil || built.disposition == controlEligible {
				t.Fatalf("invalid result was eligible after composition: %v", err)
			}
		})
	}
}

func TestRuntimeControlRequiredStagesRefuseStaleOutputAndInsufficientSupport(t *testing.T) {
	for _, test := range []requiredStageRefusal{
		{"stale assessment", stateFailed, controlResolved, controlMissing, []string{"fact", "assessment"}},
		{"insufficient support", controlWeakened, controlWeakened, controlWeakened, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			checkRequiredStageRefusal(t, test)
		})
	}
}

type requiredStageRefusal struct {
	name, disposition, fact, rule string
	wantCalls                     []string
}

func checkRequiredStageRefusal(t *testing.T, test requiredStageRefusal) {
	t.Helper()
	owner := governedProductionTestOwner(t)
	identity, request, policy, component := prepareGovernedTestAction(t, owner, "", nil)
	owner.crossing = &disjointCrossingPolicy{governedTestPolicy: policy}
	fixture := installLiveAdviceFixture(t, owner, liveAdviceOptions{configureStages: test.configure})
	provider := &staleAssessmentProvider{fixture: fixture}
	if test.disposition == stateFailed {
		owner.participantControl.input.ProvidersV2["other"] = provider
	}
	fixture.beforeProjection = func(request admission.Fragment, slot string, predecessors []admission.Fragment) error {
		if test.disposition == controlWeakened {
			return fixture.recordExpectedAbsentStage(request, slot, predecessors, controlWeakened)
		}
		if slot == "rule" {
			return fixture.recordExpectedAbsentStage(request, slot, predecessors, controlMissing)
		}
		return nil
	}
	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernedCut(t, component, receipt, "", stateFailed, 0, 2)
	evaluation := committedGovernedEvaluation(t, owner, test.disposition)
	results := controlIndexedRows(evaluation["results"], keySlotID)
	if !slices.Equal(fixture.calls, test.wantCalls) || provider.returned.Load() != (test.disposition == stateFailed) ||
		results["fact"][keyStatus] != test.fact || results["rule"][keyStatus] != test.rule ||
		results["assessment"][keyStatus] != test.disposition || results["assessment"][keyPayload] != nil {
		t.Fatalf("required assessment or dependent calls differed from the retained refusal: %v", fixture.calls)
	}
}

func (test requiredStageRefusal) configure(stage *controlStageCut, _ *controlStageFixture) {
	retainRequiredStages(stage)
	if test.disposition == controlWeakened {
		for _, raw := range stage.support {
			row, _ := raw.(map[string]any)
			row["relation"] = "insufficient"
		}
	}
}

func retainRequiredStages(stage *controlStageCut) {
	selection := controlChild(stage.document, "selection")
	selection["slots"] = slices.DeleteFunc(controlList(selection["slots"]), func(item any) bool {
		row, _ := item.(map[string]any)
		return row[keySlotID] == "monitor"
	})
	applicability := controlChild(stage.document, "applicability")
	applicability["applicable_slot_ids"] = controlList(applicability["required_slot_ids"])
	delete(stage.installed.Stages, "monitor")
}

type staleAssessmentProvider struct {
	fixture  *liveAdviceFixture
	returned atomic.Bool
}

func (p *staleAssessmentProvider) ResolveStage(ctx context.Context, invocation admission.Fragment) ([]admission.Fragment, error) {
	results, err := p.fixture.ResolveStage(ctx, invocation)
	if err != nil {
		return nil, err
	}
	result, _ := results[0].Document().(map[string]any)
	result["invocation_digest"] = controlWitnessDigest
	stale, err := admission.AdmitFragment(p.fixture.validator, admission.ParticipantControlStageResult, result, snapshotLimits())
	if err != nil {
		return nil, err
	}
	call, _ := invocation.Document().(map[string]any)
	bindings := controlIndexedRows(controlChild(p.fixture.request, "selection")["bindings"], keyInstanceID)
	expected, err := controlAbsentStage(call, "assessment", bindings["other"], stateFailed)
	if err != nil {
		return nil, err
	}
	p.fixture.mu.Lock()
	p.fixture.resolvedRows["assessment"] = marshalControlWitness(expected)
	p.fixture.mu.Unlock()
	p.returned.Store(true)
	return []admission.Fragment{stale}, nil
}
