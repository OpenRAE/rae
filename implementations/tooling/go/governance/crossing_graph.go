package governance

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// These are inert carrier values. Transition decisions belong to the separate
// abstract and concrete constructors, not this storage and enumeration code.
type crossingEntry struct {
	item, body, policy, outcome string
	before, after               int
}
type crossingIntent struct {
	slot                  int
	item, body, mode, cut string
}
type crossingState struct {
	phase, cut, decision, delivery, gate, capability string
	intent                                           crossingIntent
	hasIntent                                        bool
	ledger                                           [2]crossingEntry
	count, head, effects, known                      int
	changed                                          bool
}
type crossingStep struct {
	label  string
	target crossingState
}
type crossingEdge struct {
	source int
	label  string
	target int
}
type crossingGraph struct {
	states  []crossingState
	edges   []crossingEdge
	initial int
}

//nolint:gochecknoglobals // Fixed private vocabulary; runtime code does not mutate this table.
var crossingInputs = []string{crossingTextPlain, crossingTextTransform, crossingTextDeclassify, researchUnsupported, catalogPhaseForbidden}

//nolint:gochecknoglobals // Fixed private vocabulary; runtime code does not mutate this table.
var crossingMultiInputs = []string{crossingTextPlain, crossingTextTransform, crossingTextDeclassify, researchUnsupported, catalogPhaseForbidden, crossingTextUnresolved}

func buildCrossingGraph(multi, concrete bool, limit int) (crossingGraph, error) {
	if limit < 1 || limit > 100000 {
		return crossingGraph{}, crossingInvalid("invalid model state limit")
	}
	initial := crossingState{phase: crossingTextIdle, cut: "p0", decision: catalogNoIdentity, delivery: catalogNoIdentity, gate: crossingTextUnresolved, capability: crossingTextUnresolved}
	rules := crossingRules(multi, concrete)
	graph := crossingGraph{states: []crossingState{initial}, edges: []crossingEdge{}}
	index := map[crossingState]int{initial: 0}
	for cursor := 0; cursor < len(graph.states); cursor++ {
		steps, err := rules(graph.states[cursor])
		if err != nil {
			return crossingGraph{}, err
		}
		crossingOrderSteps(steps, multi, concrete)
		for _, step := range steps {
			ordinal, exists := index[step.target]
			if !exists {
				if len(graph.states) >= limit {
					return crossingGraph{}, crossingInvalid("model resource limit exceeded")
				}
				ordinal = len(graph.states)
				index[step.target] = ordinal
				graph.states = append(graph.states, step.target)
			}
			graph.edges = append(graph.edges, crossingEdge{cursor, step.label, ordinal})
		}
	}
	slices.SortFunc(graph.edges, crossingEdgeCompare)
	graph.edges = slices.Compact(graph.edges)
	return graph, nil
}

func crossingEdgeCompare(a, b crossingEdge) int {
	if c := cmp.Compare(a.source, b.source); c != 0 {
		return c
	}
	if c := cmp.Compare(a.label, b.label); c != 0 {
		return c
	}
	return cmp.Compare(a.target, b.target)
}
func crossingTuple(values ...string) string {
	if len(values) == 1 {
		return "(" + values[0] + ",)"
	}
	return "(" + strings.Join(values, ", ") + ")"
}
func crossingQuote(s string) string { return pythonRepr(s) }

func (s crossingState) intentValue(multi bool) any {
	if !s.hasIntent {
		return nil
	}
	if multi {
		return []any{s.intent.slot, s.intent.item, s.intent.body, s.intent.mode}
	}
	return []any{crossingTextRequest0, s.intent.item, s.intent.cut, s.intent.mode}
}
func (s crossingState) ledgerValues() []any {
	rows := make([]any, 0, s.count)
	for _, entry := range s.ledger[:s.count] {
		var policy any
		if entry.policy != "" {
			policy = entry.policy
		}
		rows = append(rows, []any{entry.item, entry.body, policy, entry.before, entry.after, entry.outcome})
	}
	return rows
}
func (s crossingState) document(multi, concrete bool) map[string]any {
	d := map[string]any{crossingTextPhase: s.phase, crossingTextCut: s.cut, crossingTextIntent: s.intentValue(multi), crossingTextDecision: s.decision}
	if multi {
		d[crossingTextHead], d[crossingTextLedger], d["effects"], d["known"] = s.head, s.ledgerValues(), s.effects, s.known
		if concrete {
			d[crossingTextChanged] = s.changed
		}
	} else {
		d["delivery"] = s.delivery
		d["last"] = nil
		if s.count > 0 {
			entry := s.ledger[0]
			d["last"] = []any{crossingTextRequest0, entry.policy, entry.outcome}
		}
		if concrete {
			d[crossingTextHead] = fmt.Sprint("h", s.head)
		}
	}
	if concrete {
		d["gate"], d["capability"] = s.gate, s.capability
	}
	return d
}
func (s crossingState) repr(multi, concrete bool) string {
	fields := []string{"phase=" + crossingQuote(s.phase), "cut=" + crossingQuote(s.cut)}
	intent := s.intentRepr(multi)
	if multi {
		fields = append(fields, s.multiReprFields(intent, concrete)...)
	} else {
		fields = append(fields, s.singleReprFields(intent, concrete)...)
	}
	return "State(" + strings.Join(fields, ", ") + ")"
}
func (s crossingState) intentRepr(multi bool) string {
	if !s.hasIntent {
		return researchPythonNone
	}
	q := crossingQuote
	if multi {
		return crossingTuple(strconv.Itoa(s.intent.slot), q(s.intent.item), q(s.intent.body), q(s.intent.mode))
	}
	return crossingTuple(q(crossingTextRequest0), q(s.intent.item), q(s.intent.cut), q(s.intent.mode))
}
func (s crossingState) multiReprFields(intent string, concrete bool) []string {
	q := crossingQuote
	rows := []string{}
	for _, entry := range s.ledger[:s.count] {
		policy := researchPythonNone
		if entry.policy != "" {
			policy = q(entry.policy)
		}
		rows = append(rows, crossingTuple(q(entry.item), q(entry.body), policy, strconv.Itoa(entry.before), strconv.Itoa(entry.after), q(entry.outcome)))
	}
	fields := []string{"head=" + strconv.Itoa(s.head), "ledger=" + crossingTuple(rows...), "effects=" + strconv.Itoa(s.effects), "known=" + strconv.Itoa(s.known), "intent=" + intent, "decision=" + q(s.decision)}
	if concrete {
		changed := "False"
		if s.changed {
			changed = "True"
		}
		fields = append(fields, "gate="+q(s.gate), "capability="+q(s.capability), "changed="+changed)
	}
	return fields
}
func (s crossingState) singleReprFields(intent string, concrete bool) []string {
	q := crossingQuote
	fields := []string{"intent=" + intent}
	if concrete {
		fields = append(fields, "gate="+q(s.gate), "capability="+q(s.capability))
	}
	fields = append(fields, "decision="+q(s.decision), "delivery="+q(s.delivery))
	if concrete {
		fields = append(fields, "head="+q("h"+strconv.Itoa(s.head)))
	}
	last := researchPythonNone
	if s.count > 0 {
		entry := s.ledger[0]
		last = crossingTuple(q(crossingTextRequest0), q(entry.policy), q(entry.outcome))
	}
	return append(fields, "last="+last)
}

func (g crossingGraph) document(multi, concrete bool) map[string]any {
	states := make([]any, len(g.states))
	edges := make([]any, len(g.edges))
	for i, s := range g.states {
		states[i] = s.document(multi, concrete)
	}
	for i, e := range g.edges {
		edges[i] = []any{e.source, e.label, e.target}
	}
	return map[string]any{crossingTextInitial: g.initial, crossingTextStates: states, "semantic_edges": edges}
}

func crossingOrderSteps(steps []crossingStep, multi, concrete bool) {
	slices.SortFunc(steps, func(a, b crossingStep) int {
		if c := cmp.Compare(a.label, b.label); c != 0 {
			return c
		}
		return cmp.Compare(a.target.repr(multi, concrete), b.target.repr(multi, concrete))
	})
}
