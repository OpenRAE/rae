package admission

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
)

func descriptionDefinition() [2]string {
	return def(termExperimentEvidenceRecordV1, "TypedRealizationDescriptionModel")
}

func readDescription(input Fragment) (map[string]any, error) {
	return defaultedFragment(input, RealizationDescription, descriptionDefinition())
}

func descriptionOutcome(status, code, message string) *constraintResult {
	return &constraintResult{Status: status, Diagnostics: []constraintFinding{{Code: "description." + code, Domain: domainRealization, Message: message, Severity: termError}}}
}

func descriptionConflict(description any) (*constraintResult, error) {
	conflict, err := assertionConflict(description)
	switch conflict {
	case stateContradictory:
		return descriptionOutcome("invalid", conflict, "Comparable assertions disagree about one subject."), err
	case stateWindows:
		return descriptionOutcome("unresolved", conflict, "Assertions require an explicit common observation window."), err
	}
	return nil, err
}

// bindAuthor requires the exact authored constraint that the description names.
func bindAuthor(description any, authored map[string]any) (*constraintResult, error) {
	bounded, err := ValidateRealizationDocument(authored, DefaultConstraintLimits())
	if err != nil {
		return nil, err
	}
	digest, err := jsonDigest(authored)
	switch {
	case err != nil:
		return nil, err
	case stringAt(bounded.Document(), "status") != assuranceConformant:
		return descriptionOutcome(termLimitExceeded, termLimitExceeded, "Author constraints exceed the supported bounds."), nil
	case !equal(at(description, termSemanticProfile), authored[termSemanticProfile]):
		return descriptionOutcome(statusUnsupported, termProfile, "Description and author semantic profiles differ."), nil
	case stringAt(description, "authored_ref", "ref_digest") != digest:
		return descriptionOutcome("invalid", "author-binding", "The description names a different original author artifact."), nil
	}
	return nil, nil //nolint:nilnil // A nil outcome means that the binding holds.
}

// authorClosure returns the local closure, or the closure of the nearest scope.
func authorClosure(authored map[string]any, local any, path []string) any {
	if stringAt(local, "posture") != termUndefined {
		return local
	}
	closure, length := authored[termDefaultClosure], -1
	for _, scope := range array(authored["scopes"]) {
		tokens := jsonpointer.Tokens(stringAt(scope, termFieldPointer))
		if len(tokens) > length && len(tokens) <= len(path) && slices.Equal(tokens, path[:len(tokens)]) {
			closure, length = at(scope, termClosure), len(tokens)
		}
	}
	return closure
}

// authorRule finds the authored rule of one fact. A nil rule without an
// outcome means that an open scope accepts the additional subject.
func authorRule(authored map[string]any, subject string) (any, *constraintResult) {
	rule := authored["root"]
	tokens := jsonpointer.Tokens(subject)
	for index, token := range tokens {
		if stringAt(rule, termPresence) == presenceForbidden {
			return rule, descriptionOutcome("nonconformant", presenceForbidden, "A supplied fact is inside a forbidden author scope.")
		}
		if stringAt(rule, termKind) != kindRecursiveRecord {
			return nil, descriptionOutcome(statusUnsupported, "projection", "Partial projection through this author structure is unsupported.")
		}
		child, present := object(at(rule, fieldFields))[token]
		if !present {
			for count := index; count < len(tokens); count++ {
				if stringAt(authorClosure(authored, at(rule, termClosure), tokens[:count]), "posture") != termOpen {
					return nil, descriptionOutcome("nonconformant", "closed-scope", "A supplied fact is outside the closed author scope.")
				}
			}
			return nil, nil
		}
		rule = child
	}
	return rule, nil
}

func factViolation(fact any, authored map[string]any) (*constraintResult, error) {
	state := stringAt(fact, termState)
	if state != stateKnown && state != stateKnownAbsent {
		return nil, nil //nolint:nilnil // A fact without a value cannot disprove a rule.
	}
	rule, failure := authorRule(authored, stringAt(fact, fieldSubject))
	if failure != nil && state == stateKnown {
		return failure, nil
	}
	if failure != nil || rule == nil {
		return nil, nil //nolint:nilnil // No authored rule applies to this subject.
	}
	presence := stringAt(rule, termPresence)
	switch {
	case state == stateKnownAbsent && presence == requirementRequired:
		return descriptionOutcome("nonconformant", stateKnownAbsent, "A required author field is positively known absent."), nil
	case state == stateKnown && presence == presenceForbidden:
		return descriptionOutcome("nonconformant", presenceForbidden, "A supplied fact contradicts an author absence constraint."), nil
	case state == stateKnown && stringAt(fact, termValue, termKind) == kindLiteral:
		return literalViolation(rule, at(fact, termValue, termValue), authored)
	}
	return nil, nil //nolint:nilnil // The fact agrees with the authored rule.
}

func literalViolation(rule, actual any, authored map[string]any) (*constraintResult, error) {
	switch stringAt(rule, termKind) {
	case kindRecursiveRecord, termKeyedCollection, termSequence:
		return descriptionOutcome("nonconformant", termValue, "A supplied scalar contradicts the authored structured value."), nil
	}
	document := maps.Clone(authored)
	document["root"], document["scopes"] = rule, []any{}
	result, err := evaluateAuthored(document, actual)
	if err != nil || result.Status == assuranceConformant {
		return nil, err
	}
	return result, nil
}

func evaluateAuthored(authored map[string]any, actual any) (*constraintResult, error) {
	rule, ruleErr := json.Marshal(authored)
	value, valueErr := json.Marshal(actual)
	if ruleErr != nil || valueErr != nil {
		return nil, fragmentInvalid()
	}
	evaluated, err := EvaluateRealizationConstraint(fragment{profile: RealizationConstraint, data: rule}, fragment{profile: RealizationValue, data: value}, DefaultConstraintLimits())
	if err != nil {
		return nil, err
	}
	owned, err := nativeFragment(evaluated, RealizationConstraintEvaluation)
	if err != nil {
		return nil, err
	}
	var result constraintResult
	if err := decodeExact(owned.data, &result); err != nil {
		return nil, fragmentInvalid()
	}
	return &result, nil
}

// knownFactViolation compares each supplied scalar, also inside a record. One
// scalar can disprove an exact rule when the report is partial.
func knownFactViolation(facts []any, authored map[string]any) (*constraintResult, error) {
	for _, fact := range facts {
		var violation *constraintResult
		var err error
		if stringAt(fact, termState) == stateKnown && stringAt(fact, termValue, termKind) == kindRecursiveRecord {
			violation, err = knownFactViolation(memberFacts(fact), authored)
		} else {
			violation, err = factViolation(fact, authored)
		}
		if violation != nil || err != nil {
			return violation, err
		}
	}
	return nil, nil //nolint:nilnil // No supplied fact disproves the authored rules.
}

// memberFacts splits a record fact in a stable order.
func memberFacts(fact any) []any {
	fields := object(at(fact, termValue, fieldFields))
	facts := make([]any, 0, len(fields))
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		member := maps.Clone(object(fact))
		member[fieldSubject], member[termValue] = pointerAppend(stringAt(fact, fieldSubject), name), fields[name]
		facts = append(facts, member)
	}
	return facts
}

// suppliedValue projects only the supplied values. It adds no default.
func suppliedValue(node any) (any, error) {
	switch stringAt(node, termKind) {
	case kindLiteral:
		return at(node, termValue), nil
	case kindRecursiveRecord:
		record := map[string]any{}
		for name, member := range object(at(node, fieldFields)) {
			value, err := suppliedValue(member)
			if err != nil {
				return nil, err
			}
			record[name] = value
		}
		return record, nil
	}
	members, err := suppliedMembers(node)
	if err != nil {
		return nil, err
	}
	values := make([]any, 0, len(members))
	for _, member := range members {
		value, err := suppliedValue(member)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

// suppliedMembers keeps the order of a sequence and sorts a keyed collection
// by the digest of each identity.
func suppliedMembers(node any) ([]any, error) {
	if stringAt(node, termKind) == termSequence {
		return array(at(node, termItems)), nil
	}
	keyed := map[string]any{}
	for _, member := range array(at(node, "members")) {
		key, err := jsonDigest(at(member, termIdentity))
		if err != nil {
			return nil, err
		}
		keyed[key] = at(member, termConstraint)
	}
	members := make([]any, 0, len(keyed))
	for _, key := range slices.Sorted(maps.Keys(keyed)) {
		members = append(members, keyed[key])
	}
	return members, nil
}

// descriptionValues joins separate record facts. It refuses an overlap and
// never fills a missing descendant.
func descriptionValues(facts []any) (any, error) {
	supplied := map[string]any{}
	for _, fact := range facts {
		if stringAt(fact, termState) != stateKnown {
			continue
		}
		value, err := suppliedValue(at(fact, termValue))
		if err != nil {
			return nil, err
		}
		subject := stringAt(fact, fieldSubject)
		if previous, repeated := supplied[subject]; repeated && !identicalJSON(previous, value) {
			return nil, invalid()
		}
		supplied[subject] = value
	}
	if overlappingSubjects(slices.Collect(maps.Keys(supplied))) {
		return nil, invalid()
	}
	if value, whole := supplied[""]; whole {
		return value, nil
	}
	root := map[string]any{}
	for subject, value := range supplied {
		placeValue(root, jsonpointer.Tokens(subject), value)
	}
	return root, nil
}

func overlappingSubjects(subjects []string) bool {
	return slices.ContainsFunc(subjects, func(subject string) bool {
		return slices.ContainsFunc(subjects, func(other string) bool { return subject != other && semanticContains(subject, other) })
	})
}

func placeValue(current map[string]any, tokens []string, value any) {
	for _, token := range tokens[:len(tokens)-1] {
		next, ok := current[token].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[token] = next
		}
		current = next
	}
	current[tokens[len(tokens)-1]] = value
}

// AssessRealizationDescription compares the facts with the original authored
// constraint at their actual coverage. A partial report can disprove a rule.
// Only complete coverage can establish conformance.
//
//nolint:ireturn // The declared consumer API returns an opaque handle from its native owner.
func AssessRealizationDescription(description, authored Fragment) (Fragment, error) {
	facts, err := readDescription(description)
	if err != nil {
		return nil, err
	}
	author, err := readRelationDocument(authored)
	if err != nil {
		return nil, err
	}
	result, err := assessDescription(facts, author.document)
	if err != nil {
		return nil, err
	}
	return relationFragment(*result)
}

func assessDescription(description, authored map[string]any) (*constraintResult, error) {
	conflict, err := descriptionConflict(description)
	if err != nil {
		return nil, err
	}
	if refused, err := bindAuthor(description, authored); refused != nil || err != nil {
		return refused, err
	}
	if conflict != nil && conflict.Status != "unresolved" {
		return conflict, nil
	}
	facts := array(description[fieldFacts])
	if slices.ContainsFunc(facts, func(fact any) bool { return len(array(at(fact, "profile_bindings"))) > 0 }) {
		return descriptionOutcome(statusUnsupported, "profile-comparison", "Private profile carriage does not establish comparison support."), nil
	}
	if violation, err := knownFactViolation(facts, authored); violation != nil || err != nil {
		return violation, err
	}
	if conflict != nil {
		return conflict, nil
	}
	return assessComplete(description, authored)
}

func assessComplete(description, authored map[string]any) (*constraintResult, error) {
	root := authored["root"]
	local := at(root, termClosure)
	if local == nil {
		local = authored[termDefaultClosure]
	}
	closure := authorClosure(authored, local, nil)
	requested := coverageScope{kind: kindField, profile: stringAt(closure, termProfile), universe: stringAt(closure, "universe")}
	if requested.profile == "" {
		requested.profile = stringAt(authored, termSemanticProfile)
	}
	if kind := stringAt(root, termKind); kind == termSequence || kind == termKeyedCollection {
		requested.kind = "collection"
	}
	covered, err := requested.completeIn(description)
	if err != nil {
		return nil, err
	}
	if !covered {
		return descriptionOutcome("unresolved", fieldCoverage, "The report does not establish complete coverage of the requested realization."), nil
	}
	values, err := descriptionValues(array(description[fieldFacts]))
	if err != nil {
		return descriptionOutcome(statusUnsupported, "overlapping-projection", "Overlapping facts require an explicit reconciled projection."), nil //nolint:nilerr // The relation reports the overlap in its result.
	}
	return evaluateAuthored(authored, values)
}
