package comparison

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestEvidenceRelationChangesReachBothCurrentProjections(t *testing.T) {
	t.Parallel()
	relation := func(kind string) map[string]any {
		return map[string]any{"evidence_requirement_relations": []any{map[string]any{"relation_id": "r", "relation_kind": kind, "scope": "task", "refinement_dimensions": []any{}}}}
	}
	for _, kind := range []string{kindTask, kindRun, kindStudy} {
		for revision, changed := range map[string]bool{"1": false, "2": true} {
			before, after := relation("refine"), relation("extend")
			if got := !cmp.Equal(documentSemantics(kind, before, revision), documentSemantics(kind, after, revision)); got != changed {
				t.Errorf("%s revision %s semantic change = %t; want %t", kind, revision, got, changed)
			}
			if got := !cmp.Equal(documentStructure(kind, before, nil, revision), documentStructure(kind, after, nil, revision)); got != changed {
				t.Errorf("%s revision %s structural change = %t; want %t", kind, revision, got, changed)
			}
		}
	}
}
