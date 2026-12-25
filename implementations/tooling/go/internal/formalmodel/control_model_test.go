package formalmodel

import (
	"errors"
	"slices"
	"strings"
)

// This file is the bounded model of SEM-235 modular participant control. See
// specs/formal/participant-semantics/modular-participant-control.md.
//
// References stand for trusted, resolved results. The model makes no claim
// about instrumentation, authentication, or a durable store.

const (
	teachingRevision = "teaching-influence/rev1"
	coachedHint      = "coached-hint"
	workedExample    = "worked-example"

	factKind     = "fact"
	decisionKind = "decision"
	adviceKind   = "advice"

	modelLimit = 16
)

var (
	errDomain      = errors.New("label outside the teaching domain")
	errFresh       = errors.New("a derivation requires a fresh identity")
	errRevision    = errors.New("the influence has another profile revision")
	errSelection   = errors.New("the control selection is not valid")
	errDependency  = errors.New("the control dependency is not valid")
	errCycle       = errors.New("the control dependencies have a cycle")
	errBinding     = errors.New("a result does not bind to one slot")
	errRealization = errors.New("the realization transition is not valid")
)

type influence struct {
	ref string
	// labels are not known when known is false.
	labels    set
	known     bool
	ancestors set
	revision  string
}

func source(ref string, labels ...string) influence {
	return influence{ref: ref, labels: refs(labels...), known: true, ancestors: refs(), revision: teachingRevision}
}

func joinTeaching(left, right set) (set, error) {
	joined := left.union(right)
	if !joined.within(refs(coachedHint, workedExample)) {
		return nil, errDomain
	}
	return joined, nil
}

// deriveInfluence needs a supplied source. No input gives no coverage.
func deriveInfluence(ref string, inputs ...influence) (influence, error) {
	derived := influence{ref: ref, labels: refs(), known: len(inputs) > 0, ancestors: refs(), revision: teachingRevision}
	for _, input := range inputs {
		derived.ancestors = derived.ancestors.union(refs(input.ref), input.ancestors)
		derived.known = derived.known && input.known
	}
	if ref == "" || derived.ancestors[ref] {
		return influence{}, errFresh
	}
	for _, input := range inputs {
		if input.revision != teachingRevision {
			return influence{}, errRevision
		}
		var err error
		if derived.labels, err = joinTeaching(derived.labels, input.labels); err != nil {
			return influence{}, err
		}
	}
	if !derived.known {
		derived.labels = nil
	}
	return derived, nil
}

type slot struct {
	ref, kind    string
	optional     bool
	dependencies []string
}

type slotResult struct{ slot, kind, status, cut, payload string }

func resolved(ref, kind, payload string) slotResult {
	return slotResult{ref, kind, "resolved", "K0", payload}
}

func findSlot(slots []slot, ref string) int {
	return slices.IndexFunc(slots, func(s slot) bool { return s.ref == ref })
}

func validSlot(item slot, slots []slot) error {
	if item.ref == "" || !refs(factKind, decisionKind, adviceKind, "request")[item.kind] || !distinct(item.dependencies) {
		return errSelection
	}
	for _, dependency := range item.dependencies {
		index := findSlot(slots, dependency)
		if index < 0 || !item.optional && slots[index].optional {
			return errDependency
		}
	}
	return nil
}

func orderSlots(slots []slot) ([]slot, error) {
	if len(slots) > modelLimit || !distinct(mapped(slots, func(s slot) string { return s.ref })) {
		return nil, errSelection
	}
	for _, item := range slots {
		if err := validSlot(item, slots); err != nil {
			return nil, err
		}
	}
	done, sorted := refs(), []slot{}
	for len(sorted) < len(slots) {
		before := len(sorted)
		for _, item := range slots {
			if !done[item.ref] && refs(item.dependencies...).within(done) {
				done[item.ref] = true
				sorted = append(sorted, item)
			}
		}
		if len(sorted) == before {
			return nil, errCycle
		}
	}
	return sorted, nil
}

func oneOf(value string, known set) string {
	if known[value] {
		return value
	}
	return "unsupported"
}

func slotFailure(item slot, result *slotResult, cut string, failures map[string]string) string {
	switch {
	case result == nil:
		return "missing"
	case result.cut != cut:
		return "stale"
	case result.status != "resolved":
		return oneOf(result.status, refs("missing", "unknown", "unsupported", "stale", "failed", "weakened"))
	case result.kind != item.kind:
		return "kind"
	case slices.ContainsFunc(item.dependencies, func(ref string) bool { return failures[ref] != "" }):
		return "dependency"
	case item.kind == decisionKind && result.payload != "permit":
		return oneOf(result.payload, refs("deny", "withhold", "abstain"))
	}
	return ""
}

// compose gives each reason that blocks the action. Advice cannot block or allow.
func compose(slots []slot, results []slotResult, incumbent bool) ([]string, error) {
	sorted, err := orderSlots(slots)
	if err != nil {
		return nil, err
	}
	known := every(results, func(r slotResult) bool { return findSlot(slots, r.slot) >= 0 })
	if !known || !distinct(mapped(results, func(r slotResult) string { return r.slot })) {
		return nil, errBinding
	}
	failures, blocking := map[string]string{}, []string{}
	for _, item := range sorted {
		var result *slotResult
		if index := slices.IndexFunc(results, func(r slotResult) bool { return r.slot == item.ref }); index >= 0 {
			result = &results[index]
		}
		failures[item.ref] = slotFailure(item, result, "K0", failures)
		if failures[item.ref] != "" && !item.optional {
			blocking = append(blocking, item.ref+":"+failures[item.ref])
		}
	}
	if !incumbent {
		blocking = append(blocking, "incumbent")
	}
	slices.Sort(blocking)
	return blocking, nil
}

type window struct{ from, to int }

type effectRequest struct {
	rule, kind, subject, target, content string
	slot, epoch                          int
	window                               window
	clock, parent                        string
}

func effect(rule, kind, subject, target string) effectRequest {
	return effectRequest{
		rule: rule, kind: kind, subject: subject, target: target, content: "artifact:one",
		window: window{0, 10}, clock: "clock:one",
	}
}

type effectKey struct {
	rule        string
	slot, epoch int
}

// key has no caller retry, cut, or transport identity.
func (r effectRequest) key() effectKey { return effectKey{r.rule, r.slot, r.epoch} }

func delayWindow(requests ...effectRequest) window {
	result := requests[0].window
	for _, request := range requests {
		result = window{max(result.from, request.window.from), min(result.to, request.window.to)}
	}
	return result
}

func edits(request effectRequest) bool { return request.kind == "transform" || request.kind == "mask" }

func moves(request effectRequest) bool { return request.kind == "route" || request.kind == "handoff" }

// sameSubjectConflict decides only the effect pairs that have an exact rule.
func sameSubjectConflict(left, right effectRequest, sorted bool) (conflict, decided bool) {
	switch {
	case edits(left) && edits(right):
		return !sorted || left.content != right.content || left.kind != right.kind || left.target != right.target, true
	case left.kind == right.kind && moves(left):
		return !sorted || left.target != right.target, true
	case left.kind == "delay" && right.kind == "delay":
		common := delayWindow(left, right)
		return left.clock != right.clock || common.from > common.to, true
	}
	return false, false
}

func effectsConflict(left, right effectRequest, reach order, independent []pair) bool {
	forward, backward := reach[pair{left.rule, right.rule}], reach[pair{right.rule, left.rule}]
	sorted := forward || backward
	if left.subject == right.subject {
		if conflict, decided := sameSubjectConflict(left, right, sorted); decided {
			return conflict
		}
	}
	if left.subject == right.subject || left.target == right.target {
		return !sorted || left.kind == "shutdown" && forward || right.kind == "shutdown" && backward
	}
	separate := slices.Contains(independent, pair{left.rule, right.rule}) ||
		slices.Contains(independent, pair{right.rule, left.rule})
	return !sorted && !separate
}

func effectKinds() set {
	return refs("permit", "deny", "withhold", "transform", "mask", "inject", "delay", "route", "audit", "handoff",
		"request-review", "interrupt", "shutdown")
}

func invalidEffect(request effectRequest) string {
	switch {
	case !effectKinds()[request.kind]:
		return "unsupported"
	case !stated(request.rule, request.subject, request.target):
		return "invalid-binding"
	case request.kind == "delay" && request.window.from > request.window.to:
		return "invalid-window"
	}
	return ""
}

func uniqueEffects(requests []effectRequest) ([]effectRequest, string) {
	if len(requests) > modelLimit {
		return nil, "unsupported"
	}
	byKey, unique, rules := map[effectKey]effectRequest{}, []effectRequest{}, refs()
	for _, request := range requests {
		if problem := invalidEffect(request); problem != "" {
			return nil, problem
		}
		prior, seen := byKey[request.key()]
		if seen && prior != request {
			return nil, "key-conflict"
		}
		if !seen {
			byKey[request.key()], rules[request.rule] = request, true
			unique = append(unique, request)
		}
	}
	if len(rules) != len(unique) {
		return nil, "unsupported"
	}
	return unique, ""
}

// effectPlan gives an empty result only for a plan with no conflict.
func effectPlan(requests []effectRequest, declared order, independent ...pair) string {
	unique, problem := uniqueEffects(requests)
	if problem != "" {
		return problem
	}
	rules := mapped(unique, func(r effectRequest) string { return r.rule })
	reach := declared.closure(rules)
	if !refs(declared.nodes()...).within(refs(rules...)) || reach.cyclic(rules) {
		return "invalid-order"
	}
	for index, left := range unique {
		for _, right := range unique[index+1:] {
			if effectsConflict(left, right, reach, independent) {
				return "conflict"
			}
		}
	}
	return ""
}

type claim struct {
	request  effectRequest
	identity string
	depth    int
	phase    string
}

type controlLimits struct{ total, depth, perRule int }

// controlState is one admitted run and root. Each step is atomic in the model.
type controlState struct {
	claims []claim
	calls  []string
	limits controlLimits
}

func newControlState() controlState { return controlState{limits: controlLimits{2, 2, 1}} }

// guard gives the store and policy facts at the instant of one step.
type guard struct{ stale, denied, storeFailed, unfenced bool }

func (s controlState) find(identity string) int {
	return slices.IndexFunc(s.claims, func(c claim) bool { return c.identity == identity })
}

func (s controlState) depth(parent string) (int, bool) {
	if parent == "" {
		return 1, true
	}
	index := s.find(parent)
	if index < 0 {
		return 0, false
	}
	return s.claims[index].depth + 1, true
}

func (s controlState) exhausted(rule string, depth int) bool {
	firings := 0
	for _, item := range s.claims {
		if item.request.rule == rule {
			firings++
		}
	}
	return len(s.claims) >= s.limits.total || depth > s.limits.depth || firings >= s.limits.perRule
}

func disposition(kind string) bool { return refs("permit", "deny", "withhold")[kind] }

func (s controlState) claim(request effectRequest, at guard) (controlState, string) {
	index := slices.IndexFunc(s.claims, func(c claim) bool { return c.request.key() == request.key() })
	if index >= 0 {
		if s.claims[index].request != request {
			return s, "key-conflict"
		}
		return s, s.claims[index].phase
	}
	depth, known := s.depth(request.parent)
	switch {
	case at.stale:
		return s, "stale"
	case at.denied || disposition(request.kind) || invalidEffect(request) != "":
		return s, "refused"
	case !known:
		return s, "unknown-parent"
	case s.exhausted(request.rule, depth):
		return s, "exhausted"
	case at.storeFailed:
		return s, "commit-failed"
	}
	s.claims = append(slices.Clone(s.claims), claim{request, s.freshIdentity(request.subject), depth, "committed"})
	return s, "committed"
}

// freshIdentity excludes each claim and source identity in the finite state.
func (s controlState) freshIdentity(subject string) string {
	used := refs(subject)
	for _, item := range s.claims {
		used[item.identity], used[item.request.subject] = true, true
	}
	for number := len(s.claims); ; number++ {
		identity := strings.Join([]string{"run:one", "root:one", "occurrence:" + decimal(number)}, "/")
		if !used[identity] {
			return identity
		}
	}
}

func (s controlState) withPhase(index int, name string) controlState {
	s.claims = slices.Clone(s.claims)
	s.claims[index].phase = name
	return s
}

func (s controlState) dispatch(identity string, at guard) (controlState, string) {
	index := s.find(identity)
	if s.claims[index].phase != "committed" {
		return s, s.claims[index].phase
	}
	if at.stale || at.denied || at.unfenced {
		return s, "refused"
	}
	next := s.withPhase(index, "dispatching")
	next.calls = append(slices.Clone(s.calls), identity)
	return next, "dispatching"
}

func (s controlState) observe(identity, result string) (controlState, error) {
	index := s.find(identity)
	open := refs("dispatching", "indeterminate")[s.claims[index].phase]
	if !open || !refs("applied", "failed", "indeterminate")[result] {
		return s, errRealization
	}
	return s.withPhase(index, result), nil
}
