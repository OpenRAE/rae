package control

import (
	"context"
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
