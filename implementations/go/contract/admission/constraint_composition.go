package admission

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/base/domain"
)

const (
	fieldConstraints  = "constraints"
	fieldFields       = "fields"
	presenceForbidden = "forbidden"

	maxConjunctionWidth = 256

	exactOutsideDomain   = "Exact value is outside the conjoined domain."
	exactValuesConflict  = "Exact typed constraints conflict."
	compositionExhausted = "Constraint composition exceeded the bounded conjunction width."
)

// constraintComposer conjoins admitted nodes. One budget covers the admission
// of both documents and the canonical order of each conjunction.
type constraintComposer struct {
	budget    constraintAdmission
	exhausted bool
}

// relationDocument is an admitted constraint with its defaults applied. The
// source is the admitted document, and the digest covers the defaulted form.
type relationDocument struct {
	source   Fragment
	document map[string]any
}

func relationLimits() ingress.Limits { return ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 256} }

// defaultedFragment returns the published model form of an admitted fragment.
func defaultedFragment(input Fragment, profile FragmentProfile, location [2]string) (map[string]any, error) {
	owned, err := nativeFragment(input, profile)
	if err != nil {
		return nil, err
	}
	owner, err := packagedAdmission()
	if err != nil {
		return nil, err
	}
	return owner.low.DefaultedObjectFragment(location[0], location[1], owned.data, relationLimits())
}

func constraintDefinition() [2]string {
	return def("plan-realization-profiles-v1", "RealizationConstraintDocument")
}

func readRelationDocument(input Fragment) (relationDocument, error) {
	document, err := defaultedFragment(input, RealizationConstraint, constraintDefinition())
	return relationDocument{source: input, document: document}, err
}

// ComposeRealizationConstraints conjoins two admitted documents in canonical
// order. The result and each conflict do not depend on the input order. The
// inputs stay unchanged, and the result grants no authoring permission.
func ComposeRealizationConstraints(left, right Fragment, limits ConstraintLimits) (RealizationConstraintBuildResult, error) {
	if err := limits.Validate(); err != nil {
		return RealizationConstraintBuildResult{}, err
	}
	first, err := readRelationDocument(left)
	if err != nil {
		return RealizationConstraintBuildResult{}, err
	}
	second, err := readRelationDocument(right)
	if err != nil {
		return RealizationConstraintBuildResult{}, err
	}
	return composeDocuments(first, second, limits)
}

func composeDocuments(left, right relationDocument, limits ConstraintLimits) (RealizationConstraintBuildResult, error) {
	composer := constraintComposer{budget: constraintAdmission{limits: limits}}
	for _, input := range []relationDocument{left, right} {
		native, err := decodeConstraint(input.document)
		if err != nil {
			return RealizationConstraintBuildResult{}, err
		}
		if failure := composer.budget.document(native, input.document); failure != nil {
			return buildRefusal(*failure), nil
		}
	}
	for _, field := range []string{termSemanticProfile, termDefaultClosure, termScopes, fieldDefinitions} {
		if !equal(left.document[field], right.document[field]) {
			return normalizationFailure(statusUnsupported, "", "Constraint documents use incompatible profiles, scopes, closures, or definitions."), nil
		}
	}
	root, conflict := composer.compose(object(left.document["root"]), object(right.document["root"]))
	switch {
	case composer.exhausted:
		return normalizationFailure(termLimitExceeded, "", compositionExhausted), nil
	case conflict != "":
		return normalizationFailure("nonconformant", "", conflict), nil
	}
	document := maps.Clone(left.document)
	document["root"] = root
	owner, err := packagedAdmission()
	if err != nil {
		return RealizationConstraintBuildResult{}, err
	}
	built, err := AdmitFragment(owner, RealizationConstraint, document, relationLimits())
	if err != nil {
		return RealizationConstraintBuildResult{}, err
	}
	return RealizationConstraintBuildResult{Status: assuranceConformant, Document: built, Diagnostics: []diagnostic.Diagnostic{}}, nil
}

func buildRefusal(result constraintResult) RealizationConstraintBuildResult {
	refusal := RealizationConstraintBuildResult{Status: result.Status}
	for _, finding := range result.Diagnostics {
		refusal.Diagnostics = append(refusal.Diagnostics, diagnostic.Diagnostic{Code: finding.Code, Domain: finding.Domain, Address: finding.Address, Message: finding.Message, Severity: finding.Severity})
	}
	return refusal
}

// RealizationConstraintRefines recognizes a refinement when the conjunction
// with the baseline leaves the candidate unchanged.
//
//nolint:ireturn // The declared consumer API returns an opaque handle from its native owner.
func RealizationConstraintRefines(candidate, baseline Fragment, limits ConstraintLimits) (Fragment, error) {
	composed, err := ComposeRealizationConstraints(candidate, baseline, limits)
	if err != nil {
		return nil, err
	}
	if composed.Status != assuranceConformant {
		findings := make([]constraintFinding, 0, len(composed.Diagnostics))
		for _, row := range composed.Diagnostics {
			findings = append(findings, constraintFinding{Code: row.Code, Domain: row.Domain, Address: row.Address, Message: row.Message, Severity: row.Severity})
		}
		return relationFragment(constraintResult{Status: composed.Status, Diagnostics: findings})
	}
	original, err := readRelationDocument(candidate)
	if err != nil {
		return nil, err
	}
	if !equal(composed.Document.Document(), original.document) {
		return relationFragment(constraintFailure("nonconformant", "", "The candidate is not a recognized structural refinement of the baseline."))
	}
	return relationFragment(constraintSuccess())
}

// compose returns the conjunction of two nodes or the reason of a conflict.
func (c *constraintComposer) compose(left, right map[string]any) (map[string]any, string) {
	presence := intersectPresence(stringAt(left, termPresence), stringAt(right, termPresence))
	if presence == "" {
		return nil, "Constraint presence declarations conflict."
	}
	left, right = withPresence(left, requirementRequired), withPresence(right, requirementRequired)
	if presence == presenceForbidden {
		return c.conjunction(c.canonical([]any{left, right}), presence), ""
	}
	node, conflict := composeSimple(left, right)
	if conflict != "" {
		return nil, conflict
	}
	if node != nil {
		return withPresence(node, presence), ""
	}
	var parts []any
	for _, side := range []map[string]any{left, right} {
		if stringAt(side, termKind) == termAllOf {
			parts = append(parts, array(side[fieldConstraints])...)
		} else {
			parts = append(parts, side)
		}
	}
	parts, conflict = foldExact(c.canonical(parts))
	if conflict != "" {
		return nil, conflict
	}
	return c.conjunction(parts, presence), ""
}

func withPresence(node map[string]any, presence string) map[string]any {
	node = maps.Clone(node)
	node[termPresence] = presence
	return node
}

// conjunction keeps one constraint as it is and joins more in one all-of node.
func (c *constraintComposer) conjunction(parts []any, presence string) map[string]any {
	if len(parts) == 1 {
		return withPresence(object(parts[0]), presence)
	}
	if len(parts) == 0 || len(parts) > maxConjunctionWidth {
		c.exhausted = true
		return nil
	}
	return map[string]any{termKind: termAllOf, fieldConstraints: parts, termPresence: presence, termOrigin: termAuthor}
}

// canonical removes repeated nodes, sorts the others by digest and drops a
// delegated node when another node of the same origin decides the value.
func (c *constraintComposer) canonical(nodes []any) []any {
	unique, origins := map[string]any{}, map[string]bool{}
	for _, node := range nodes {
		c.budget.operations++
		key, err := jsonDigest(node)
		if err != nil || c.budget.operations > c.budget.limits.MaxOperations {
			c.exhausted = true
			return nil
		}
		unique[key] = node
		if stringAt(node, termKind) != termDelegated {
			origins[stringAt(node, termOrigin)] = true
		}
	}
	result := make([]any, 0, len(unique))
	for _, key := range slices.Sorted(maps.Keys(unique)) {
		if node := unique[key]; stringAt(node, termKind) != termDelegated || !origins[stringAt(node, termOrigin)] {
			result = append(result, node)
		}
	}
	return result
}

func composeSimple(left, right map[string]any) (map[string]any, string) {
	sameOrigin := stringAt(left, termOrigin) == stringAt(right, termOrigin)
	switch {
	case identicalJSON(left, right):
		return left, ""
	case sameOrigin && stringAt(left, termKind) == termDelegated:
		return right, ""
	case sameOrigin && stringAt(right, termKind) == termDelegated:
		return left, ""
	}
	return composeExact(left, right, sameOrigin)
}

func composeExact(left, right map[string]any, sameOrigin bool) (map[string]any, string) {
	if stringAt(left, termKind) != kindLiteral {
		left, right = right, left
	}
	if stringAt(left, termKind) != kindLiteral {
		return nil, ""
	}
	switch stringAt(right, termKind) {
	case kindLiteral:
		if !sameScalar(left[termValue], right[termValue]) {
			return nil, exactValuesConflict
		}
	case fieldDomain:
		membership := domainMembership(left[termValue], right)
		if membership == statusNonconformant {
			return nil, exactOutsideDomain
		}
		sameOrigin = sameOrigin && membership == assuranceConformant
	default:
		return nil, ""
	}
	if !sameOrigin {
		return nil, ""
	}
	return left, ""
}

func domainMembership(actual any, node any) string {
	engine := constraintEvaluation{limits: DefaultConstraintLimits()}
	return engine.domain(&constraintNode{Domain: at(node, fieldDomain)}, actual, "").Status
}

// foldExact compares each part with the first exact value. It removes a domain
// of the same origin that the exact value satisfies.
func foldExact(parts []any) ([]any, string) {
	index := slices.IndexFunc(parts, func(node any) bool { return stringAt(node, termKind) == kindLiteral })
	if index < 0 {
		return parts, ""
	}
	exact := parts[index]
	kept := make([]any, 0, len(parts))
	for _, node := range parts {
		kind := stringAt(node, termKind)
		if kind == kindLiteral && !sameScalar(at(exact, termValue), at(node, termValue)) {
			return nil, exactValuesConflict
		}
		membership := ""
		if kind == fieldDomain {
			membership = domainMembership(at(exact, termValue), node)
		}
		if membership == "nonconformant" {
			return nil, exactOutsideDomain
		}
		if membership != assuranceConformant || stringAt(node, termOrigin) != stringAt(exact, termOrigin) {
			kept = append(kept, node)
		}
	}
	return kept, ""
}

func intersectPresence(left, right string) string {
	switch {
	case left == right:
		return left
	case left == termOptional:
		return right
	case right == termOptional:
		return left
	}
	return ""
}

// identicalJSON compares two trees and keeps the distinction between an
// integer spelling and a decimal spelling at each scalar.
func identicalJSON(left, right any) bool {
	if fields, ok := left.(map[string]any); ok {
		others := object(right)
		if others == nil || len(fields) != len(others) {
			return false
		}
		for name, member := range fields {
			other, present := others[name]
			if !present || !identicalJSON(member, other) {
				return false
			}
		}
		return true
	}
	if rows, ok := left.([]any); ok {
		others, same := right.([]any)
		return same && slices.EqualFunc(rows, others, identicalJSON)
	}
	return sameScalar(left, right)
}

func sameScalar(left, right any) bool {
	return left == nil && right == nil || domain.Equal(left, right)
}

func decodeConstraint(document any) (constraintDocument, error) {
	raw, err := json.Marshal(document)
	if err != nil {
		return constraintDocument{}, fragmentInvalid()
	}
	var native constraintDocument
	if decodeExact(raw, &native) != nil || native.Root == nil {
		return constraintDocument{}, fragmentInvalid()
	}
	return native, nil
}

func relationFragment(result constraintResult) (Fragment, error) { //nolint:ireturn // Each relation returns the owner's sealed result.
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	return fragment{profile: RealizationConstraintEvaluation, data: raw}, nil
}
