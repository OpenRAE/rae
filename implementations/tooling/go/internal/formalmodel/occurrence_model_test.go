package formalmodel

import (
	"errors"
	"slices"
)

// This file is the bounded model of MC-03 to MC-08. See
// specs/formal/participant-semantics/reusable-mixed-control.md.
//
// The model assumes trusted policy and target resolution, an admitted total
// order, and an atomic store.

const (
	proposalKind     = "proposal"
	actionKind       = "action"
	controlKind      = "control"
	attemptKind      = "attempt"
	handoffKind      = "handoff"
	directionKind    = "external-direction"
	interventionKind = "intervention"

	revisionLimit = 1_000_000
)

var (
	errContinuity = errors.New("the control history is not continuous")
	errPolicyPin  = errors.New("the control history has another policy")
)

type controlEdge struct {
	kind, from, to string
	targets        set
}

// controlEdges gives the reusable edges between controllers A and B.
func controlEdges() map[string]controlEdge {
	return map[string]controlEdge{
		"take":      {handoffKind, "A", "B", nil},
		"return":    {handoffKind, "B", "A", nil},
		"propose":   {proposalKind, "A", "A", nil},
		"approve":   {"approval", "B", "B", refs(proposalKind)},
		"deny":      {"denial", "B", "B", refs(proposalKind)},
		"direct":    {directionKind, "B", "B", refs(proposalKind, actionKind, controlKind)},
		"intervene": {interventionKind, "B", "B", refs(actionKind, controlKind, attemptKind)},
	}
}

func controllerOf(state string) string {
	if state == "A" {
		return "self"
	}
	return "supervisor"
}

type controlTarget struct {
	kind, identity string
	revision       int
	episode        string
	availableAt    int
}

type controlRequest struct {
	key, edge, actor, state string
	revision, head, order   int
	episode, policy         string
	scope                   []string
	target                  controlTarget
	proposal                string
	evidence, completion    string
}

type controlRecord struct {
	request            controlRequest
	principal, result  string
	state              string
	revision, position int
	policy             string
}

type clockEpoch struct {
	name  string
	epoch int
}

type occurrenceState struct {
	episode, policy, phase, current string
	revision, lastOrder             int
	history                         []controlRecord
	targets, incumbents, closed     []controlTarget
	scripted                        bool
	script                          []string
	cursor                          int
	revoked                         bool
	grant                           set
	orders, ticks                   window
	clock, validClock               clockEpoch
	tick, historyLimit              int
}

func newOccurrenceState() occurrenceState {
	return occurrenceState{
		episode: "e1", policy: "p1", phase: "running", current: "A", lastOrder: -1, grant: refs("node"),
		orders: window{0, 1000}, ticks: window{90, 110}, clock: clockEpoch{"clock", 0}, validClock: clockEpoch{"clock", 0},
		tick: 100, historyLimit: 100,
	}
}

func (w window) contains(value int) bool { return w.from <= value && value <= w.to }

type condition struct {
	holds  bool
	reason string
}

func firstBroken(conditions ...condition) string {
	index := slices.IndexFunc(conditions, func(c condition) bool { return !c.holds })
	if index < 0 {
		return ""
	}
	return conditions[index].reason
}

func (s occurrenceState) rejection(request controlRequest) string {
	edge, known := controlEdges()[request.edge]
	if !known {
		return "edge"
	}
	scope := refs(request.scope...)
	problem := firstBroken(
		condition{s.phase == "running", "episode-state"},
		condition{request.policy == s.policy, "policy"},
		condition{s.revision < revisionLimit, "exhausted"},
		condition{request.state == s.current && s.current == edge.from && request.revision == s.revision, "stale-state"},
		condition{request.head == len(s.history), "stale-head"},
		condition{request.actor == controllerOf(edge.from), "controller"},
		condition{len(scope) > 0 && scope.within(s.grant) && scope.within(refs("node")), "scope"},
		condition{!s.revoked, "revoked"},
		condition{request.order > s.lastOrder, "order"},
		condition{s.orders.contains(request.order), "validity"},
		condition{s.clock == s.validClock && s.ticks.contains(s.tick), "validity"},
		condition{request.evidence != "", "evidence"},
		condition{edge.kind != handoffKind || request.completion != "", "completion"},
	)
	if problem == "" {
		problem = s.scriptError(request)
	}
	if problem == "" {
		problem = s.targetError(edge, request)
	}
	return problem
}

func (s occurrenceState) scriptError(request controlRequest) string {
	switch {
	case !s.scripted:
		return ""
	case s.cursor >= len(s.script):
		return "script-exhausted"
	case s.script[s.cursor] != request.edge:
		return "script-step"
	}
	return ""
}

func (s occurrenceState) targetError(edge controlEdge, request controlRequest) string {
	if edge.kind == proposalKind {
		reused := slices.ContainsFunc(s.targets, func(t controlTarget) bool {
			return t.kind == proposalKind && t.identity == request.proposal
		})
		if request.proposal == "" || reused {
			return "proposal-identity"
		}
	}
	if len(edge.targets) == 0 {
		return ""
	}
	target := request.target
	incumbent := (target.kind == actionKind || target.kind == attemptKind) &&
		target.availableAt <= len(s.history) && slices.Contains(s.incumbents, target)
	known := incumbent || slices.Contains(s.targets, target)
	return firstBroken(
		condition{edge.targets[target.kind] && target.episode == s.episode && known, "target"},
		condition{!slices.Contains(s.closed, target), "decided-proposal"},
	)
}

type controlCaller struct {
	principal string
	subjects  set
}

func operator() controlCaller { return controlCaller{"operator", refs("self", "supervisor")} }

func (s occurrenceState) apply(request controlRequest, caller controlCaller, stored bool) (occurrenceState, string) {
	if !caller.subjects[request.actor] {
		return s, "unauthorized"
	}
	for _, record := range s.history {
		if record.principal == caller.principal && record.request.key == request.key {
			if equalValues(record.request, request) {
				return s, record.result
			}
			return s, "identity-conflict"
		}
	}
	if request.episode != s.episode {
		return s, "episode"
	}
	if len(s.history) >= s.historyLimit {
		return s, "exhausted"
	}
	result := s.rejection(request)
	next := s
	if result == "" {
		result = "accepted"
		next = s.accept(request)
	}
	if !stored {
		return s, "commit-failed"
	}
	next.history = append(slices.Clone(s.history), controlRecord{
		request, caller.principal, result, next.current, next.revision, len(s.history) + 1, s.policy,
	})
	return next, result
}

func (s occurrenceState) accept(request controlRequest) occurrenceState {
	edge, position := controlEdges()[request.edge], len(s.history)+1
	s.current, s.revision, s.lastOrder = edge.to, s.revision+1, request.order
	s.targets = slices.Clone(s.targets)
	if edge.kind == proposalKind {
		s.targets = append(s.targets, controlTarget{proposalKind, request.proposal, 1, s.episode, position})
	}
	s.targets = append(s.targets, controlTarget{controlKind, "event:" + decimal(position), position, s.episode, position})
	if edge.kind == "approval" || edge.kind == "denial" {
		s.closed = append(slices.Clone(s.closed), request.target)
	}
	if s.scripted {
		s.cursor++
	}
	return s
}

// applyBatch resolves one group of candidates by their admitted order.
func (s occurrenceState) applyBatch(requests []controlRequest) (occurrenceState, map[string]string) {
	results := map[string]string{}
	if !distinct(mapped(requests, func(r controlRequest) int { return r.order })) {
		for _, request := range requests {
			results[request.key] = "ambiguous-order"
		}
		return s, results
	}
	sorted := slices.SortedFunc(slices.Values(requests), func(left, right controlRequest) int { return left.order - right.order })
	for _, request := range sorted {
		s, results[request.key] = s.apply(request, operator(), true)
	}
	return s, results
}

// joins reports an exact control application. It is not an actual delivery.
func (s occurrenceState) joins(record controlRecord, position int, actor, episode string) bool {
	kind := controlEdges()[record.request.edge].kind
	known := slices.ContainsFunc(s.history, func(item controlRecord) bool { return equalValues(item, record) })
	return known && record.position == position && record.request.episode == episode && episode == s.episode &&
		record.request.actor == actor && record.result == "accepted" && (kind == directionKind || kind == interventionKind)
}

type replayPosition struct {
	current  string
	revision int
	order    int
}

func (p replayPosition) step(record controlRecord, policy string) (replayPosition, error) {
	request := record.request
	if record.policy != policy {
		return p, errPolicyPin
	}
	if record.result == "accepted" {
		edge := controlEdges()[request.edge]
		continuous := request.policy == policy && request.state == p.current && edge.from == p.current &&
			request.revision == p.revision && request.order > p.order
		if !continuous {
			return p, errContinuity
		}
		p = replayPosition{edge.to, p.revision + 1, request.order}
	}
	if record.state != p.current || record.revision != p.revision {
		return p, errContinuity
	}
	return p, nil
}

// replayControl reads one pinned episode. It makes no dispatch.
func replayControl(records []controlRecord, episode, policy string) (replayPosition, error) {
	at := replayPosition{"A", 0, -1}
	for index, record := range records {
		if record.position != index+1 {
			return at, errContinuity
		}
		if record.request.episode != episode {
			continue
		}
		var err error
		if at, err = at.step(record, policy); err != nil {
			return at, err
		}
	}
	return at, nil
}
