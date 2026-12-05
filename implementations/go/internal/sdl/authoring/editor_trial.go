package authoring

import (
	"errors"

	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// relationshipTrial is the baseline of relationship candidate trials: the
// normalized trial data and its semantic findings. A candidate changes one
// relationship. As in the reference, a trial checks only that relationship
// structurally, then puts it into the baseline for semantic validation.
// Document-level construction rules do not run again, as a reference
// scenario copy does not run its validators again.
type relationshipTrial struct {
	normalized ordered
	findings   map[string]bool
}

// trialBaseline returns the baseline of the trial data, built once for each
// editor. A baseline that does not construct has no normalized data.
func (e *Editor) trialBaseline() *relationshipTrial {
	if e.baseline != nil {
		return e.baseline
	}
	e.baseline = &relationshipTrial{}
	value := object(cloneTree(e.trial))
	normalized, modelData, err := e.parser.constructValue(value, authoringContract, e.hints, e.source)
	root, isOrdered := normalized.(ordered)
	if err != nil || !isOrdered {
		return e.baseline
	}
	e.baseline.normalized = root
	e.baseline.findings, _ = e.parser.findingsOf(root, modelData, value, e.source)
	return e.baseline
}

// candidateFindings returns the semantic findings of trial data in which one
// relationship changed, and false when that relationship does not construct.
func (e *Editor) candidateFindings(data map[string]any, name string) (map[string]bool, bool) {
	base := e.trialBaseline()
	if base.normalized == nil {
		return nil, false
	}
	limit := jsonWorkingLimit(e.parser.limits.MaxInputBytes, e.parser.limits.MaxExpandedNodes)
	walk := normalizer{parser: e.parser, id: authoringContract, hints: e.hints, workingLimit: limit}
	entries := map[string]any{name: object(data[relationshipsField])[name]}
	presentation := mappingPresentation{layout: e.parser.layoutFor(authoringContract, "#")}
	section, err := walk.mappingField(e.parser.schemas[authoringContract], "#", relationshipsField, entries, nil, presentation, e.source.View())
	if err != nil {
		return nil, false
	}
	fragment, err := encode(section.value, limit, false)
	if err != nil || e.parser.models.CheckSDLConstruction(authoringContract, "#/properties/"+relationshipsField, fragment, modelLimits(fragment)) != nil {
		return nil, false
	}
	entry, found := fieldNamed(section.value, name)
	if !found {
		return nil, false
	}
	candidate, spliced := spliceRelationship(base.normalized, entry)
	if !spliced {
		return nil, false
	}
	modelData, err := encode(candidate, limit, false)
	if err != nil {
		return nil, false
	}
	return e.parser.findingsOf(candidate, modelData, data, e.source)
}

// fieldNamed returns the field of a normalized mapping.
func fieldNamed(value any, name string) (field, bool) {
	mapping, ok := value.(ordered)
	if !ok {
		return field{}, false
	}
	for _, entry := range mapping {
		if entry.name == name {
			return entry, true
		}
	}
	return field{}, false
}

// spliceRelationship returns a copy of the normalized root with one
// relationship entry replaced. The baseline does not change.
func spliceRelationship(root ordered, entry field) (ordered, bool) {
	for i, section := range root {
		if section.name != relationshipsField {
			continue
		}
		entries, ok := section.value.(ordered)
		if !ok {
			return nil, false
		}
		replaced := make(ordered, len(entries))
		copy(replaced, entries)
		for j := range replaced {
			if replaced[j].name == entry.name {
				replaced[j] = entry
				result := make(ordered, len(root))
				copy(result, root)
				result[i].value = replaced
				return result, true
			}
		}
	}
	return nil, false
}

// findingsOf returns the semantic finding texts of a normalized document, and
// false when it does not validate for another reason.
func (p *Parser) findingsOf(normalized any, modelData []byte, value map[string]any, parsed *source.Document) (map[string]bool, bool) {
	encoded, err := encode(normalized, jsonWorkingLimit(p.limits.MaxInputBytes, p.limits.MaxExpandedNodes), true)
	if err != nil {
		return nil, false
	}
	document := &Document{contract: authoringContract, data: encoded, modelData: modelData, source: parsed, compositionValue: value}
	findings := map[string]bool{}
	_, _, err = p.Validate(document)
	if carrier, ok := errors.AsType[*semanticError](err); ok {
		for _, finding := range carrier.findings {
			findings[finding.Message] = true
		}
	} else if err != nil {
		return nil, false
	}
	return findings, true
}
