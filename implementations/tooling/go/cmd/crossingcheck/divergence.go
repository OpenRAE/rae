package main

type divergence struct{ Prefix, Cycle []edge }

func checkDivergence(left, right []byte, w divergence) error {
	opposing, err := witnessGraph(left)
	if err != nil {
		return err
	}
	g, err := witnessGraph(right)
	if err != nil {
		return err
	}
	for _, e := range opposing.Edges {
		if e.Label == termInternal {
			return invalid("opposing graph has internal transitions")
		}
	}
	if len(w.Cycle) == 0 || len(w.Prefix) > 512 || len(w.Cycle) > 512 {
		return invalid("invalid divergence witness")
	}
	actual := map[edge]bool{}
	for _, e := range g.Edges {
		actual[e] = true
	}

	start, err := walkDivergence(actual, w.Prefix, g.Initial, false)
	if err != nil {
		return err
	}
	end, err := walkDivergence(actual, w.Cycle, start, true)
	if err != nil {
		return err
	}
	if start != end {
		return invalid("divergence cycle is not closed")
	}
	return nil
}

func divergenceWitness(raw []byte) (divergence, error) {
	g, err := witnessGraph(raw)
	if err != nil {
		return divergence{}, err
	}
	paths := map[int][]edge{g.Initial: {}}
	queue := []int{g.Initial}
	for cursor := 0; cursor < len(queue); cursor++ {
		state := queue[cursor]
		if cycle, ok := internalSelfCycle(g.Edges, state); ok {
			return divergence{paths[state], []edge{cycle}}, nil
		}
		for _, e := range g.Edges {
			if e.From != state {
				continue
			}
			if _, seen := paths[e.To]; !seen {
				path := append([]edge{}, paths[state]...)
				paths[e.To] = append(path, e)
				queue = append(queue, e.To)
			}
		}
	}
	return divergence{}, invalid("no reachable internal self-cycle")
}

func walkDivergence(actual map[edge]bool, path []edge, start int, internal bool) (int, error) {
	for _, e := range path {
		if e.From != start || !actual[e] || internal && e.Label != termInternal {
			return 0, invalid("invalid divergence path")
		}
		start = e.To
	}
	return start, nil
}

func internalSelfCycle(edges []edge, state int) (edge, bool) {
	for _, e := range edges {
		if e.From == state && e.Label == termInternal && e.To == state {
			return e, true
		}
	}
	return edge{}, false
}
