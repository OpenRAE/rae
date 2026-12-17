package main

import "slices"

type mutation struct {
	ID             string
	Selector       map[string]any
	Location       int
	Removed, Added []edge
	Graph          graph[singleState]
}

func caseIDs() []string {
	return []string{termHiddenDenial, termHiddenObservation, termHiddenDivergence, termRemovedDelivery, termLaterCutReplay}
}
func modes() []string {
	return []string{"bisim", "weak-bisim", termBranchingBisim, termDpbranchingBisim}
}

func reachable[S comparable](g graph[S]) map[int]bool {
	return reachedNodes(g.Edges)
}
func mutationDocument(m mutation) map[string]any {
	return map[string]any{"case_id": m.ID, "mutation_revision": "rev1", "mutated_side": termConcrete, "selector": m.Selector, "location": m.Location, "removed_semantic_edges": edgeRows(m.Removed), "added_semantic_edges": edgeRows(m.Added), "stored_states": len(m.Graph.States), "reachable_states": len(reachable(m.Graph)), "expected_dpbranching_bisim": false}
}

func mutationLocation(g graph[singleState], selector map[string]any) (int, error) {
	location := -1
	for i, s := range g.States {
		doc := singleDocument(s, termConcrete)
		matches, err := selectorMatches(selector, doc)
		if err != nil {
			return 0, err
		}
		if matches {
			if location != -1 {
				return 0, invalid("mutation selector must identify one state")
			}
			location = i
		}
	}
	if location < 0 {
		return 0, invalid("mutation selector must identify one state")
	}
	return location, nil
}

func buildMutations(g graph[singleState]) ([]mutation, error) {
	if err := validateSingle(g, termConcrete); err != nil {
		return nil, err
	}
	declarations := [][4]string{{termHiddenDenial, termGating, termForbidden, "crossing.decision.deny"}, {termHiddenObservation, termDeliveryPending, termPlain, termCrossingObservation}, {termHiddenDivergence, termResolvingCut, termPlain, termInternalResolvePolicyCut}, {termRemovedDelivery, termCommitting, termTransform, termCrossingDelivery}, {termLaterCutReplay, termResolvingCut, termPlain, termCrossingReplayReject}}
	result := []mutation{}
	for _, d := range declarations {
		m, err := buildMutation(g, d)
		if err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	return result, nil
}

func validateDelta(g graph[singleState], m mutation) error {
	if len(m.Removed)+len(m.Added) == 0 || !slices.Contains(caseIDs(), m.ID) || len(m.Graph.States) < len(g.States) || len(m.Graph.States) > len(g.States)+2 || !slices.Equal(g.States, m.Graph.States[:len(g.States)]) {
		return invalid(errorInvalidMutationDelta)
	}
	location, err := mutationLocation(g, m.Selector)
	if err != nil || location != m.Location || !reachable(g)[location] || !reachable(m.Graph)[location] {
		return invalid(errorInvalidMutationDelta)
	}
	before := map[edge]bool{}
	for _, e := range g.Edges {
		before[e] = true
	}
	after := map[edge]bool{}
	for _, e := range m.Graph.Edges {
		if after[e] {
			return invalid(errorInvalidMutationDelta)
		}
		after[e] = true
	}
	removed, err := deltaEdges(m.Removed, before, location, len(g.States), true)
	if err != nil {
		return err
	}
	added, err := deltaEdges(m.Added, before, location, len(g.States), false)
	if err != nil {
		return err
	}
	if err = checkChangedEdges(before, after, removed, added); err != nil {
		return err
	}
	_, err = renderAUT(len(m.Graph.States), m.Graph.Edges, singleVisible(), 4096, 2<<20)
	return err
}

type calibration struct {
	ID          string
	Left, Right []byte
	Expected    []bool
}

func calibrations() []calibration {
	return []calibration{
		{"finite-stutter", []byte("des (0, 1, 2)\n(0,\"crossing.request\",1)\n"), []byte("des (0, 2, 3)\n(0,\"internal\",1)\n(1,\"crossing.request\",2)\n"), []bool{false, true, true, true}},
		{"weak-choice", []byte("des (0, 5, 4)\n(0,\"crossing.request\",3)\n(0,\"internal\",1)\n(1,\"crossing.delivery\",3)\n(1,\"internal\",2)\n(2,\"crossing.request\",3)\n"), []byte("des (1, 5, 4)\n(0,\"crossing.request\",3)\n(0,\"internal\",1)\n(1,\"crossing.delivery\",3)\n(1,\"internal\",2)\n(2,\"crossing.request\",3)\n"), []bool{false, true, false, false}},
		{"internal-divergence", []byte("des (0, 0, 1)\n"), []byte("des (0, 1, 1)\n(0,\"internal\",0)\n"), []bool{false, true, true, false}},
	}
}

func selectorMatches(selector, doc map[string]any) (bool, error) {
	matches := true
	for k, v := range selector {
		a, err := encoded(v)
		if err != nil {
			return false, err
		}
		b, err := encoded(doc[k])
		if err != nil {
			return false, err
		}
		if string(a) != string(b) {
			matches = false
			break
		}
	}
	return matches, nil
}

func buildMutation(g graph[singleState], d [4]string) (mutation, error) {
	cut, replay := "p0", termFresh
	if d[0] == termLaterCutReplay {
		cut, replay = "p1", termLaterCut
	}
	selector := map[string]any{termPhase: d[1], termCut: cut, termIntent: [4]string{termRequest0, d[2], "p0", replay}}
	if d[0] == termRemovedDelivery {
		selector["last"] = [3]string{termRequest0, "p0", termTransform}
	}
	location, err := mutationLocation(g, selector)
	if err != nil {
		return mutation{}, err
	}
	selected := []edge{}
	for _, e := range g.Edges {
		if e.From == location && e.Label == d[3] {
			selected = append(selected, e)
		}
	}
	if len(selected) != 1 {
		return mutation{}, invalid("mutation requires one enabled edge")
	}
	m := mutation{ID: d[0], Selector: selector, Location: location, Removed: selected, Added: []edge{}, Graph: graph[singleState]{States: slices.Clone(g.States)}}
	applyMutation(&m, g, selected, location)
	for _, e := range g.Edges {
		if !slices.Contains(m.Removed, e) {
			m.Graph.Edges = append(m.Graph.Edges, e)
		}
	}
	m.Graph.Edges = append(m.Graph.Edges, m.Added...)
	slices.SortFunc(m.Graph.Edges, edgeOrder)
	if err = validateDelta(g, m); err != nil {
		return mutation{}, err
	}
	return m, nil
}

func applyMutation(m *mutation, g graph[singleState], selected []edge, location int) {
	switch m.ID {
	case termHiddenDenial, termHiddenObservation:
		m.Added = []edge{{location, termInternalValidate, selected[0].To}}
	case termHiddenDivergence:
		m.Removed = []edge{}
		m.Added = []edge{{location, termInternalValidate, location}}
	case termLaterCutReplay:
		first := len(g.States)
		origin := g.States[location]
		origin.Phase = "fault-replay-permitted"
		origin.Decision = termPermit
		origin.Delivery = termPending
		m.Graph.States = append(m.Graph.States, origin)
		origin.Phase = "fault-replay-delivered"
		m.Graph.States = append(m.Graph.States, origin)
		m.Added = []edge{{location, termCrossingDecisionPermit, first}, {first, termCrossingDelivery, first + 1}, {first + 1, termCrossingObservation, selected[0].To}}
	}
}

func deltaEdges(edges []edge, before map[edge]bool, location, states int, removal bool) (map[edge]bool, error) {
	selected := map[edge]bool{}
	for _, e := range edges {
		if before[e] != removal || selected[e] || e.From != location && e.From < states {
			return nil, invalid(errorInvalidMutationDelta)
		}
		selected[e] = true
	}
	return selected, nil
}

func checkChangedEdges(before, after, removed, added map[edge]bool) error {
	expected := map[edge]bool{}
	for e := range before {
		if !removed[e] {
			expected[e] = true
		}
	}
	for e := range added {
		expected[e] = true
	}
	if len(expected) != len(after) {
		return invalid(errorInvalidMutationDelta)
	}
	for e := range after {
		if !expected[e] {
			return invalid(errorInvalidMutationDelta)
		}
	}
	return nil
}
