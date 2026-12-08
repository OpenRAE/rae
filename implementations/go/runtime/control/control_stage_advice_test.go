package control

import (
	"slices"
	"testing"
)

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
