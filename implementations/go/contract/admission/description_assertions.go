package admission

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
)

const (
	stateKnown         = "known"
	stateKnownAbsent   = "known-absent"
	stateContradictory = "contradictory"
	stateWindows       = "different-windows"

	fieldFacts      = "facts"
	fieldFactIDs    = "fact_ids"
	fieldSubject    = "subject"
	fieldProvenance = "provenance"
	fieldCoverage   = "coverage"
	fieldBasis      = "basis"
	fieldLimits     = "limitations"
)

// windowAssertions keeps the markers of each address in one observation
// window. Two different marker sets at one address contradict each other.
type windowAssertions struct {
	markers map[string][]string
	paths   map[string][]string
	absent  map[string]bool
}

func effectiveProvenance(description, claim any) any {
	if own := at(claim, fieldProvenance); own != nil {
		return own
	}
	return at(description, fieldProvenance)
}

func observationWindow(provenance any) (string, error) {
	return jsonDigest([]any{at(provenance, "recorded_at"), at(provenance, "window_ref"), at(provenance, "operation_ref"), at(provenance, "configuration_ref")})
}

func (w *windowAssertions) add(fact any) error {
	path := jsonpointer.Tokens(stringAt(fact, fieldSubject))
	if stringAt(fact, termState) == stateKnownAbsent {
		w.absent[join(path...)] = true
		return nil
	}
	return w.value(path, at(fact, termValue))
}

func (w *windowAssertions) value(path []string, node any) error {
	marker, err := assertionMarker(node)
	if err != nil {
		return err
	}
	key := join(path...)
	w.paths[key] = path
	if !slices.Contains(w.markers[key], marker) {
		w.markers[key] = append(w.markers[key], marker)
	}
	children, err := assertionChildren(node)
	if err != nil {
		return err
	}
	for name, child := range children {
		if err := w.value(append(slices.Clone(path), name), child); err != nil {
			return err
		}
	}
	return nil
}

// assertionChildren names each member of a structured value by its own identity.
func assertionChildren(node any) (map[string]any, error) {
	children := map[string]any{}
	switch stringAt(node, termKind) {
	case kindRecursiveRecord:
		return object(at(node, fieldFields)), nil
	case termSequence:
		for index, member := range array(at(node, termItems)) {
			children[strconv.Itoa(index)] = member
		}
	case termKeyedCollection:
		for _, member := range array(at(node, "members")) {
			identity, err := jsonDigest(at(member, termIdentity))
			if err != nil {
				return nil, err
			}
			children["@"+identity] = at(member, termConstraint)
		}
	}
	return children, nil
}

// assertionMarker identifies the local claim of one node. A scalar keeps its
// JSON type, and a collection keeps its identity rule.
func assertionMarker(node any) (string, error) {
	switch kind := stringAt(node, termKind); kind {
	case kindLiteral:
		value := at(node, termValue)
		return jsonDigest([]any{kind, scalarTypeName(value), value})
	case termKeyedCollection:
		return jsonDigest([]any{kind, at(node, "identity_fields"), at(node, "collection_kind")})
	default:
		return kind, nil
	}
}

// scalarTypeName separates an integer spelling from a decimal spelling.
func scalarTypeName(value any) string {
	switch scalar := value.(type) {
	case nil:
		return termNull
	case string:
		return typeString
	case bool:
		return typeBoolean
	case json.Number:
		if !strings.ContainsAny(string(scalar), ".eE") {
			return termInteger
		}
	}
	return typeNumber
}

func (w *windowAssertions) conflicts() bool {
	for key, path := range w.paths {
		if len(w.markers[key]) > 1 {
			return true
		}
		for length := range len(path) + 1 {
			if w.absent[join(path[:length]...)] {
				return true
			}
		}
	}
	return false
}

// assertionConflict returns the conflict category of the supplied facts, or an
// empty text. Facts of separate windows never prove one common state.
func assertionConflict(description any) (string, error) {
	facts := array(at(description, fieldFacts))
	if slices.ContainsFunc(facts, func(fact any) bool { return stringAt(fact, termState) == stateContradictory }) {
		return stateContradictory, nil
	}
	windows, err := groupAssertions(description, facts)
	if err != nil {
		return "", err
	}
	for _, window := range windows {
		if window.conflicts() {
			return stateContradictory, nil
		}
	}
	if len(windows) > 1 {
		return stateWindows, nil
	}
	return "", nil
}

func groupAssertions(description any, facts []any) (map[string]*windowAssertions, error) {
	windows := map[string]*windowAssertions{}
	for _, fact := range facts {
		if state := stringAt(fact, termState); state != stateKnown && state != stateKnownAbsent {
			continue
		}
		key, err := observationWindow(effectiveProvenance(description, fact))
		if err != nil {
			return nil, err
		}
		if windows[key] == nil {
			windows[key] = &windowAssertions{markers: map[string][]string{}, paths: map[string][]string{}, absent: map[string]bool{}}
		}
		if err := windows[key].add(fact); err != nil {
			return nil, err
		}
	}
	return windows, nil
}
