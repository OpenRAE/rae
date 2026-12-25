package formalmodel

import (
	"errors"
	"maps"
	"slices"
)

// This file is the bounded model of control applicability and evaluation. See
// specs/formal/participant-semantics/control-applicability-and-evaluation.md.
// SEM-235 decides if a typed result satisfies its slot.

const parentEffect = "parent"

var (
	errEffectIdentity = errors.New("an effect identity is not unique")
	errEffectPhase    = errors.New("the effect phase is not valid")
	errResolver       = errors.New("the resolver failed")
	errAbsent         = errors.New("the resolver has no result")
)

type controlNode struct {
	slot     slot
	provider string
	// sinks are not known when unscoped is true.
	sinks                 set
	unscoped, unknownLoss bool
	loss, allowedLoss     int
}

type obligation struct {
	identity string
	sinks    set
	unscoped bool
	slots    []string
}

type evaluation struct {
	applicable, inapplicable []string
	required                 set
	results                  []slotResult
	blockers, lost           []string
}

type resolver func(node controlNode, inputs []slotResult) (slotResult, error)

func (n controlNode) supported() bool {
	return !n.unknownLoss && n.loss >= 0 && n.loss <= n.allowedLoss
}

func inputSatisfied(result slotResult) bool {
	return result.status == "resolved" && (result.kind != decisionKind || result.payload == "permit")
}

func (n controlNode) unresolved(status string) slotResult {
	return slotResult{n.slot.ref, n.slot.kind, status, "K0", ""}
}

// invoke isolates the failure of one resolver. It keeps no private value.
func (n controlNode) invoke(inputs []slotResult, resolve resolver) slotResult {
	result, err := resolve(n, slices.Clone(inputs))
	switch {
	case errors.Is(err, errAbsent):
		return n.unresolved("missing")
	case err != nil:
		return n.unresolved("failed")
	case result.slot != n.slot.ref || result.kind != n.slot.kind:
		return n.unresolved("failed")
	case result.cut != "K0":
		return n.unresolved("stale")
	}
	return result
}

type controlRun struct {
	nodes      map[string]controlNode
	sorted     []slot
	applicable set
	required   set
	blockers   findings
	results    map[string]slotResult
}

func newControlRun(nodes []controlNode, sink string) (*controlRun, error) {
	// An optional slot can feed a required one. The closure makes it required.
	sorted, err := orderSlots(mapped(nodes, func(n controlNode) slot {
		item := n.slot
		item.optional = false
		return item
	}))
	if err != nil {
		return nil, err
	}
	run := &controlRun{map[string]controlNode{}, sorted, refs(), refs(), findings{}, map[string]slotResult{}}
	for _, node := range nodes {
		ref := node.slot.ref
		run.nodes[ref] = node
		if !node.unscoped && node.sinks[sink] {
			run.applicable[ref] = true
		}
		if !node.slot.optional && (node.unscoped || run.applicable[ref]) {
			run.required[ref] = true
		}
	}
	return run, nil
}

// bind reports whether the obligation applies to the sink.
func (r *controlRun) bind(item obligation, sink string) bool {
	if item.unscoped {
		r.blockers["applicability:"+item.identity] = true
		return true
	}
	if !item.sinks[sink] {
		return false
	}
	r.blockers.when(len(item.slots) == 0 || !refs(item.slots...).within(r.applicable), "coverage:"+item.identity)
	for _, ref := range item.slots {
		if _, found := r.nodes[ref]; found {
			r.required[ref] = true
		}
	}
	return true
}

// close adds each dependency of the selected slots.
func (r *controlRun) close(selected set) set {
	selected = selected.union()
	for _, item := range slices.Backward(r.sorted) {
		if selected[item.ref] {
			selected = selected.union(refs(item.dependencies...))
		}
	}
	return selected
}

func (r *controlRun) resolve(ref string, resolve resolver) slotResult {
	node := r.nodes[ref]
	inputs := mapped(node.slot.dependencies, func(dependency string) slotResult { return r.results[dependency] })
	switch {
	case !r.applicable[ref]:
		return node.unresolved("unknown")
	case !node.supported():
		return node.unresolved("unsupported")
	case !every(inputs, inputSatisfied):
		return node.unresolved("missing")
	}
	return node.invoke(inputs, resolve)
}

func evaluateControls(
	nodes []controlNode, obligations []obligation, resolve resolver, sink string, incumbent bool,
) (evaluation, error) {
	run, err := newControlRun(nodes, sink)
	if err != nil {
		return evaluation{}, err
	}
	inapplicable := refs()
	for _, item := range obligations {
		if !run.bind(item, sink) {
			inapplicable[item.identity] = true
		}
	}
	run.required = run.close(run.required)
	selected := run.close(run.applicable.union(run.required))
	report := evaluation{
		applicable: findings(run.applicable).sorted(), inapplicable: findings(inapplicable).sorted(), required: run.required,
	}
	var slots []slot
	lost := findings{}
	for _, item := range run.sorted {
		if !selected[item.ref] {
			continue
		}
		result := run.resolve(item.ref, resolve)
		run.results[item.ref] = result
		report.results = append(report.results, result)
		item.optional = !run.required[item.ref]
		slots = append(slots, item)
		lost.when(item.optional && !inputSatisfied(result), item.ref)
	}
	reasons, err := compose(slots, report.results, incumbent)
	if err != nil {
		return evaluation{}, err
	}
	for _, reason := range reasons {
		run.blockers[reason] = true
	}
	report.blockers, report.lost = run.blockers.sorted(), lost.sorted()
	return report, nil
}

type phasedEffect struct {
	identity, kind, target, phase string
	predecessors                  []string
	unauthorized, unsupported     bool
	accepts                       set
}

func audit(identity, phase string, predecessors ...string) phasedEffect {
	return phasedEffect{
		identity: identity, kind: "audit", target: "audit", phase: phase, predecessors: predecessors,
		accepts: refs("deny", "withhold", "permit"),
	}
}

func (e phasedEffect) parentDecision() bool { return e.target == parentEffect && disposition(e.kind) }

// effectGraph gives the predecessors of each effect and of the parent.
func effectGraph(effects []phasedEffect) (map[string]set, error) {
	graph := map[string]set{parentEffect: refs()}
	for _, effect := range effects {
		if _, found := graph[effect.identity]; found {
			return nil, errEffectIdentity
		}
		graph[effect.identity] = refs(effect.predecessors...)
	}
	for _, effect := range effects {
		if effect.parentDecision() {
			continue
		}
		switch effect.phase {
		case "predecessor":
			graph[parentEffect][effect.identity] = true
		case "subsequent":
			graph[effect.identity][parentEffect] = true
		case "independent":
		default:
			return nil, errEffectPhase
		}
	}
	return graph, checkGraph(graph)
}

func checkGraph(graph map[string]set) error {
	done := refs()
	for len(done) < len(graph) {
		before := len(done)
		for identity, predecessors := range graph {
			for predecessor := range predecessors {
				if _, found := graph[predecessor]; !found {
					return errDependency
				}
			}
			if predecessors.within(done) {
				done[identity] = true
			}
		}
		if len(done) == before {
			return errCycle
		}
	}
	return nil
}

func rootDecision(decisions []string, effects []phasedEffect, incumbent bool) string {
	opinions := refs(decisions...)
	for _, effect := range effects {
		if effect.parentDecision() {
			opinions[effect.kind] = true
		}
	}
	switch {
	case opinions["deny"] || !incumbent:
		return "deny"
	case len(opinions.minus(refs("permit"))) > 0:
		return "withhold"
	}
	return "permit"
}

func (e phasedEffect) runnable(root, decision string) bool {
	if e.parentDecision() || e.unauthorized || e.unsupported {
		return false
	}
	switch e.phase {
	case "predecessor":
		return root == "permit"
	case "subsequent":
		return decision == "permit"
	default:
		return e.accepts[decision]
	}
}

// decideEffects makes a new evaluation. The applied set has exact receipts.
func decideEffects(
	decisions []string, effects []phasedEffect, applied set, incumbent bool,
) (string, []string, error) {
	graph, err := effectGraph(effects)
	if err != nil {
		return "", nil, err
	}
	root := rootDecision(decisions, effects, incumbent)
	decision := root
	if root == "permit" && !graph[parentEffect].within(applied) {
		decision = "withhold"
	}
	ready := findings{}
	for _, effect := range effects {
		open := !applied[effect.identity] && graph[effect.identity].within(applied)
		ready.when(open && effect.runnable(root, decision), effect.identity)
	}
	return decision, ready.sorted(), nil
}

type controlStore struct {
	head             int
	cells            map[string]int
	history, intents []string
}

type cellWrite struct {
	scope         string
	before, after int
	// onRelease writes the cell only when the decision permits the action.
	onRelease bool
}

// commit writes the state, the decision, and the intents, or it writes nothing.
func (s controlStore) commit(expected int, decision string, writes []cellWrite, intents []string, stored bool) (controlStore, string) {
	if s.head != expected {
		return s, "stale"
	}
	selected := slices.DeleteFunc(slices.Clone(writes), func(w cellWrite) bool { return w.onRelease && decision != "permit" })
	current := every(writes, func(w cellWrite) bool {
		value, found := s.cells[w.scope]
		return found && value == w.before
	})
	if !current || !distinct(mapped(selected, func(w cellWrite) string { return w.scope })) {
		return s, "state-conflict"
	}
	if !stored {
		return s, "commit-failed"
	}
	next := controlStore{s.head + 1, map[string]int{}, append(slices.Clone(s.history), decision), slices.Concat(s.intents, intents)}
	maps.Copy(next.cells, s.cells)
	for _, write := range selected {
		next.cells[write.scope] = write.after
	}
	return next, "committed"
}
