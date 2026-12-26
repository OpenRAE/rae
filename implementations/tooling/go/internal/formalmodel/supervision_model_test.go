package formalmodel

import (
	"errors"
	"maps"
	"slices"
)

// This file is the bounded model of operation supervision S1 to S7. See
// specs/formal/runtime-control-plane/supervision.md.
//
// Each evidence value stands for an independent boundary attestation. One model
// has one operation in one scope of conflicting effects.

const (
	accepted      = "ACCEPTED"
	running       = "RUNNING"
	succeeded     = "SUCCEEDED"
	failed        = "FAILED"
	cancelled     = "CANCELLED"
	indeterminate = "INDETERMINATE"

	noEffect       = "absent"
	partialEffect  = "partial"
	completeEffect = "complete"
	unknownEffect  = "unknown"
)

var (
	errAdmission     = errors.New("the operation is not admitted")
	errAuthorization = errors.New("supervision requires authorization")
	errDisposition   = errors.New("the supervision reply is not valid")
	errTerminal      = errors.New("a terminal operation cannot change")
	errSettlement    = errors.New("the settlement is not valid")
	errStale         = errors.New("the settlement has a stale revision")
	errCommit        = errors.New("an acknowledgment requires a commit")
	errDuration      = errors.New("the monotonic duration is not valid")
	errContext       = errors.New("the context is not available")
	errRebinding     = errors.New("an operation binding cannot change")
	errReserved      = errors.New("another context reserves the resources")
	errRelease       = errors.New("the release has no verification")
)

type effectEvidence struct {
	effects                          string
	quiescent, validated, satisfying bool
}

type operation struct {
	state, actor, supervisor, cancel string
	closed                           bool
	invocations                      int
	effects                          string
	quiescent, quarantined           bool
	revision                         int
	audit                            []string
}

func (o operation) terminal() bool { return refs(succeeded, failed, cancelled, indeterminate)[o.state] }

func admitOperation(required, supported set, willing bool) (operation, error) {
	if !required.within(supported) || !willing {
		return operation{}, errAdmission
	}
	return operation{state: accepted, actor: "author", cancel: "none", effects: noEffect, quiescent: true}, nil
}

func (o operation) start() (operation, error) {
	if o.closed || o.quarantined || o.state != accepted {
		return o, errAdmission
	}
	o.state, o.invocations, o.effects, o.quiescent = running, 1, unknownEffect, false
	return o, nil
}

func (o operation) stopAdmission() operation {
	o.closed = true
	return o
}

func (o operation) supervise(actor, reply string, authorized bool) (operation, error) {
	switch {
	case !authorized:
		return o, errAuthorization
	case !refs("requested", "accepted", "refused", "unsupported")[reply]:
		return o, errDisposition
	case o.terminal():
		return o, nil
	case o.state == accepted:
		o.state, o.supervisor, o.cancel, o.audit = cancelled, actor, "completed", []string{cancelled}
		return o, nil
	}
	o.supervisor, o.cancel = actor, reply
	return o, nil
}

func (o operation) result(evidence effectEvidence, cancel bool) string {
	switch {
	case !evidence.validated || !evidence.quiescent || evidence.effects == unknownEffect:
		return indeterminate
	case cancel && o.cancel == "accepted":
		return cancelled
	case evidence.satisfying && evidence.effects != partialEffect:
		return succeeded
	}
	return failed
}

func (o operation) settle(evidence effectEvidence, cancel bool, expected int) (operation, error) {
	switch {
	case o.terminal():
		return o, errTerminal
	case o.state != running || !refs(noEffect, partialEffect, completeEffect, unknownEffect)[evidence.effects]:
		return o, errSettlement
	case expected != o.revision:
		return o, errStale
	}
	o.state = o.result(evidence, cancel)
	o.quarantined = o.state == indeterminate
	o.quiescent = evidence.quiescent && evidence.validated
	o.effects = evidence.effects
	if o.quarantined {
		o.effects = unknownEffect
	} else if evidence.effects != noEffect {
		o.revision++
	}
	o.audit = append(slices.Clone(o.audit), o.state)
	return o, nil
}

type publication struct {
	authoritative, visible operation
	poisoned               bool
}

func publish(before, after operation, persisted, acknowledged bool) (publication, error) {
	if acknowledged && !persisted {
		return publication{}, errCommit
	}
	result := publication{before, before, !acknowledged}
	if persisted {
		result.authoritative = after
	}
	if acknowledged {
		result.visible = after
	}
	return result, nil
}

func deadlineExpired(started, now, budget int) (bool, error) {
	if budget <= 0 || now < started {
		return false, errDuration
	}
	return now-started >= budget, nil
}

// continuation holds the facts for one retry, resume, or new trial. A durable
// record gives neither permission nor safety evidence.
type continuation struct {
	permitted, quiescent, durable, continuity bool
	allocated, clean, safetyProved            bool
	effects, posture                          string
	attemptsLeft                              int
}

func (c continuation) allows(action string) bool {
	if !c.permitted || !c.quiescent || c.effects == unknownEffect {
		return false
	}
	switch action {
	case "resume":
		return c.continuity
	case "new-trial":
		return c.allocated && c.clean
	case "retry":
		safe := refs("idempotent", "reset", "compensate")[c.posture] && c.safetyProved
		return c.attemptsLeft > 0 && (c.effects == noEffect || safe)
	}
	return false
}

// engine is the finite S7 model of immutable run contexts.
type engine struct {
	contexts, retired set
	bindings          map[string]string
	reservation       string
}

func (e engine) open(context string) (engine, error) {
	if e.contexts[context] {
		return e, errContext
	}
	e.contexts = e.contexts.union(refs(context))
	return e, nil
}

func (e engine) dispatch(operation, context string) (engine, error) {
	if !e.contexts[context] || e.retired[context] {
		return e, errContext
	}
	if bound, found := e.bindings[operation]; found {
		if bound != context {
			return e, errRebinding
		}
		return e, nil
	}
	if e.reservation != "" && e.reservation != context {
		return e, errReserved
	}
	bindings := map[string]string{operation: context}
	maps.Copy(bindings, e.bindings)
	e.bindings, e.reservation = bindings, context
	return e, nil
}

type cleanup struct{ unknown, active, verified bool }

func (e engine) retire(context string, state cleanup) (engine, error) {
	if !e.contexts[context] || state.unknown || state.active || !state.verified {
		return e, errRelease
	}
	e.retired = e.retired.union(refs(context))
	if e.reservation == context {
		e.reservation = ""
	}
	return e, nil
}
