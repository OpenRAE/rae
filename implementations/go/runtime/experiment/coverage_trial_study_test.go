package experiment

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestTrialStudyRejectsReservedRuntimeMembershipKeys(t *testing.T) {
	ref := scienceReference(t)
	c, _ := scienceRuntime(t, ref)
	reader, _ := scienceReader(t, ref)
	id := c.slotSnapshot()[0].entry.RunID
	metadata := recordMetadataFixture(t, ref.Case.Metadata)
	bundle, err := c.Records(t.Context(), c.options.Identity, RecordOptions{
		Metadata: map[string]RunMetadata{id: metadata}, Evidence: reader,
	})
	if err != nil || len(bundle.Runs) != 1 || len(bundle.EligibleRunIDs) != 1 {
		t.Fatalf("eligible study input fixture unavailable: %v", err)
	}

	runtimeKey := "runtime:" + id
	run := bundle.Runs[0]
	accounting := run
	if err := accounting.RunVersion.UnmarshalJSON([]byte(`"2"`)); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, key string
		run       binding.ExperimentRunV1
	}{
		{name: "evaluation key", key: runtimeKey, run: run},
		{name: "accounting key", key: runtimeKey + ":accounting", run: accounting},
	} {
		t.Run(test.name, func(t *testing.T) {
			members := map[string]any{test.key: map[string]any{"role": "other"}}
			bundle.Runs = []binding.ExperimentRunV1{test.run}
			if err := addStudyRun(members, bundle, 0); err == nil || len(members) != 1 ||
				text(members[test.key], "role") != "other" {
				t.Fatal("scientific membership displaced authored content or was partially applied")
			}
		})
	}
}

func TestTrialStudyCleanupLookupRequiresOneImmutablePlan(t *testing.T) {
	const ref = "cleanup-selected"
	original := map[string]any{"cleanup_plan_id": ref, "clean_state": map[string]any{"mode": "declared-reusable"}}
	conflict := map[string]any{"cleanup_plan_id": ref, "clean_state": map[string]any{"mode": "fresh-range-required"}}
	plan := func(cleanup any) any {
		return map[string]any{"cleanup_plans": map[string]any{ref: cleanup}}
	}

	want, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := studyCleanupPlan([]any{plan(original), plan(original)}, ref)
	if err != nil || !same(json.RawMessage(raw), json.RawMessage(want)) {
		t.Fatal("identical retained cleanup changed authority", err)
	}
	for _, plans := range [][]any{{plan(original), plan(conflict)}, {map[string]any{}}} {
		if raw, err = studyCleanupPlan(plans, ref); err == nil || raw != nil {
			t.Fatal("study chose a conflicting or absent cleanup plan")
		}
	}
}
