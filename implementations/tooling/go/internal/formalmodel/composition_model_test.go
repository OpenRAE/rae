package formalmodel

import (
	"errors"
	"slices"
)

// This file is the bounded model of SEM-234 mixed composition. See
// specs/formal/participant-semantics/cross-backend-participant-control.md.
//
// The apparatus is a trusted finite record of compiled scopes, support, and
// revision resolution. It does not authenticate a backend. Each effect is a
// symbolic model event.

const (
	simulationForm = "simulation"
	emulationForm  = "emulation-or-operational"
	federatedForm  = "federated-composition"

	alternativeMode = "alternative-realization"
	mixedMode       = "simultaneous-mixed-realization"

	mixedRevision = "sem-234/rev1"
	workLimit     = 256
	orderNodes    = 32
	strongSupport = 2
)

var errTrialLineage = errors.New("the two plans do not form a trial lineage")

func edgeKinds() []string {
	return []string{"adapter", "authority", "failure", "mapping", "observer", "policy", "release", "time"}
}

type pin struct{ kind, identity, revision, digest string }

type scope struct {
	ref, kind string
	atoms     set
}

type component struct {
	ref, form, clock    string
	supported, evidence set
	strength            int
}

type pair struct{ left, right string }

type exchange struct{ source, destination, scope string }

type edge struct {
	exchange

	pins   []pin
	clocks pair
	loss   set
}

type allocation struct{ scope, provider string }

type phase struct {
	ref         string
	members     set
	allocations []allocation
	edges       []edge
	exchanges   []exchange
}

type transition struct{ from, to, trigger string }

type mixedPlan struct {
	scenario, policy, plan, entry, run string
	mode, loop, world, membership      string
	revision                           string
	components                         []string
	phases                             []phase
	required, allowedLoss              set
	transitions                        []transition
}

type clockMap struct {
	pin    pin
	clocks pair
}

type apparatusRecord struct {
	scopes     []scope
	components []component
	pins       []pin
	clocks     []clockMap
}

func (a apparatusRecord) component(ref string) (component, bool) {
	index := slices.IndexFunc(a.components, func(c component) bool { return c.ref == ref })
	if index < 0 {
		return component{}, false
	}
	return a.components[index], true
}

func (a apparatusRecord) scope(ref string) (scope, bool) {
	index := slices.IndexFunc(a.scopes, func(s scope) bool { return s.ref == ref })
	if index < 0 {
		return scope{}, false
	}
	return a.scopes[index], true
}

// findings collects each reason for a refusal.
type findings set

func (f findings) when(broken bool, reason string) {
	if broken {
		f[reason] = true
	}
}

func (f findings) sorted() []string {
	result := keys(set(f))
	slices.Sort(result)
	return result
}

func distinct[T comparable](items []T) bool {
	seen := map[T]bool{}
	for _, item := range items {
		seen[item] = true
	}
	return len(seen) == len(items)
}

func mapped[T, R any](items []T, convert func(T) R) []R {
	result := make([]R, 0, len(items))
	for _, item := range items {
		result = append(result, convert(item))
	}
	return result
}

func (e edge) check(owner phase, plan mixedPlan, record apparatusRecord, found findings) {
	found.when(!owner.members[e.source] || !owner.members[e.destination], "edge-endpoint")
	boundary, known := record.scope(e.scope)
	allocated := slices.ContainsFunc(owner.allocations, func(a allocation) bool { return a.scope == e.scope })
	found.when(!known || boundary.kind != "crossing-boundary" || !allocated, "edge-scope")
	kinds := mapped(e.pins, func(p pin) string { return p.kind })
	slices.Sort(kinds)
	resolved := every(e.pins, func(p pin) bool { return slices.Contains(record.pins, p) })
	found.when(!slices.Equal(kinds, edgeKinds()) || !resolved, "edge-binding")
	found.when(!e.loss.within(plan.allowedLoss), "unadmitted-loss")
	found.when(!e.clocksResolve(record), "clock-mapping")
}

func (e edge) clocksResolve(record apparatusRecord) bool {
	source, sourceKnown := record.component(e.source)
	destination, destinationKnown := record.component(e.destination)
	var maps []pair
	for _, item := range record.clocks {
		if item.pin.kind == "time" && slices.Contains(e.pins, item.pin) {
			maps = append(maps, item.clocks)
		}
	}
	return sourceKnown && destinationKnown && e.clocks == pair{source.clock, destination.clock} &&
		slices.Equal(maps, []pair{e.clocks})
}

func (p phase) check(plan mixedPlan, record apparatusRecord, found findings) {
	found.when(len(p.members) == 0 || !p.members.within(refs(plan.components...)), "unadmitted-member")
	found.when(!distinct(mapped(p.allocations, func(a allocation) string { return a.scope })), "duplicate-allocation")
	providers := map[string]set{}
	for _, item := range p.allocations {
		p.checkAllocation(item, record, found, providers)
	}
	for atom := range plan.required {
		found.when(len(providers[atom]) == 0, "incomplete-allocation")
	}
	for _, owners := range providers {
		found.when(len(owners) != 1, "competing-providers")
	}
	connected := mapped(p.edges, func(e edge) exchange { return e.exchange })
	found.when(!distinct(connected) || !distinct(p.exchanges), "ambiguous-edge")
	found.when(!sameMembers(connected, p.exchanges), "exchange-edge")
	for _, item := range p.edges {
		item.check(p, plan, record, found)
	}
}

func sameMembers[T comparable](left, right []T) bool {
	return every(left, func(item T) bool { return slices.Contains(right, item) }) &&
		every(right, func(item T) bool { return slices.Contains(left, item) })
}

func (p phase) checkAllocation(item allocation, record apparatusRecord, found findings, providers map[string]set) {
	provider, known := record.component(item.provider)
	if !p.members[item.provider] || !known {
		found.when(true, "inactive-provider")
		return
	}
	kinds := refs("participant-runtime", "controlled-scope", "action-family", "observation-source", "crossing-boundary")
	target, resolved := record.scope(item.scope)
	if !resolved || !kinds[target.kind] || len(target.atoms) == 0 {
		found.when(true, "unresolved-scope")
		return
	}
	found.when(!target.atoms.within(provider.supported) || provider.strength < strongSupport, "unsupported-effect")
	found.when(len(provider.evidence) == 0, "support-evidence")
	for atom := range target.atoms {
		providers[atom] = providers[atom].union(refs(item.provider))
	}
}

// work counts the complete graph. The model refuses a graph above its limit.
func (p mixedPlan) work(record apparatusRecord) int {
	total := len(record.scopes) + len(record.components) + len(record.pins) + len(record.clocks) +
		len(p.components) + len(p.phases) + len(p.required) + len(p.transitions)
	for _, item := range record.scopes {
		total += len(item.atoms)
	}
	for _, item := range record.components {
		total += len(item.supported) + len(item.evidence)
	}
	for _, item := range p.phases {
		total += len(item.members) + len(item.allocations) + len(item.exchanges)
		for _, connection := range item.edges {
			total += 1 + len(connection.pins) + len(connection.loss)
		}
	}
	return total
}

func (p mixedPlan) admit(record apparatusRecord, limit int) []string {
	if p.work(record) > limit {
		return []string{"work-limit"}
	}
	found := findings{}
	found.when(p.revision != mixedRevision, "profile-revision")
	found.when(!stated(p.scenario, p.policy, p.plan, p.entry, p.run), "identity")
	found.when(!distinct(mapped(record.components, func(c component) string { return c.ref })) ||
		!distinct(mapped(record.scopes, func(s scope) string { return s.ref })), "ambiguous-context")
	p.checkComponents(record, found)
	p.checkSchedule(found)
	p.checkAxes(found)
	p.checkMode(record, found)
	for _, item := range p.phases {
		item.check(p, record, found)
	}
	return found.sorted()
}

func (p mixedPlan) checkComponents(record apparatusRecord, found findings) {
	forms := refs(simulationForm, emulationForm, "hardware-or-native", federatedForm)
	found.when(!distinct(p.components), "component-resolution")
	for _, ref := range p.components {
		item, known := record.component(ref)
		found.when(!known, "component-resolution")
		found.when(known && !forms[item.form], "realization-form")
		found.when(known && item.form == federatedForm, "nested-profile-required")
	}
}

func (p mixedPlan) checkSchedule(found findings) {
	found.when(len(p.phases) == 0 || !distinct(mapped(p.phases, func(item phase) string { return item.ref })), "phase-schedule")
	var expected []pair
	for index := 1; index < len(p.phases); index++ {
		expected = append(expected, pair{p.phases[index-1].ref, p.phases[index].ref})
	}
	declared := mapped(p.transitions, func(t transition) pair { return pair{t.from, t.to} })
	triggered := every(p.transitions, func(t transition) bool { return t.trigger != "" })
	found.when(len(declared) != len(expected) || !sameMembers(declared, expected) || !triggered, "phase-schedule")
}

func (p mixedPlan) checkAxes(found findings) {
	known := refs("open-loop", "closed-loop")[p.loop] && refs("closed-world", "bounded-open-world")[p.world] &&
		refs("fixed", "pre-admitted-dynamic")[p.membership]
	found.when(!known, "axes")
	stable := every(p.phases, func(item phase) bool { return item.members.equal(p.phases[0].members) })
	found.when(p.membership == "fixed" && !stable, "fixed-membership")
}

func (p mixedPlan) checkMode(record apparatusRecord, found findings) {
	switch p.mode {
	case alternativeMode:
		found.when(!every(p.phases, func(item phase) bool { return len(item.members) == 1 }), "alternative-components")
	case mixedMode:
		found.when(!slices.ContainsFunc(p.phases, func(item phase) bool { return item.mixes(record) }), "mixed-forms")
	default:
		found.when(true, "composition-mode")
	}
}

// mixes reports whether allocated providers have two or more forms.
func (p phase) mixes(record apparatusRecord) bool {
	forms := set{}
	for _, item := range p.allocations {
		if provider, known := record.component(item.provider); known && p.members[item.provider] {
			forms[provider.form] = true
		}
	}
	return len(forms) >= 2
}

type controlCut struct {
	ref, participant, episode   string
	controllers                 []string
	authority, policyRevision   string
	capability                  string
	revision                    int
	controlHead, crossingHead   string
	authorityStatus, orderScope string
}

type mixedState struct {
	plan      mixedPlan
	phase     int
	cut       controlCut
	history   []string
	effects   []exchange
	knowledge set
	pending   []string
}

func (s mixedState) record(result string) mixedState {
	s.cut.revision++
	s.cut.ref = "cut:" + decimal(s.cut.revision)
	s.cut.crossingHead = "crossing:" + decimal(s.cut.revision)
	s.history = append(slices.Clone(s.history), result)
	return s
}

func (s mixedState) cutError(record apparatusRecord, expected controlCut) string {
	switch {
	case !equalValues(expected, s.cut):
		return "stale"
	case s.cut.authorityStatus != "active":
		return "inactive-authority"
	case len(s.cut.controllers) != 1 || !stated(s.cut.controllers[0], s.cut.authority):
		return "controller-authority"
	case len(s.plan.admit(record, workLimit)) > 0 || s.phase < 0 || s.phase >= len(s.plan.phases):
		return "invalid-plan"
	}
	return ""
}

// order is a finite relation. It does not compare each pair of events.
type order map[pair]bool

func ordered(pairs ...pair) order {
	result := order{}
	for _, item := range pairs {
		result[item] = true
	}
	return result
}

func (o order) nodes() []string {
	found := set{}
	for item := range o {
		found[item.left], found[item.right] = true, true
	}
	return keys(found)
}

func (o order) closure(nodes []string) order {
	reach := order{}
	for item := range o {
		reach[item] = true
	}
	for _, middle := range nodes {
		for _, left := range nodes {
			for _, right := range nodes {
				if reach[pair{left, middle}] && reach[pair{middle, right}] {
					reach[pair{left, right}] = true
				}
			}
		}
	}
	return reach
}

func (o order) cyclic(nodes []string) bool {
	return slices.ContainsFunc(nodes, func(node string) bool { return o[pair{node, node}] })
}

func (o order) comparisonError(before, after string) string {
	nodes := o.nodes()
	if len(nodes) > orderNodes || len(o) > workLimit {
		return "work-limit"
	}
	reach := o.closure(nodes)
	if reach.cyclic(nodes) {
		return "invalid-order"
	}
	if !reach[pair{before, after}] {
		return "unresolved-order"
	}
	return ""
}

type deliveryRequest struct {
	edge                              exchange
	expected                          controlCut
	crossings                         []crossing
	policies                          []projectionDecision
	emitted                           set
	before, after                     string
	order                             order
	action, actionAdmitted, committed bool
	result                            string
}

func (e edge) pin(kind string) pin {
	return e.pins[slices.IndexFunc(e.pins, func(p pin) bool { return p.kind == kind })]
}

func (s mixedState) policyBound(connection edge, policies []projectionDecision) bool {
	bound := connection.pin("policy")
	return bound.identity == s.plan.policy && bound.revision == s.cut.policyRevision && len(policies) > 0 &&
		every(policies, func(p projectionDecision) bool {
			return p.policy == s.plan.policy && p.revision == s.cut.policyRevision && p.cut == s.cut.ref
		})
}

func (s mixedState) routeError(request deliveryRequest) string {
	edges := s.plan.phases[s.phase].edges
	index := slices.IndexFunc(edges, func(e edge) bool { return e.exchange == request.edge })
	switch {
	case index < 0:
		return "unadmitted-edge"
	case edges[index].pin("authority").identity != s.cut.authority:
		return "authority-binding"
	case !s.policyBound(edges[index], request.policies):
		return "policy-binding"
	case request.action && s.plan.loop == "open-loop":
		return "open-loop-actuation"
	case request.action && !request.actionAdmitted:
		return "action-denied"
	}
	return request.order.comparisonError(request.before, request.after)
}

func (s mixedState) projectionError(request deliveryRequest) string {
	if !every(request.crossings, func(c crossing) bool {
		return c.cut == s.cut.ref && c.revision == s.cut.policyRevision
	}) {
		return "stale-projection"
	}
	history, err := projectHistory(request.crossings, request.policies, s.cut.participant, "participant:"+s.cut.participant)
	if err != nil {
		return "policy-binding"
	}
	if !request.emitted.within(refs(mapped(history, func(d delivered) string { return d.source })...)) {
		return "projection-widened"
	}
	return ""
}

// deliver makes one bounded attempt. SEM-230 supplies the projection.
func (s mixedState) deliver(record apparatusRecord, request deliveryRequest) (mixedState, string) {
	problem := s.cutError(record, request.expected)
	if problem == "" {
		problem = s.routeError(request)
	}
	if problem == "" {
		problem = s.projectionError(request)
	}
	if problem == "" && !refs("delivered", "failed", "unknown")[request.result] {
		problem = "invalid-result"
	}
	if !request.committed {
		return s, "commit-failed"
	}
	if problem != "" {
		return s.record(problem), problem
	}
	next := s.record(request.result)
	next.effects = append(slices.Clone(s.effects), request.edge)
	if request.result == "delivered" {
		next.knowledge = s.knowledge.union(request.emitted)
	}
	return next, request.result
}

// advance commits the next phase. It keeps the controller and the history.
func (s mixedState) advance(record apparatusRecord, expected controlCut, trigger string, committed bool) (mixedState, string) {
	problem := s.cutError(record, expected)
	if problem == "" {
		problem = s.phaseError(trigger)
	}
	if !committed {
		return s, "commit-failed"
	}
	if problem != "" {
		return s.record(problem), problem
	}
	next := s.record("phase-committed")
	next.phase++
	return next, "phase-committed"
}

func (s mixedState) phaseError(trigger string) string {
	if s.phase+1 >= len(s.plan.phases) {
		return "terminal-phase"
	}
	step := transition{s.plan.phases[s.phase].ref, s.plan.phases[s.phase+1].ref, trigger}
	if !slices.Contains(s.plan.transitions, step) {
		return "unadmitted-trigger"
	}
	if len(s.pending) > 0 {
		return "in-flight"
	}
	return ""
}

// linkTrials records a lineage. It makes no claim that the two runs are equal.
func linkTrials(source, target mixedPlan, record apparatusRecord) ([]string, error) {
	invalid := source.scenario != target.scenario || source.policy != target.policy ||
		source.entry == target.entry || source.run == target.run ||
		len(source.admit(record, workLimit)) > 0 || len(target.admit(record, workLimit)) > 0
	if invalid {
		return nil, errTrialLineage
	}
	return []string{source.entry, source.run, target.entry, target.run}, nil
}
