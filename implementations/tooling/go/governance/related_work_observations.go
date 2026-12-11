package governance

import (
	"cmp"
	"maps"
	"math/big"
	"slices"
)

func (b *relatedWorkBundle) validateObservations(rows []any) {
	const fields = "system_id axis_id applicability score measure extraction_method rationale evidence_refs confidence limitations review_status"
	b.scores = map[relatedWorkPair]*big.Int{}
	for i, raw := range rows {
		label := relatedWorkIndex(researchObservationsField, i)
		if !b.shape(raw, fields, relatedWorkSnapshot, "observation-shape", label) {
			continue
		}
		row := object(raw)
		key := relatedWorkPair{scientificString(row, "system_id"), scientificString(row, "axis_id")}
		if !b.systems[key.first] || !b.axes[key.second] {
			b.add(relatedWorkSnapshot, "observation-reference", label+": unknown system or axis")
			continue
		}
		if _, exists := b.scores[key]; exists {
			b.add(relatedWorkSnapshot, "observations-rectangular", "duplicate observation "+sdlCatalogTuple([]string{key.first, key.second}))
			continue
		}
		b.scores[key] = b.validateScore(label, row)
		b.observationText(row, label, "observation", "scoring")
		classes := b.observationRefs(row.get("evidence_refs"), key.first, label, "observation-evidence")
		if key.first == relatedWorkRAES && (key.second == "concrete-syntax-soundness" || key.second == "implementation-maturity") && !classes["executable"] {
			b.add(relatedWorkSnapshot, "raes-executable-evidence", label+": RAES delivery claims require executable evidence")
		}
	}
	expected := relatedWorkMatrix(b.systems, b.axes)
	actual := map[relatedWorkPair]bool{}
	for key := range b.scores {
		actual[key] = true
	}
	if missing, extra := relatedWorkPairDifference(expected, actual), relatedWorkPairDifference(actual, expected); len(missing)+len(extra) > 0 {
		message := "observations must cover every system × axis cell; missing=" + pythonRepr(missing) + ", unexpected=" + pythonRepr(extra)
		b.add(relatedWorkSnapshot, "observations-rectangular", message)
	}
}

func (b *relatedWorkBundle) validateScore(label string, row *mapping) *big.Int {
	const rule = "observation-score"
	score, _ := pythonInteger(row.get("score"), true)
	levels := []string{"absent", "limited", "substantial", "strong"}
	switch row.get("applicability") {
	case "out-of-scope":
		if row.get("score") != nil || row.get("measure") != "not-applicable" {
			b.add(relatedWorkSnapshot, rule, label+": out-of-scope cells require null score and not-applicable measure")
		}
	case "applicable":
		if score == nil || !score.IsInt64() || score.Sign() < 0 || score.Int64() >= int64(len(levels)) || row.get("measure") != levels[score.Int64()] {
			b.add(relatedWorkSnapshot, rule, label+": applicable cells require a 0..3 score and matching measure")
		}
	default:
		b.add(relatedWorkSnapshot, rule, label+": invalid applicability")
	}
	return score
}

func (b *relatedWorkBundle) observationText(row *mapping, label, kind, rationale string) {
	if !researchBoundedText(row.get("rationale"), 4000) {
		b.add(relatedWorkSnapshot, kind+"-rationale", label+": a bounded reproducible "+rationale+" rationale is required")
	}
	if !researchBoundedTexts(row.get("limitations")) {
		b.add(relatedWorkSnapshot, kind+"-limitations", label+": at least one bounded limitation is required")
	}
}

func (b *relatedWorkBundle) observationRefs(value any, system, label, rule string) map[string]bool {
	refs, _ := value.([]any)
	classes := map[string]bool{}
	if len(refs) == 0 {
		b.add(relatedWorkSnapshot, rule, label+": at least one primary-source reference is required")
	}
	for i, raw := range refs {
		ref := object(raw)
		source := b.sourceByID[scientificString(ref, "source_id")]
		if source != nil {
			classes[scientificString(source, "evidence_class")] = true
		}
		if !b.shape(raw, "source_id locator", relatedWorkSnapshot, rule, relatedWorkIndex(label+".evidence_refs", i)) {
			continue
		}
		switch {
		case source == nil || source.get("primary") != true:
			b.add(relatedWorkSnapshot, rule, label+": unknown or non-primary source "+pythonRepr(ref.get("source_id")))
		case source.get("system_id") != system:
			b.add(relatedWorkSnapshot, rule, label+": source "+pythonRepr(ref.get("source_id"))+" belongs to another system")
		}
		if !researchBoundedText(ref.get("locator"), 500) {
			b.add(relatedWorkSnapshot, rule, label+": evidence locator must be bounded and exact")
		}
	}
	return classes
}

func (b *relatedWorkBundle) validateTasks(rows []any) {
	const fields = "system_id case_id applicability outcome method rationale evidence_refs limitations"
	actual := map[relatedWorkPair]bool{}
	for i, raw := range rows {
		label := relatedWorkIndex("task_observations", i)
		if !b.shape(raw, fields, relatedWorkSnapshot, "task-observation-shape", label) {
			continue
		}
		row := object(raw)
		key := relatedWorkPair{scientificString(row, "system_id"), scientificString(row, "case_id")}
		if !b.systems[key.first] || !b.cases[key.second] || actual[key] {
			message := label + ": unknown or duplicate system/case pair " + sdlCatalogTuple([]string{key.first, key.second})
			b.add(relatedWorkSnapshot, "task-observations-rectangular", message)
			continue
		}
		actual[key] = true
		b.validateTaskFields(row, label)
		b.observationText(row, label, "task-observation", "case")
		b.observationRefs(row.get("evidence_refs"), key.first, label, "task-observation-evidence")
	}
	expected := relatedWorkMatrix(b.systems, b.cases)
	if missing := relatedWorkPairDifference(expected, actual); len(missing) > 0 {
		b.add(relatedWorkSnapshot, "task-observations-rectangular", "task observations must cover every system × case pair; missing="+pythonRepr(missing))
	}
}

func (b *relatedWorkBundle) validateTaskFields(row *mapping, label string) {
	choices := []struct {
		field  string
		values []string
	}{
		{"applicability", []string{"applicable", "out-of-scope"}},
		{"outcome", []string{"supported", researchPartial, researchUnsupported, "not-applicable", "not-evaluated"}},
		{"method", []string{"repository-execution", "source-walkthrough"}},
	}
	for _, choice := range choices {
		if !slices.Contains(choice.values, scientificString(row, choice.field)) {
			b.add(relatedWorkSnapshot, "task-observation-outcome", label+": invalid "+choice.field)
		}
	}
}

func relatedWorkMatrix(left, right map[string]bool) map[relatedWorkPair]bool {
	result := make(map[relatedWorkPair]bool, len(left)*len(right))
	for first := range left {
		for second := range right {
			result[relatedWorkPair{first, second}] = true
		}
	}
	return result
}

func relatedWorkPairDifference(left, right map[relatedWorkPair]bool) []any {
	pairs := slices.SortedFunc(maps.Keys(left), func(a, b relatedWorkPair) int {
		return cmp.Or(cmp.Compare(a.first, b.first), cmp.Compare(a.second, b.second))
	})
	result := []any{}
	for _, pair := range pairs {
		if !right[pair] {
			result = append(result, yamlTuple{pair.first, pair.second})
			if len(result) == 10 {
				break
			}
		}
	}
	return result
}
