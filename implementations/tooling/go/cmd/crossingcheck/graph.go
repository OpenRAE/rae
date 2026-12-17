// Command crossingcheck generates finite crossing models and independently
// admits machine-check results. researchcapture owns execution and custody.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

type edge struct {
	From  int
	Label string
	To    int
}
type transition[S comparable] struct {
	Label  string
	Target S
}
type graph[S comparable] struct {
	States []S
	Edges  []edge
}

func invalid(code string) error {
	return fault.New(fault.EvidenceIntegrity, strings.ReplaceAll(code, " ", "-"), nil)
}

func encoded(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	raw, err = canonjson.JCS(raw)
	return append(raw, '\n'), err
}

func edgeOrder(a, b edge) int {
	if n := cmp.Compare(a.From, b.From); n != 0 {
		return n
	}
	if n := cmp.Compare(a.Label, b.Label); n != 0 {
		return n
	}
	return cmp.Compare(a.To, b.To)
}

func enumerate[S comparable](ctx context.Context, start S, next func(S) ([]transition[S], error), order func(S) string, limit int) (graph[S], error) {
	if limit < 1 {
		return graph[S]{}, invalid("model resource limit exceeded")
	}
	g := graph[S]{States: []S{start}, Edges: []edge{}}
	index := map[S]int{start: 0}
	seen := map[edge]bool{}
	for cursor := 0; ; cursor++ {
		if cursor >= len(g.States) {
			break
		}
		if err := ctx.Err(); err != nil {
			return graph[S]{}, err
		}
		arcs, err := next(g.States[cursor])
		if err != nil {
			return graph[S]{}, err
		}
		slices.SortFunc(arcs, func(a, b transition[S]) int {
			if n := cmp.Compare(a.Label, b.Label); n != 0 {
				return n
			}
			return cmp.Compare(order(a.Target), order(b.Target))
		})
		if err = appendTransitions(&g, index, seen, arcs, cursor, limit); err != nil {
			return graph[S]{}, err
		}
	}
	slices.SortFunc(g.Edges, edgeOrder)
	return g, nil
}

func closure[S comparable](g graph[S], start S, next func(S) ([]transition[S], error)) error {
	if len(g.States) == 0 || g.States[0] != start {
		return invalid("invalid model initial state")
	}
	index := map[S]int{}
	for id, state := range g.States {
		if _, exists := index[state]; exists {
			return invalid("duplicate model states")
		}
		index[state] = id
	}
	expected, err := expectedEdges(g, index, next)
	if err != nil {
		return err
	}
	if len(expected) != len(g.Edges) {
		return invalid(termIncompleteModelTransitionClosure)
	}
	actual := map[edge]bool{}
	for _, e := range g.Edges {
		if !expected[e] || actual[e] {
			return invalid(termIncompleteModelTransitionClosure)
		}
		actual[e] = true
	}
	reached := reachedNodes(g.Edges)
	if len(reached) != len(g.States) {
		return invalid("unreachable model states")
	}
	return nil
}

func edgeRows(edges []edge) [][3]any {
	rows := make([][3]any, 0, len(edges))
	for _, e := range edges {
		rows = append(rows, [3]any{e.From, e.Label, e.To})
	}
	return rows
}

func appendTransitions[S comparable](g *graph[S], index map[S]int, seen map[edge]bool, arcs []transition[S], cursor, limit int) error {
	for _, arc := range arcs {
		id, exists := index[arc.Target]
		if !exists {
			if len(g.States) >= limit {
				return invalid("model resource limit exceeded")
			}
			id = len(g.States)
			index[arc.Target] = id
			g.States = append(g.States, arc.Target)
		}
		e := edge{cursor, arc.Label, id}
		if !seen[e] {
			seen[e] = true
			g.Edges = append(g.Edges, e)
		}
	}
	return nil
}

func expectedEdges[S comparable](g graph[S], index map[S]int, next func(S) ([]transition[S], error)) (map[edge]bool, error) {
	expected := map[edge]bool{}
	for id, state := range g.States {
		arcs, err := next(state)
		if err != nil {
			return nil, err
		}
		for _, arc := range arcs {
			to, ok := index[arc.Target]
			if !ok {
				return nil, invalid(termIncompleteModelTransitionClosure)
			}
			expected[edge{id, arc.Label, to}] = true
		}
	}
	return expected, nil
}

func reachedNodes(edges []edge) map[int]bool {
	reached := map[int]bool{0: true}
	for changed := true; changed; {
		changed = false
		for _, e := range edges {
			if reached[e.From] && !reached[e.To] {
				reached[e.To] = true
				changed = true
			}
		}
	}
	return reached
}
