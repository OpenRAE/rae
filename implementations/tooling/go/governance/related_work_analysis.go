package governance

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"math/big"
	"slices"
)

const (
	relatedWorkWeightShapeRule = "weight-shape"
	relatedWorkParetoShapeRule = "pareto-shape"
	relatedWorkAnalysisFields  = "analysis_id protocol_revision snapshot_id generated_at score_method pareto_groups weight_profiles sensitivity claims"
)

func (b *relatedWorkBundle) validateAnalysis() {
	if !b.shape(b.analysis, relatedWorkAnalysisFields, relatedWorkAnalysis, dslAnalysisShapeRule, researchAnalysisField) {
		return
	}
	if !relatedWorkEqual(b.analysis.get("protocol_revision"), b.protocol.get("revision")) ||
		!relatedWorkEqual(b.analysis.get("snapshot_id"), b.snapshot.get("snapshot_id")) {
		b.add(relatedWorkAnalysis, "analysis-join", "analysis does not identify the loaded protocol and snapshot")
	}
	b.validatePareto()
	winners := b.validateWeights()
	b.validateClaims(winners)
}

func (b *relatedWorkBundle) validatePareto() {
	rows := b.list(b.analysis.get("pareto_groups"), 32, relatedWorkAnalysis, relatedWorkParetoShapeRule, "pareto_groups")
	for index, raw := range rows {
		label := relatedWorkIndex("pareto_groups", index)
		if !b.shape(raw, "group_id scope_stratum system_ids axis_ids frontier_system_ids", relatedWorkAnalysis, relatedWorkParetoShapeRule, label) {
			continue
		}
		b.validateParetoRow(object(raw), label)
	}
}

func (b *relatedWorkBundle) validateParetoRow(group *mapping, label string) {
	systems, systemsOK := stringList(group.get("system_ids"), false)
	axes, axesOK := stringList(group.get("axis_ids"), false)
	if !systemsOK || !axesOK {
		b.add(relatedWorkAnalysis, relatedWorkParetoShapeRule, label+": ids must be lists")
		return
	}
	if slices.ContainsFunc(systems, func(id string) bool { return b.systemByID[id] == nil }) ||
		slices.ContainsFunc(axes, func(id string) bool { return !b.axes[id] }) {
		b.add(relatedWorkAnalysis, relatedWorkParetoShapeRule, label+": unknown system or axis")
		return
	}
	if slices.ContainsFunc(systems, func(id string) bool {
		return !relatedWorkEqual(b.systemByID[id].get("scope_stratum"), group.get("scope_stratum"))
	}) {
		b.add(relatedWorkAnalysis, "pareto-scope", label+": mixed scope strata")
	}
	for _, system := range systems {
		for _, axis := range axes {
			if b.scores[relatedWorkPair{system, axis}] == nil {
				b.add(relatedWorkAnalysis, "pareto-scope", label+": includes out-of-scope cells")
				return
			}
		}
	}
	frontier := b.frontier(systems, axes)
	if !relatedWorkMatches(group.get("frontier_system_ids"), frontier) {
		b.add(relatedWorkAnalysis, "pareto-drift", label+": recorded frontier does not match "+pythonRepr(frontier))
	}
}

func (b *relatedWorkBundle) frontier(systems, axes []string) []string {
	frontier := []string{}
	for _, candidate := range systems {
		if !slices.ContainsFunc(systems, func(challenger string) bool { return b.dominates(challenger, candidate, axes) }) {
			frontier = append(frontier, candidate)
		}
	}
	slices.Sort(frontier)
	return frontier
}

func (b *relatedWorkBundle) dominates(challenger, candidate string, axes []string) bool {
	strict := false
	for _, axis := range axes {
		left, right := b.scores[relatedWorkPair{challenger, axis}], b.scores[relatedWorkPair{candidate, axis}]
		order := left.Cmp(right)
		if order < 0 {
			return false
		}
		strict = strict || order > 0
	}
	return strict
}

func (b *relatedWorkBundle) validateWeights() map[string]string {
	profiles := b.list(b.analysis.get("weight_profiles"), 64, relatedWorkAnalysis, relatedWorkWeightShapeRule, "weight_profiles")
	ids, winners := []string{}, map[string]string{}
	allWinners := map[string]bool{}
	for i, raw := range profiles {
		label := relatedWorkIndex("weight_profiles", i)
		if !b.shape(raw, "profile_id scope_stratum weights totals ranking", relatedWorkAnalysis, relatedWorkWeightShapeRule, label) {
			continue
		}
		profile := object(raw)
		id := scientificString(profile, "profile_id")
		ids = append(ids, id)
		if winner := b.validateWeightRow(profile, label); winner != "" {
			winners[id] = winner
			allWinners[winner] = true
		}
	}
	set := slices.Sorted(maps.Keys(allWinners))
	if set == nil {
		set = []string{}
	}
	sensitivity := object(b.analysis.get("sensitivity"))
	if b.shape(b.analysis.get("sensitivity"), "profile_ids ranking_reversal_observed winning_systems disclosure", relatedWorkAnalysis, "sensitivity-shape", "sensitivity") &&
		(!relatedWorkMatches(sensitivity.get("profile_ids"), ids) || !relatedWorkMatches(sensitivity.get("winning_systems"), set) ||
			sensitivity.get("ranking_reversal_observed") != (len(set) > 1)) {
		b.add(relatedWorkAnalysis, "sensitivity-drift", "sensitivity record hides or misstates recomputed profile reversals")
	}
	return winners
}

func (b *relatedWorkBundle) validateWeightRow(profile *mapping, label string) string {
	rawWeights := object(profile.get("weights"))
	weights := map[string]*big.Int{}
	anyPositive := false
	for _, axis := range sortedMappingKeys(rawWeights) {
		weight, ok := pythonInteger(rawWeights.get(axis), true)
		if ok && weight.Sign() >= 0 && weight.Cmp(big.NewInt(10)) <= 0 {
			weights[axis] = weight
			anyPositive = anyPositive || weight.Sign() > 0
		}
	}
	if rawWeights.size() != len(weights) || len(sdlCatalogSymmetric(sdlCatalogMapKeys(weights), b.axes)) != 0 {
		b.add(relatedWorkAnalysis, relatedWorkWeightShapeRule, label+": weights must cover all axes with bounded non-negative integers")
		return ""
	}
	if !anyPositive {
		b.add(relatedWorkAnalysis, relatedWorkWeightShapeRule, label+": at least one weight is required")
		return ""
	}
	totals := b.weightedTotals(weights, profile.get("scope_stratum"))
	ranking := slices.SortedFunc(maps.Keys(totals), func(a, c string) int {
		return cmp.Or(totals[c].Cmp(totals[a]), cmp.Compare(a, c))
	})
	if ranking == nil {
		ranking = []string{}
	}
	if !relatedWorkMatches(profile.get("totals"), totals) || !relatedWorkMatches(profile.get("ranking"), ranking) {
		b.add(relatedWorkAnalysis, "weight-drift", label+": totals/ranking do not match recomputation")
	}
	if len(ranking) == 0 {
		return ""
	}
	return ranking[0]
}

func (b *relatedWorkBundle) weightedTotals(weights map[string]*big.Int, stratum any) map[string]*big.Int {
	totals := map[string]*big.Int{}
	for id, system := range b.systemByID {
		if !relatedWorkEqual(system.get("scope_stratum"), stratum) {
			continue
		}
		total := new(big.Int)
		for axis, weight := range weights {
			if score := b.scores[relatedWorkPair{id, axis}]; score != nil {
				total.Add(total, new(big.Int).Mul(score, weight))
			}
		}
		totals[id] = total
	}
	return totals
}

func relatedWorkMatches(actual, expected any) bool {
	raw, err := json.Marshal(expected)
	if err != nil {
		return false
	}
	decoded, err := decodeJSON(raw, 0, false)
	return err == nil && relatedWorkEqual(actual, decoded)
}

func relatedWorkEqual(left, right any) bool {
	leftJSON, leftErr := publicationJSON(left)
	rightJSON, rightErr := publicationJSON(right)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}
