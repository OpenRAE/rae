package authoring

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

func TestEditorCompletesTheFieldsOfASection(t *testing.T) {
	editor := trialEditor(t)
	for _, pointer := range [][]string{{nodesSection}, {nodesSection, "web", "unknown"}} {
		context, items := editor.Complete(pointer)
		if context != "section:"+nodesSection || len(items) == 0 {
			t.Fatalf("Complete(%v) = %s with %d items", pointer, context, len(items))
		}
		for _, item := range items {
			if item.Kind != "field" || item.InsertText != item.Label+": " {
				t.Fatalf("Complete(%v) item = %+v", pointer, item)
			}
		}
	}
}

func TestMixedMigrationComparesScopesAsSets(t *testing.T) {
	if !equalStringSet([]string{"b", "a", "a"}, []string{"a", "b"}) {
		t.Fatal("equal sets differ")
	}
	if equalStringSet([]string{"a"}, []string{"a", "b"}) {
		t.Fatal("different sets are equal")
	}
}

func TestVariationProbesTreatOnlyInvalidInputAsARefusal(t *testing.T) {
	if admitted, err := probeRefusal(fault.New(fault.InvalidInput, "test", nil)); admitted || err != nil {
		t.Fatalf("invalid input = %v, %v", admitted, err)
	}
	failure := fault.New(fault.Operational, "test", nil)
	if admitted, err := probeRefusal(failure); admitted || !errors.Is(err, failure) {
		t.Fatalf("an operational failure = %v, %v", admitted, err)
	}
}

func TestInstantiationNamesThePythonTypeOfEachValue(t *testing.T) {
	for value, want := range map[any]string{"text": "str", true: "bool", json.Number("1"): "int", json.Number("1.5"): termFloat, 2.5: termFloat, nil: "NoneType"} {
		if got := pythonType(value); got != want {
			t.Fatalf("pythonType(%v) = %s, want %s", value, got, want)
		}
	}
	if pythonType([]any{}) != "list" || pythonType(map[string]any{}) != "dict" {
		t.Fatal("collections have the wrong type")
	}
}

func TestVariationCollectionSlotsNameTheirOwnerAndMemberSections(t *testing.T) {
	for _, slot := range []string{"nodes.features", "nodes.conditions", "nodes.injects", "events.assertions", "events.injects", "stories.scripts", "agents.starting_accounts", "agents.starting_assertions", "objectives.targets", "objectives.depends_on"} {
		if owner, member := variationCollectionSlot(slot); owner == "" || member == "" {
			t.Fatalf("slot %s has no sections", slot)
		}
	}
	if owner, member := variationCollectionSlot("nodes.other"); owner != "" || member != "" {
		t.Fatal("an unknown slot has sections")
	}
}

func TestInstantiationNumbersBecomeJSONNumbers(t *testing.T) {
	for value, want := range map[any]any{3: json.Number("3"), int64(4): json.Number("4"), uint64(5): json.Number("5"), "x": "x"} {
		if got := instantiationNumber(value); got != want {
			t.Fatalf("instantiationNumber(%v) = %v, want %v", value, got, want)
		}
	}
}

func TestVariationTimingSlotsNameTheirSectionTypeAndUnit(t *testing.T) {
	for _, slot := range []string{"conditions.interval", "scripts.start_time", "scripts.speed", "stories.speed"} {
		if section, kind, unit := variationTimingSlot(slot); section == "" || kind == "" || unit == "" {
			t.Fatalf("slot %s is incomplete", slot)
		}
	}
	if section, _, _ := variationTimingSlot("stories.other"); section != "" {
		t.Fatal("an unknown timing slot has a section")
	}
}

func TestSafeStateOmitsOnlyANullExpectation(t *testing.T) {
	absent := map[string]any{"predicate": map[string]any{"expected_from": nil, "kind": "equals"}}
	omitAbsentExpectation(absent)
	if _, present := object(absent["predicate"])["expected_from"]; present {
		t.Fatal("a null expectation was kept")
	}
	given := map[string]any{"predicate": map[string]any{"expected_from": "baseline"}}
	omitAbsentExpectation(given)
	if object(given["predicate"])["expected_from"] != "baseline" {
		t.Fatal("a given expectation was removed")
	}
}

func TestExtraNumericProbeStepsPastTheActualValue(t *testing.T) {
	if probe := extraNumericProbe("41"); len(probe) != 1 || probe[0] != json.Number("42") {
		t.Fatalf("integer probe = %v", probe)
	}
	if probe := extraNumericProbe("1.5"); len(probe) != 1 || probe[0] != 2.5 {
		t.Fatalf("decimal probe = %v", probe)
	}
	if probe := extraNumericProbe("1e999"); probe != nil {
		t.Fatalf("an overflowing probe = %v", probe)
	}
	if probe := extraNumericProbe("x"); probe != nil {
		t.Fatalf("a text probe = %v", probe)
	}
}
