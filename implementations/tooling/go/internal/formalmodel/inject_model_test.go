package formalmodel

import (
	"slices"
)

// This file is the bounded model of EI-01 to EI-06. See
// docs/explain/sdl/external-inject-cases.md.
//
// Resolution, authentication, clocks, evidence validation, and the atomic
// store are trusted inputs.

type injectRequest struct {
	key, occurrence, actor    string
	run, plan, inject, source string
	input                     string
	targets                   []string
	head, order               int
	slot                      string
}

// injectCut has resolved live facts. The caller does not assert them.
type injectCut struct {
	authorized, supported, asserted, clockValid, inputValid, ordered, willing bool
	targets                                                                   set
	capacity                                                                  int
}

type targetResult struct{ target, result string }

type injectRecord struct {
	request    injectRequest
	phase      string
	dispatches int
	results    []targetResult
}

type deliveryClaim struct{ occurrence, binding, control string }

type injectState struct {
	records                []injectRecord
	history                []pair
	head, lastOrder        int
	deliveries, receipts   []deliveryClaim
	participantObservation set
}

type targetEvidence struct{ target, result, basis string }

type injectEvidence struct {
	request    injectRequest
	generation int
	results    []targetEvidence
}

func (s injectState) priorConflict(request injectRequest) string {
	for _, record := range s.records {
		prior := record.request
		switch {
		case prior.actor == request.actor && prior.key == request.key:
			if equalValues(prior, request) {
				return "retry"
			}
			return "key-conflict"
		case prior.occurrence == request.occurrence:
			return "occurrence-conflict"
		case request.slot != "" && prior.slot == request.slot:
			return "slot-conflict"
		}
	}
	return ""
}

func (s injectState) admit(request injectRequest, cut injectCut, stored bool) (injectState, string) {
	if !cut.authorized {
		return s, "unauthorized"
	}
	if conflict := s.priorConflict(request); conflict != "" {
		return s, conflict
	}
	bound := request.run == "r1" && request.plan == "p1" && request.inject == "release" &&
		request.source == "artifact:resolved-1"
	targets := refs(request.targets...)
	problem := firstBroken(
		condition{cut.supported && cut.asserted && cut.clockValid && cut.inputValid && cut.ordered, "ineligible"},
		condition{len(s.records) < cut.capacity, "capacity"},
		condition{bound, "binding"},
		condition{len(targets) > 0 && len(targets) == len(request.targets) && targets.within(cut.targets), "targets"},
		condition{request.head == s.head && request.order > s.lastOrder, "stale-or-order"},
		condition{stored, "commit-failed"},
	)
	if problem != "" {
		return s, problem
	}
	s.records = append(slices.Clone(s.records), injectRecord{request: request, phase: "admitted"})
	s.lastOrder = request.order
	return s.recorded(), "admitted"
}

// recorded adds the current phase to the history in one step.
func (s injectState) recorded() injectState {
	record := s.records[len(s.records)-1]
	s.history = append(slices.Clone(s.history), pair{record.request.occurrence, record.phase})
	s.head++
	return s
}

func (s injectState) last(phase string) (injectRecord, bool) {
	if len(s.records) == 0 {
		return injectRecord{}, false
	}
	record := s.records[len(s.records)-1]
	return record, record.phase == phase
}

func (s injectState) replaceLast(record injectRecord) injectState {
	s.records = slices.Clone(s.records)
	s.records[len(s.records)-1] = record
	return s.recorded()
}

// dispatch checks the live facts again. It gives the number of new calls.
func (s injectState) dispatch(cut injectCut, stored bool) (injectState, int) {
	record, admitted := s.last("admitted")
	if !admitted || !stored {
		return s, 0
	}
	eligible := cut.authorized && cut.supported && cut.asserted && cut.clockValid && cut.inputValid && cut.willing &&
		refs(record.request.targets...).within(cut.targets) && len(s.records) <= cut.capacity
	if !eligible {
		record.phase = "withdrawn"
		return s.replaceLast(record), 0
	}
	record.phase, record.dispatches = "running", 1
	return s.replaceLast(record), 1
}

func (e injectEvidence) resultFor(target string) string {
	index := slices.IndexFunc(e.results, func(item targetEvidence) bool { return item.target == target })
	if index < 0 {
		return unknownEffect
	}
	item := e.results[index]
	proven := item.result == "applied" && item.basis == "readback" || item.result == noEffect && item.basis == "cessation"
	if !proven {
		return unknownEffect
	}
	return item.result
}

func (e injectEvidence) binds(request injectRequest) bool {
	reported := mapped(e.results, func(item targetEvidence) string { return item.target })
	return e.generation == 1 && equalValues(e.request, request) && distinct(reported) &&
		refs(reported...).within(refs(request.targets...))
}

func injectPhase(results []targetResult) string {
	values := refs(mapped(results, func(r targetResult) string { return r.result })...)
	switch {
	case values[unknownEffect]:
		return "indeterminate"
	case values.equal(refs("applied")):
		return "effect-applied"
	case values.equal(refs(noEffect)):
		return "effect-absent"
	}
	return "known-partial"
}

func (s injectState) settle(evidence injectEvidence, stored bool) injectState {
	record, active := s.last("running")
	if !active || !stored {
		return s
	}
	bound := evidence.binds(record.request)
	record.results = mapped(record.request.targets, func(target string) targetResult {
		if !bound {
			return targetResult{target, unknownEffect}
		}
		return targetResult{target, evidence.resultFor(target)}
	})
	record.phase = injectPhase(record.results)
	return s.replaceLast(record)
}

// reserve makes a delivery claim. A claim is not an observation.
func (s injectState) reserve(claim deliveryClaim, expectedControl string, authorized bool) (injectState, string) {
	record, applied := s.last("effect-applied")
	if !authorized || claim.control != expectedControl || !applied || claim.occurrence != record.request.occurrence {
		return s, "denied"
	}
	for _, prior := range s.deliveries {
		if prior == claim {
			return s, "retry"
		}
		if claim.control != "" && prior.binding == claim.binding && prior.control == claim.control {
			return s, "delivery-conflict"
		}
	}
	s.deliveries = append(slices.Clone(s.deliveries), claim)
	return s, "reserved"
}

func (s injectState) acknowledge(claim deliveryClaim, basis string) injectState {
	if basis == "sink-ack" && slices.Contains(s.deliveries, claim) {
		s.receipts = append(slices.Clone(s.receipts), claim)
	}
	return s
}

// succeeded needs the world effect and each required delivery.
func (s injectState) succeeded(required ...deliveryClaim) bool {
	record, applied := s.last("effect-applied")
	return applied && every(required, func(claim deliveryClaim) bool {
		return claim.occurrence == record.request.occurrence && slices.Contains(s.receipts, claim)
	})
}
