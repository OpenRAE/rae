package governance

import (
	"maps"
	"slices"
)

type crossingMutation struct {
	id             string
	selector       map[string]any
	location       int
	removed, added []crossingEdge
	graph          crossingGraph
}

func crossingReachable(g crossingGraph) map[int]bool {
	seen := map[int]bool{g.initial: true}
	queue := []int{g.initial}
	next := make([][]int, len(g.states))
	for _, edge := range g.edges {
		if edge.source >= 0 && edge.source < len(next) {
			next[edge.source] = append(next[edge.source], edge.target)
		}
	}
	for cursor := 0; cursor < len(queue); cursor++ {
		for _, target := range next[queue[cursor]] {
			if !seen[target] {
				seen[target] = true
				queue = append(queue, target)
			}
		}
	}
	return seen
}
func crossingEdgeValues(edges []crossingEdge) []any {
	out := make([]any, len(edges))
	for i, edge := range edges {
		out[i] = []any{edge.source, edge.label, edge.target}
	}
	return out
}
func (m crossingMutation) document() map[string]any {
	return map[string]any{"case_id": m.id, "mutation_revision": "rev1", "mutated_side": crossingTextConcrete, "selector": m.selector, "location": m.location, "removed_semantic_edges": crossingEdgeValues(m.removed), "added_semantic_edges": crossingEdgeValues(m.added), "stored_states": len(m.graph.states), "reachable_states": len(crossingReachable(m.graph)), "expected_dpbranching_bisim": false}
}
func crossingLocation(g crossingGraph, selector map[string]any) (int, error) {
	location := -1
	for i, s := range g.states {
		d := s.document(false, true)
		match := true
		for key, value := range selector {
			if !crossingMappingEqual(d[key], value) {
				match = false
				break
			}
		}
		if match {
			if location != -1 {
				return 0, crossingInvalid("mutation selector must identify one state")
			}
			location = i
		}
	}
	if location < 0 {
		return 0, crossingInvalid("mutation selector must identify one state")
	}
	return location, nil
}
func crossingEdgeSet(edges []crossingEdge) map[crossingEdge]bool {
	set := make(map[crossingEdge]bool, len(edges))
	for _, edge := range edges {
		set[edge] = true
	}
	return set
}
func validateCrossingDelta(baseline crossingGraph, mutation crossingMutation) error {
	bad := crossingInvalid("invalid mutation delta")
	before, after := crossingEdgeSet(baseline.edges), crossingEdgeSet(mutation.graph.edges)
	removed, added := crossingEdgeSet(mutation.removed), crossingEdgeSet(mutation.added)
	if len(removed)+len(added) == 0 || len(removed) != len(mutation.removed) || len(added) != len(mutation.added) || len(after) != len(mutation.graph.edges) || mutation.graph.initial != baseline.initial || len(mutation.graph.states) < len(baseline.states) || len(mutation.graph.states) > len(baseline.states)+2 || !slices.Equal(mutation.graph.states[:len(baseline.states)], baseline.states) {
		return bad
	}
	location, err := crossingLocation(baseline, mutation.selector)
	if err != nil || location != mutation.location || !crossingReachable(baseline)[location] || !crossingReachable(mutation.graph)[location] {
		return bad
	}
	if err = crossingDeltaEdges(before, after, removed, added, location, len(baseline.states)); err != nil {
		return err
	}
	recovered := maps.Clone(after)
	for edge := range added {
		delete(recovered, edge)
	}
	for edge := range removed {
		recovered[edge] = true
	}
	if !maps.Equal(before, recovered) {
		return bad
	}
	_, err = renderCrossingAUT(mutation.graph, false, 4096, 2<<20)
	return err
}
func buildCrossingMutations() ([]crossingMutation, error) {
	baseline, err := buildCrossingGraph(false, true, 4096)
	if err != nil {
		return nil, err
	}
	declarations := []struct{ id, phase, item, label string }{
		{crossingTextHiddenDenial, crossingTextGating, catalogPhaseForbidden, crossingTextCrossingDecisionDeny},
		{crossingTextHiddenObservation, crossingTextDeliveryPending, crossingTextPlain, crossingTextCrossingObservation},
		{crossingTextHiddenDivergence, crossingTextResolvingCut, crossingTextPlain, crossingTextInternalResolvePolicyCut},
		{crossingTextRemovedDelivery, crossingTextCommitting, crossingTextTransform, crossingTextCrossingDelivery},
		{crossingTextLaterCutReplay, crossingTextResolvingCut, crossingTextPlain, "crossing.replay.reject"},
	}
	out := make([]crossingMutation, 0, len(declarations))
	for _, row := range declarations {
		cut, mode := "p0", crossingTextFresh
		if row.id == crossingTextLaterCutReplay {
			cut, mode = "p1", crossingTextLaterCut
		}
		selector := map[string]any{crossingTextPhase: row.phase, crossingTextCut: cut, crossingTextIntent: []any{crossingTextRequest0, row.item, "p0", mode}}
		if row.id == crossingTextRemovedDelivery {
			selector["last"] = []any{crossingTextRequest0, "p0", crossingTextTransform}
		}
		location, err := crossingLocation(baseline, selector)
		if err != nil {
			return nil, err
		}
		m, err := crossingMutateAt(baseline, row.id, row.label, selector, location)
		if err != nil {
			return nil, err
		}

		out = append(out, m)
	}
	return out, nil
}

func crossingDeltaEdges(before, after, removed, added map[crossingEdge]bool, location, baselineStates int) error {
	expected := maps.Clone(before)
	for edge := range removed {
		if !before[edge] || (edge.source != location && edge.source < baselineStates) {
			return crossingInvalid("invalid mutation delta")
		}
		delete(expected, edge)
	}
	for edge := range added {
		if before[edge] || (edge.source != location && edge.source < baselineStates) {
			return crossingInvalid("invalid mutation delta")
		}
		expected[edge] = true
	}
	if !maps.Equal(expected, after) {
		return crossingInvalid("invalid mutation delta")
	}
	return nil
}

func crossingMutateAt(baseline crossingGraph, id, label string, selector map[string]any, location int) (crossingMutation, error) {
	matches := []crossingEdge{}
	for _, edge := range baseline.edges {
		if edge.source == location && edge.label == label {
			matches = append(matches, edge)
		}
	}
	if len(matches) != 1 {
		return crossingMutation{}, crossingInvalid("mutation requires one enabled edge")
	}
	edge := matches[0]
	m := crossingMutation{id: id, selector: selector, location: location, removed: []crossingEdge{edge}, added: []crossingEdge{}, graph: crossingGraph{states: slices.Clone(baseline.states), initial: baseline.initial}}
	switch id {
	case crossingTextHiddenDenial, crossingTextHiddenObservation:
		m.added = []crossingEdge{{location, crossingTextInternalValidate, edge.target}}
	case crossingTextHiddenDivergence:
		m.removed = []crossingEdge{}
		m.added = []crossingEdge{{location, crossingTextInternalValidate, location}}
	case crossingTextLaterCutReplay:
		first := len(m.graph.states)
		a, b := baseline.states[location], baseline.states[location]
		a.phase = "fault-replay-permitted"
		b.phase = "fault-replay-delivered"
		a.decision, b.decision = crossingTextPermit, crossingTextPermit
		a.delivery, b.delivery = crossingTextPending, crossingTextPending
		m.graph.states = append(m.graph.states, a, b)
		m.added = []crossingEdge{{location, crossingTextCrossingDecisionPermit, first}, {first, crossingTextCrossingDelivery, first + 1}, {first + 1, crossingTextCrossingObservation, edge.target}}
	}
	edges := crossingEdgeSet(baseline.edges)
	for _, removed := range m.removed {
		delete(edges, removed)
	}
	for _, added := range m.added {
		edges[added] = true
	}
	m.graph.edges = slices.Collect(maps.Keys(edges))
	slices.SortFunc(m.graph.edges, crossingEdgeCompare)
	if err := validateCrossingDelta(baseline, m); err != nil {
		return crossingMutation{}, err
	}
	return m, nil
}
