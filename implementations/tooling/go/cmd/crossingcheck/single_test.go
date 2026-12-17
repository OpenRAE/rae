package main

import (
	"bytes"
	"context"
	"os"
	"slices"
	"strconv"
	"testing"
)

// The fixtures were recorded by the unchanged Python authorities at
// 98e50ccc89f9aa38a9c9d2dbbc26adaa8e1f8429. They are test inputs, not evidence.
func TestSingleReferenceArtifacts(t *testing.T) {
	for _, side := range []string{"abstract", "concrete"} {
		t.Run(side, func(t *testing.T) {
			checkSingleReference(t, side)
		})
	}
}

func TestSingleExhaustionAndUnknownSide(t *testing.T) {
	for _, side := range []string{"abstract", "concrete", "unknown"} {
		if _, err := singleModel(t.Context(), side, 1); err == nil {
			t.Fatal("accepted exhausted or unsupported model")
		}
	}
}

func TestSinglePolicyReplayAndAtomicProgress(t *testing.T) {
	for _, side := range []string{"abstract", "concrete"} {
		g, err := singleModel(t.Context(), side, 4096)
		if err != nil {
			t.Fatal(err)
		}
		for _, arc := range g.Edges {
			before, after := g.States[arc.From], g.States[arc.To]
			if side == "concrete" && before.Head != after.Head && (arc.Label != "internal.atomic-commit" || before.HasLast || !after.HasLast) {
				t.Fatal("history changed outside a fresh atomic commit")
			}
			if arc.Label == "crossing.replay.reject" && (before.Last != after.Last || after.Phase != "terminal") {
				t.Fatal("replay changed original result")
			}
		}
	}
}

func checkSingleReference(t *testing.T, side string) {
	t.Helper()
	g, err := singleModel(t.Context(), side, 4096)
	if err != nil {
		t.Fatal(err)
	}
	got, err := singleSidecar(g, side)
	if err != nil {
		t.Fatal(err)
	}
	// #nosec G304 -- side is one of the two literal authority names in this test.
	want, err := os.ReadFile("testdata/" + side + ".json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s differs from the independent Python artifact", side)
	}
	if err := validateSingle(g, side); err != nil {
		t.Fatal(err)
	}
	g.Edges = g.Edges[:len(g.Edges)-1]
	if validateSingle(g, side) == nil {
		t.Fatal("accepted incomplete closure")
	}
}

func TestGraphTraversalDoesNotDependOnSuccessorOrder(t *testing.T) {
	arcs := []transition[int]{{"z", 2}, {"a", 1}}
	next := func(state int) ([]transition[int], error) {
		if state == 0 {
			return slices.Clone(arcs), nil
		}
		return nil, nil
	}
	first, err := enumerate(t.Context(), 0, next, strconv.Itoa, 4)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(arcs)
	second, err := enumerate(t.Context(), 0, next, strconv.Itoa, 4)
	if err != nil || !slices.Equal(first.States, second.States) || !slices.Equal(first.Edges, second.Edges) {
		t.Fatal("successor order changed the model", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = enumerate(ctx, 0, next, strconv.Itoa, 4); err == nil {
		t.Fatal("cancelled construction returned a partial graph")
	}
}
