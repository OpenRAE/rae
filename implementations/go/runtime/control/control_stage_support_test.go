package control

import (
	"maps"
	"slices"
	"testing"
)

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
