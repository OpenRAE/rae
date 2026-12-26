// Package formalmodel holds bounded models of the participant semantics.
//
// Each model is an independent statement of a published specification. It gives
// falsification evidence for a finite domain. It is not a production policy, a
// provider, a model checker, or a proof. The package has test files only, so no
// command or release can use a model.
package formalmodel

import (
	"iter"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

type set map[string]bool

func refs(values ...string) set {
	result := set{}
	for _, value := range values {
		result[value] = true
	}
	return result
}

func (s set) within(other set) bool {
	for value := range s {
		if !other[value] {
			return false
		}
	}
	return true
}

func (s set) equal(other set) bool { return s.within(other) && other.within(s) }

func (s set) union(others ...set) set {
	result := maps.Clone(s)
	if result == nil {
		result = set{}
	}
	for _, other := range others {
		maps.Copy(result, other)
	}
	return result
}

func (s set) minus(other set) set {
	result := set{}
	for value := range s {
		if !other[value] {
			result[value] = true
		}
	}
	return result
}

// subsets yields each subset of values.
func subsets(values ...string) iter.Seq[set] {
	return func(yield func(set) bool) {
		for mask := range 1 << len(values) {
			subset := set{}
			for index, value := range values {
				if mask&(1<<index) != 0 {
					subset[value] = true
				}
			}
			if !yield(subset) {
				return
			}
		}
	}
}

// permutations yields each order of values.
func permutations[T any](values []T) iter.Seq[[]T] {
	return func(yield func([]T) bool) { permute(slices.Clone(values), 0, yield) }
}

func permute[T any](values []T, start int, yield func([]T) bool) bool {
	if start >= len(values)-1 {
		return yield(slices.Clone(values))
	}
	for index := start; index < len(values); index++ {
		values[start], values[index] = values[index], values[start]
		more := permute(values, start+1, yield)
		values[start], values[index] = values[index], values[start]
		if !more {
			return false
		}
	}
	return true
}

// equalValues compares model values with their private fields. A nil and an
// empty collection are equal.
func equalValues(left, right any) bool {
	return cmp.Equal(left, right, cmp.Exporter(func(reflect.Type) bool { return true }), cmpopts.EquateEmpty())
}

func check(t *testing.T, holds bool, claim string) {
	t.Helper()
	if !holds {
		t.Error("does not hold: " + claim)
	}
}

func same(t *testing.T, got, want any, claim string) {
	t.Helper()
	if !equalValues(got, want) {
		t.Errorf("%s: got %v, want %v", claim, got, want)
	}
}

func refused(t *testing.T, err, want error, claim string) {
	t.Helper()
	if err == nil || err.Error() != want.Error() {
		t.Errorf("%s: error %v, want %v", claim, err, want)
	}
}
