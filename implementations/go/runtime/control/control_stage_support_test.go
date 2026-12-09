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
	if len(predecessors) != 1 {
		return invalidCommand()
	}
	predecessor, _ := predecessors[0].Document().(map[string]any)
	predecessorDigest, err := commitmentOf(predecessor)
	if err != nil {
		return err
	}
	doc, _ := request.Document().(map[string]any)
	cut := controlChild(doc, keyContext)
	binding := controlIndexedRows(controlChild(doc, "selection")["bindings"], keyInstanceID)["influence"]
	bindingDigest, err := commitmentOf(binding)
	if err != nil {
		return err
	}
	callID, err := commitmentOf([]any{controlChild(cut, "crossing")[keyReference], cut["attempt"], id})
	if err != nil {
		return err
	}
	state := controlIndexedRows(cut["provider_states"], keyInstanceID)["influence"]
	call := map[string]any{keyInvocationID: "stage:" + callID, keyInstanceID: "influence", "requested_slot_ids": []any{id},
		keyBindingDigest: bindingDigest, keyContextDigest: controlChild(doc, "applicability")[keyContextDigest],
		"state_input": map[string]any{"scope": binding["state_scope"], "state": state["state"], "source": controlCommitted,
			"predecessor_invocation_id": nil}, "projection": f.projection.Document(),
		"predecessor_inputs": []any{map[string]any{keySlotID: "assessment", keyKind: "advisory", keyResultID: predecessor[keyResultID], "result_digest": predecessorDigest}}}
	result, err := controlAbsentStage(call, id, binding, controlWeakened)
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
