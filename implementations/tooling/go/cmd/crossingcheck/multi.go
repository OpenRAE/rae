package main

import (
	"context"
	"fmt"
)

type ledgerEntry struct {
	Input, Body, Policy string
	Before, After       int
	Outcome             string
}

func multiStep(label string, target multiState) ([]transition[multiState], error) {
	return []transition[multiState]{{label, target}}, nil
}

type multiState struct {
	Phase, Cut, Input, Body, Mode, Decision, Gate, Capability string
	Head, Count, Effects, Known, Slot                         int
	Ledger                                                    [2]ledgerEntry
	HasIntent, Changed                                        bool
}

func multiModel(ctx context.Context, side string, limit int) (graph[multiState], error) {
	var start multiState
	var next func(multiState) ([]transition[multiState], error)
	switch side {
	case termAbstract:
		start = multiAbstractInitial()
		next = multiAbstractNext
	case termConcrete:
		start = multiConcreteInitial()
		next = multiConcreteNext
	default:
		return graph[multiState]{}, invalid("unsupported multi model side")
	}
	g, err := enumerate(ctx, start, next, func(s multiState) string { return s.Input + "|" + s.Body }, limit)
	if err != nil {
		return g, err
	}
	return g, closure(g, start, next)
}

func ledgerDocument(s multiState) [][6]any {
	rows := make([][6]any, 0, s.Count)
	for _, r := range s.Ledger[:s.Count] {
		var policy any
		if r.Policy != "" {
			policy = r.Policy
		}
		rows = append(rows, [6]any{r.Input, r.Body, policy, r.Before, r.After, r.Outcome})
	}
	return rows
}

func multiStateMaps(g graph[multiState], side string) (map[string][]byte, error) {
	result := map[string][]byte{}
	ledgers := [][][6]any{}
	index := map[[2]ledgerEntry]int{}
	columns := []string{termPhase, termCut, termHead, "ledger", "effects", "known", termIntent, termDecision}
	if side == termConcrete {
		columns = append(columns, termGate, termCapability, termChanged)
	}
	for first := 0; first < len(g.States); first += 2000 {
		end := min(first+2000, len(g.States))
		rows := [][]any{}
		for _, s := range g.States[first:end] {
			id, ok := index[s.Ledger]
			if !ok {
				id = len(ledgers)
				index[s.Ledger] = id
				ledgers = append(ledgers, ledgerDocument(s))
			}
			row := multiStateRow(s, id, side)
			rows = append(rows, row)
		}
		raw, err := encoded(map[string]any{"first_ordinal": first, "columns": columns, termStates: rows})
		if err != nil {
			return nil, err
		}
		result[fmt.Sprintf("%s.states-%03d.json", side, first/2000)] = raw
	}
	raw, err := encoded(map[string]any{"entries": ledgers})
	if err != nil {
		return nil, err
	}
	result[side+".ledgers.json"] = raw
	return result, nil
}

func multiStateRow(s multiState, id int, side string) []any {
	var intent any
	if s.HasIntent {
		intent = [4]any{s.Slot, s.Input, s.Body, s.Mode}
	}
	row := []any{s.Phase, s.Cut, s.Head, id, s.Effects, s.Known, intent, s.Decision}
	if side == termConcrete {
		row = append(row, s.Gate, s.Capability, s.Changed)
	}
	return row
}
