package control

import (
	"maps"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

func TestRuntimeControlBoundedSupportControlsDispatch(t *testing.T) {
	for _, test := range []struct {
		relation, disposition, state string
		calls                        int
		revision                     int64
	}{
		{"bounded-compatible", controlEligible, stateSucceeded, 1, 3},
		{"insufficient", controlWeakened, stateFailed, 0, 2},
	} {
		t.Run(test.relation, func(t *testing.T) {
			owner := governedProductionTestOwner(t)
			identity, request, policy, backend := prepareGovernedTestAction(t, owner, "", nil)
			owner.crossing = &disjointCrossingPolicy{governedTestPolicy: policy}
			resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{
				retainMonitorResult: true,
				configureStages: func(stage *controlStageCut, _ *controlStageFixture) {
					configureBoundedSupport(stage, test.relation)
				},
			})
			if test.calls == 0 {
				resolver.beforeProjection = resolver.expectUnsupportedRule
			}
			close(resolver.release)
			receipt, err := owner.Submit(t.Context(), identity, request)
			if err != nil {
				t.Fatal(err)
			}
			checkGovernedCut(t, backend, receipt, "", test.state, test.calls, test.revision)
			evaluation := committedGovernedEvaluation(t, owner, test.disposition)
			support := controlIndexedRows(evaluation[keySupport], "obligation_id")["teaching-there"]
			if support["relation"] != test.relation || support["required_strength"] != "bounded" ||
				controlChild(support, "effective_support")["effective_level"] != "bounded" ||
				slices.Contains(resolver.calls, "rule") != (test.calls == 1) {
				t.Fatalf("the retained support did not control rule invocation: calls %v", resolver.calls)
			}
		})
	}
}

func TestRuntimeControlEmptySubsetRequiresCompleteCoverage(t *testing.T) {
	for _, test := range []struct {
		coverage, disposition, state string
		calls                        int
		revision                     int64
	}{
		{"proven-inapplicable", controlEligible, stateSucceeded, 1, 3},
		{"unresolved", policyWithhold, stateFailed, 0, 2},
		{"missing", "", stateFailed, 0, 2},
	} {
		t.Run(test.coverage, func(t *testing.T) {
			owner := governedProductionTestOwner(t)
			identity, request, policy, backend := prepareGovernedTestAction(t, owner, "", nil)
			owner.crossing = &disjointCrossingPolicy{governedTestPolicy: policy}
			resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{
				configureStages: func(stage *controlStageCut, _ *controlStageFixture) {
					configureEmptySubset(stage, test.coverage)
				},
			})
			close(resolver.release)
			receipt, err := owner.Submit(t.Context(), identity, request)
			if err != nil {
				t.Fatal(err)
			}
			checkGovernedCut(t, backend, receipt, "", test.state, test.calls, test.revision)
			if len(resolver.calls) != 0 {
				t.Fatalf("an empty subset invoked a provider: %v", resolver.calls)
			}
			checkEmptySubsetRetention(t, owner, test.coverage, test.disposition)
		})
	}
}

func checkEmptySubsetRetention(t *testing.T, owner *runtimeOwner, coverage, disposition string) {
	t.Helper()
	if disposition == "" {
		requireNoRetainedGovernedEvaluation(t, owner)
		return
	}
	evaluation := committedGovernedEvaluation(t, owner, disposition)
	applicability := controlChild(controlChild(evaluation, keyRequest), "applicability")
	retained := controlIndexedRows(applicability["coverage"], "obligation_id")
	if len(controlList(evaluation["invocations"])) != 0 || len(retained) != 2 ||
		retained["teaching-here"][keyStatus] != coverage || retained["teaching-there"][keyStatus] != coverage {
		t.Fatal("the retained evaluation did not use the exact empty subset")
	}
}

func TestRuntimeControlRefusesMalformedOrStaleCoverageBeforeProviders(t *testing.T) {
	for _, test := range []struct {
		name          string
		validFragment bool
		edit          func(map[string]any)
	}{
		{"duplicate obligation coverage", false, func(request map[string]any) {
			coverage := controlList(controlChild(request, "applicability")["coverage"])
			coverage[1] = coverage[0]
		}},
		{"coverage at an old history head", true, func(request map[string]any) {
			controlChild(request, keyContext)["expected_history_heads"] = []any{witnessReference("history", "stale-head", controlWitnessDigest)}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			owner := governedProductionTestOwner(t)
			identity, request, policy, backend := prepareGovernedTestAction(t, owner, "", nil)
			owner.crossing = &disjointCrossingPolicy{governedTestPolicy: policy}
			resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{retainMonitorResult: true})
			resolver.beforeRequestAdmission = test.edit
			close(resolver.release)
			receipt, err := owner.Submit(t.Context(), identity, request)
			if err != nil {
				t.Fatal(err)
			}
			checkGovernedCut(t, backend, receipt, "", stateFailed, 0, 2)
			if len(resolver.calls) != 0 {
				t.Fatalf("unusable coverage reached providers: %v", resolver.calls)
			}
			if (len(resolver.witness.snapshot.AdmittedRequest) != 0) != test.validFragment {
				t.Fatal("the coverage refusal occurred at the wrong validation boundary")
			}
			requireNoRetainedGovernedEvaluation(t, owner)
		})
	}
}

func requireNoRetainedGovernedEvaluation(t *testing.T, owner *runtimeOwner) {
	t.Helper()
	snapshot, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	history, _ := snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	if len(history[governedTestParticipant]) != 0 {
		t.Fatal("refused coverage left a committed evaluation")
	}
}

func configureEmptySubset(stage *controlStageCut, coverage string) {
	controlChild(stage.document, keyContext)["provider_states"] = []any{}
	applicability := controlChild(stage.document, "applicability")
	applicability["applicable_slot_ids"], applicability["required_slot_ids"] = []any{}, []any{}
	stage.support = nil
	if coverage == "missing" {
		applicability["coverage"] = []any{}
		return
	}
	for _, raw := range controlList(applicability["coverage"]) {
		row, _ := raw.(map[string]any)
		row[keyStatus], row["slot_ids"] = coverage, []any{}
	}
}

func configureBoundedSupport(stage *controlStageCut, relation string) {
	constraint := []any{witnessReference("constraint", "bounded-constraint", controlWitnessDigest)}
	selection := controlChild(stage.document, "selection")
	for _, raw := range slices.Concat(controlList(selection["slots"]), controlList(selection["obligations"])) {
		row, _ := raw.(map[string]any)
		row["required_strength"], row["constraints"] = "bounded", constraint
	}
	for _, raw := range stage.support {
		row, _ := raw.(map[string]any)
		row["required_strength"], row["required_constraints"], row["relation"] = "bounded", constraint, "bounded-compatible"
		if row["obligation_id"] == "teaching-there" {
			row["relation"] = relation
		}
		effective := controlChild(row, "effective_support")
		effective["constraints"], effective["declared_level"], effective["effective_level"] = constraint, "bounded", "bounded"
	}
}

func (f *liveAdviceFixture) expectUnsupportedRule(request admission.Fragment, id string, predecessors []admission.Fragment) error {
	if id != "rule" {
		return nil
	}
	return f.recordExpectedAbsentStage(request, id, predecessors, controlWeakened)
}

func (f *liveAdviceFixture) recordExpectedAbsentStage(request admission.Fragment, id string, predecessors []admission.Fragment, status string) error {
	doc, _ := request.Document().(map[string]any)
	cut := controlChild(doc, keyContext)
	selection := controlChild(doc, "selection")
	slot := controlIndexedRows(selection["slots"], keySlotID)[id]
	dependencies := controlIndexedRows(slot["dependencies"], keySlotID)
	inputs := make([]any, 0, len(predecessors))
	for _, fragment := range predecessors {
		predecessor, _ := fragment.Document().(map[string]any)
		hash, err := commitmentOf(predecessor)
		if err != nil {
			return err
		}
		inputs = append(inputs, map[string]any{keySlotID: predecessor[keySlotID], keyKind: dependencies[controlText(predecessor, keySlotID)][keyKind],
			keyResultID: predecessor[keyResultID], "result_digest": hash})
	}
	instance := controlText(slot, keyInstanceID)
	binding := controlIndexedRows(selection["bindings"], keyInstanceID)[instance]
	bindingDigest, err := commitmentOf(binding)
	if err != nil {
		return err
	}
	callID, err := commitmentOf([]any{controlChild(cut, "crossing")[keyReference], cut["attempt"], id})
	if err != nil {
		return err
	}
	state := controlIndexedRows(cut["provider_states"], keyInstanceID)[instance]
	call := map[string]any{keyInvocationID: "stage:" + callID, keyInstanceID: instance, "requested_slot_ids": []any{id},
		keyBindingDigest: bindingDigest, keyContextDigest: controlChild(doc, "applicability")[keyContextDigest],
		"state_input": map[string]any{"scope": binding["state_scope"], "state": state["state"], "source": controlCommitted,
			"predecessor_invocation_id": nil}, "projection": f.projection.Document(),
		"predecessor_inputs": inputs}
	result, err := controlAbsentStage(call, id, binding, status)
	if err != nil {
		return err
	}
	f.mu.Lock()
	f.resolvedRows[id] = marshalControlWitness(result)
	f.mu.Unlock()
	return nil
}

func TestRuntimeControlStageDoesNotCallAProviderAfterSupportHasLapsed(t *testing.T) {
	owner, _ := emptyOwner(t)
	for _, test := range []struct {
		name, relation, status, level, want string
		modifyEvidence                      bool
	}{
		{"expired support", "unsupported", "stale", "unsupported", "stale", false},
		{"no installed support", "unsupported", "unsupported", "unsupported", "unsupported", false},
		{"declared support weakened", "unsupported", "weakened", "unsupported", "weakened", false},
		{"unsupported effective level", "unsupported", "resolved", "unsupported", "unsupported", false},
		{"resolved incompatible support", "unsupported", "resolved", "exact", "weakened", false},
		{"unresolved evidence", "unsupported", "failed", "exact", "failed", false},
		{"exact support omits evidence", "exact", "resolved", "exact", "weakened", true},
		{"exact support carries evidence", "exact", "resolved", "exact", "resolved", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			stage, fixture, _ := controlReferenceStages(t, owner)
			support, _ := stage.support[0].(map[string]any)
			support["relation"] = test.relation
			effective := controlChild(support, "effective_support")
			effective[keyStatus], effective["effective_level"] = test.status, test.level
			admitStageSupportPromise(t, &stage, support, effective, test.modifyEvidence)
			rows, err := owner.evaluateControlStages(t.Context(), &stage)
			if err != nil || len(rows) == 0 || rows[0].result[keyStatus] != test.want {
				t.Fatalf("stage resolved with wrong support status, want %s: %v", test.want, err)
			}
			if slices.Contains(fixture.calls, "fact") != (test.want == "resolved") {
				t.Fatalf("provider invocation did not follow effective support, calls %v", fixture.calls)
			}
		})
	}
}

func admitStageSupportPromise(t *testing.T, stage *controlStageCut, support, effective map[string]any, omitEvidence bool) {
	t.Helper()
	promised := maps.Clone(effective)
	obligations := controlIndexedRows(controlChild(stage.document, "selection")["obligations"], "obligation_id")
	id := controlText(support, "obligation_id")
	if obligations[id] == nil {
		t.Fatal("fixture didn't supply the support obligation")
	}
	obligations[id]["admitted_support"] = []any{promised}
	if omitEvidence {
		effective["evidence"] = []any{witnessReference("evidence", "unrelated-evidence", controlWitnessDigest)}
	}
}
