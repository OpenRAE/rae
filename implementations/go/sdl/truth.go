package sdl

import (
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

// TruthValue is the portable outcome of a proposition. TruthUnsupported is a
// realization disposition, so it stays separate from missing evidence and from
// falsity.
type TruthValue string

// The portable outcome domain.
const (
	TruthTrue        TruthValue = "true"
	TruthFalse       TruthValue = "false"
	TruthUnknown     TruthValue = "unknown"
	TruthUnsupported TruthValue = "unsupported"
)

// TruthCompositionMode selects one portable composition table.
type TruthCompositionMode string

// The portable composition tables.
const (
	ComposeAllOf   TruthCompositionMode = "all_of"
	ComposeAnyOf   TruthCompositionMode = "any_of"
	ComposeAtLeast TruthCompositionMode = "at_least"
)

// SubjectQuantifier aggregates the finite subjects of one proposition.
type SubjectQuantifier string

// The subject quantifiers.
const (
	QuantifyAll     SubjectQuantifier = "all"
	QuantifyAny     SubjectQuantifier = "any"
	QuantifyAtLeast SubjectQuantifier = "at_least"
)

// AssertionPolarity is the expected polarity of a referenced proposition.
type AssertionPolarity string

// The assertion polarities.
const (
	PositiveAssertion AssertionPolarity = "positive"
	NegativeAssertion AssertionPolarity = "negative"
)

func invalidTruth() error { return fault.New(fault.InvalidInput, "sdl-truth-composition", nil) }

func (value TruthValue) known() bool {
	return value == TruthTrue || value == TruthFalse || value == TruthUnknown || value == TruthUnsupported
}

// EvaluateAssertion applies the polarity of an assertion to its proposition
// outcome. A negative polarity does not decide an unknown or unsupported outcome.
func EvaluateAssertion(value TruthValue, polarity AssertionPolarity) (TruthValue, error) {
	if !value.known() || polarity != PositiveAssertion && polarity != NegativeAssertion {
		return "", invalidTruth()
	}
	if polarity == PositiveAssertion {
		return value, nil
	}
	switch value {
	case TruthTrue:
		return TruthFalse, nil
	case TruthFalse:
		return TruthTrue, nil
	case TruthUnknown, TruthUnsupported:
	}
	return value, nil
}

// ComposeTruth composes a non-empty sequence of outcomes. ComposeAtLeast
// requires a threshold from 1 to the sequence length. The other modes accept none.
func ComposeTruth(values []TruthValue, mode TruthCompositionMode, threshold *int) (TruthValue, error) {
	if len(values) == 0 || slices.ContainsFunc(values, func(value TruthValue) bool { return !value.known() }) {
		return "", invalidTruth()
	}
	switch mode {
	case ComposeAtLeast:
		if threshold == nil || *threshold < 1 || *threshold > len(values) {
			return "", invalidTruth()
		}
		return composeAtLeast(values, *threshold), nil
	case ComposeAllOf:
		return composeUniform(values, threshold, TruthFalse, TruthTrue)
	case ComposeAnyOf:
		return composeUniform(values, threshold, TruthTrue, TruthFalse)
	}
	return "", invalidTruth()
}

// QuantifySubjectTruth aggregates the outcome of each subject of a proposition.
func QuantifySubjectTruth(values []TruthValue, quantifier SubjectQuantifier, threshold *int) (TruthValue, error) {
	switch quantifier {
	case QuantifyAll:
		return ComposeTruth(values, ComposeAllOf, threshold)
	case QuantifyAny:
		return ComposeTruth(values, ComposeAnyOf, threshold)
	case QuantifyAtLeast:
		return ComposeTruth(values, ComposeAtLeast, threshold)
	}
	return "", invalidTruth()
}

// composeUniform returns decisive when one value has it, and otherwise the
// uniform outcome when each value has it.
func composeUniform(values []TruthValue, threshold *int, decisive, uniform TruthValue) (TruthValue, error) {
	if threshold != nil {
		return "", invalidTruth()
	}
	if slices.Contains(values, decisive) {
		return decisive, nil
	}
	if !slices.ContainsFunc(values, func(value TruthValue) bool { return value != uniform }) {
		return uniform, nil
	}
	return indeterminateTruth(values), nil
}

func composeAtLeast(values []TruthValue, threshold int) TruthValue {
	var satisfied, undecided int
	for _, value := range values {
		switch value {
		case TruthTrue:
			satisfied++
		case TruthUnknown, TruthUnsupported:
			undecided++
		case TruthFalse:
		}
	}
	if satisfied >= threshold {
		return TruthTrue
	}
	if satisfied+undecided < threshold {
		return TruthFalse
	}
	return indeterminateTruth(values)
}

func indeterminateTruth(values []TruthValue) TruthValue {
	if slices.Contains(values, TruthUnsupported) {
		return TruthUnsupported
	}
	return TruthUnknown
}
