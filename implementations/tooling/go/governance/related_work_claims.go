package governance

import (
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/cases"
)

const (
	relatedWorkOCRSDL         = "ocr-sdl"
	relatedWorkCACAOV2        = "cacao-v2"
	relatedWorkCybORG         = "cyborg"
	relatedWorkClaimShapeRule = "claim-shape"
)

const (
	relatedWorkNoWinner    = "no-overall-winner"
	relatedWorkBreadth     = "scope-qualified-breadth"
	relatedWorkMaturity    = "maturity-governance"
	relatedWorkSensitivity = "sensitivity"
	relatedWorkBreadthAxis = "expressive-breadth"
	relatedWorkScenario    = "scenario-authoring"
)

type relatedWorkClaim struct {
	facts         map[string]any
	systems, axes map[string]bool
	statement     string
}

func (b *relatedWorkBundle) validateClaims(winners map[string]string) {
	rows := b.list(b.analysis.get("claims"), 64, relatedWorkAnalysis, relatedWorkClaimShapeRule, "claims")
	expected := b.expectedClaims(winners)
	kinds, ids := map[string]bool{}, map[string]bool{}
	for i, raw := range rows {
		label := relatedWorkIndex("claims", i)
		if !b.shape(raw, "claim_id kind statement system_ids axis_ids evidence_status threats_to_validity falsification derivation", relatedWorkAnalysis, relatedWorkClaimShapeRule, label) {
			continue
		}
		row := object(raw)
		id := scientificString(row, "claim_id")
		if !researchHasID(id) || ids[id] {
			b.add(relatedWorkAnalysis, relatedWorkClaimShapeRule, label+": claim_id must be unique and use the closed id grammar")
		} else {
			ids[id] = true
		}
		kind := scientificString(row, researchKindField)
		derivation, exists := expected[kind]
		if !exists {
			b.add(relatedWorkAnalysis, relatedWorkClaimShapeRule, label+": unknown claim kind "+pythonRepr(row.get(researchKindField)))
			continue
		}
		kinds[kind] = true
		statement, typed := row.get("statement").(string)
		if !typed {
			b.add(relatedWorkAnalysis, relatedWorkClaimShapeRule, label+": statement must be text")
			continue
		}
		b.validateClaimEvidence(row, label)
		b.compareClaim(row, label, statement, derivation)
	}
	if len(sdlCatalogDifference(sdlCatalogMapKeys(expected), kinds)) > 0 {
		message := "claims must distinguish " + pythonRepr(slices.Sorted(maps.Keys(expected)))
		b.add(relatedWorkAnalysis, "claim-coverage", message)
	}
}

func (b *relatedWorkBundle) compareClaim(row *mapping, label, statement string, expected relatedWorkClaim) {
	const rule = "claim-derivation"
	raw := object(row.get("derivation"))
	keys := slices.Sorted(maps.Keys(expected.facts))
	if raw == nil || !slices.Equal(sortedMappingKeys(raw), keys) {
		b.add(relatedWorkAnalysis, rule, label+": derivation fields must exactly match "+pythonRepr(keys))
	} else if !relatedWorkMatches(raw, expected.facts) {
		b.add(relatedWorkAnalysis, rule, label+": derivation does not match recomputed observations and profiles")
	}
	if statement != expected.statement {
		b.add(relatedWorkAnalysis, rule, label+": statement is not the canonical rendering of its recomputed derivation")
	}
	if !relatedWorkMatchesSet(row.get("system_ids"), expected.systems) || !relatedWorkMatchesSet(row.get("axis_ids"), expected.axes) {
		b.add(relatedWorkAnalysis, rule, label+": declared systems and axes do not match the recomputed derivation")
	}
	folded := cases.Fold().String(statement)
	if strings.Contains(folded, "highest quality") && !strings.Contains(folded, "not supported") {
		b.add(relatedWorkAnalysis, "claim-overreach", label+": highest-quality claim is not supported")
	}
}

func relatedWorkMatchesSet(raw any, expected map[string]bool) bool {
	items, ok := stringList(raw, false)
	set := sdlCatalogSet(items)
	return ok && len(items) == len(set) && len(sdlCatalogSymmetric(set, expected)) == 0
}

func (b *relatedWorkBundle) validateClaimEvidence(row *mapping, label string) {
	var issues []string
	switch status := scientificString(row, researchEvidenceStatusField); status {
	case researchPartial:
	case researchUntested, researchDemonstrated, researchRefuted:
		issues = append(issues, "corpus-bounded public claims must retain evidence_status='partial'")
	default:
		issues = append(issues, "unknown ADR-021 evidence status "+pythonRepr(row.get(researchEvidenceStatusField)))
	}
	if !researchBoundedTexts(row.get("threats_to_validity")) {
		issues = append(issues, "threats_to_validity must be a non-empty bounded text list")
	}
	issues = append(issues, b.falsificationIssues(object(row.get("falsification")))...)
	if len(issues) > 0 {
		b.add(relatedWorkAnalysis, "claim-evidence-gate", label+": "+strings.Join(issues, "; "))
	}
}

func (b *relatedWorkBundle) falsificationIssues(record *mapping) []string {
	fields := strings.Fields("allowed_evidence_classes disallowed_evidence_classes evidence_artifact_refs objective_fail_criteria objective_pass_criteria protocol")
	if !slices.Equal(fields, sortedMappingKeys(record)) {
		return []string{"falsification fields must exactly match " + pythonRepr(fields)}
	}
	var issues []string
	if !researchBoundedText(record.get(researchProtocolField), 4000) {
		issues = append(issues, "falsification protocol must be non-empty bounded text")
	}
	for _, field := range []string{"objective_pass_criteria", "objective_fail_criteria"} {
		if !researchBoundedTexts(record.get(field)) {
			issues = append(issues, field+" must be a non-empty bounded text list")
		}
	}
	issues = append(issues, b.falsificationClasses(record)...)
	artifacts := []any{b.protocol.get("revision"), b.snapshot.get("snapshot_id"), b.analysis.get("analysis_id")}
	if !relatedWorkMatches(record.get("evidence_artifact_refs"), artifacts) {
		issues = append(issues, "named evidence artifacts must exactly match "+pythonRepr(artifacts))
	}
	return issues
}

func (b *relatedWorkBundle) falsificationClasses(record *mapping) []string {
	allowed, disallowed := record.get("allowed_evidence_classes"), record.get("disallowed_evidence_classes")
	if !researchBoundedTexts(allowed) || !researchBoundedTexts(disallowed) {
		return []string{"allowed and disallowed evidence classes must be non-empty bounded text lists"}
	}
	valid, _ := stringList(allowed, true)
	invalid, _ := stringList(disallowed, true)
	accepted := sdlCatalogSet(valid)
	classes := map[string]bool{}
	rows, _ := scientificRows(b.snapshot.get(researchSourcesField))
	for _, source := range rows {
		if key, ok := source.get("evidence_class").(string); ok {
			classes[key] = true
		}
	}
	var issues []string
	if missing := sdlCatalogDifference(classes, accepted); len(missing) > 0 {
		issues = append(issues, "allowed evidence omits frozen source classes "+pythonRepr(missing))
	}
	if slices.ContainsFunc(invalid, func(value string) bool { return accepted[value] }) {
		issues = append(issues, "allowed and disallowed evidence classes overlap")
	}
	return issues
}

func (b *relatedWorkBundle) expectedClaims(winners map[string]string) map[string]relatedWorkClaim {
	scope, winnerSet := map[string]bool{}, map[string]bool{}
	for _, system := range b.systemByID {
		scope[pythonStr(system.get("scope_stratum"))] = true
	}
	for _, winner := range winners {
		winnerSet[winner] = true
	}
	strata := slices.Sorted(maps.Keys(scope))
	if strata == nil {
		strata = []string{}
	}
	return map[string]relatedWorkClaim{
		relatedWorkNoWinner: {
			facts:   map[string]any{researchKindField: "scope-and-sensitivity", "scope_strata": strata, "profile_winners": winners, "ranking_reversal_observed": len(winnerSet) > 1},
			systems: sdlCatalogMapKeys(b.systemByID), axes: b.axes,
			statement: fmt.Sprintf("No overall winner is supported: the %s declared scope strata are analyzed separately, and the scenario-authoring first-ranked system changes across the %s declared weight profiles.", relatedWorkCount(len(strata)), relatedWorkCount(len(winners))),
		},
		relatedWorkBreadth:     b.breadthClaim(),
		relatedWorkMaturity:    b.maturityClaim(),
		relatedWorkSensitivity: b.sensitivityClaim(winners),
	}
}

func (b *relatedWorkBundle) breadthClaim() relatedWorkClaim {
	scores := map[string]*big.Int{}
	var maximum *big.Int
	for id, system := range b.systemByID {
		if system.get("scope_stratum") != relatedWorkScenario {
			continue
		}
		score := b.scores[relatedWorkPair{id, relatedWorkBreadthAxis}]
		scores[id] = score
		if score != nil && (maximum == nil || score.Cmp(maximum) > 0) {
			maximum = score
		}
	}
	leaders := []string{}
	for id, score := range scores {
		if score == maximum || score != nil && maximum != nil && score.Cmp(maximum) == 0 {
			leaders = append(leaders, id)
		}
	}
	slices.Sort(leaders)
	name := "No system"
	if len(leaders) == 1 {
		name = b.systemName(leaders[0])
	}
	statement := fmt.Sprintf("Within the %s-system scenario-authoring stratum and this frozen rubric, %s is the sole expressive-breadth leader at level %s. This is the broadest combined surface observed in this corpus; `highest quality` is not supported, and standardization or maturity do not follow from breadth.", relatedWorkCount(len(scores)), name, relatedWorkClaimScore(maximum))
	return relatedWorkClaim{
		facts:   map[string]any{researchKindField: "axis-maximum", "scope_stratum": relatedWorkScenario, "axis_id": relatedWorkBreadthAxis, "system_scores": scores, "max_score": maximum, "leading_system_ids": leaders},
		systems: sdlCatalogMapKeys(scores), axes: map[string]bool{relatedWorkBreadthAxis: true}, statement: statement,
	}
}

func (b *relatedWorkBundle) maturityClaim() relatedWorkClaim {
	const governance, maturity = "governance-community", "implementation-maturity"
	comparisons := make([]map[string]any, 0, 4)
	systems := map[string]bool{relatedWorkRAES: true}
	for _, row := range []relatedWorkPair{{relatedWorkCACAOV2, governance}, {"cyber-fom", governance}, {relatedWorkCybORG, maturity}, {relatedWorkOCRSDL, maturity}} {
		comparisons = append(comparisons, map[string]any{
			"axis_id": row.second, "left_system_id": row.first, "left_score": b.scores[row],
			researchOperatorField: "greater-than", "right_system_id": relatedWorkRAES, "right_score": b.scores[relatedWorkPair{relatedWorkRAES, row.second}],
		})
		systems[row.first] = true
	}
	statement := fmt.Sprintf("Against %s's recorded level %s, %s and %s each record level %s for governance and community, while %s records level %s and %s level %s for implementation maturity. These are axis-specific evidence comparisons, not cross-scope overall rankings or adoption claims.",
		b.systemName(relatedWorkRAES), relatedWorkClaimScore(b.scores[relatedWorkPair{relatedWorkRAES, governance}]),
		b.systemName(relatedWorkCACAOV2), b.systemName("cyber-fom"), relatedWorkClaimScore(b.scores[relatedWorkPair{relatedWorkCACAOV2, governance}]),
		b.systemName(relatedWorkCybORG), relatedWorkClaimScore(b.scores[relatedWorkPair{relatedWorkCybORG, maturity}]),
		b.systemName(relatedWorkOCRSDL), relatedWorkClaimScore(b.scores[relatedWorkPair{relatedWorkOCRSDL, maturity}]))
	return relatedWorkClaim{
		facts:   map[string]any{researchKindField: "cell-comparisons", "comparisons": comparisons},
		systems: systems, axes: map[string]bool{governance: true, maturity: true}, statement: statement,
	}
}

func (b *relatedWorkBundle) sensitivityClaim(winners map[string]string) relatedWorkClaim {
	profiles := []string{"breadth-and-composition", "formal-rigor", "maturity-and-governance"}
	selected := map[string]any{}
	systems := map[string]bool{}
	names := make([]string, len(profiles))
	for i, profile := range profiles {
		id, found := winners[profile]
		if found {
			selected[profile] = id
		} else {
			selected[profile] = nil
			id = researchPythonNone
		}
		systems[id] = true
		names[i] = b.systemName(id)
	}
	return relatedWorkClaim{
		facts:   map[string]any{researchKindField: "profile-winners", "profile_winners": selected, "ranking_reversal_observed": len(systems) > 1},
		systems: systems, axes: b.axes,
		statement: fmt.Sprintf("Across the declared scenario-authoring profiles, breadth and composition ranks %s first, formal rigor ranks %s first, and maturity and governance ranks %s first; this observed reversal prohibits a weight-independent winner claim.", names[0], names[1], names[2]),
	}
}

func relatedWorkClaimScore(score *big.Int) string {
	if score == nil {
		return researchPythonNone
	}
	return score.String()
}

func relatedWorkCount(value int) string {
	words := []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight"}
	if value < len(words) {
		return words[value]
	}
	return strconv.Itoa(value)
}

func (b *relatedWorkBundle) systemName(id string) string {
	if name, ok := b.systemByID[id].get("name").(string); ok {
		return name
	}
	return id
}
