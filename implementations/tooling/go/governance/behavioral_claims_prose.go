package governance

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const behavioralUnboundRule = "behavioral-relation-unbound-positive-claim"

type behavioralPattern struct {
	pattern   *regexp.Regexp
	relations []string
}

type behavioralProse struct {
	claims   []behavioralPattern
	nonclaim *regexp.Regexp
	boundary *regexp.Regexp
}

func newBehavioralProse() behavioralProse {
	const verb = `\b(?:are|is|was|were|establish|establishes|prove|proves|claim|claims)\b`
	const strengthened = `\b(?:are|is|was|were|remain|remains|establish|establishes|prove|proves|guarantee|guarantees|claim|claims)\b`
	const noninterference = `\b(?:are|is|was|were|remain|remains|establish|establishes|prove|proves|guarantee|guarantees|claim|claims|satisfy|satisfies)\b`
	const modifiers = `(?:\s+[a-z-]+){0,5}\s+`
	const divergence = "divergence-preserving-branching-bisimulation"
	const history = "participant-projected-history-equivalence"
	const probabilistic = "probabilistic-bisimulation"
	const strong = "strong-bisimulation"
	const weak = "weak-bisimulation"
	const trace = "trace-equivalence"

	definitions := []struct {
		expression string
		relations  []string
	}{
		{noninterference + modifiers + `(?:universal\s+)?(?:policy[- ]?)?noninterference\b`, []string{"policy-noninterference"}},
		{`\bbehavior(?:al(?:ly)?)?[- ]history[- ]equivalent\b`, []string{history}},
		{strengthened + modifiers + `(?:behaviorally equivalent|behavioral equivalence)\b`, []string{divergence, history, probabilistic, strong, trace, weak}},
		{verb + modifiers + `trace equivalen(?:ce|t)\b`, []string{trace}},
		{verb + modifiers + `strong (?:bisimulation|bisimilar)\b`, []string{strong}},
		{verb + modifiers + `weak (?:bisimulation|bisimilar)\b`, []string{weak}},
		{verb + modifiers + `probabilistic (?:bisimulation|bisimilar)\b`, []string{probabilistic}},
		{verb + modifiers + `(?:bisimulation|bisimilar(?:ity)?)\b`, []string{divergence, probabilistic, strong, weak}},
		{verb + modifiers + `strategic(?:ally)? equivalen(?:ce|t)\b`, []string{"alternating-strategic-equivalence"}},
		{verb + modifiers + `epistemic(?:ally)? indistinguish(?:ability|able)\b`, []string{"epistemic-indistinguishability"}},
		{verb + modifiers + `statistical(?:ly)? equivalen(?:ce|t)\b`, []string{"statistical-equivalence"}},
		{`\bimplementation refines? (?:this|the) (?:design|model|specification)\b`, []string{"backward-simulation", "data-refinement", "forward-simulation", "trace-inclusion"}},
	}
	prose := behavioralProse{
		nonclaim: compileBehavioralPattern(`\b(?:does not|do not|is not|are not|was not|were not|neither|cannot|can not|must not|not evidence|not establish|not imply|not\s+(?:a|an)\s+[^.]{0,80}claim|no [^.]{0,80}claim|deliberately unproved|remains? unproved|future work)\b`),
		boundary: compileBehavioralPattern(`\b(?:evidence boundary|bounded by|bounded to|only (?:the|these|named|under)|finite (?:case|probe|trace|observation)|quantifier.scope|evidence.scope|observation projection|projection revision|proof obligation)\b`),
	}
	for _, def := range definitions {
		prose.claims = append(prose.claims, behavioralPattern{compileBehavioralPattern(def.expression), def.relations})
	}
	return prose
}

func compileBehavioralPattern(expression string) *regexp.Regexp {
	// Python's Unicode whitespace includes the four information separators.
	const whitespace = `[\p{Z}\s\x0b\x1c-\x1f\x{0085}]`
	return regexp.MustCompile("(?i)" + strings.ReplaceAll(expression, `\s`, whitespace))
}

func (prose behavioralProse) findings(text, path string) []Finding {
	if !possibleBehavioralClaim(text) {
		return nil
	}
	type matchKey struct {
		offset int
		text   string
	}
	seen := map[matchKey]bool{}
	var findings []Finding
	for _, rule := range prose.claims {
		for _, span := range rule.pattern.FindAllStringIndex(text, -1) {
			matched := text[span[0]:span[1]]
			key := matchKey{span[0], strings.ToLower(matched)}
			if seen[key] {
				continue
			}
			seen[key] = true
			if !prose.boundClaim(text, span[0], span[1], rule.relations) {
				message := fmt.Sprintf("positive phrase %s must bind relation identity (%s) and an evidence boundary, or be stated as an explicit weaker nonclaim", pythonRepr(matched), strings.Join(rule.relations, ", "))
				findings = append(findings, finding(behavioralUnboundRule, message, path))
			}
		}
	}
	return findings
}

func possibleBehavioralClaim(text string) bool {
	// RE2's case fold equates long s with ASCII s. Retain the same match
	// candidates when applying the cheap keyword filter to the full file.
	lower := strings.ReplaceAll(strings.ToLower(text), "ſ", "s")
	keywords := []string{"noninterference", "equivalen", "bisimil", "bisimulation", "indistinguish", "refine"}
	return slices.ContainsFunc(keywords, func(keyword string) bool { return strings.Contains(lower, keyword) })
}

func (prose behavioralProse) boundClaim(text string, start, end int, relations []string) bool {
	sentence := behavioralSentence(text, start, end)
	if prose.nonclaim.MatchString(sentence) {
		return true
	}
	window := text[precedingRunes(text, start, 700):followingRunes(text, end, 700)]
	if !prose.boundary.MatchString(window) {
		return false
	}
	window = strings.ToLower(window)
	for _, id := range relations {
		if behavioralRelationPresent(window, id) {
			return true
		}
	}
	return false
}

func behavioralSentence(text string, start, end int) string {
	before := precedingRunes(text, start, 500)
	left := max(strings.LastIndex(text[:start], "."), strings.LastIndex(text[:start], "\n\n"))
	if left >= before {
		before = left + 1
	} else if before > 0 || utf8.RuneCountInString(text[:start]) == 500 {
		before = followingRunes(text, before, 1)
	}
	after := followingRunes(text, end, 500)
	if dot := strings.IndexByte(text[end:], '.'); dot >= 0 {
		after = end + dot + 1
	}
	if blank := strings.Index(text[end:], "\n\n"); blank >= 0 {
		if dot := strings.IndexByte(text[end:], '.'); dot < 0 || blank < dot {
			after = end + blank + 1
		}
	}
	return text[before:after]
}

func precedingRunes(text string, offset, count int) int {
	for range count {
		if offset == 0 {
			break
		}
		_, size := utf8.DecodeLastRuneInString(text[:offset])
		offset -= size
	}
	return offset
}

func followingRunes(text string, offset, count int) int {
	for range count {
		if offset == len(text) {
			break
		}
		_, size := utf8.DecodeRuneInString(text[offset:])
		offset += size
	}
	return offset
}

func behavioralRelationPresent(text, id string) bool {
	for offset := 0; offset < len(text); {
		match := strings.Index(text[offset:], id)
		if match < 0 {
			return false
		}
		start := offset + match
		end := start + len(id)
		if (start == 0 || !behavioralIDByte(text[start-1])) && (end == len(text) || !behavioralIDByte(text[end])) {
			return true
		}
		offset = start + 1
	}
	return false
}

func behavioralIDByte(value byte) bool {
	return value == '-' || value >= 'a' && value <= 'z' || value >= '0' && value <= '9'
}
