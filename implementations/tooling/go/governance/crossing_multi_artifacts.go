package governance

import (
	"bytes"
	"fmt"
)

func crossingMultiArtifacts(bundle map[string][]byte, name string, g crossingGraph, concrete bool, aut []byte) (map[string]any, error) {
	lines := bytes.SplitAfter(aut, []byte{'\n'})
	if len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	autParts := []string{}
	for first := 0; first < len(lines); first += 5000 {
		file := fmt.Sprintf("%s.aut-%03d.part", name, first/5000)
		bundle[file] = bytes.Join(lines[first:min(first+5000, len(lines))], nil)
		autParts = append(autParts, file)
	}
	edgeMaps := []string{}
	for first := 0; first < len(g.edges); first += 5000 {
		file := fmt.Sprintf("%s.edges-%03d.json", name, first/5000)
		data, err := crossingJSON(map[string]any{"first_edge": first, "semantic_edges": crossingEdgeValues(g.edges[first:min(first+5000, len(g.edges))])})
		if err != nil {
			return nil, err
		}
		bundle[file] = data
		edgeMaps = append(edgeMaps, file)
	}
	columns := []string{crossingTextPhase, crossingTextCut, crossingTextHead, crossingTextLedger, "effects", "known", crossingTextIntent, crossingTextDecision}
	if concrete {
		columns = append(columns, "gate", "capability", crossingTextChanged)
	}
	stateMaps, ledgers, err := crossingMultiStateMaps(bundle, name, g, concrete, columns)
	if err != nil {
		return nil, err
	}
	data, err := crossingJSON(map[string]any{"entries": ledgers})
	if err != nil {
		return nil, err
	}
	bundle[name+".ledgers.json"] = data
	projected, err := parseCrossingAUT(aut, true, 100000, 32<<20)
	if err != nil {
		return nil, err
	}
	return map[string]any{crossingTextStates: len(g.states), "transitions": len(g.edges), "projected_transitions": len(projected.edges), "initial_states": 1, "initial_ordinal": g.initial, "initial_state": g.states[g.initial].document(true, concrete), "state_maps": stateMaps, "ledger_map": name + ".ledgers.json", "aut_parts": autParts, "aut_digest": crossingDigest(aut), "aut_bytes": len(aut), "edge_maps": edgeMaps}, nil
}

func crossingMultiStateMaps(bundle map[string][]byte, name string, g crossingGraph, concrete bool, columns []string) ([]string, []any, error) {
	type ledgerKey struct {
		entries [2]crossingEntry
		count   int
	}
	ledgerIDs := map[ledgerKey]int{}
	ledgers := []any{}
	stateMaps := []string{}
	for first := 0; first < len(g.states); first += 2000 {
		rows := []any{}
		for _, state := range g.states[first:min(first+2000, len(g.states))] {
			key := ledgerKey{state.ledger, state.count}
			id, exists := ledgerIDs[key]
			if !exists {
				id = len(ledgers)
				ledgerIDs[key] = id
				ledgers = append(ledgers, state.ledgerValues())
			}
			row := crossingMultiStateRow(state, concrete, columns, id)
			rows = append(rows, row)
		}
		file := fmt.Sprintf("%s.states-%03d.json", name, first/2000)
		data, err := crossingJSON(map[string]any{"first_ordinal": first, "columns": columns, crossingTextStates: rows})
		if err != nil {
			return nil, nil, err
		}
		bundle[file] = data
		stateMaps = append(stateMaps, file)
	}
	return stateMaps, ledgers, nil
}

func crossingMultiStateRow(state crossingState, concrete bool, columns []string, id int) []any {
	d := state.document(true, concrete)
	row := make([]any, len(columns))
	for i, column := range columns {
		row[i] = d[column]
		if column == crossingTextLedger {
			row[i] = id
		}
	}
	return row
}
