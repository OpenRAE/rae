package admission

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
)

const maxDescriptionBytes = 1 << 20

// ErrDescriptionCoverage reports a valid partial description that cannot
// satisfy an exhaustive request.
var ErrDescriptionCoverage = errors.New("admission: required description coverage is unsatisfied")

func selectorDefinition() [2]string { return def("observation-demand-v1", "ObservationSelector") }

// ParseRealizationDescription admits bounded JSON without duplicate members.
//
//nolint:ireturn // The declared consumer API returns an opaque handle from its native owner.
func ParseRealizationDescription(source []byte) (Fragment, error) {
	limits := ingress.Limits{MaxBytes: maxDescriptionBytes, MaxDepth: 256}
	if _, err := ingress.Parse(source, limits, ingress.Object); err != nil {
		return nil, err
	}
	var document any
	if err := decodeExact(source, &document); err != nil {
		return nil, fragmentInvalid()
	}
	owner, err := packagedAdmission()
	if err != nil {
		return nil, err
	}
	return AdmitFragment(owner, RealizationDescription, document, limits)
}

// ProjectDescription returns only the facts and the coverage that the selector
// requests. Each kept claim must have the achieved basis. A structured fact
// that contains an excluded subject is omitted as a whole.
//
//nolint:ireturn // The declared consumer API returns an opaque handle from its native owner.
func ProjectDescription(description, selector Fragment, basis string, exhaustive bool) (Fragment, error) {
	source, err := readDescription(description)
	if err != nil {
		return nil, err
	}
	request, err := defaultedFragment(selector, ObservationSelector, selectorDefinition())
	if err != nil {
		return nil, err
	}
	facts := selectedFacts(source, request)
	if limit := request["max_items"]; limit != nil && numericGreater(json.Number(strconv.Itoa(len(facts))), limit) {
		return nil, fragmentInvalid()
	}
	scope := coverageScope{scope: stringAt(request, "semantic_scope"), kind: stringAt(request, "data_kind"), profile: stringAt(request, "coverage_profile"), exclusions: stringsOf(request["excluded_scopes"])}
	coverage := selectedCoverage(source, scope, rowSet(facts, "fact_id"))
	for _, claim := range slices.Concat(facts, coverage) {
		if stringAt(effectiveProvenance(source, claim), fieldBasis) != basis {
			return nil, fragmentInvalid()
		}
	}
	projected := maps.Clone(source)
	projected[fieldFacts], projected[fieldCoverage] = jsonArray(facts), jsonArray(coverage)
	owner, err := packagedAdmission()
	if err != nil {
		return nil, err
	}
	result, err := AdmitFragment(owner, RealizationDescription, projected, relationLimits())
	if err != nil {
		return nil, err
	}
	if exhaustive {
		if err := exhaustiveCoverage(projected, scope, stringsOf(request["names"])); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func jsonArray(rows []any) []any {
	if rows == nil {
		return []any{}
	}
	return rows
}

func selectedFacts(description, request map[string]any) []any {
	if stringAt(request, "data_kind") != kindField {
		return nil
	}
	names, components, windows := set(request["names"]), set(request["component_refs"]), set(request["window_refs"])
	var facts []any
	for _, fact := range array(description[fieldFacts]) {
		subject := stringAt(fact, fieldSubject)
		excluded := slices.ContainsFunc(stringsOf(request["excluded_scopes"]), func(scope string) bool {
			return semanticContains(scope, subject) || semanticContains(subject, scope)
		})
		if excluded || !semanticContains(stringAt(request, "semantic_scope"), subject) || !names[subject] && !names[lastToken(subject)] {
			continue
		}
		if len(components) > 0 && !components[stringAt(fact, "component_ref")] || len(windows) > 0 && !windows[stringAt(effectiveProvenance(description, fact), "window_ref")] {
			continue
		}
		facts = append(facts, fact)
	}
	return facts
}

// lastToken returns the last token of a pointer. The root has no name.
func lastToken(subject string) string {
	tokens := jsonpointer.Tokens(subject)
	if len(tokens) == 0 {
		return ""
	}
	return tokens[len(tokens)-1]
}

// selectedCoverage keeps the claims about selected facts. A claim that loses a
// fact becomes partial and is no longer recursive.
func selectedCoverage(description map[string]any, scope coverageScope, selected map[string]bool) []any {
	var kept []any
	for _, coverage := range array(description[fieldCoverage]) {
		var ids []string
		for _, id := range stringsOf(at(coverage, fieldFactIDs)) {
			if selected[id] {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 || !scope.contains(coverage) {
			continue
		}
		claim := maps.Clone(object(coverage))
		if len(ids) != len(array(claim[fieldFactIDs])) {
			claim["status"], claim["recursive"] = statusPartial, false
		}
		claim[fieldFactIDs] = jsonStrings(ids)
		kept = append(kept, claim)
	}
	return kept
}

func exhaustiveCoverage(projected map[string]any, scope coverageScope, names []string) error {
	covered, err := scope.completeIn(projected)
	if err != nil {
		return err
	}
	for _, name := range names {
		covered = covered && slices.ContainsFunc(array(projected[fieldFacts]), func(fact any) bool {
			subject := stringAt(fact, fieldSubject)
			return subject != "" && (name == subject || name == lastToken(subject))
		})
	}
	if !covered {
		return fault.New(fault.InvalidInput, "description-coverage-unsatisfied", ErrDescriptionCoverage)
	}
	return nil
}

// DescriptionProfileBindings returns the private profile bindings of the facts.
// The caller admits them with an explicit offline context and policy.
func DescriptionProfileBindings(description Fragment) ([]binding.DomainProfileBindingV1, error) {
	source, err := readDescription(description)
	if err != nil {
		return nil, err
	}
	rows := []any{}
	for _, fact := range array(source[fieldFacts]) {
		rows = append(rows, array(at(fact, "profile_bindings"))...)
	}
	return profileBindings(rows)
}

// CheckDescriptionEvidence joins each observed claim to the one evidence
// record that the external verifier accepted. The verifier accepts only the
// record identity, so a qualified reference does not join it.
func CheckDescriptionEvidence(description Fragment, basis, evidenceRef string) error {
	source, err := readDescription(description)
	if err != nil {
		return err
	}
	if basis != basisObserved && basis != basisIndependentlyVerified {
		return nil
	}
	references := map[string]bool{}
	for _, claim := range slices.Concat(array(source[fieldFacts]), array(source[fieldCoverage])) {
		for _, reference := range array(at(effectiveProvenance(source, claim), fieldEvidenceRefs)) {
			references[referenceKey(reference)] = true
		}
		for _, id := range bindingEvidence(array(at(claim, "profile_bindings"))) {
			references[evidenceRecordKey(id)] = true
		}
	}
	if len(references) == 0 {
		return nil
	}
	if strings.TrimSpace(evidenceRef) == "" || len(references) != 1 || !references[evidenceRecordKey(evidenceRef)] {
		return fragmentInvalid()
	}
	return nil
}

func evidenceRecordKey(id string) string {
	return referenceKey(map[string]any{fieldRefKind: kindEvidenceRecord, fieldRefID: id})
}

func bindingEvidence(bindings []any) []string {
	var ids []string
	for _, item := range bindings {
		ids = append(ids, stringsOf(at(item, fieldProvenance, fieldEvidenceRefs))...)
		ids = append(ids, bindingEvidence(array(at(item, "children")))...)
	}
	return ids
}
