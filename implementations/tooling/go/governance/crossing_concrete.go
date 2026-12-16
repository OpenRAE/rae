package governance

import "errors"

// crossingConcrete derives the gate/prepare/commit kernel independently of
// the abstract policy table. Environment choices are explicit transitions.
func crossingConcrete(s crossingState) ([]crossingStep, error) {
	const (
		modelTextValidating = "validating"
	)

	const (
		modelTextCommitting          = "committing"
		modelTextDeliveryPending     = "delivery-pending"
		modelTextGating              = "gating"
		modelTextIdle                = "idle"
		modelTextPreparingRecord     = "preparing-record"
		modelTextResolvingCapability = "resolving-capability"
		modelTextResolvingCut        = "resolving-cut"
		modelTextTerminal            = "terminal"
	)
	switch s.phase {
	case modelTextIdle, modelTextTerminal:
		return crossingConcretePhaseIdle(s)
	case modelTextValidating:
		return crossingConcretePhaseValidating(s)
	case modelTextResolvingCut:
		return crossingConcretePhaseResolvingCut(s)
	case modelTextResolvingCapability:
		return crossingConcretePhaseResolvingCapability(s)
	case modelTextGating:
		return crossingConcretePhaseGating(s)
	case modelTextPreparingRecord:
		return crossingConcretePhasePreparingRecord(s)
	case modelTextCommitting:
		return crossingConcretePhaseCommitting(s)
	case modelTextDeliveryPending:
		return crossingConcretePhaseDeliveryPending(s)

	default:
		return nil, errors.New("invalid concrete phase")
	}
}

// crossingMultiConcrete independently prepares the current candidate before
// checking the scoped claim and commits only fresh logical results.
func crossingMultiConcrete(s crossingState) ([]crossingStep, error) {
	const (
		modelTextValidating = "validating"
	)

	const (
		modelTextCommitting          = "committing"
		modelTextDelivering          = "delivering"
		modelTextGating              = "gating"
		modelTextIdle                = "idle"
		modelTextPreparingRecord     = "preparing-record"
		modelTextResolvingCapability = "resolving-capability"
		modelTextResolvingCut        = "resolving-cut"
		modelTextResponding          = "responding"
	)

	if s.phase == modelTextIdle {
		return crossingMultiConcreteIdle(s)
	}

	slot := s.intent.slot
	if slot < 0 || slot >= 2 {
		return nil, errors.New("invalid concrete identity")
	}
	key := string("ab"[slot])

	switch s.phase {
	case modelTextValidating:
		return crossingMultiConcretePhaseValidating(s)
	case modelTextResolvingCut:
		return crossingMultiConcretePhaseResolvingCut(s)
	case modelTextResolvingCapability:
		return crossingMultiConcretePhaseResolvingCapability(s)
	case modelTextGating:
		return crossingMultiConcretePhaseGating(s, slot, key)
	case modelTextPreparingRecord:
		return crossingMultiConcretePhasePreparingRecord(s, key)
	case modelTextCommitting:
		return crossingMultiConcretePhaseCommitting(s, slot)
	case modelTextDelivering:
		return crossingMultiConcretePhaseDelivering(s, key)
	case modelTextResponding:
		return crossingMultiConcretePhaseResponding(s, slot)

	default:
		return nil, errors.New("invalid concrete multi phase")
	}
}
func crossingConcretePhaseIdle(s crossingState) ([]crossingStep, error) {
	const (
		modelTextValidating = "validating"
	)

	const (
		modelTextCrossingRequest = "crossing.request"
		modelTextFresh           = "fresh"
		modelTextLaterCut        = "later-cut"
		modelTextNone            = "none"
		modelTextSameCut         = "same-cut"
		modelTextUnresolved      = "unresolved"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	if s.cut == "p0" {
		next := s
		next.cut = "p1"
		add("policy.cut.advance", next)
	}
	inputs := crossingInputs
	if s.count > 0 {
		inputs = []string{s.intent.item}
	}
	for _, item := range inputs {
		mode, cut := modelTextFresh, s.cut
		if s.count > 0 {
			cut = s.ledger[0].policy
			mode = modelTextLaterCut
			if s.cut == cut {
				mode = modelTextSameCut
			}
		}
		next := crossingState{phase: modelTextValidating, cut: s.cut, intent: crossingIntent{item: item, cut: cut, mode: mode}, hasIntent: true, gate: modelTextUnresolved, capability: modelTextUnresolved, decision: modelTextNone, delivery: modelTextNone, head: s.head, count: s.count, ledger: s.ledger}
		add(modelTextCrossingRequest, next)
	}
	return out, nil
}
func crossingConcretePhaseValidating(s crossingState) ([]crossingStep, error) {
	const (
		modelTextInternalValidate = "internal.validate"
		modelTextResolvingCut     = "resolving-cut"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	s.phase = modelTextResolvingCut
	add(modelTextInternalValidate, s)
	return out, nil
}
func crossingConcretePhaseResolvingCut(s crossingState) ([]crossingStep, error) {
	const (
		modelTextUnsupported = "unsupported"
	)

	const (
		modelTextDelivered                = "delivered"
		modelTextDeny                     = "deny"
		modelTextInternalResolvePolicyCut = "internal.resolve-policy-cut"
		modelTextResolvingCapability      = "resolving-capability"
		modelTextTerminal                 = "terminal"
		modelTextWithheld                 = "withheld"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	if s.intent.cut != s.cut {
		s.decision = s.ledger[0].outcome
		s.delivery = modelTextDelivered
		if s.decision == modelTextDeny || s.decision == modelTextUnsupported {
			s.delivery = modelTextWithheld
		}
		s.phase = modelTextTerminal
		add("crossing.replay.reject", s)
	} else {
		s.phase = modelTextResolvingCapability
		add(modelTextInternalResolvePolicyCut, s)
	}
	return out, nil
}
func crossingConcretePhaseResolvingCapability(s crossingState) ([]crossingStep, error) {
	const (
		modelTextUnsupported = "unsupported"
	)

	const (
		modelTextDeclassify = "declassify"
		modelTextDeny       = "deny"
		modelTextForbidden  = "forbidden"
		modelTextGating     = "gating"
		modelTextPermit     = "permit"
		modelTextSupported  = "supported"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	s.capability = modelTextSupported
	if s.intent.item == modelTextUnsupported {
		s.capability = modelTextUnsupported
	}
	s.gate = modelTextPermit
	if s.intent.item == modelTextForbidden || (s.intent.item == modelTextDeclassify && s.cut == "p0") {
		s.gate = modelTextDeny
	}
	s.phase = modelTextGating
	add("internal.resolve-capability", s)
	return out, nil
}
func crossingConcretePhaseGating(s crossingState) ([]crossingStep, error) {
	const (
		modelTextUnsupported = "unsupported"
	)

	const (
		modelTextCrossingDecisionPermit = "crossing.decision.permit"
		modelTextDeclassify             = "declassify"
		modelTextDeny                   = "deny"
		modelTextNone                   = "none"
		modelTextPending                = "pending"
		modelTextPermit                 = "permit"
		modelTextPreparingRecord        = "preparing-record"
		modelTextSupported              = "supported"
		modelTextTerminal               = "terminal"
		modelTextTransform              = "transform"
		modelTextWithheld               = "withheld"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	switch {
	case s.gate == modelTextDeny:
		s.decision = modelTextDeny
	case s.capability != modelTextSupported:
		s.decision = modelTextUnsupported
	case s.intent.item == modelTextTransform || s.intent.item == modelTextDeclassify:
		s.decision = s.intent.item
	default:
		s.decision = modelTextPermit
	}
	refused := s.decision == modelTextDeny || s.decision == modelTextUnsupported
	s.phase = modelTextPreparingRecord
	if refused && s.count > 0 {
		s.phase = modelTextTerminal
	}
	s.delivery = modelTextNone
	if refused {
		s.delivery = modelTextWithheld
	} else if s.decision == modelTextPermit {
		s.delivery = modelTextPending
	}
	label := modelTextCrossingDecisionPermit
	if refused {
		label = "crossing.decision." + s.decision
	}
	add(label, s)
	return out, nil
}
func crossingConcretePhasePreparingRecord(s crossingState) ([]crossingStep, error) {
	const (
		modelTextCommitting = "committing"
		modelTextDeclassify = "declassify"
		modelTextNone       = "none"
		modelTextPending    = "pending"
		modelTextTransform  = "transform"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	if (s.decision == modelTextTransform || s.decision == modelTextDeclassify) && s.delivery == modelTextNone {
		s.delivery = modelTextPending
		add("crossing."+s.decision, s)
	} else {
		s.phase = modelTextCommitting
		add("internal.prepare-record", s)
	}
	return out, nil
}
func crossingConcretePhaseCommitting(s crossingState) ([]crossingStep, error) {
	const (
		modelTextUnsupported = "unsupported"
	)

	const (
		modelTextCrossingDelivery     = "crossing.delivery"
		modelTextDeliveryPending      = "delivery-pending"
		modelTextDeny                 = "deny"
		modelTextInternalAtomicCommit = "internal.atomic-commit"
		modelTextTerminal             = "terminal"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	if s.count == 0 {
		s.head = 1
		s.count = 1
		s.ledger[0] = crossingEntry{policy: s.cut, outcome: s.decision}
		if s.decision == modelTextDeny || s.decision == modelTextUnsupported {
			s.phase = modelTextTerminal
		}
		add(modelTextInternalAtomicCommit, s)
	} else {
		s.phase = modelTextDeliveryPending
		add(modelTextCrossingDelivery, s)
	}
	return out, nil
}
func crossingConcretePhaseDeliveryPending(s crossingState) ([]crossingStep, error) {
	const (
		modelTextCrossingObservation = "crossing.observation"
		modelTextDelivered           = "delivered"
		modelTextTerminal            = "terminal"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	s.phase = modelTextTerminal
	s.delivery = modelTextDelivered
	add(modelTextCrossingObservation, s)
	return out, nil
}
func crossingMultiConcreteReset(s crossingState) crossingState {
	const (
		modelTextIdle       = "idle"
		modelTextNone       = "none"
		modelTextUnresolved = "unresolved"
	)

	s.phase = modelTextIdle
	s.intent = crossingIntent{}
	s.hasIntent = false
	s.decision = modelTextNone
	s.gate = modelTextUnresolved
	s.capability = modelTextUnresolved
	s.changed = false
	return s
}
func crossingMultiConcreteRespond(s crossingState, slot int, outcome string) []crossingStep {
	const (
		modelTextRuntimeRestart = "runtime.restart"
	)

	out := []crossingStep{}
	key := string("ab"[slot])

	idle := crossingMultiConcreteReset(s)
	known := idle
	known.known |= 1 << slot
	out = append(out, crossingStep{"crossing.result." + outcome + "." + key, known})
	out = append(out, crossingStep{"crossing.outcome.unknown." + key, idle})
	out = append(out, crossingStep{modelTextRuntimeRestart, idle})
	return out
}
func crossingMultiConcreteIdle(s crossingState) ([]crossingStep, error) {
	const (
		modelTextRuntimeRestart = "runtime.restart"
		modelTextUnsupported    = "unsupported"
		modelTextValidating     = "validating"
	)

	const (
		modelTextChanged    = "changed"
		modelTextCompleted  = "completed"
		modelTextDeny       = "deny"
		modelTextFailed     = "failed"
		modelTextFresh      = "fresh"
		modelTextOriginal   = "original"
		modelTextRetry      = "retry"
		modelTextUnresolved = "unresolved"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	add(modelTextRuntimeRestart, s)
	if s.cut == "p0" {
		next := s
		next.cut = "p1"
		add("policy.cut.advance", next)
	}
	positions := s.count
	if positions < 2 {
		positions++
	}
	for slot := range positions {
		fresh := slot == s.count
		mode := modelTextRetry
		bodies := []string{modelTextOriginal, modelTextChanged}
		key := string("ab"[slot])
		if fresh {
			mode = modelTextFresh
			bodies = bodies[:1]
		} else {
			status := modelTextCompleted
			outcome := s.ledger[slot].outcome
			if outcome == modelTextDeny || outcome == modelTextUnsupported || outcome == modelTextUnresolved {
				status = modelTextFailed
			}
			add("crossing.status."+status+"."+key, s)
		}
		for _, item := range crossingMultiInputs {
			for _, body := range bodies {
				next := crossingMultiConcreteReset(s)
				next.phase = modelTextValidating
				next.hasIntent = true
				next.intent = crossingIntent{slot: slot, item: item, body: body, mode: mode}
				add("crossing.request."+mode+"."+key, next)
			}
		}
	}
	return out, nil
}
func crossingMultiConcretePhaseValidating(s crossingState) ([]crossingStep, error) {
	const (
		modelTextInternalValidate = "internal.validate"
		modelTextResolvingCut     = "resolving-cut"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	s.phase = modelTextResolvingCut
	add(modelTextInternalValidate, s)
	return out, nil
}
func crossingMultiConcretePhaseResolvingCut(s crossingState) ([]crossingStep, error) {
	const (
		modelTextGating                   = "gating"
		modelTextInternalResolvePolicyCut = "internal.resolve-policy-cut"
		modelTextResolvingCapability      = "resolving-capability"
		modelTextUnresolved               = "unresolved"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	s.phase = modelTextResolvingCapability
	if s.intent.item == modelTextUnresolved {
		s.phase = modelTextGating
	}
	add(modelTextInternalResolvePolicyCut, s)
	return out, nil
}
func crossingMultiConcretePhaseResolvingCapability(s crossingState) ([]crossingStep, error) {
	const (
		modelTextUnsupported = "unsupported"
	)

	const (
		modelTextDeclassify = "declassify"
		modelTextDeny       = "deny"
		modelTextForbidden  = "forbidden"
		modelTextGating     = "gating"
		modelTextPermit     = "permit"
		modelTextSupported  = "supported"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	s.capability = modelTextSupported
	if s.intent.item == modelTextUnsupported {
		s.capability = modelTextUnsupported
	}
	s.gate = modelTextPermit
	if s.intent.item == modelTextForbidden || (s.intent.item == modelTextDeclassify && s.cut == "p0") {
		s.gate = modelTextDeny
	}
	s.phase = modelTextGating
	add("internal.resolve-capability", s)
	return out, nil
}
func crossingMultiConcretePhaseGating(s crossingState, slot int, key string) ([]crossingStep, error) {
	const (
		modelTextUnsupported = "unsupported"
	)

	const (
		modelTextDeclassify      = "declassify"
		modelTextDeny            = "deny"
		modelTextPermit          = "permit"
		modelTextPreparingRecord = "preparing-record"
		modelTextRetry           = "retry"
		modelTextSupported       = "supported"
		modelTextTransform       = "transform"
		modelTextUnresolved      = "unresolved"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	if s.intent.mode == modelTextRetry {
		entry := s.ledger[slot]
		policy := s.cut
		if s.intent.item == modelTextUnresolved {
			policy = ""
		}
		if s.intent.item != entry.item || s.intent.body != entry.body || policy != entry.policy || (s.head != entry.before && s.head != entry.after) {
			add("crossing.replay.reject."+key, crossingMultiConcreteReset(s))
		} else {
			out = append(out, crossingMultiConcreteRespond(s, slot, entry.outcome)...)
		}
		return out, nil
	}
	switch {
	case s.intent.item == modelTextUnresolved:
		s.decision = modelTextUnresolved
	case s.gate == modelTextDeny:
		s.decision = modelTextDeny
	case s.capability != modelTextSupported:
		s.decision = modelTextUnsupported
	case s.intent.item == modelTextTransform || s.intent.item == modelTextDeclassify:
		s.decision = s.intent.item
	default:
		s.decision = modelTextPermit
	}
	label := modelTextPermit
	if s.decision == modelTextDeny || s.decision == modelTextUnsupported || s.decision == modelTextUnresolved {
		label = s.decision
	}
	s.phase = modelTextPreparingRecord
	add("crossing.decision."+label+"."+key, s)
	return out, nil
}
func crossingMultiConcretePhasePreparingRecord(s crossingState, key string) ([]crossingStep, error) {
	const (
		modelTextCommitting = "committing"
		modelTextDeclassify = "declassify"
		modelTextTransform  = "transform"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	if (s.decision == modelTextTransform || s.decision == modelTextDeclassify) && !s.changed {
		s.changed = true
		add("crossing."+s.decision+"."+key, s)
	} else {
		s.phase = modelTextCommitting
		add("internal.prepare-record", s)
	}
	return out, nil
}
func crossingMultiConcretePhaseCommitting(s crossingState, slot int) ([]crossingStep, error) {
	const (
		modelTextUnsupported = "unsupported"
	)

	const (
		modelTextDelivering           = "delivering"
		modelTextDeny                 = "deny"
		modelTextFresh                = "fresh"
		modelTextInternalAtomicCommit = "internal.atomic-commit"
		modelTextResponding           = "responding"
		modelTextUnresolved           = "unresolved"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	if slot != s.count || s.count >= 2 || s.intent.mode != modelTextFresh {
		return nil, errors.New("invalid concrete fresh claim")
	}
	nextHead := s.head
	policy := ""
	if s.intent.item != modelTextUnresolved {
		nextHead++
		policy = s.cut
	}
	s.ledger[s.count] = crossingEntry{s.intent.item, s.intent.body, policy, s.decision, s.head, nextHead}
	s.count++
	s.head = nextHead
	s.phase = modelTextDelivering
	if s.decision == modelTextDeny || s.decision == modelTextUnsupported || s.decision == modelTextUnresolved {
		s.phase = modelTextResponding
	}
	add(modelTextInternalAtomicCommit, s)
	return out, nil
}
func crossingMultiConcretePhaseDelivering(s crossingState, key string) ([]crossingStep, error) {
	const (
		modelTextResponding = "responding"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	s.phase = modelTextResponding
	s.effects++
	add("crossing.delivery."+key, s)
	return out, nil
}
func crossingMultiConcretePhaseResponding(s crossingState, slot int) ([]crossingStep, error) {
	out := []crossingStep{}
	out = append(out, crossingMultiConcreteRespond(s, slot, s.decision)...)
	return out, nil
}
