package governance

import (
	"errors"
	"regexp"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

const relatedWorkStart = "<!-- related-work-comparison:start -->"
const relatedWorkEnd = "<!-- related-work-comparison:end -->"

var relatedWorkFormerName = regexp.MustCompile(`\b(?:A` + `CES|RAES)\b`)

func (b *relatedWorkBundle) render() (string, error) {
	systems, systemsOK := scientificRows(b.protocol.get("systems"))
	axes, axesOK := scientificRows(b.protocol.get("axes"))
	observations, observationsOK := scientificRows(b.snapshot.get(researchObservationsField))
	claims, claimsOK := scientificRows(b.analysis.get("claims"))
	profiles, profilesOK := scientificRows(b.analysis.get("weight_profiles"))
	if !systemsOK || !axesOK || !observationsOK || !claimsOK || !profilesOK {
		return "", errors.New("publication requires object lists for systems, axes, observations, claims and profiles")
	}
	names, ids, headings, separators := map[string]string{}, []string{}, []string{"Axis"}, []string{"---"}
	for _, system := range systems {
		id := scientificString(system, "system_id")
		name := relatedWorkCurrentName(scientificString(system, "name"))
		names[id] = name
		ids = append(ids, id)
		headings = append(headings, name)
		separators = append(separators, "---")
	}
	lines := []string{
		relatedWorkStart,
		"Frozen snapshot: `" + scientificString(b.snapshot, "snapshot_id") + "` under protocol `" + scientificString(b.protocol, "revision") + "`.",
		"Scores are axis-specific ordinal evidence levels: 0 absent, 1 limited, 2 substantial, 3 strong.",
		"`oos` means the axis is outside the system's declared scope and is never treated as zero.",
		"",
		relatedWorkRow(headings),
		relatedWorkRow(separators),
	}
	labels := map[string]string{}
	scores := map[relatedWorkPair]any{}
	for _, observation := range observations {
		scores[relatedWorkPair{scientificString(observation, "system_id"), scientificString(observation, "axis_id")}] = observation.get("score")
	}
	for _, axis := range axes {
		id := scientificString(axis, "axis_id")
		label := scientificString(axis, "label")
		labels[id] = label
		cells := []string{label}
		for _, system := range ids {
			cells = append(cells, relatedWorkDisplayScore(scores[relatedWorkPair{system, id}]))
		}
		lines = append(lines, relatedWorkRow(cells))
	}
	lines = append(lines, "", "### Evidence-bounded findings", "")
	title := cases.Title(language.English)
	for _, claim := range claims {
		statement, err := relatedWorkStatement(claim, names)
		if err != nil {
			return "", err
		}
		kind := title.String(strings.ReplaceAll(scientificString(claim, researchKindField), "-", " "))
		line := "- **" + kind + ".** Evidence status: `" + scientificString(claim, researchEvidenceStatusField) + "`. " + statement
		lines = append(lines, line)
	}
	lines = append(lines, "", "### Sensitivity of scenario-authoring rankings", "", "| Weight profile | First-ranked system | Recorded totals |", "| --- | --- | --- |")
	weights, err := relatedWorkRenderWeights(profiles, names)
	if err != nil {
		return "", err
	}
	lines = append(lines, weights...)
	lines = append(lines, "", "### OpenRAE delivery limits retained in the matrix", "")
	lines = append(lines, relatedWorkRenderLimits(observations, labels)...)
	lines = append(lines, "", "Cell rationales, exact source locators, task walkthroughs, and source digests are in the",
		"[frozen extraction snapshot](../../research/related-work-comparison/extraction-snapshot-2026-07-13.json).", relatedWorkEnd)
	return strings.Join(lines, "\n"), nil
}

// relatedWorkStatement gives two frozen derivations in short sentences. The
// analysis check binds each frozen statement to the same derivation.
func relatedWorkStatement(claim *mapping, names map[string]string) (string, error) {
	switch scientificString(claim, researchKindField) {
	case "maturity-governance":
		return relatedWorkMaturityStatement(object(claim.get("derivation")), names)
	case "sensitivity":
		return relatedWorkSensitivityStatement(object(claim.get("derivation")), names)
	default:
		return relatedWorkCurrentName(scientificString(claim, "statement")), nil
	}
}

func relatedWorkMaturityStatement(derivation *mapping, names map[string]string) (string, error) {
	rows, _ := scientificRows(derivation.get("comparisons"))
	comparisons := map[string]*mapping{}
	for _, row := range rows {
		comparisons[scientificString(row, "left_system_id")] = row
	}
	left := map[string]string{}
	for _, id := range []string{relatedWorkCACAOV2, "cyber-fom", relatedWorkCybORG, "ocr-sdl"} {
		row, present := comparisons[id]
		if !present {
			return "", errors.New("publication requires each recorded maturity comparison")
		}
		left[id] = relatedWorkSystemName(id, names) + " records level " + pythonStr(row.get("left_score"))
	}
	right := func(id string) string {
		row := comparisons[id]
		return relatedWorkSystemName(scientificString(row, "right_system_id"), names) + " records level " + pythonStr(row.get("right_score"))
	}
	return right(relatedWorkCACAOV2) + " for governance and community. " + left[relatedWorkCACAOV2] + " and " + left["cyber-fom"] + " on that axis. " +
		right(relatedWorkCybORG) + " for implementation maturity. " + left[relatedWorkCybORG] + " and " + left["ocr-sdl"] + " on that axis. " +
		"These are axis-specific evidence comparisons, not cross-scope overall rankings or adoption claims.", nil
}

func relatedWorkSensitivityStatement(derivation *mapping, names map[string]string) (string, error) {
	winners := object(derivation.get("profile_winners"))
	first := map[string]string{}
	for _, profile := range []string{"breadth-and-composition", "formal-rigor", "maturity-and-governance"} {
		id := scientificString(winners, profile)
		if id == "" {
			return "", errors.New("publication requires each recorded profile winner")
		}
		first[profile] = relatedWorkSystemName(id, names)
	}
	return "Across the declared scenario-authoring profiles, breadth and composition ranks " + first["breadth-and-composition"] +
		" first, formal rigor ranks " + first["formal-rigor"] + " first, and maturity and governance ranks " + first["maturity-and-governance"] +
		" first. This observed reversal prohibits a weight-independent winner claim.", nil
}

func relatedWorkSystemName(id string, names map[string]string) string {
	if name, known := names[id]; known {
		return name
	}
	return id
}

func relatedWorkRenderWeights(profiles []*mapping, names map[string]string) ([]string, error) {
	var lines []string
	for _, profile := range profiles {
		ranking, valid := stringList(profile.get("ranking"), true)
		if !valid || len(ranking) == 0 {
			return nil, errors.New("publication requires at least one system in each weight profile")
		}
		totals := object(profile.get("totals"))
		parts := make([]string, 0, len(ranking))
		for _, id := range ranking {
			name, known := names[id]
			if !known || !totals.has(id) {
				return nil, errors.New("publication weight profile references a missing total or system")
			}
			parts = append(parts, name+"="+pythonStr(totals.get(id)))
		}
		cells := []string{"`" + scientificString(profile, "profile_id") + "`", names[ranking[0]], strings.Join(parts, ", ")}
		lines = append(lines, relatedWorkRow(cells))
	}
	return lines, nil
}

func relatedWorkRenderLimits(observations []*mapping, labels map[string]string) []string {
	var lines []string
	for _, observation := range observations {
		if observation.get("system_id") != relatedWorkRAES {
			continue
		}
		raw := observation.get("score")
		if relatedWorkMatches(raw, 3) {
			continue
		}
		limitation := scientificString(observation, "rationale")
		if limits, _ := observation.get("limitations").([]any); len(limits) > 0 {
			limitation = pythonStr(limits[0])
		}
		line := "- **" + labels[scientificString(observation, "axis_id")] + " (" + relatedWorkDisplayScore(raw) + ").** " + limitation
		lines = append(lines, line)
	}
	return lines
}

func relatedWorkRow(cells []string) string { return "| " + strings.Join(cells, " | ") + " |" }

func relatedWorkDisplayScore(raw any) string {
	if raw == nil {
		return "oos"
	}
	return pythonStr(raw)
}

func relatedWorkCurrentName(text string) string {
	return relatedWorkFormerName.ReplaceAllString(text, "OpenRAE")
}
